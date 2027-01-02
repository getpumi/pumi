// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"slices"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/kernel/workflow"
)

// basicsProject is a project with check commands and protected paths, which
// archives where step says.
func basicsProject(step configv1alpha1.Project_ArchiveStep) Project {
	return Project{
		Commands:       []string{"make build", "make test"},
		ProtectedPaths: []string{"AGENTS.md", "openspec/specs/**"},
		ArchiveStep:    step,
	}
}

// succeeded follows the request, the result and the finish, as succeeded, of
// the next invocation of state, whose result carries tree and the output out,
// and returns the events it followed, so that a test can replay them in
// another kernel, as after a restart.
func succeeded(t *testing.T, k *kernel, r *planRun, state, out, tree string) []*cloudeventsv1.CloudEvent {
	t.Helper()
	req, err := r.request(t.Context(), state, k.states[state].GetInvoke(), "cause")
	if err != nil {
		t.Fatal(err)
	}
	evs := []*cloudeventsv1.CloudEvent{req}
	if err := k.follow(req); err != nil {
		t.Fatal(err)
	}
	attrs := events.Attributes{Source: "/runner", Subject: r.invocation, Tenant: "kernel"}
	attrs.ID = "result-" + r.invocation
	res, err := events.New(&eventsv1alpha1.InvocationResult{Invocation: r.invocation, Output: out, Tree: tree, EvidenceCheck: &eventsv1alpha1.InvocationResult_EvidenceCheck{}}, attrs)
	if err != nil {
		t.Fatal(err)
	}
	attrs.ID = "finished-" + r.invocation
	fin, err := events.New(&eventsv1alpha1.InvocationFinished{
		Invocation: r.invocation, Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED,
	}, attrs)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []*cloudeventsv1.CloudEvent{res, fin} {
		if err := k.follow(e); err != nil {
			t.Fatal(err)
		}
		evs = append(evs, e)
	}
	return evs
}

// archivedOf returns the archived change that the next check of state would
// be given, and whether it is given the project's checks at all.
func archivedOf(t *testing.T, k *kernel, r *planRun, state string) (string, bool) {
	t.Helper()
	pc := documentOfState(t, k, r, state).GetInput().GetProjectChecks()
	return pc.GetArchivedChange(), pc != nil
}

// Verifies: BAS-004
func TestACheckThatAsksForTheProjectChecksGetsThem(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING), treeFiles{})
	pc := documentOfState(t, k, r, "checking").GetInput().GetProjectChecks()
	if pc == nil {
		t.Fatal("the checking state's input has no project checks")
	}
	if want := []string{"make build", "make test"}; !slices.Equal(pc.GetCheckCommands(), want) {
		t.Errorf("the check commands are %q, want %q", pc.GetCheckCommands(), want)
	}
	if want := []string{"AGENTS.md", "openspec/specs/**"}; !slices.Equal(pc.GetProtectedPaths(), want) {
		t.Errorf("the protected paths are %q, want %q", pc.GetProtectedPaths(), want)
	}
	for _, state := range []string{"planning", "implementing", "spec", "door", "archiving", "report-coverage", "conformance-audit"} {
		if got := documentOfState(t, k, r, state).GetInput().GetProjectChecks(); got != nil {
			t.Errorf("the input of %s has the project checks %v, want none: the state does not ask for them", state, got)
		}
	}
}

// Verifies: BAS-004
func TestTheChecksAfterTheArchiveStepNameTheChangeAsArchived(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING), treeFiles{})
	succeeded(t, k, r, "implementing", `{"summary":"s"}`, "tree-impl")
	if got, ok := archivedOf(t, k, r, "checking"); !ok || got != "" {
		t.Errorf("before the archive step the change is %q, project checks %v, want none archived", got, ok)
	}
	evs := succeeded(t, k, r, "archiving", "", "tree-archived")
	doc := documentOfState(t, k, r, "checking")
	if got := doc.GetInput().GetProjectChecks().GetArchivedChange(); got != "p1" || doc.GetInput().GetTree() != "tree-archived" {
		t.Errorf("after the archive step the check starts from %q with the archived change %q, want tree-archived and p1", doc.GetInput().GetTree(), got)
	}
	// The same after a restart, which follows the same events again.
	k2, r2 := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING), treeFiles{})
	succeeded(t, k2, r2, "implementing", `{"summary":"s"}`, "tree-impl")
	for _, e := range evs {
		if err := k2.follow(e); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := archivedOf(t, k2, r2, "checking"); got != "p1" {
		t.Errorf("after a restart the archived change is %q, want p1", got)
	}
	// A later implementing run leaves another tree, which the archive step has
	// not archived.
	succeeded(t, k, r, "implementing", `{"summary":"s"}`, "tree-fix")
	if got, _ := archivedOf(t, k, r, "checking"); got != "" {
		t.Errorf("after a later implementing run the archived change is %q, want none", got)
	}
}

// Verifies: BAS-004
func TestTheChecksBeforeTheArchiveStepAfterTheAuditNameNoArchivedChange(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE), treeFiles{})
	succeeded(t, k, r, "implementing", `{"summary":"s"}`, "tree-impl")
	if got, ok := archivedOf(t, k, r, "checking"); !ok || got != "" {
		t.Errorf("the archived change of the checking state is %q, project checks %v, want none and the project checks", got, ok)
	}
	succeeded(t, k, r, "archiving", "", "tree-archived")
	if got, ok := archivedOf(t, k, r, "archived-checking"); !ok || got != "p1" {
		t.Errorf("the archived change of the archived-checking state is %q, project checks %v, want p1", got, ok)
	}
}

// Verifies: BAS-004
func TestUnderNoArchiveStepNoCheckNamesAnArchivedChange(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_OFF), treeFiles{})
	succeeded(t, k, r, "implementing", `{"summary":"s"}`, "tree-impl")
	// Even a result that carries a tree from an archive-like state names no
	// archived change when the project does not archive.
	succeeded(t, k, r, "archiving", "", "tree-archived")
	if got, ok := archivedOf(t, k, r, "checking"); !ok || got != "" {
		t.Errorf("under the archive step off the archived change is %q, project checks %v, want none", got, ok)
	}
}

// Verifies: BAS-007
func TestImplementingAfterFailedChecksGetsTheirFindings(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_OFF), treeFiles{})
	const heading = "## The checks' findings"
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, heading) {
		t.Errorf("the first implementing task holds the checks' findings:\n%s", got)
	}
	result(t, k, r, "checking", `{"verifyPassed":{"tree":"`+inputTree+`","gateVersion":"v1","value":false},`+
		`"pathsProtected":{"baseTree":"b","headTree":"`+inputTree+`"},`+
		`"findings":["make test exited with status 2:\n--- FAIL: TestX\n    x_test.go:3: boom\n\nFAIL\n"," ","make lint exited with status 1"]}`)
	// Each finding keeps its line breaks: the lines after its first are an
	// indented block under its item.
	want := strings.Join([]string{
		"",
		"## The checks' findings",
		"",
		"The checks failed the tree as the last implementing run left it. Fix each finding, then report the change again:",
		"",
		"- make test exited with status 2:",
		"",
		"      --- FAIL: TestX",
		"          x_test.go:3: boom",
		"",
		"      FAIL",
		"- make lint exited with status 1",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "implementing"); !strings.HasSuffix(got, want) {
		t.Errorf("the implementing task after failing tests =\n%s\nwant it to end with\n%s", got, want)
	}
	for _, state := range []string{"planning", "plan-review", "conformance-audit"} {
		if got := taskOfState(t, k, r, state); strings.Contains(got, heading) {
			t.Errorf("the task of %s holds the checks' findings:\n%s", state, got)
		}
	}
	result(t, k, r, "checking", `{"verifyPassed":{"tree":"`+inputTree+`","gateVersion":"v1","value":true},`+
		`"pathsProtected":{"baseTree":"b","headTree":"`+inputTree+`","value":["AGENTS.md"]}}`)
	if got := taskOfState(t, k, r, "implementing"); !strings.Contains(got, "\n- none given\n") {
		t.Errorf("the implementing task after a protected path changed, with no findings =\n%s\nwant it to say none were given", got)
	}
	result(t, k, r, "checking", `{"verifyPassed":{"tree":"`+inputTree+`","gateVersion":"v1","value":true},`+
		`"pathsProtected":{"baseTree":"b","headTree":"`+inputTree+`"}}`)
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, heading) {
		t.Errorf("the implementing task after a check passed the tree holds the findings:\n%s", got)
	}
}

// Verifies: BAS-007
func TestAChecksResultForAnotherTreeCountsAsFailed(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_OFF), treeFiles{})
	result(t, k, r, "checking", `{"verifyPassed":{"tree":"tree-9","gateVersion":"v1","value":true},`+
		`"pathsProtected":{"baseTree":"b","headTree":"tree-9"}}`)
	if got := taskOfState(t, k, r, "implementing"); !strings.Contains(got, "## The checks' findings") {
		t.Errorf("the implementing task after a check for another tree =\n%s\nwant the findings section, as the gate denies", got)
	}
}

// Verifies: BAS-005, BAS-007
func TestEachWayTheChecksGateDeniesCountsAsFailed(t *testing.T) {
	t.Parallel()
	verify := func(tree string, value bool) *factsv1alpha1.VerifyPassed {
		return &factsv1alpha1.VerifyPassed{Tree: tree, GateVersion: "v1", Value: value}
	}
	paths := func(tree string, value ...string) *factsv1alpha1.PathsProtected {
		return &factsv1alpha1.PathsProtected{BaseTree: "b", HeadTree: tree, Value: value}
	}
	for _, c := range []struct {
		name   string
		tree   string
		out    *workflowv1alpha1.CheckingOutput
		failed bool
	}{
		{"the basics hold", "tree-1", &workflowv1alpha1.CheckingOutput{VerifyPassed: verify("tree-1", true), PathsProtected: paths("tree-1")}, false},
		{"verify.passed is false", "tree-1", &workflowv1alpha1.CheckingOutput{VerifyPassed: verify("tree-1", false), PathsProtected: paths("tree-1")}, true},
		{"verify.passed is missing", "tree-1", &workflowv1alpha1.CheckingOutput{PathsProtected: paths("tree-1")}, true},
		{"verify.passed is for another tree", "tree-1", &workflowv1alpha1.CheckingOutput{VerifyPassed: verify("tree-9", true), PathsProtected: paths("tree-1")}, true},
		{"paths.protected is missing", "tree-1", &workflowv1alpha1.CheckingOutput{VerifyPassed: verify("tree-1", true)}, true},
		// Only the missing fact tells this case apart: the empty head tree
		// of a missing paths.protected is the check's tree.
		{"paths.protected is missing for a check with no input tree", "", &workflowv1alpha1.CheckingOutput{VerifyPassed: verify("", true)}, true},
		{"paths.protected is for another tree", "tree-1", &workflowv1alpha1.CheckingOutput{VerifyPassed: verify("tree-1", true), PathsProtected: paths("tree-9")}, true},
		{"paths.protected holds a path", "tree-1", &workflowv1alpha1.CheckingOutput{VerifyPassed: verify("tree-1", true), PathsProtected: paths("tree-1", "AGENTS.md")}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := &planRun{}
			c.out.Findings = []string{"a finding"}
			r.followChecks(c.out, c.tree)
			if r.checksFailed != c.failed {
				t.Errorf("checksFailed = %v, want %v", r.checksFailed, c.failed)
			}
			if !slices.Equal(r.checkFindings, []string{"a finding"}) {
				t.Errorf("checkFindings = %q, want the output's findings", r.checkFindings)
			}
		})
	}
}

// targetOf returns the target of the first transition of state on a result
// with the action action that holds under the project's archive step.
func targetOf(t *testing.T, k *kernel, state, action string) string {
	t.Helper()
	for _, tr := range k.cfg.Workflow.Transitions() {
		if tr.State == state && tr.Trigger == workflow.Result && tr.Action == action && tr.Holds(k.cfg.Project.ArchiveStep) {
			return tr.Target
		}
	}
	t.Fatalf("the state %s has no %s transition on a result", state, action)
	return ""
}

// TestAFixAfterArchivedCheckingGoesThroughTheArchiveStepAgain: under the
// archive step after the conformance audit, the implementing run that fixes a
// denied archived check goes to the archive step, not to checking, so that
// the check after it gets the archive step's tree with the plan's change
// named as archived (decision 0380).
//
// Verifies: BAS-004
func TestAFixAfterArchivedCheckingGoesThroughTheArchiveStepAgain(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE), treeFiles{})
	succeeded(t, k, r, "implementing", `{"summary":"s"}`, "tree-impl")
	succeeded(t, k, r, "archiving", "", "tree-archived")
	succeeded(t, k, r, "archived-checking", `{"verifyPassed":{"tree":"tree-archived","gateVersion":"v1","value":false},`+
		`"pathsProtected":{"baseTree":"b","headTree":"tree-archived"},"findings":["make test exited with status 1"]}`, "")
	fix := targetOf(t, k, "archived-checking", "retry")
	succeeded(t, k, r, fix, `{"summary":"s"}`, "tree-fix")
	next := targetOf(t, k, fix, "advance")
	if next != "archiving" {
		doc := documentOfState(t, k, r, next)
		t.Fatalf("after the fix in %s the plan goes to %s, whose check starts from %q with the archived change %q, want archiving",
			fix, next, doc.GetInput().GetTree(), doc.GetInput().GetProjectChecks().GetArchivedChange())
	}
	succeeded(t, k, r, next, "", "tree-rearchived")
	check := targetOf(t, k, next, "advance")
	doc := documentOfState(t, k, r, check)
	if got := doc.GetInput().GetProjectChecks().GetArchivedChange(); check != "archived-checking" || got != "p1" || doc.GetInput().GetTree() != "tree-rearchived" {
		t.Errorf("after the archive step the plan goes to %s, whose check starts from %q with the archived change %q, want archived-checking from tree-rearchived with p1",
			check, doc.GetInput().GetTree(), got)
	}
}
