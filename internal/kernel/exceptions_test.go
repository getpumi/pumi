// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"slices"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// The outputs of an implementing run that asks for an exception, each with one
// point whose evidence is a command.
const (
	excPoint = `"points":[{"point":"The policy allows it.","outcome":"OUTCOME_PASS","evidence":[{"command":{"command":"go test ./x","exitStatus":0,"output":"ok"}}]}]`

	deferralOut = `{"summary":"half","exceptionRequest":{"kind":"KIND_DEFERRAL","rule":"0092","reason":"no Windows runner exists","task":"3.2",` +
		`"deferred":"the Windows build",` + excPoint + `}}`
	licenseOut = `{"summary":"half","exceptionRequest":{"kind":"KIND_LICENSE_EXCEPTION","rule":"0078","reason":"the module is MPL-2.0","task":"3.1",` +
		excPoint + `,"entries":[{"path":".form31/license-exceptions.json","content":"{\"mpl\":true}"}]}}`
	allowlistOut = `{"summary":"half","exceptionRequest":{"kind":"KIND_ALLOWLIST_ADDITION","rule":"0064","reason":"we need a yaml module","task":"2.4",` +
		excPoint + `,"entries":[{"path":".form31/allowlist.json","content":"[]"}]}}`
)

// exceptionDispute returns a kernel of the first workflow with two makers, a
// ceiling that holds go test, make test and gofmt, and the protected path
// .form31/**.
func exceptionDispute(t *testing.T) *disputed {
	t.Helper()
	d := newDispute(t, modelsOf(map[string]string{"z-other": sol}))
	d.k.cfg.Project.ProtectedPaths = []string{".form31/**"}
	return d
}

// askFor lets the plan enter state, whose run reports out and the result tree
// tree, which may be empty, and fires the transitions on the result.
func (d *disputed) askFor(state, out, tree string, deny ...string) []*cloudeventsv1.CloudEvent {
	d.t.Helper()
	d.request(state)
	res := proved(out, opus)
	res.Tree = tree
	return d.fire(d.finish(res), deny...)
}

// rule runs the advocate, the challenger and the arbitrator of the request, the
// arbitrator with the output out, and returns what the arbitrator's result
// appended.
func (d *disputed) rule(out string) []*cloudeventsv1.CloudEvent {
	d.t.Helper()
	d.argue()
	return d.fire(d.finish(proved(out, sol)))
}

// rulingOf returns an arbitrator's output that rules for or against the work
// with the reason.
func rulingOf(forWork bool, reason string) string {
	ruling := "RULING_AGAINST_THE_WORK"
	if forWork {
		ruling = "RULING_FOR_THE_WORK"
	}
	return `{"ruling":"` + ruling + `","reason":"` + reason + `",` + provedJSON + `}`
}

// exceptionsOf returns the exception.requested events of evs.
func exceptionsOf(t *testing.T, evs []*cloudeventsv1.CloudEvent) []*eventsv1alpha1.ExceptionRequested {
	t.Helper()
	var out []*eventsv1alpha1.ExceptionRequested
	for _, e := range evs {
		if e.GetType() != events.TypeExceptionRequested {
			continue
		}
		var x eventsv1alpha1.ExceptionRequested
		if err := unpack(e, &x); err != nil {
			t.Fatal(err)
		}
		out = append(out, &x)
	}
	return out
}

// answerOf returns an escalation.resolved of p1 from a person.
func answerOf(t *testing.T, id, answer, tree string, changes ...*harnessv1alpha1.PersonChange) *cloudeventsv1.CloudEvent {
	t.Helper()
	e, err := events.New(&eventsv1alpha1.EscalationResolved{Escalation: "raised", Person: "michael", Answer: answer, Tree: tree, TreeChanges: changes},
		events.Attributes{ID: id, Source: "/person/michael", Subject: "p1", Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// lastTo returns the state that the last transition.fired of evs went to.
func lastTo(t *testing.T, evs []*cloudeventsv1.CloudEvent) string {
	t.Helper()
	to := ""
	for _, e := range evs {
		if e.GetType() == events.TypeTransitionFired {
			var f eventsv1alpha1.TransitionFired
			if err := unpack(e, &f); err != nil {
				t.Fatal(err)
			}
			to = f.GetToState()
		}
	}
	return to
}

// nextTask returns the task of the next run of state, for the plan of d.
func (d *disputed) nextTask(state string) string {
	d.t.Helper()
	return taskOfState(d.t, d.k, d.r, state)
}

// checkTask fails the test unless task holds each of the texts.
func checkTask(t *testing.T, task string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(task, want) {
			t.Errorf("the task does not hold %q:\n%s", want, task)
		}
	}
}

// Verifies: EXC-002, ASK-002
func TestTheAgentIsToldHowToAskForAnException(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{ProtectedPaths: []string{".form31/**"}}, treeFiles{})
	k.cfg.Base.Capabilities = testCapabilities()
	for _, state := range []string{"planning", "second-opinion", "comparing", "plan-review", "implementing", "conformance-audit", "archived-implementing"} {
		section, ok := limitsOf(taskOf(t, mustRequest(t, r, state, k.states[state].GetInvoke())))
		if !ok {
			t.Errorf("the task of %s has no section on what the run may do", state)
			continue
		}
		for _, want := range []string{
			"`exceptionRequest`", "An arbitration decides the request", "entry at a protected path also waits for a person",
			"`commandRequests`", "An arbitration answers a command within the project's ceiling and a person any other",
		} {
			if !strings.Contains(section, want) {
				t.Errorf("the section of %s does not hold %q:\n%s", state, want, section)
			}
		}
		if !strings.HasSuffix(section, closingWords) {
			t.Errorf("the section of %s does not end with the closing words:\n%s", state, section)
		}
	}
}

// Verifies: EXC-002, ASK-002
func TestARefinementRunIsToldThatAPersonAnswers(t *testing.T) {
	t.Parallel()
	rk, rr := refinementKernel(t)
	for _, state := range []string{"refining", "check"} {
		section, ok := limitsOf(taskOf(t, mustRequest(t, rr, state, rk.refinementStates[state].GetInvoke())))
		if !ok && state == "check" {
			t.Fatalf("the task of %s has no section on what the run may do", state)
		}
		if strings.Contains(section, "exceptionRequest") || (ok && !strings.Contains(section, "A person answers")) {
			t.Errorf("the section of the refinement state %s names exceptionRequest or does not say that a person answers:\n%s", state, section)
		}
	}
}

// Verifies: EXC-003
func TestARequestThatCannotBeArguedFails(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		out, reason string
	}{
		"no reason": {strings.Replace(deferralOut, "no Windows runner exists", " ", 1), "no reason"},
		"a deferral with entries": {strings.Replace(deferralOut, `"deferred"`, `"entries":[{"path":".form31/x","content":"y"}],"deferred"`, 1),
			"a deferral has no entries"},
		"a license exception with none": {strings.Replace(licenseOut, `,"entries":[{"path":".form31/license-exceptions.json","content":"{\"mpl\":true}"}]`, "", 1),
			"needs entries"},
		"an entry that is not protected": {strings.Replace(allowlistOut, ".form31/allowlist.json", "internal/x.go", 1),
			"an entry must be at a protected path"},
		"an entry that leaves the protected folder": {strings.Replace(allowlistOut, ".form31/allowlist.json", ".form31/../internal/x.go", 1),
			"an entry must name one file of the workspace"},
		"an entry inside a .git folder": {strings.Replace(allowlistOut, ".form31/allowlist.json", ".form31/.git/config", 1),
			"an entry must name one file of the workspace"},
		"no kind": {strings.Replace(licenseOut, `"kind":"KIND_LICENSE_EXCEPTION",`, "", 1), "names no kind"},
		"command requests": {strings.Replace(deferralOut, `"exceptionRequest"`, `"commandRequests":[{"command":"make license","reason":"r","task":"1.1"}],"exceptionRequest"`, 1),
			"command requests"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := exceptionDispute(t)
			evs := d.askFor("implementing", tc.out, "")
			if len(exceptionsOf(t, evs)) != 0 {
				t.Fatalf("the kernel appended an exception.requested for a request that cannot be argued")
			}
			if moves := firedOf(t, d.c); len(moves) != 1 || moves[0].GetTrigger() != "failed" || moves[0].GetToState() != "implementing" {
				t.Fatalf("the plan fired %v, want failed back into implementing", moves)
			}
			checkTask(t, d.nextTask("implementing"), "## Refused exceptions", tc.reason)
		})
	}
}

// Verifies: EXC-003
func TestAnExceptionThatWasRefusedIsNotAskedForAgain(t *testing.T) {
	t.Parallel()
	d := exceptionDispute(t)
	d.askFor("implementing", deferralOut, "")
	d.rule(rulingOf(false, "the work can be done"))
	again := d.askFor("implementing", deferralOut, "")
	if len(exceptionsOf(t, again)) != 0 {
		t.Fatal("the kernel appended an exception.requested for an exception that an arbitration refused")
	}
	checkTask(t, d.nextTask("implementing"), "## Refused exceptions", "the work can be done", "cannot appeal")
	// The refusal holds for the plan, not only for the role that asked.
	other := d.askFor("planning", strings.Replace(deferralOut, `"summary":"half",`, "", 1), "")
	if len(exceptionsOf(t, other)) != 0 {
		t.Error("the kernel appended an exception.requested for another role's request of an exception that an arbitration refused for the plan")
	}
}

// Verifies: EXC-003
func TestARefinementPlanCannotAskForAnException(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := refinementKernel(t)
	k.cfg.Client = c
	r.state = "refining"
	if err := k.follow(mustRequest(t, r, "refining", k.refinementStates["refining"].GetInvoke())); err != nil {
		t.Fatal(err)
	}
	res, err := events.New(&eventsv1alpha1.InvocationResult{Invocation: r.invocation, Output: deferralOut},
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
	if err := k.fireFor(t.Context(), fin); err != nil {
		t.Fatal(err)
	}
	if len(exceptionsOf(t, c.appended)) != 0 {
		t.Error("the kernel appended an exception.requested for a refinement plan")
	}
	if moves := firedOf(t, c); len(moves) != 1 || moves[0].GetTrigger() != "failed" {
		t.Errorf("the plan fired %v, want failed", moves)
	}
}

// Verifies: EXC-004
func TestTheKernelRecordsAnExceptionRequest(t *testing.T) {
	t.Parallel()
	d := exceptionDispute(t)
	planned(t, d.k, d.r, `{"plan":"the plan"}`)
	evs := d.askFor("implementing", deferralOut, "tree-7")
	asked := exceptionsOf(t, evs)
	if len(asked) != 1 {
		t.Fatalf("the kernel appended %d exception.requested events, want 1: %v", len(asked), d.c.calls)
	}
	x := asked[0]
	if x.GetPlan() != "p1" || x.GetInvocation() != d.k.plans["p1"].runs[len(d.k.plans["p1"].runs)-2] || x.GetModelRole() != "implementer" ||
		x.GetState() != "implementing" || x.GetTree() != "tree-7" || x.GetRequest().GetRule() != "0092" || x.GetRequest().GetDeferred() != "the Windows build" {
		t.Errorf("the request is %v, want p1, the implementing run, implementer, implementing, tree-7 and the deferral", x)
	}
	if d.c.calls[0] != "append:exception.requested" || d.c.calls[1] != "decide:arbitrate" {
		t.Errorf("the kernel's calls are %v, want the request appended and then arbitrate decided", d.c.calls)
	}
	var fin string
	for _, e := range evs {
		if e.GetType() == events.TypeExceptionRequested {
			fin = e.GetAttributes()[events.ExtensionCause].GetCeString()
		}
	}
	if fin != "finished-p1/2" && !strings.HasPrefix(fin, "finished-") {
		t.Errorf("the request's cause is %q, want the run's invocation.finished", fin)
	}
	if d.r.planText != "the plan" {
		t.Errorf("the plan's text is %q after the request, want the planning output's", d.r.planText)
	}
	// With no result tree, the request's tree is the run's input tree.
	d2 := exceptionDispute(t)
	if got := exceptionsOf(t, d2.askFor("implementing", deferralOut, "")); len(got) != 1 || got[0].GetTree() != inputTree {
		t.Errorf("the request of a run with no result tree is %v, want the input tree %s", got, inputTree)
	}
}

// Verifies: EXC-004
func TestARestartAppendsTheExceptionRequestOnlyOnce(t *testing.T) {
	t.Parallel()
	// A restart after the request was appended and before the transitions were
	// decided appends it no more and fires asked once.
	c := &scriptClient{failDecide: true}
	k, r := grantKernel(t, c)
	k.cfg.Project.ProtectedPaths = []string{".form31/**"}
	fin1 := askRun(t, k, r, "implementing", deferralOut, "")
	if err := k.fireFor(t.Context(), fin1); err == nil {
		t.Fatal("fireFor succeeded, want the stop of the decision")
	}
	c2 := &scriptClient{}
	k2, r2 := grantKernel(t, c2)
	k2.cfg.Project.ProtectedPaths = []string{".form31/**"}
	for i, e := range c.appended {
		k2.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(100 + i)})
		if err := k2.follow(e); err != nil {
			t.Fatal(err)
		}
	}
	fin2 := askRun(t, k2, r2, "implementing", deferralOut, "")
	if err := k2.fireFor(t.Context(), fin2); err != nil {
		t.Fatal(err)
	}
	if len(exceptionsOf(t, c.appended)) != 1 || len(exceptionsOf(t, c2.appended)) != 0 {
		t.Errorf("the log holds %d + %d exception.requested events, want 1 and then none", len(exceptionsOf(t, c.appended)), len(exceptionsOf(t, c2.appended)))
	}
	if moves := firedOf(t, c2); len(moves) != 1 || moves[0].GetTrigger() != "asked" {
		t.Errorf("after a restart the plan fired %v, want asked once", moves)
	}
}

// Verifies: EXC-005, ASK-005
func TestARequestGoesToArbitration(t *testing.T) {
	t.Parallel()
	t.Run("an exception", func(t *testing.T) {
		t.Parallel()
		d := exceptionDispute(t)
		evs := d.askFor("implementing", licenseOut, "")
		if to := lastTo(t, evs); to != "request-advocating" {
			t.Errorf("the plan went to %q, want request-advocating", to)
		}
	})
	t.Run("a command within the ceiling", func(t *testing.T) {
		t.Parallel()
		d := exceptionDispute(t)
		evs := d.askFor("implementing", asking("", [3]string{"go test ./internal/kernel/...", "to see it", "2.1"}), "")
		if len(requestsOf(t, d.c)) != 1 || lastTo(t, evs) != "request-advocating" {
			t.Errorf("the plan went to %q with %d grant requests, want request-advocating and one", lastTo(t, evs), len(requestsOf(t, d.c)))
		}
	})
	t.Run("a command beyond the ceiling", func(t *testing.T) {
		t.Parallel()
		d := exceptionDispute(t)
		evs := d.askFor("implementing", asking("", [3]string{"make license", "the change adds a module", "3.1"}, [3]string{"go test ./x", "r", "3.2"}), "")
		if slices.Contains(d.c.calls, "decide:arbitrate") {
			t.Errorf("the kernel asked for arbitrate for a command beyond the ceiling: %v", d.c.calls)
		}
		if lastTo(t, evs) != "implementing-asking" {
			t.Errorf("the plan went to %q, want implementing-asking", lastTo(t, evs))
		}
	})
	t.Run("plan review asks after a dispute", func(t *testing.T) {
		t.Parallel()
		d := exceptionDispute(t)
		d.disputeReview()
		d.argue()
		d.fire(d.finish(proved(forWork, sol)))
		evs := d.askFor("plan-review", asking("", [3]string{"go test ./x", "r", "2.1"}), "")
		if lastTo(t, evs) != "request-advocating" {
			t.Errorf("the plan went to %q, want request-advocating", lastTo(t, evs))
		}
	})
	t.Run("no other model", func(t *testing.T) {
		t.Parallel()
		d := newDispute(t, modelsOf(nil))
		d.k.cfg.Project.ProtectedPaths = []string{".form31/**"}
		// The control plane allows requestGrant only while a grant request is
		// open, and an exception request is none.
		evs := d.askFor("implementing", licenseOut, "", "requestGrant")
		if slices.Contains(d.c.calls, "decide:arbitrate") {
			t.Errorf("the kernel asked for arbitrate with no other model: %v", d.c.calls)
		}
		if lastTo(t, evs) != "implementing-escalated" {
			t.Errorf("the plan went to %q, want implementing-escalated", lastTo(t, evs))
		}
		checkTask(t, raisedQuestion(t, evs), "0428", "0078")
	})
}

// Verifies: EXC-006
func TestTheRequestIsArguedOnItsTreeAndRuledWithItsMatter(t *testing.T) {
	t.Parallel()
	d := exceptionDispute(t)
	evs := d.askFor("implementing", licenseOut, "tree-7")
	requestID := ""
	for _, e := range evs {
		if e.GetType() == events.TypeExceptionRequested {
			requestID = e.GetId()
		}
	}
	asked := d.r.runs[len(d.r.runs)-2]
	role, _, task, tree := d.documentIn("request-advocating")
	if role != "advocate" || tree != "tree-7" {
		t.Errorf("the advocate's run has the model role %q and the tree %q, want advocate and tree-7", role, tree)
	}
	checkTask(t, task, "## The request", "license exception", "`0078`", "the module is MPL-2.0", "The policy allows it.", "go test ./x",
		"`.form31/license-exceptions.json`", `{"mpl":true}`, "ruling for the work grants the request")
	if strings.Contains(task, disputeHeading) {
		t.Errorf("the advocate's task holds the dispute:\n%s", task)
	}
	d.c.policies = nil
	d.fire(d.finish(proved(caseText, opus)))
	role, _, task, tree = d.documentIn("request-challenging")
	if role != "z-other" || tree != "tree-7" {
		t.Errorf("the challenger's run has the model role %q and the tree %q, want z-other and tree-7", role, tree)
	}
	checkTask(t, task, "## The request", caseHeading)
	d.fire(d.finish(proved(challengeText, sol)))
	role, _, task, _ = d.documentIn("request-ruling")
	if role != "z-other" {
		t.Errorf("the arbitrator's run has the model role %q, want z-other", role)
	}
	checkTask(t, task, "## The request", caseHeading, challengeHeading)
	ruled := ruledOf(t, d.fire(d.finish(proved(rulingOf(true, "it holds"), sol))))
	if len(ruled) != 1 || ruled[0].GetMatter() != requestID || ruled[0].GetDisputed() != asked || !ruled[0].GetForWork() {
		t.Errorf("the ruling is %v, want one for the work whose matter is %s and whose disputed run is %s", ruled, requestID, asked)
	}

	// A run that cannot finish escalates to request-escalated, and an answer
	// there goes back to the state that asked.
	e := exceptionDispute(t)
	e.askFor("implementing", deferralOut, "")
	e.c.deny = map[string]bool{"retry": true}
	failed, err := events.New(&eventsv1alpha1.InvocationFinished{Invocation: e.r.invocation, Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_FAILED},
		events.Attributes{ID: "failed-" + e.r.invocation, Source: "/runner", Subject: e.r.invocation, Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	e.follow(failed)
	if to := lastTo(t, e.fire(failed, "retry")); to != "request-escalated" {
		t.Fatalf("the plan went to %q, want request-escalated", to)
	}
	answer := answerOf(t, "answer-1", "go on", "")
	e.follow(answer)
	if to := lastTo(t, e.fire(answer)); to != "implementing" {
		t.Errorf("the plan went to %q after the answer, want implementing", to)
	}
}

// Verifies: EXC-007
func TestThePlanGoesBackToTheStateThatAsked(t *testing.T) {
	t.Parallel()
	d := exceptionDispute(t)
	d.askFor("implementing", deferralOut, "tree-7")
	asked := d.r.invocation
	_ = asked
	before := slices.Clone(d.c.calls)
	evs := d.rule(rulingOf(true, "it holds"))
	if to := lastTo(t, evs); to != "implementing" {
		t.Fatalf("the plan went to %q, want implementing", to)
	}
	var resumes int
	for _, c := range d.c.calls[len(before):] {
		if c == "decide:resume" {
			resumes++
		}
	}
	if resumes != 1 {
		t.Errorf("the kernel decided resume %d times, want once: the other requester transitions are skipped", resumes)
	}
	role, _, task, tree := d.documentIn("implementing")
	if role != "implementer" || tree != "tree-7" {
		t.Errorf("the next implementing run has the model role %q and the tree %q, want implementer and tree-7", role, tree)
	}
	checkTask(t, task, "## Earlier work")

	p := exceptionDispute(t)
	p.askFor("plan-review", asking("", [3]string{"go test ./x", "r", "2.1"}), "")
	if to := lastTo(t, p.rule(rulingOf(true, "it holds"))); to != "plan-review" {
		t.Errorf("the plan went to %q after plan review asked, want plan-review", to)
	}
}

// Verifies: EXC-008
func TestARulingGrantsOrRefusesTheCommandToTheRoleThatAsked(t *testing.T) {
	t.Parallel()
	const command = "go test ./internal/kernel/..."
	d := exceptionDispute(t)
	d.askFor("implementing", asking("", [3]string{command, "to see it", "2.1"}), "")
	d.rule(rulingOf(true, "it holds"))
	doc := documentOf(t, mustRequest(t, d.r, "implementing", d.k.states["implementing"].GetInvoke()))
	if !slices.Contains(doc.GetCapabilities().GetCommands(), command) {
		t.Errorf("the next implementing run's commands are %q, want %q among them", doc.GetCapabilities().GetCommands(), command)
	}
	for _, state := range []string{"planning", "plan-review"} {
		other := documentOf(t, mustRequest(t, d.r, state, d.k.states[state].GetInvoke()))
		if slices.Contains(other.GetCapabilities().GetCommands(), command) {
			t.Errorf("the %s run's commands hold %q, which only the implementer was granted", state, command)
		}
	}
	follow(t, d.k, &eventsv1alpha1.PlanAdded{Plan: "p2", Track: "a"}, "add-p2")
	r2 := d.k.plans["p2"]
	r2.started, r2.state = true, "implementing"
	if other := documentOf(t, mustRequest(t, r2, "implementing", d.k.states["implementing"].GetInvoke())); slices.Contains(other.GetCapabilities().GetCommands(), command) {
		t.Errorf("the commands of another plan's implementing run hold %q", command)
	}

	a := exceptionDispute(t)
	a.askFor("implementing", asking("", [3]string{"make test ./x", "r", "2.1"}), "")
	a.rule(rulingOf(false, "make test runs it"))
	checkTask(t, a.nextTask("implementing"), "## Refused commands", "`make test ./x`", "make test runs it")
	before := len(a.c.calls)
	evs := a.askFor("implementing", asking("", [3]string{"make test ./x", "again", "2.1"}), "")
	if slices.Contains(a.c.calls[before:], "decide:arbitrate") || lastTo(t, evs) != "implementing-asking" {
		t.Errorf("a refused command was argued again: calls %v, went to %q, want implementing-asking and no arbitrate", a.c.calls[before:], lastTo(t, evs))
	}
}

// Verifies: EXC-009
func TestAGrantedExceptionTakesEffectForThePlanOnly(t *testing.T) {
	t.Parallel()
	d := exceptionDispute(t)
	d.askFor("implementing", deferralOut, "")
	evs := d.rule(rulingOf(true, "no runner exists"))
	if lastTo(t, evs) != "implementing" {
		t.Fatalf("the plan went to %q, want implementing with no person asked", lastTo(t, evs))
	}
	for _, e := range evs {
		if e.GetType() == events.TypeEscalationRaised {
			t.Fatal("the kernel raised an escalation for a deferral")
		}
	}
	for _, state := range []string{"implementing", "conformance-audit"} {
		task := d.nextTask(state)
		checkTask(t, task, "## Granted exceptions", "the Windows build", "`0092`", "no runner exists", "Do not fail")
		if n := strings.Count(task, "the Windows build"); n != 1 {
			t.Errorf("the task of %s lists the granted deferral %d times, want once", state, n)
		}
	}
	follow(t, d.k, &eventsv1alpha1.PlanAdded{Plan: "p2", Track: "a"}, "add-p2")
	r2 := d.k.plans["p2"]
	r2.started = true
	if task := taskOf(t, mustRequest(t, r2, "implementing", d.k.states["implementing"].GetInvoke())); strings.Contains(task, "## Granted exceptions") {
		t.Errorf("another plan's task lists the granted exceptions:\n%s", task)
	}
}

// Verifies: EXC-010
func TestAGrantedEntryWaitsForAPerson(t *testing.T) {
	t.Parallel()
	d := exceptionDispute(t)
	d.askFor("implementing", licenseOut, "tree-7")
	d.argue()
	res := proved(`{"ruling":"RULING_FOR_THE_WORK","reason":"the license is allowed","points":[{"point":"The license is allowed.","outcome":"OUTCOME_PASS",`+
		`"evidence":[{"command":{"command":"go test ./x","exitStatus":0,"output":"ok"}}]}]}`, sol)
	res.EvidenceCheck.Reruns = []*eventsv1alpha1.InvocationResult_EvidenceCheck_Rerun{{Command: "go test ./x", ClaimedExitStatus: 0, ExitStatus: 0, Output: "ok"}}
	evs := d.fire(d.finish(res))
	if lastTo(t, evs) != "exception-approving" {
		t.Fatalf("the plan went to %q, want exception-approving", lastTo(t, evs))
	}
	checkTask(t, raisedQuestion(t, evs), "the module is MPL-2.0", "`.form31/license-exceptions.json`", `{"mpl":true}`, "the license is allowed",
		"Form 31's rerun", "f31 grant p1 yes", "f31 grant p1 no <reason>")
	// A denied resume keeps the plan in the wait.
	answer := answerOf(t, "answer-1", "yes", "")
	d.follow(answer)
	denied := d.fire(answer, "resume")
	if d.r.state != "exception-approving" {
		t.Errorf("the plan is in %q after a denied resume, want exception-approving", d.r.state)
	}
	// It waits with a new question, which a person answers again.
	checkTask(t, raisedQuestion(t, denied), "f31 grant p1 yes")
	// A deferral does not wait for a person.
	e := exceptionDispute(t)
	e.askFor("implementing", deferralOut, "")
	if lastTo(t, e.rule(rulingOf(true, "it holds"))) == "exception-approving" {
		t.Error("a deferral waited for a person")
	}
}

// Verifies: EXC-011
func TestThePersonsYesIsThePlansTree(t *testing.T) {
	t.Parallel()
	d := exceptionDispute(t)
	d.askFor("implementing", licenseOut, "tree-7")
	d.rule(rulingOf(true, "the license is allowed"))
	change := &harnessv1alpha1.PersonChange{Path: ".form31/license-exceptions.json", Object: "object-1"}
	answer := answerOf(t, "answer-1", "yes", "tree-person", change)
	d.follow(answer)
	if d.r.head != "tree-person" || len(d.r.personChanges) != 1 || d.r.personChanges[0].GetPath() != change.GetPath() {
		t.Errorf("the plan's head is %q with the changes %v, want tree-person and the entry's path", d.r.head, d.r.personChanges)
	}
	if to := lastTo(t, d.fire(answer)); to != "implementing" {
		t.Fatalf("the plan went to %q, want implementing", to)
	}
	if _, _, _, tree := d.documentIn("implementing"); tree != "tree-person" {
		t.Errorf("the rerun starts from %q, want tree-person", tree)
	}
	checkTask(t, d.nextTask("implementing"), "## Granted exceptions", "`.form31/license-exceptions.json`")

	// After a restart the log gives the same.
	k2, r2 := grantKernel(t, &scriptClient{})
	for _, e := range d.log {
		switch e.GetType() {
		case events.TypeExceptionRequested, events.TypeTransitionFired, events.TypeEscalationResolved:
			k2.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(500 + len(k2.positionOf))})
			if err := k2.follow(e); err != nil {
				t.Fatal(err)
			}
		}
	}
	if r2.head != "tree-person" || len(r2.personChanges) != 1 {
		t.Errorf("after a restart the head is %q with the changes %v, want tree-person and the entry's path", r2.head, r2.personChanges)
	}
}

// Verifies: EXC-012
func TestARefusedExceptionReturnsTheWork(t *testing.T) {
	t.Parallel()
	d := exceptionDispute(t)
	d.askFor("implementing", allowlistOut, "tree-7")
	evs := d.rule(rulingOf(false, "the standard library suffices"))
	if lastTo(t, evs) != "implementing" {
		t.Fatalf("the plan went to %q, want implementing", lastTo(t, evs))
	}
	for i := 0; i < 2; i++ {
		checkTask(t, d.nextTask("implementing"), "## Refused exceptions", "`0064`", "the standard library suffices", "not ask for it again")
	}
	if task := d.nextTask("planning"); strings.Contains(task, "## Refused exceptions") {
		t.Errorf("another role's task lists the refused exceptions:\n%s", task)
	}

	p := exceptionDispute(t)
	p.askFor("implementing", licenseOut, "tree-7")
	p.rule(rulingOf(true, "the license is allowed"))
	head := p.r.head
	no := answerOf(t, "answer-no", "use the existing module", "")
	p.follow(no)
	if to := lastTo(t, p.fire(no)); to != "implementing" {
		t.Fatalf("the plan went to %q after the no, want implementing", to)
	}
	if p.r.head != head {
		t.Errorf("the plan's tree is %q after the no, want it unchanged (%q)", p.r.head, head)
	}
	checkTask(t, p.nextTask("implementing"), "## Refused exceptions", "`0078`", "use the existing module")
	if strings.Contains(p.nextTask("implementing"), "## Granted exceptions") {
		t.Error("the task lists an exception that a person refused as granted")
	}
}

// Verifies: EXC-008, EXC-009
func TestARestartAppliesTheRulingThatTheLogHolds(t *testing.T) {
	t.Parallel()
	// A restart after the ruling was appended and before the transitions were
	// decided applies the ruling it finds in the log before it has handled it,
	// and appends it no more.
	d := exceptionDispute(t)
	d.askFor("implementing", deferralOut, "")
	d.argue()
	fin := d.finish(proved(rulingOf(true, "no runner exists"), sol))
	before := len(d.c.appended)
	d.c.failDecide = true
	if err := d.k.fireFor(t.Context(), fin); err == nil {
		t.Fatal("fireFor succeeded, want the stop of the decision")
	}
	written := slices.Clone(d.c.appended[before:])
	if n := countOf(written, events.TypeArbitrationRuled); n != 1 {
		t.Fatalf("the first kernel appended %d arbitration.ruled events, want 1", n)
	}
	// The restarted kernel indexes the whole log before it handles it, so it
	// knows the ruling when it handles the arbitrator's invocation.finished,
	// which the ruling follows.
	d2 := exceptionDispute(t)
	for i, e := range written {
		d2.k.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(5000 + i)})
	}
	for _, e := range d.log {
		d2.follow(e)
	}
	// The tests enter states by hand, so the log holds no transition into the
	// ruling state.
	d2.r.state = d.r.state
	evs := d2.fire(fin)
	if n := countOf(evs, events.TypeArbitrationRuled); n != 0 {
		t.Errorf("after a restart the kernel appended %d arbitration.ruled events, want none", n)
	}
	if to := lastTo(t, evs); to != "implementing" {
		t.Fatalf("after a restart the plan went to %q, want implementing", to)
	}
	checkTask(t, d2.nextTask("implementing"), "## Granted exceptions", "the Windows build", "no runner exists")
}

// Verifies: EXC-004, EXC-006
func TestARestartTakesTheRequestThatTheLogHolds(t *testing.T) {
	t.Parallel()
	// A restart after the request was appended and before the transitions were
	// decided takes the request it finds in the log before it has handled it to
	// arbitration, and the ruling then applies to it.
	d := exceptionDispute(t)
	d.request("implementing")
	res := proved(deferralOut, opus)
	fin := d.finish(res)
	before := len(d.c.appended)
	d.c.failDecide = true
	if err := d.k.fireFor(t.Context(), fin); err == nil {
		t.Fatal("fireFor succeeded, want the stop of the decision")
	}
	written := slices.Clone(d.c.appended[before:])
	if n := countOf(written, events.TypeExceptionRequested); n != 1 {
		t.Fatalf("the first kernel appended %d exception.requested events, want 1", n)
	}
	d2 := exceptionDispute(t)
	for i, e := range written {
		d2.k.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(5000 + i)})
	}
	for _, e := range d.log {
		d2.follow(e)
	}
	d2.r.state = d.r.state
	evs := d2.fire(fin)
	if n := countOf(evs, events.TypeExceptionRequested); n != 0 {
		t.Errorf("after a restart the kernel appended %d exception.requested events, want none", n)
	}
	if to := lastTo(t, evs); to != "request-advocating" {
		t.Fatalf("after a restart the plan went to %q, want request-advocating", to)
	}
	for _, e := range written {
		d2.follow(e)
	}
	d2.rule(rulingOf(true, "no runner exists"))
	checkTask(t, d2.nextTask("implementing"), "## Granted exceptions", "the Windows build")
}

// Verifies: EXC-003
func TestARequestThatCouldNotBeArguedCanBeAskedForAgain(t *testing.T) {
	t.Parallel()
	// Only a refusal by an arbitration or a person is final: a request that
	// failed for its form can be asked for again in the right form.
	d := exceptionDispute(t)
	d.askFor("implementing", strings.Replace(deferralOut, "no Windows runner exists", " ", 1), "")
	again := d.askFor("implementing", deferralOut, "")
	if len(exceptionsOf(t, again)) != 1 || lastTo(t, again) != "request-advocating" {
		t.Errorf("the request in the right form appended %d exception.requested events and went to %q, want 1 and request-advocating",
			len(exceptionsOf(t, again)), lastTo(t, again))
	}
}

// Verifies: EXC-010, EXC-012
func TestAnAnswerOutsideTheApprovalWaitRefusesNoException(t *testing.T) {
	t.Parallel()
	// An answer with no tree refuses the exception only in the wait for a
	// person's approval; in request-escalated it lets the arbitration go on.
	d := exceptionDispute(t)
	d.askFor("implementing", licenseOut, "tree-7")
	d.r.state = "request-escalated"
	d.follow(answerOf(t, "answer-1", "go on", ""))
	if task := d.nextTask("implementing"); strings.Contains(task, "## Refused exceptions") {
		t.Errorf("an answer in request-escalated refused the exception:\n%s", task)
	}
}

// Verifies: ASK-010, EXC-005
func TestARestartTakesTheGrantRequestThatTheLogHolds(t *testing.T) {
	t.Parallel()
	// As for an exception: a restart after a command request within the
	// ceiling was appended takes it to arbitration, and the ruling grants it.
	const command = "go test ./internal/kernel/..."
	d := exceptionDispute(t)
	d.request("implementing")
	fin := d.finish(proved(asking("", [3]string{command, "to see it", "2.1"}), opus))
	before := len(d.c.appended)
	d.c.failDecide = true
	if err := d.k.fireFor(t.Context(), fin); err == nil {
		t.Fatal("fireFor succeeded, want the stop of the decision")
	}
	written := slices.Clone(d.c.appended[before:])
	if n := countOf(written, events.TypeGrantRequested); n != 1 {
		t.Fatalf("the first kernel appended %d grant.requested events, want 1", n)
	}
	d2 := exceptionDispute(t)
	for i, e := range written {
		d2.k.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(5000 + i)})
	}
	for _, e := range d.log {
		d2.follow(e)
	}
	d2.r.state = d.r.state
	evs := d2.fire(fin)
	if n := countOf(evs, events.TypeGrantRequested); n != 0 {
		t.Errorf("after a restart the kernel appended %d grant.requested events, want none", n)
	}
	if to := lastTo(t, evs); to != "request-advocating" {
		t.Fatalf("after a restart the plan went to %q, want request-advocating", to)
	}
	for _, e := range written {
		d2.follow(e)
	}
	d2.rule(rulingOf(true, "it holds"))
	doc := documentOf(t, mustRequest(t, d2.r, "implementing", d2.k.states["implementing"].GetInvoke()))
	if !slices.Contains(doc.GetCapabilities().GetCommands(), command) {
		t.Errorf("after a restart the next implementing run's commands are %q, want %q among them", doc.GetCapabilities().GetCommands(), command)
	}
}

// countOf returns how many of evs have the type.
func countOf(evs []*cloudeventsv1.CloudEvent, typ string) int {
	n := 0
	for _, e := range evs {
		if e.GetType() == typ {
			n++
		}
	}
	return n
}
