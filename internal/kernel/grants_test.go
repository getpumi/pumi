// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
)

// grantOf returns the capabilities with only the commands, the tools for
// reading files and running commands, and the models as the network.
func grantOf(commands ...string) *harnessv1alpha1.Capabilities {
	return &harnessv1alpha1.Capabilities{
		Commands: commands,
		Tools:    []harnessv1alpha1.Capabilities_ToolKind{toolRead, toolRun},
		Network:  &harnessv1alpha1.Capabilities_Network{Access: harnessv1alpha1.Capabilities_Network_ACCESS_GATEWAY},
	}
}

// documentOf returns the invocation document that req records.
func documentOf(t *testing.T, req *cloudeventsv1.CloudEvent) *runnerv1alpha1.Invocation {
	t.Helper()
	var data eventsv1alpha1.InvocationRequested
	if err := unpack(req, &data); err != nil {
		t.Fatal(err)
	}
	doc, err := events.Document(&data)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// withGrants gives the kernel k a ceiling and a grant of planner and
// implementer that differ from each other and from the ceiling.
func withGrants(k *kernel) {
	k.cfg.Base.Capabilities = testCapabilities()
	k.cfg.Grants = map[string]*harnessv1alpha1.Capabilities{
		"planner":     grantOf("go list"),
		"implementer": grantOf("make test"),
	}
}

// roleState returns the name and invocation of the agent state of wf whose
// model role is role.
func roleState(t *testing.T, wf map[string]*workflowv1alpha1.Invoke, role string) (string, *workflowv1alpha1.Invoke) {
	t.Helper()
	for name, inv := range wf {
		if inv.GetModelRole() == role {
			return name, inv
		}
	}
	t.Fatalf("the first workflow has no agent state of the model role %q", role)
	return "", nil
}

// Verifies: GRT-002
func TestEachAgentRunGetsOnlyTheGrantOfItsModelRole(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	withGrants(k)
	states := agentStates(t, k.cfg.Workflow)
	for role, want := range k.cfg.Grants {
		name, inv := roleState(t, states, role)
		doc := documentOf(t, mustRequest(t, r, name, inv))
		// The implementing state gets the project's checks and the plan's
		// commands in place of its grant's commands (PGR-009); this project
		// lists none and the plan none.
		if inv.GetPlanGrants() {
			want = proto.CloneOf(want)
			want.Commands = nil
		}
		if !proto.Equal(doc.GetCapabilities(), want) {
			t.Errorf("the capabilities of the %s run = %v, want the grant %v", role, doc.GetCapabilities(), want)
		}
	}
	// The grants differ from each other and from the ceiling, so the check
	// above shows that no run holds a command of another's.
	name, inv := roleState(t, states, "implementer")
	doc := documentOf(t, mustRequest(t, r, name, inv))
	for _, c := range []string{"go list", "GOWORK=off go vet"} {
		if strings.Contains(strings.Join(doc.GetCapabilities().GetCommands(), "\n"), c) {
			t.Errorf("the implementer's capabilities hold %q", c)
		}
	}
}

// Verifies: GRT-002
func TestTheTaskSectionListsTheGrantAndNotTheCeiling(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{Commands: []string{"make test"}}, treeFiles{})
	withGrants(k)
	name, inv := roleState(t, agentStates(t, k.cfg.Workflow), "implementer")
	section, ok := limitsOf(taskOf(t, mustRequest(t, r, name, inv)))
	if !ok {
		t.Fatal("the task has no section on what the run may do")
	}
	if !strings.Contains(section, "`make test`") || strings.Contains(section, "GOWORK=off go vet") {
		t.Errorf("the section does not list only the grant:\n%s", section)
	}
}

// Verifies: GRT-002
func TestTheRetryOfAStoppedRunGetsItsRolesGrant(t *testing.T) {
	// The project's check is the one command of the implementer's grant, and
	// the plan lists none, so the implementing state's commands equal it.
	k, r := firstWorkflowKernel(t, Project{Commands: []string{"make test"}}, treeFiles{})
	withGrants(k)
	r.stopped = &stoppedRun{
		invocation: "p1/1", tree: inputTree, state: "implementing",
		outcome: eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED,
	}
	doc := documentOf(t, mustRequest(t, r, "implementing", k.states["implementing"].GetInvoke()))
	if !proto.Equal(doc.GetCapabilities(), k.cfg.Grants["implementer"]) {
		t.Errorf("the retry's capabilities = %v, want the implementer's grant", doc.GetCapabilities())
	}
}

// Verifies: GRT-002
func TestACheckKeepsTheCeiling(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	withGrants(k)
	checked := false
	for _, s := range k.cfg.Workflow.Definition().GetStates() {
		inv, ok := s.GetEntry().(*workflowv1alpha1.State_Invoke)
		if !ok || inv.Invoke.GetKind() == workflowv1alpha1.Invoke_KIND_HARNESS {
			continue
		}
		doc := documentOf(t, mustRequest(t, r, s.GetName(), inv.Invoke))
		if !proto.Equal(doc.GetCapabilities(), k.cfg.Base.GetCapabilities()) {
			t.Errorf("the capabilities of %s = %v, want the ceiling", s.GetName(), doc.GetCapabilities())
		}
		checked = true
	}
	if !checked {
		t.Fatal("the first workflow has no check or external action")
	}
}

// Verifies: GRT-002
func TestAnAgentRunWhoseModelRoleHasNoGrantFailsTheRequest(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	withGrants(k)
	delete(k.cfg.Grants, "implementer")
	_, err := r.request(t.Context(), "implementing", k.states["implementing"].GetInvoke(), "cause")
	if err == nil || !strings.Contains(err.Error(), `"implementer"`) {
		t.Fatalf("request error = %v, want one that names the role implementer", err)
	}
}

// Verifies: GRT-002
func TestWithNoGrantsAnAgentRunKeepsTheBaseCapabilities(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	k.cfg.Base.Capabilities = testCapabilities()
	doc := documentOf(t, mustRequest(t, r, "planning", k.states["planning"].GetInvoke()))
	if !proto.Equal(doc.GetCapabilities(), testCapabilities()) {
		t.Errorf("the capabilities = %v, want Base's", doc.GetCapabilities())
	}
}

// implementersPaths is the lead-in of the list of the paths that the
// implementing run may write, in the planning task (decision 0381).
const implementersPaths = "The paths that the run that implements the plan may write"

// Verifies: decision 0381
func TestThePlanningTaskNamesThePathsTheImplementerMayWrite(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	withGrants(k)
	k.cfg.Grants["implementer"].WritePaths = []string{"cmd/**", "go.mod"}
	k.cfg.Grants["planner"].WritePaths = []string{"openspec/changes/**"}
	states := agentStates(t, k.cfg.Workflow)
	name, inv := roleState(t, states, "planner")
	task := taskOf(t, mustRequest(t, r, name, inv))
	_, after, ok := strings.Cut(task, implementersPaths)
	if !ok {
		t.Fatalf("the planning task does not name the implementer's write paths:\n%s", task)
	}
	list, _, _ := strings.Cut(after, "\n## ")
	if !strings.Contains(list, "`cmd/**`") || !strings.Contains(list, "`go.mod`") || strings.Contains(list, "openspec/changes") {
		t.Errorf("the list holds other than the implementer's write paths:\n%s", list)
	}
	name, inv = roleState(t, states, "implementer")
	if task := taskOf(t, mustRequest(t, r, name, inv)); strings.Contains(task, implementersPaths) {
		t.Errorf("the implementing task names the implementer's write paths:\n%s", task)
	}
}

// Verifies: decision 0381
func TestWithNoGrantsThePlanningTaskNamesTheCeilingsWritePaths(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	k.cfg.Base.Capabilities = testCapabilities()
	k.cfg.Base.Capabilities.WritePaths = []string{"internal/**"}
	name, inv := roleState(t, agentStates(t, k.cfg.Workflow), "planner")
	task := taskOf(t, mustRequest(t, r, name, inv))
	_, after, ok := strings.Cut(task, implementersPaths)
	if !ok || !strings.Contains(after, "`internal/**`") {
		t.Errorf("the planning task does not name the ceiling's write paths:\n%s", task)
	}
}
