// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"form31.dev/form31/api/events"
	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/kernel/workflow"
)

// asking returns the JSON of an agent output with the fields in extra, such as
// `"plan":"p"`, and the command requests, as command, reason and task triples.
func asking(extra string, commands ...[3]string) string {
	var items []string
	for _, c := range commands {
		items = append(items, `{"command":"`+c[0]+`","reason":"`+c[1]+`","task":"`+c[2]+`"}`)
	}
	if extra != "" {
		extra += ","
	}
	return `{` + extra + `"commandRequests":[` + strings.Join(items, ",") + `]}`
}

// askRun lets the kernel follow the invocation.requested of the plan's next
// invocation in state, its invocation.result with the output out and the tree
// tree, which may be empty, and its invocation.finished, which succeeded, and
// returns that invocation.finished.
func askRun(t *testing.T, k *kernel, r *planRun, state, out, tree string) *cloudeventsv1.CloudEvent {
	t.Helper()
	r.state = state
	if err := k.follow(mustRequest(t, r, state, k.states[state].GetInvoke())); err != nil {
		t.Fatal(err)
	}
	res, err := events.New(&eventsv1alpha1.InvocationResult{Invocation: r.invocation, Output: out, Tree: tree},
		events.Attributes{ID: "result-" + r.invocation, Source: "/runner", Subject: r.invocation, Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	if err := k.follow(res); err != nil {
		t.Fatal(err)
	}
	fin := finishedOf(t, r)
	if err := k.follow(fin); err != nil {
		t.Fatal(err)
	}
	return fin
}

// answeredBy lets k follow a grant.requested of p1 from the agent run p1/1 of
// the model role in state with the commands, and the answer to it, a
// grant.allowed when allow is true and otherwise a grant.refused with the
// reason.
func answeredBy(t *testing.T, k *kernel, role, state string, allow bool, reason string, commands ...string) {
	t.Helper()
	req := &eventsv1alpha1.GrantRequested{Plan: "p1", Invocation: "p1/1", ModelRole: role, State: state}
	for _, c := range commands {
		req.Commands = append(req.Commands, &eventsv1alpha1.GrantRequested_Command{Command: c})
	}
	id := "request-" + role + "-" + strings.Join(commands, "-")
	follow(t, k, req, id)
	if allow {
		follow(t, k, &eventsv1alpha1.GrantAllowed{Plan: "p1", Request: id, Person: "michael"}, "answer-"+id)
		return
	}
	follow(t, k, &eventsv1alpha1.GrantRefused{Plan: "p1", Request: id, Person: "michael", Reason: reason}, "answer-"+id)
}

// firedOf returns the transition.fired events that c appended.
func firedOf(t *testing.T, c *scriptClient) []*eventsv1alpha1.TransitionFired {
	t.Helper()
	var out []*eventsv1alpha1.TransitionFired
	for _, e := range c.appended {
		if e.GetType() == events.TypeTransitionFired {
			var f eventsv1alpha1.TransitionFired
			if err := unpack(e, &f); err != nil {
				t.Fatal(err)
			}
			out = append(out, &f)
		}
	}
	return out
}

// questionOf returns the question of the escalation.raised that c appended.
func questionOf(t *testing.T, c *scriptClient) string {
	t.Helper()
	for _, e := range c.appended {
		if e.GetType() == events.TypeEscalationRaised {
			var raised eventsv1alpha1.EscalationRaised
			if err := unpack(e, &raised); err != nil {
				t.Fatal(err)
			}
			return raised.GetQuestion()
		}
	}
	t.Fatal("the kernel raised no escalation")
	return ""
}

// recoveryKernel returns a kernel of a workflow whose implementing state
// starts a harness and has no transition on asked, with the client c and the
// plan p1 in implementing.
func recoveryKernel(t *testing.T, c *scriptClient) (*kernel, *planRun) {
	t.Helper()
	wf, err := workflow.Load(os.DirFS("testdata/recovery"), "workflow.txtpb")
	if err != nil {
		t.Fatal(err)
	}
	k, err := newKernel(Config{
		Client: c, Workflow: wf,
		Base: &runnerv1alpha1.Invocation{
			Input:        &harnessv1alpha1.Input{Repo: "case", Tree: inputTree},
			Capabilities: grantOf("make test"),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	follow(t, k, &eventsv1alpha1.PlanAdded{Plan: "p1", Track: "a"}, "add-p1")
	r := k.plans["p1"]
	r.started, r.state = true, "implementing"
	return k, r
}

const licenseRequest = `the change adds a module`

// Verifies: ASK-002
func TestEveryAgentStateThatCanAskTellsTheAgentHowToAsk(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, testProject, treeFiles{"AGENTS.md": true})
	k.cfg.Base.Capabilities = testCapabilities()
	states := agentStates(t, k.cfg.Workflow)
	if len(states) != 20 {
		t.Fatalf("the first workflow has %d agent states, want 20", len(states))
	}
	for name, inv := range states {
		section, ok := limitsOf(taskOf(t, mustRequest(t, r, name, inv)))
		if !ok {
			t.Errorf("the task of %s has no section on what the run may do", name)
			continue
		}
		// The seven states that can ask try arbitrate on asked, so an arbitration
		// answers a command within the ceiling (requirements ASK-002 and EXC-002).
		// The run that proposes follow-ups cannot ask: its output lists no
		// command requests.
		canAsk := !isArbitration(inv.GetOutputMessage()) && canAskIn(inv.GetOutputMessage())
		checkAskingSection(t, name, section, canAsk, r.canArbitrate(name))
	}
}

// checkAskingSection fails the test unless the section of the state name says
// how to ask for commands when canAsk is true, and says nothing about it when
// it is false: a run of an arbitration cannot ask, as its output lists no
// command requests and its state has no transition on asked. A state that tries
// arbitrate on asked says that an arbitration answers a command within the
// ceiling, and a person answers any other otherwise.
func checkAskingSection(t *testing.T, name, section string, canAsk, arbitrated bool) {
	t.Helper()
	if !canAsk {
		if strings.Contains(section, "commandRequests") {
			t.Errorf("the section of %s says how to ask:\n%s", name, section)
		}
		return
	}
	if arbitrated {
		if !strings.Contains(section, arbitratedWords) || !strings.HasSuffix(section, closingWords) {
			t.Errorf("the section of %s does not hold the words of an arbitrated state before the closing words:\n%s", name, section)
		}
		return
	}
	for _, want := range []string{"`commandRequests`", "the reason", "the task", "A person answers", askingWords} {
		if !strings.Contains(section, want) {
			t.Errorf("the section of %s does not hold %q:\n%s", name, want, section)
		}
	}
	if !strings.HasSuffix(section, closingWords) {
		t.Errorf("the section of %s does not end with the closing words:\n%s", name, section)
	}
}

// Verifies: ASK-002
func TestAStateWithNoTransitionOnAskedSaysNothingAboutAsking(t *testing.T) {
	t.Parallel()
	k, r := recoveryKernel(t, &scriptClient{})
	task := taskOf(t, mustRequest(t, r, "implementing", k.states["implementing"].GetInvoke()))
	section, ok := limitsOf(task)
	if !ok {
		t.Fatalf("the task has no section on what the run may do:\n%s", task)
	}
	if strings.Contains(task, "commandRequests") || !strings.HasSuffix(section, closingWords) {
		t.Errorf("the task of a state that cannot ask names commandRequests or lost its closing words:\n%s", task)
	}
}

// Verifies: ASK-004
func TestTheKernelRecordsTheImplementersRequestBeforeItFiresAsked(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := grantKernel(t, c)
	fin := askRun(t, k, r, "implementing", asking("", [3]string{"make license", licenseRequest, "3.1"}), "")
	if err := k.fireFor(t.Context(), fin); err != nil {
		t.Fatal(err)
	}
	reqs := requestsOf(t, c)
	if len(reqs) != 1 {
		t.Fatalf("the kernel appended %d grant.requested events, want 1: %v", len(reqs), c.calls)
	}
	g := reqs[0]
	if g.GetPlan() != "p1" || g.GetInvocation() != r.invocation || g.GetModelRole() != "implementer" || g.GetState() != "implementing" {
		t.Errorf("the request names %s, %s, %s and %s, want p1, %s, implementer and implementing", g.GetPlan(), g.GetInvocation(), g.GetModelRole(), g.GetState(), r.invocation)
	}
	if len(g.GetCommands()) != 1 || g.GetCommands()[0].GetCommand() != "make license" || g.GetCommands()[0].GetReason() != licenseRequest || g.GetCommands()[0].GetTask() != "3.1" {
		t.Errorf("the request's commands are %v, want make license with its reason and the task 3.1", g.GetCommands())
	}
	if got := c.appended[0].GetAttributes()[events.ExtensionCause].GetCeString(); got != fin.GetId() {
		t.Errorf("the request's cause is %q, want the invocation.finished %q", got, fin.GetId())
	}
	if len(c.calls) < 2 || c.calls[0] != "append:grant.requested" || c.calls[1] != "decide:requestGrant" {
		t.Errorf("the kernel's calls are %v, want the request appended and then requestGrant decided", c.calls)
	}
	if slices.Contains(c.calls, "decide:advance") {
		t.Errorf("the kernel decided advance, a transition on result: %v", c.calls)
	}
	moves := firedOf(t, c)
	if len(moves) != 1 || moves[0].GetTrigger() != "asked" || moves[0].GetToState() != "implementing-asking" {
		t.Errorf("the plan fired %v, want asked into implementing-asking", moves)
	}
}

// Verifies: ASK-004
func TestTheSameCommandAskedTwiceIsRequestedOnce(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := grantKernel(t, c)
	fin := askRun(t, k, r, "implementing", asking("", [3]string{"go test ./cmd/...", "r", "2.7"}, [3]string{"go test ./cmd/...", "again", "2.8"}), "")
	if err := k.fireFor(t.Context(), fin); err != nil {
		t.Fatal(err)
	}
	if reqs := requestsOf(t, c); len(reqs) != 1 || !slices.Equal(commandsOf(reqs[0]), []string{"go test ./cmd/..."}) {
		t.Errorf("the requests are %v, want one that lists the command once", reqs)
	}
}

// Verifies: ASK-004
func TestARestartDoesNotAppendTheAgentsRequestAgainAndFiresAskedOnce(t *testing.T) {
	t.Parallel()
	// The kernel stops after it appended the request and before it decided.
	c := &scriptClient{failDecide: true}
	k, r := grantKernel(t, c)
	out := asking("", [3]string{"make license", licenseRequest, "3.1"})
	fin := askRun(t, k, r, "implementing", out, "")
	if err := k.fireFor(t.Context(), fin); err == nil {
		t.Fatal("fireFor succeeded, want the stop of the decision")
	}
	if len(requestsOf(t, c)) != 1 {
		t.Fatalf("the first run appended %d requests, want 1", len(requestsOf(t, c)))
	}
	c2 := &scriptClient{}
	k2, r2 := grantKernel(t, c2)
	for i, e := range c.appended {
		k2.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(100 + i)})
		if err := k2.follow(e); err != nil {
			t.Fatal(err)
		}
	}
	fin2 := askRun(t, k2, r2, "implementing", out, "")
	if err := k2.fireFor(t.Context(), fin2); err != nil {
		t.Fatal(err)
	}
	if reqs := requestsOf(t, c2); len(reqs) != 0 {
		t.Errorf("after a restart the kernel appended %d grant.requested events, want none", len(reqs))
	}
	if moves := firedOf(t, c2); len(c2.calls) == 0 || c2.calls[0] != "decide:requestGrant" || len(moves) != 1 || moves[0].GetTrigger() != "asked" {
		t.Errorf("after a restart the kernel's calls are %v and it fired %v, want requestGrant decided and asked fired once", c2.calls, moves)
	}
}

// Verifies: ASK-004
func TestAPlannersRequestKeepsTheLastPlanningOutputAndAsksForNoPlanCommands(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := grantKernel(t, c)
	planned(t, k, r, `{"plan":"the plan","declaredPaths":["internal/**"],"commands":[{"command":"make generate","reason":"r","task":"1.1"}]}`)
	fin := askRun(t, k, r, "planning", asking(`"plan":"half","declaredPaths":["other/**"],"commands":[{"command":"make license","reason":"r","task":"1.2"}]`,
		[3]string{"go test ./internal/...", "to see what it covers", "2.1"}), "")
	if err := k.fireFor(t.Context(), fin); err != nil {
		t.Fatal(err)
	}
	reqs := requestsOf(t, c)
	if len(reqs) != 1 || reqs[0].GetModelRole() != "planner" || !slices.Equal(commandsOf(reqs[0]), []string{"go test ./internal/..."}) {
		t.Fatalf("the requests are %v, want one of the planner for go test ./internal/... and none for the commands of a plan", reqs)
	}
	task := taskOfState(t, k, r, "plan-review")
	for _, want := range []string{"`internal/**`", "`make generate`"} {
		if !strings.Contains(task, want) {
			t.Errorf("the planning output section does not hold %q after the planner asked:\n%s", want, task)
		}
	}
	for _, not := range []string{"other/**", "> half", "`make license`"} {
		if strings.Contains(task, not) {
			t.Errorf("the planning output section holds %q from the output that asked:\n%s", not, task)
		}
	}
}

// Verifies: ASK-007, PGR-009, GRT-002
func TestAYesGrantsTheCommandToTheRoleForTheRestOfThePlan(t *testing.T) {
	t.Parallel()
	k, r := grantKernel(t, &scriptClient{})
	planned(t, k, r, output([3]string{"go test ./internal/kernel/...", "r", "2.1"}))
	answeredBy(t, k, "implementer", "implementing", true, "", "make license")
	want := []string{"make build", "make test", "go test ./internal/kernel/...", "make license"}
	for range 2 {
		doc := documentOf(t, mustRequest(t, r, "implementing", k.states["implementing"].GetInvoke()))
		if !slices.Equal(doc.GetCapabilities().GetCommands(), want) {
			t.Errorf("the implementing run's commands are %q, want %q", doc.GetCapabilities().GetCommands(), want)
		}
		section, _ := limitsOf(taskOf(t, mustRequest(t, r, "implementing", k.states["implementing"].GetInvoke())))
		if !strings.Contains(section, "`make license`") {
			t.Errorf("the section on what the run may do does not list make license:\n%s", section)
		}
	}
	// Another role gets nothing from it, and nor does another plan.
	for _, state := range []string{"planning", "plan-review"} {
		doc := documentOf(t, mustRequest(t, r, state, k.states[state].GetInvoke()))
		if slices.Contains(doc.GetCapabilities().GetCommands(), "make license") {
			t.Errorf("the %s run's commands %q hold make license, which only the implementer was granted", state, doc.GetCapabilities().GetCommands())
		}
	}
	follow(t, k, &eventsv1alpha1.PlanAdded{Plan: "p2", Track: "a"}, "add-p2")
	r2 := k.plans["p2"]
	r2.started, r2.state = true, "implementing"
	if doc := documentOf(t, mustRequest(t, r2, "implementing", k.states["implementing"].GetInvoke())); slices.Contains(doc.GetCapabilities().GetCommands(), "make license") {
		t.Errorf("the commands of p2's implementing run hold make license, which only p1 granted")
	}
	// The grant is not a PGR-003 allowance: the plan's own list stays as it was.
	if slices.Contains(r.allowed, "make license") {
		t.Errorf("the plan's allowed commands %q hold make license", r.allowed)
	}
}

// Verifies: ASK-007, GRT-002
func TestAYesGivesARoleWithNoToolForRunningCommandsThatTool(t *testing.T) {
	t.Parallel()
	k, r := grantKernel(t, &scriptClient{})
	k.cfg.Grants["plan-reviewer"] = &harnessv1alpha1.Capabilities{Tools: []harnessv1alpha1.Capabilities_ToolKind{toolRead}}
	answeredBy(t, k, "plan-reviewer", "plan-review", true, "", "go test ./internal/kernel/...")
	doc := documentOf(t, mustRequest(t, r, "plan-review", k.states["plan-review"].GetInvoke()))
	caps := doc.GetCapabilities()
	if !slices.Equal(caps.GetCommands(), append([]string{"go test ./internal/kernel/..."}, quoteCommands...)) || !slices.Equal(caps.GetTools(), []harnessv1alpha1.Capabilities_ToolKind{toolRead, toolRun}) {
		t.Errorf("the plan review run's capabilities are %v, want the command and the tool for running commands after reading", caps)
	}
	if len(caps.GetWritePaths()) != 0 || caps.GetNetwork().GetAccess() != harnessv1alpha1.Capabilities_Network_ACCESS_UNSPECIFIED {
		t.Errorf("the plan review run's write paths and network are %v, want nothing added", caps)
	}
	section, _ := limitsOf(taskOf(t, mustRequest(t, r, "plan-review", k.states["plan-review"].GetInvoke())))
	if !strings.Contains(section, "`go test ./internal/kernel/...`") {
		t.Errorf("the section does not list the command:\n%s", section)
	}
	if grant := k.cfg.Grants["plan-reviewer"]; len(grant.GetTools()) != 1 {
		t.Errorf("the role's grant changed to %v", grant)
	}
}

// Verifies: ASK-008
func TestTheRerunStartsFromTheTreeOfTheRunThatAsked(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := grantKernel(t, c)
	r.tree = "base-tree"
	fin := askRun(t, k, r, "implementing", asking("", [3]string{"make license", licenseRequest, "3.1"}), "tree-asked")
	asked := r.invocation
	if err := k.fireFor(t.Context(), fin); err != nil {
		t.Fatal(err)
	}
	if r.head == "tree-asked" {
		t.Error("the plan's tree is the tree of a run that asked, which no invocation that succeeded confirmed")
	}
	answeredBy(t, k, "implementer", "implementing", true, "", "make license")
	r.state = "implementing"
	req := mustRequest(t, r, "implementing", k.states["implementing"].GetInvoke())
	doc := documentOf(t, req)
	if doc.GetInput().GetTree() != "tree-asked" || doc.GetInput().GetBaseTree() != "base-tree" {
		t.Errorf("the rerun's input tree is %q and its base tree %q, want tree-asked and base-tree", doc.GetInput().GetTree(), doc.GetInput().GetBaseTree())
	}
	task := doc.GetInput().GetTask()
	if got := task[strings.LastIndex(task, "\n## "):]; !strings.HasPrefix(got, "\n## Earlier work\n") || !strings.Contains(got, asked) || !strings.Contains(got, "stopped to ask for commands") {
		t.Errorf("the rerun's task ends with %q, want Earlier work that names %s and says it stopped to ask for commands", got, asked)
	}
	// The rerun succeeds with no tree: the tree of the run that asked is the plan's.
	if err := k.follow(req); err != nil {
		t.Fatal(err)
	}
	if err := k.follow(finishedOf(t, r)); err != nil {
		t.Fatal(err)
	}
	if r.head != "tree-asked" {
		t.Errorf("the plan's tree is %q, want tree-asked", r.head)
	}
}

// Verifies: ASK-008
func TestARunThatAsksWithNoTreeIsRerunFromItsInputTreeWithNoEarlierWork(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := grantKernel(t, c)
	r.head = "tree-before"
	fin := askRun(t, k, r, "plan-review", asking("", [3]string{"go test ./internal/...", "r", "2.1"}), "")
	if err := k.fireFor(t.Context(), fin); err != nil {
		t.Fatal(err)
	}
	r.state = "plan-review"
	doc := documentOf(t, mustRequest(t, r, "plan-review", k.states["plan-review"].GetInvoke()))
	if doc.GetInput().GetTree() != "tree-before" {
		t.Errorf("the rerun's input tree is %q, want tree-before", doc.GetInput().GetTree())
	}
	if strings.Contains(doc.GetInput().GetTask(), "## Earlier work") {
		t.Errorf("the rerun's task has Earlier work although the run had no tree:\n%s", doc.GetInput().GetTask())
	}
}

// Verifies: ASK-009
func TestANoKeepsTheCommandOutAndTellsEveryLaterRunOfTheRoleWhy(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := grantKernel(t, c)
	answeredBy(t, k, "implementer", "implementing", false, "the license check runs in CI", "make license")
	doc := documentOf(t, mustRequest(t, r, "implementing", k.states["implementing"].GetInvoke()))
	if slices.Contains(doc.GetCapabilities().GetCommands(), "make license") {
		t.Errorf("the capabilities %q hold a command that a person refused", doc.GetCapabilities().GetCommands())
	}
	task := doc.GetInput().GetTask()
	for _, want := range []string{"## Refused commands", "`make license`: the license check runs in CI", "without them", "not ask for them again"} {
		if !strings.Contains(task, want) {
			t.Errorf("the task does not hold %q:\n%s", want, task)
		}
	}
	for _, state := range []string{"planning", "plan-review"} {
		if other := taskOfState(t, k, r, state); strings.Contains(other, "## Refused commands") {
			t.Errorf("the %s task holds the refusals of the implementer:\n%s", state, other)
		}
	}
	// Asked again, the command is a new request and the plan waits again.
	fin := askRun(t, k, r, "implementing", asking("", [3]string{"make license", licenseRequest, "3.1"}), "")
	if err := k.fireFor(t.Context(), fin); err != nil {
		t.Fatal(err)
	}
	if reqs := requestsOf(t, c); len(reqs) != 1 || !slices.Equal(commandsOf(reqs[0]), []string{"make license"}) {
		t.Errorf("the requests are %v, want a new one for make license", reqs)
	}
}

// Verifies: ASK-009
func TestALaterYesForARefusedCommandGrantsItAndLeavesTheRefusalsOfTheOthers(t *testing.T) {
	t.Parallel()
	k, r := grantKernel(t, &scriptClient{})
	answeredBy(t, k, "implementer", "implementing", false, "not now", "make license", "make pins")
	follow(t, k, &eventsv1alpha1.GrantRequested{Plan: "p1", Invocation: "p1/2", ModelRole: "implementer", State: "implementing",
		Commands: []*eventsv1alpha1.GrantRequested_Command{{Command: "make license"}}}, "request-again")
	follow(t, k, &eventsv1alpha1.GrantAllowed{Plan: "p1", Request: "request-again", Person: "michael"}, "answer-again")
	doc := documentOf(t, mustRequest(t, r, "implementing", k.states["implementing"].GetInvoke()))
	if !slices.Contains(doc.GetCapabilities().GetCommands(), "make license") || slices.Contains(doc.GetCapabilities().GetCommands(), "make pins") {
		t.Errorf("the capabilities %q, want make license and not make pins", doc.GetCapabilities().GetCommands())
	}
	task := doc.GetInput().GetTask()
	if strings.Contains(task, "`make license`: not now") || !strings.Contains(task, "`make pins`: not now") {
		t.Errorf("the refusals in the task are wrong:\n%s", task)
	}
}

// Verifies: ASK-010
func TestACommandThatIsNotSimpleFailsTheRunAndIsNamedToTheNextRunOfTheRole(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := grantKernel(t, c)
	fin := askRun(t, k, r, "implementing", asking("", [3]string{"go test ./... ; rm -rf .", "r", "2.1"}), "")
	if err := k.fireFor(t.Context(), fin); err != nil {
		t.Fatal(err)
	}
	if reqs := requestsOf(t, c); len(reqs) != 0 {
		t.Fatalf("the kernel appended %d grant.requested events for a command that is not simple", len(reqs))
	}
	if len(c.calls) == 0 || c.calls[0] != "decide:retry" {
		t.Errorf("the kernel's calls are %v, want retry decided, the first transition on failed", c.calls)
	}
	if moves := firedOf(t, c); len(moves) != 1 || moves[0].GetTrigger() != "failed" || moves[0].GetToState() != "implementing" {
		t.Errorf("the plan fired %v, want failed back into implementing", moves)
	}
	var next string
	for _, e := range c.appended {
		if e.GetType() == events.TypeInvocationRequested {
			next = taskOf(t, e)
		}
	}
	for _, want := range []string{"## Refused commands", "`go test ./... ; rm -rf .`", "a requested command must be one simple command"} {
		if !strings.Contains(next, want) {
			t.Errorf("the next implementing task does not hold %q:\n%s", want, next)
		}
	}
}

// Verifies: ASK-010
func TestARequestFromAStateThatCannotAskFailsTheRun(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := recoveryKernel(t, c)
	fin := askRun(t, k, r, "implementing", asking("", [3]string{"make license", "r", "3.1"}), "")
	if err := k.fireFor(t.Context(), fin); err != nil {
		t.Fatal(err)
	}
	if reqs := requestsOf(t, c); len(reqs) != 0 {
		t.Fatalf("the kernel appended %d grant.requested events for a state that cannot ask", len(reqs))
	}
	if moves := firedOf(t, c); len(moves) != 1 || moves[0].GetTrigger() != "failed" {
		t.Errorf("the plan fired %v, want failed", moves)
	}
	r.state = "implementing"
	task := taskOf(t, mustRequest(t, r, "implementing", k.states["implementing"].GetInvoke()))
	for _, want := range []string{"## Refused commands", "`make license`", "cannot stop to ask"} {
		if !strings.Contains(task, want) {
			t.Errorf("the next task does not hold %q:\n%s", want, task)
		}
	}
}

// Verifies: ASK-010
func TestTheQuestionOfTheEscalationNamesTheCommandThatWasAskedFor(t *testing.T) {
	t.Parallel()
	c := &scriptClient{deny: map[string]bool{"retry": true}}
	k, r := grantKernel(t, c)
	fin := askRun(t, k, r, "implementing", asking("", [3]string{"go test && curl x", "r", "2.1"}), "")
	if err := k.fireFor(t.Context(), fin); err != nil {
		t.Fatal(err)
	}
	if q := questionOf(t, c); !strings.Contains(q, "`go test && curl x`") {
		t.Errorf("the question %q does not name the command that was asked for", q)
	}
	// An escalation of a request that could not wait names it too.
	c = &scriptClient{deny: map[string]bool{"requestGrant": true}}
	k, r = grantKernel(t, c)
	fin = askRun(t, k, r, "implementing", asking("", [3]string{"make license", "r", "3.1"}), "")
	if err := k.fireFor(t.Context(), fin); err != nil {
		t.Fatal(err)
	}
	if q := questionOf(t, c); !strings.Contains(q, "`make license`") {
		t.Errorf("the question %q does not name the command of the request", q)
	}
}

// TestTheQuestionNamesACommandListedTwiceOnce: an output that lists the same
// command twice is one request for it, and the question of the escalation
// names it once.
//
// Verifies: ASK-004
func TestTheQuestionNamesACommandListedTwiceOnce(t *testing.T) {
	t.Parallel()
	c := &scriptClient{deny: map[string]bool{"requestGrant": true}}
	k, r := grantKernel(t, c)
	fin := askRun(t, k, r, "implementing", asking("", [3]string{"make license", "r", "3.1"}, [3]string{"make license", "r", "3.2"}), "")
	if err := k.fireFor(t.Context(), fin); err != nil {
		t.Fatal(err)
	}
	// The denial of arbitrate names the command too (requirement EXC-005); the
	// sentence on what the run asked for names it once.
	if q := questionOf(t, c); strings.Count(q, "`make license` (decision 0357)") != 1 || strings.Contains(q, "`make license`, `make license`") {
		t.Errorf("the question %q does not name the command once", q)
	}
}

// Verifies: ASK-010
func TestARestartAfterARequestThatCannotBeGrantedFiresFailedOnceAndAppendsNoRequest(t *testing.T) {
	t.Parallel()
	c := &scriptClient{failDecide: true}
	k, r := grantKernel(t, c)
	out := asking("", [3]string{"go test | sh", "r", "2.1"})
	fin := askRun(t, k, r, "implementing", out, "")
	if err := k.fireFor(t.Context(), fin); err == nil {
		t.Fatal("fireFor succeeded, want the stop of the decision")
	}
	c2 := &scriptClient{}
	k2, r2 := grantKernel(t, c2)
	fin2 := askRun(t, k2, r2, "implementing", out, "")
	if err := k2.fireFor(t.Context(), fin2); err != nil {
		t.Fatal(err)
	}
	if reqs := requestsOf(t, c2); len(reqs) != 0 {
		t.Errorf("after a restart the kernel appended %d grant.requested events", len(reqs))
	}
	if moves := firedOf(t, c2); len(moves) != 1 || moves[0].GetTrigger() != "failed" {
		t.Errorf("after a restart the plan fired %v, want failed once", moves)
	}
}

// Verifies: ASK-009
func TestALaterNoTakesBackTheCommandAnEarlierYesGrantedToTheRole(t *testing.T) {
	t.Parallel()
	k, r := grantKernel(t, &scriptClient{})
	answeredBy(t, k, "implementer", "implementing", true, "", "make license")
	follow(t, k, &eventsv1alpha1.GrantRequested{Plan: "p1", Invocation: "p1/2", ModelRole: "implementer", State: "implementing",
		Commands: []*eventsv1alpha1.GrantRequested_Command{{Command: "make license"}}}, "request-again")
	follow(t, k, &eventsv1alpha1.GrantRefused{Plan: "p1", Request: "request-again", Person: "michael", Reason: "not any more"}, "answer-again")
	doc := documentOf(t, mustRequest(t, r, "implementing", k.states["implementing"].GetInvoke()))
	if slices.Contains(doc.GetCapabilities().GetCommands(), "make license") {
		t.Errorf("the capabilities %q hold a command that a later no refused", doc.GetCapabilities().GetCommands())
	}
	if !strings.Contains(doc.GetInput().GetTask(), "`make license`: not any more") {
		t.Errorf("the task does not hold the refusal:\n%s", doc.GetInput().GetTask())
	}
}

// TestOnlyATransitionOnAskedThatHoldsUnderTheArchiveStepLetsARunAsk: a run can
// ask only when its state has a transition on asked that holds under the
// project's archive step (decision 0296).
//
// Verifies: ASK-003, ASK-010
func TestOnlyATransitionOnAskedThatHoldsUnderTheArchiveStepLetsARunAsk(t *testing.T) {
	t.Parallel()
	testdata := os.DirFS(filepath.Join("workflow", "testdata"))
	src, err := fs.ReadFile(testdata, "valid-asked.txtpb")
	if err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{}
	for _, name := range []string{"plan.md", "review-plan.md"} {
		b, err := fs.ReadFile(testdata, name)
		if err != nil {
			t.Fatal(err)
		}
		fsys[name] = &fstest.MapFile{Data: b}
	}
	text := strings.ReplaceAll(string(src), "trigger { asked {} }", "trigger { asked {} }\n    archive_steps: ARCHIVE_STEP_AFTER_IMPLEMENTING")
	fsys["workflow.txtpb"] = &fstest.MapFile{Data: []byte(text)}
	wf, err := workflow.Load(fsys, "workflow.txtpb")
	if err != nil {
		t.Fatal(err)
	}
	for step, want := range map[configv1alpha1.Project_ArchiveStep]bool{
		configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING: true,
		configv1alpha1.Project_ARCHIVE_STEP_OFF:                false,
	} {
		k, err := newKernel(Config{Client: fakeClient{}, Workflow: wf, Project: Project{ArchiveStep: step}, Base: &runnerv1alpha1.Invocation{}})
		if err != nil {
			t.Fatal(err)
		}
		follow(t, k, &eventsv1alpha1.PlanAdded{Plan: "p1", Track: "a"}, "add-p1")
		if got := k.plans["p1"].canAsk("planning"); got != want {
			t.Errorf("under %s, canAsk(planning) = %t, want %t", step, got, want)
		}
	}
}

// TestACommandTheRoleAlreadyHasIsNotListedTwice: a yes for a command that the
// run already has, here the project's check command make test, lists it once.
//
// Verifies: ASK-007
func TestACommandTheRoleAlreadyHasIsNotListedTwice(t *testing.T) {
	t.Parallel()
	k, r := grantKernel(t, &scriptClient{})
	planned(t, k, r, output())
	answeredBy(t, k, "implementer", "implementing", true, "", "make test")
	doc := documentOf(t, mustRequest(t, r, "implementing", k.states["implementing"].GetInvoke()))
	if want := []string{"make build", "make test"}; !slices.Equal(doc.GetCapabilities().GetCommands(), want) {
		t.Errorf("the implementing run's commands are %q, want %q", doc.GetCapabilities().GetCommands(), want)
	}
}

// TestARefusalToThePlannerTellsItNotToAskAgain: a command refused to the
// planner role is listed in the next planning task, which tells the planner
// not to list it or ask for it again.
//
// Verifies: ASK-009
func TestARefusalToThePlannerTellsItNotToAskAgain(t *testing.T) {
	t.Parallel()
	k, r := grantKernel(t, &scriptClient{})
	answeredBy(t, k, "planner", "planning", false, "use go list", "go mod graph")
	task := taskOf(t, mustRequest(t, r, "planning", k.states["planning"].GetInvoke()))
	for _, want := range []string{"## Refused commands", "`go mod graph`: use go list", "do not list them or ask for them again"} {
		if !strings.Contains(task, want) {
			t.Errorf("the planning task does not hold %q:\n%s", want, task)
		}
	}
}
