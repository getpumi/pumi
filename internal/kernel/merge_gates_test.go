// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"context"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/kernel/firstworkflow"
)

// headCommitWriter is a fake wiring of the plan's head commit: it records
// what it is asked for and names the commit of a tree "head-<tree>", with the
// text "text-<tree>".
type headCommitWriter struct {
	asked []PlanCommit
}

func (h *headCommitWriter) write(_ context.Context, c PlanCommit) (string, string, error) {
	h.asked = append(h.asked, c)
	return "head-" + c.Tree, "text-" + c.Tree + "-" + c.SignedOffBy, nil
}

// headCommitKernel returns a kernel of the first workflow with the fake
// wiring w of the head commit and one plan, p1, added with the sign-off
// signoff, started, whose base tree is the input tree and whose base commit
// is commit.
func headCommitKernel(t *testing.T, w *headCommitWriter, signoff, commit string) (*kernel, *planRun) {
	t.Helper()
	wf, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		Client: fakeClient{}, Workflow: wf,
		Base: &runnerv1alpha1.Invocation{
			Component: &harnessv1alpha1.Component{Name: "scripted", Version: "1"},
			Input:     &harnessv1alpha1.Input{Repo: "case", Tree: inputTree},
		},
	}
	if w != nil {
		cfg.HeadCommit = w.write
	}
	k, err := newKernel(cfg)
	if err != nil {
		t.Fatal(err)
	}
	follow(t, k, &eventsv1alpha1.PlanAdded{Plan: "p1", Track: "a", SignedOffBy: signoff}, "add-p1")
	r := k.plans["p1"]
	r.started = true
	r.tree, r.commit = inputTree, commit
	return k, r
}

// Verifies: MRG-003
func TestTheDcoCheckIsGivenTheProjectsAgentEmails(t *testing.T) {
	t.Parallel()
	w := &headCommitWriter{}
	k, r := headCommitKernel(t, w, "Ann <ann@example.com>", "c0")
	k.cfg.Project.AgentEmails = []string{"noreply@anthropic.com"}
	for _, state := range []string{"dco", "archived-dco"} {
		doc := documentOfState(t, k, r, state)
		if got := doc.GetInput().GetProjectChecks().GetAgentEmails(); !slices.Equal(got, []string{"noreply@anthropic.com"}) {
			t.Errorf("the input of %s has the agent emails %q, want the project's [noreply@anthropic.com]", state, got)
		}
	}
}

// Verifies: MRG-004
func TestTheDcoStateRequestsTheCheckWithThePlansHeadCommit(t *testing.T) {
	t.Parallel()
	w := &headCommitWriter{}
	k, r := headCommitKernel(t, w, "Ann <ann@example.com>", "c0")
	for _, state := range []string{"dco", "archived-dco"} {
		inv := k.states[state].GetInvoke()
		if inv.GetKind().String() != "KIND_CHECK" || inv.GetComponent() != "checks" || inv.GetTask() != "check-dco" || !inv.GetHeadCommit() {
			t.Fatalf("%s invokes %v, want the check check-dco of the component checks with head_commit", state, inv)
		}
		doc := documentOfState(t, k, r, state)
		if got := doc.GetInput().GetHeadCommit(); got.GetName() != "head-"+inputTree || got.GetText() != "text-"+inputTree+"-Ann <ann@example.com>" {
			t.Errorf("the input of %s has the head commit %v, want the plan's head commit of %s with its text", state, got, inputTree)
		}
		if doc.GetComponent().GetName() != "checks" {
			t.Errorf("%s requests the component %q, want checks", state, doc.GetComponent().GetName())
		}
	}
	want := PlanCommit{Plan: "p1", Track: "a", SignedOffBy: "Ann <ann@example.com>", Parent: "c0", Tree: inputTree, Title: "Plan p1"}
	if len(w.asked) == 0 || w.asked[0] != want {
		t.Errorf("the wiring was asked for %+v, want %+v", w.asked, want)
	}
}

// askedTitle returns the title of the head commit that the wiring w was asked
// for when the plan's dco state started.
func askedTitle(t *testing.T, k *kernel, r *planRun, w *headCommitWriter) string {
	t.Helper()
	documentOfState(t, k, r, "dco")
	if len(w.asked) == 0 {
		t.Fatal("the wiring was asked for no head commit")
	}
	return w.asked[len(w.asked)-1].Title
}

// Verifies: MRG-001, MSG-002
func TestTheHeadCommitHasTheTitleOfTheLastPlanningOutput(t *testing.T) {
	t.Parallel()
	w := &headCommitWriter{}
	k, r := headCommitKernel(t, w, "", "c0")
	succeeded(t, k, r, "planning", `{"title":"Adds X"}`, "")
	if got := askedTitle(t, k, r, w); got != "Adds X" {
		t.Errorf("the head commit has the title %q, want Adds X", got)
	}
	succeeded(t, k, r, "planning", `{"title":"Other","commandRequests":[{"command":"make license","reason":"r","task":"1.1"}]}`, "")
	if got := askedTitle(t, k, r, w); got != "Adds X" {
		t.Errorf("after an output that asks for commands the title is %q, want Adds X", got)
	}
	asked := len(w.asked)
	succeeded(t, k, r, "planning", `{"title":"Adds Y"}`, "")
	if got := askedTitle(t, k, r, w); got != "Adds Y" || len(w.asked) != asked+1 {
		t.Errorf("after a new title the wiring was asked %d more times, the last with %q, want once with Adds Y", len(w.asked)-asked, got)
	}
}

// TestPlanningTitleReadsAsTheKernelDoes: the title that the wiring gives form31
// branch is the one the kernel keeps of the same result.
//
// Verifies: MRG-011, MSG-002
func TestPlanningTitleReadsAsTheKernelDoes(t *testing.T) {
	t.Parallel()
	const (
		agent    = harnessv1alpha1.Component_KIND_AGENT_RUN
		check    = harnessv1alpha1.Component_KIND_CHECK
		commands = `"command_requests":[{"command":"make license","reason":"r","task":"1.1"}]`
		excepted = `"exception_request":{"kind":"KIND_DEFERRAL","rule":"0092","reason":"r","task":"1.1","deferred":"d"}`
	)
	for name, tc := range map[string]struct {
		kind    harnessv1alpha1.Component_Kind
		message protoreflect.FullName
		output  string
		title   string
		ok      bool
	}{
		"a title":                     {agent, planningOutput, `{"title":"Adds X"}`, "Adds X", true},
		"no title":                    {agent, planningOutput, `{"plan":"p"}`, "", true},
		"a null exception request":    {agent, planningOutput, `{"title":"Adds X","exceptionRequest":null}`, "Adds X", true},
		"commands":                    {agent, planningOutput, `{"title":"Other",` + commands + `}`, "", false},
		"an exception":                {agent, planningOutput, `{"title":"Other",` + excepted + `}`, "", false},
		"a request of no agent run":   {check, planningOutput, `{"title":"Adds X",` + commands + `}`, "Adds X", true},
		"no output":                   {agent, planningOutput, "", "", false},
		"the output of another stage": {agent, planReviewOutput, `{"title":"Other"}`, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := &runnerv1alpha1.Invocation{Component: &harnessv1alpha1.Component{Kind: tc.kind}, OutputMessage: string(tc.message)}
			title, ok, err := PlanningTitle(doc, &eventsv1alpha1.InvocationResult{Invocation: "p1/1", Output: tc.output})
			if err != nil || title != tc.title || ok != tc.ok {
				t.Errorf("PlanningTitle = %q, %t, %v; want %q, %t", title, ok, err, tc.title, tc.ok)
			}
		})
	}
}

// TestUpdatedBaseReadsAsTheKernelDoes: the base commit that the wiring gives
// f31 branch is the one the kernel takes from the same result.
//
// Verifies: MRG-011
func TestUpdatedBaseReadsAsTheKernelDoes(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		message protoreflect.FullName
		output  string
		commit  string
		ok      bool
	}{
		"an update":                 {updateOutput, `{"trunkCommit":"c2","trunkTree":"t2"}`, "c2", true},
		"no output":                 {updateOutput, "", "", false},
		"the output of another run": {planningOutput, `{"title":"Adds X"}`, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := &runnerv1alpha1.Invocation{OutputMessage: string(tc.message)}
			commit, ok, err := UpdatedBase(doc, &eventsv1alpha1.InvocationResult{Invocation: "p1/1", Output: tc.output})
			if err != nil || commit != tc.commit || ok != tc.ok {
				t.Errorf("UpdatedBase = %q, %t, %v; want %q, %t", commit, ok, err, tc.commit, tc.ok)
			}
		})
	}
}

// Verifies: MRG-011
func TestUpdatedBaseRefusesAnOutputThatDoesNotParse(t *testing.T) {
	t.Parallel()
	doc := &runnerv1alpha1.Invocation{OutputMessage: string(updateOutput)}
	_, ok, err := UpdatedBase(doc, &eventsv1alpha1.InvocationResult{Invocation: "p1/1", Output: `{"trunkCommit":`})
	if ok || err == nil || !strings.Contains(err.Error(), "p1/1") {
		t.Errorf("UpdatedBase = %t, %v; want an error that names p1/1", ok, err)
	}
}

// Verifies: MSG-002
func TestPlanningTitleRefusesAnOutputThatDoesNotParse(t *testing.T) {
	t.Parallel()
	doc := &runnerv1alpha1.Invocation{OutputMessage: string(planningOutput)}
	_, ok, err := PlanningTitle(doc, &eventsv1alpha1.InvocationResult{Invocation: "p1/1", Output: `{"title":`})
	if ok || err == nil || !strings.Contains(err.Error(), "p1/1") {
		t.Errorf("PlanningTitle = %t, %v; want an error that names p1/1", ok, err)
	}
}

// Verifies: MRG-001, MSG-002
func TestAPlanWithNoTitleNamesThePlan(t *testing.T) {
	t.Parallel()
	for name, out := range map[string]string{
		"no planning output": "",
		"no title":           `{"plan":"p"}`,
		"a trailer":          `{"title":"Signed-off-by: Jane <jane@example.com>"}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := &headCommitWriter{}
			k, r := headCommitKernel(t, w, "", "c0")
			if out != "" {
				succeeded(t, k, r, "planning", out, "")
			}
			if got := askedTitle(t, k, r, w); got != "Plan p1" {
				t.Errorf("the head commit has the title %q, want Plan p1", got)
			}
		})
	}
}

// Verifies: MRG-004
func TestAStateThatDoesNotAskForTheHeadCommitDoesNotGetIt(t *testing.T) {
	t.Parallel()
	k, r := headCommitKernel(t, &headCommitWriter{}, "", "c0")
	for _, state := range []string{"checking", "planning", "implementing", "spec", "budgets"} {
		if got := documentOfState(t, k, r, state).GetInput().GetHeadCommit(); got != nil {
			t.Errorf("the input of %s has the head commit %v, want none: the state does not ask for it", state, got)
		}
	}
}

// Verifies: MRG-004
func TestAPlanWithNoBaseCommitHasNoHeadCommit(t *testing.T) {
	t.Parallel()
	w := &headCommitWriter{}
	k, r := headCommitKernel(t, w, "Ann <ann@example.com>", "")
	if got := documentOfState(t, k, r, "dco").GetInput().GetHeadCommit(); got != nil {
		t.Errorf("the input of dco has the head commit %v, want none for a plan with no base commit", got)
	}
	if len(w.asked) != 0 {
		t.Errorf("the wiring was asked for %+v, want nothing for a plan with no base commit", w.asked)
	}
	k2, r2 := headCommitKernel(t, nil, "Ann <ann@example.com>", "c0")
	if got := documentOfState(t, k2, r2, "dco").GetInput().GetHeadCommit(); got != nil {
		t.Errorf("the input of dco has the head commit %v, want none from a wiring that gives none", got)
	}
}

// Verifies: MRG-004
func TestTheDecisionsOfTheDcoAndOutsideChecksGatesNameTheHeadCommit(t *testing.T) {
	t.Parallel()
	w := &headCommitWriter{}
	k, r := headCommitKernel(t, w, "", "c0")
	rec := &decideRecorder{}
	k.cfg.Client = rec
	result(t, k, r, "dco", `{}`)
	for _, action := range []string{"dco", "outsideChecks", "scope"} {
		if _, err := r.decide(t.Context(), action, "cause"); err == nil {
			t.Fatal("the recorder's error did not reach the kernel")
		}
	}
	if len(rec.requests) != 3 {
		t.Fatalf("the kernel sent %d Decide requests, want 3", len(rec.requests))
	}
	for i, want := range []string{"head-" + inputTree, "head-" + inputTree, ""} {
		if got := rec.requests[i].GetKeys().GetHeadCommit(); got != want {
			t.Errorf("the decision of %s names the head commit %q, want %q", rec.requests[i].GetAction(), got, want)
		}
	}
	if len(w.asked) != 1 {
		t.Errorf("the wiring was asked for %d head commits of the one tree, want one: the kernel keeps the commit of each tree", len(w.asked))
	}
	// No base commit: nothing to name.
	k2, r2 := headCommitKernel(t, w, "", "")
	rec2 := &decideRecorder{}
	k2.cfg.Client = rec2
	result(t, k2, r2, "dco", `{}`)
	if _, err := r2.decide(t.Context(), "dco", "cause"); err == nil {
		t.Fatal("the recorder's error did not reach the kernel")
	}
	if got := rec2.requests[0].GetKeys().GetHeadCommit(); got != "" {
		t.Errorf("the decision of a plan with no base commit names the head commit %q, want none", got)
	}
}

// Verifies: MRG-004
func TestTheHeadCommitIsTheSameAfterARestart(t *testing.T) {
	t.Parallel()
	k, r := headCommitKernel(t, &headCommitWriter{}, "Ann <ann@example.com>", "c0")
	evs := succeeded(t, k, r, "implementing", `{"summary":"s"}`, "tree-impl")
	first := documentOfState(t, k, r, "dco").GetInput().GetHeadCommit()
	if first.GetName() != "head-tree-impl" {
		t.Fatalf("the head commit before a restart is %v, want that of the plan's last tree tree-impl", first)
	}
	k2, r2 := headCommitKernel(t, &headCommitWriter{}, "Ann <ann@example.com>", "c0")
	for _, e := range evs {
		if err := k2.follow(e); err != nil {
			t.Fatal(err)
		}
	}
	if got := documentOfState(t, k2, r2, "dco").GetInput().GetHeadCommit(); got.GetName() != first.GetName() || got.GetText() != first.GetText() {
		t.Errorf("after a restart the head commit is %v, want %v", got, first)
	}
}

// Verifies: MRG-005
func TestADeniedDcoGateEscalatesAndRequestsNoImplementingRun(t *testing.T) {
	t.Parallel()
	k, r := headCommitKernel(t, &headCommitWriter{}, "", "c0")
	rec := &appendRecorder{}
	k.cfg.Client = rec
	r.state = "dco"
	result(t, k, r, "dco", `{}`)
	trigger, err := events.New(&eventsv1alpha1.InvocationFinished{Invocation: r.invocation, Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED},
		events.Attributes{ID: "finished-" + r.invocation, Source: "/runner", Subject: r.invocation, Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	k.index(&controlplanev1alpha1.Entry{Event: trigger, Position: 10})
	for i, e := range []*cloudeventsv1.CloudEvent{
		madeBy(t, modeEnforced, "d1", trigger.GetId(), "dco", eventsv1alpha1.DecisionMade_OUTCOME_DENY),
		madeBy(t, modeEnforced, "d2", trigger.GetId(), "escalate", eventsv1alpha1.DecisionMade_OUTCOME_ALLOW, "core.workflow-actions"),
	} {
		k.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(11 + i)})
	}
	if err := k.fireFor(t.Context(), trigger); err != nil {
		t.Fatal(err)
	}
	var to, question string
	requested := false
	for _, e := range rec.appended {
		var tf eventsv1alpha1.TransitionFired
		var raised eventsv1alpha1.EscalationRaised
		switch {
		case e.GetType() == events.TypeTransitionFired && unpack(e, &tf) == nil:
			to = tf.GetToState()
		case e.GetType() == events.TypeEscalationRaised && unpack(e, &raised) == nil:
			question = raised.GetQuestion()
		case e.GetType() == events.TypeInvocationRequested:
			requested = true
		}
	}
	if to != "dco-escalated" || !strings.Contains(question, "dco denied") || requested {
		t.Errorf("a denied dco gate moved the plan to %q with the question %q, requested an invocation %v; want dco-escalated, the denial named, and no invocation", to, question, requested)
	}
}

// checkResultsJSON returns the output of a read of the head commit of the input
// tree whose results are the pairs of a check's name and its result, such as
// "ci", "PENDING".
func checkResultsJSON(pairs ...string) string {
	results := make([]string, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		results = append(results, `{"check":"`+pairs[i]+`","commit":"head-`+inputTree+`","result":"RESULT_`+pairs[i+1]+`"}`)
	}
	return `{"headCommit":"head-` + inputTree + `","results":[` + strings.Join(results, ",") + `]}`
}

// finishRead runs the read of state to its success with the output out and
// handles its invocation.finished as the trigger it is.
func finishRead(t *testing.T, k *kernel, r *planRun, state, out string) {
	t.Helper()
	if k.states[state].GetInvoke() == nil {
		t.Fatalf("the first workflow has no state %s that starts an invocation", state)
	}
	r.state = state
	evs := succeeded(t, k, r, state, out, "")
	if err := k.fireFor(t.Context(), evs[len(evs)-1]); err != nil {
		t.Fatal(err)
	}
}

// TestAPendingReadIsReadAgainAndAFailedOneEscalates: when the outsideChecks
// gate denies the tree on a read that reported a pending result or none, the
// plan enters the reading state again and reads again without escalating, and
// with nothing pending it escalates and reads no more.
//
// Verifies: CIR-004
func TestAPendingReadIsReadAgainAndAFailedOneEscalates(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		out   string
		again bool
	}{
		"pending":                       {checkResultsJSON("ci", "PENDING"), true},
		"nothing reported yet":          {checkResultsJSON(), true},
		"failed":                        {checkResultsJSON("ci", "FAILED"), false},
		"failed while one is pending":   {checkResultsJSON("ci", "FAILED", "lint", "PENDING"), true},
		"passed, and one is missing":    {checkResultsJSON("lint", "PASSED"), false},
		"an output that does not parse": {`{"results":`, false},
	} {
		for _, state := range checkResultsStates {
			t.Run(name+" in "+state, func(t *testing.T) {
				t.Parallel()
				c := &scriptClient{deny: map[string]bool{"outsideChecks": true}}
				k, r := pushKernel(t, c)
				finishRead(t, k, r, state, tc.out)
				checkAfterDenial(t, c, state, tc.again)
			})
		}
	}
}

// checkAfterDenial fails the test unless the kernel of c, after the gate denied
// a read of state, advanced to state and requested a new read without
// escalating when again is true, and otherwise escalated and requested nothing.
func checkAfterDenial(t *testing.T, c *scriptClient, state string, again bool) {
	t.Helper()
	to, action, reads := state+"-escalated", "escalate", 0
	if again {
		to, action, reads = state, "advance", 1
	}
	fired := firedOf(t, c)
	if len(fired) != 1 || fired[0].GetToState() != to || fired[0].GetAction() != action {
		t.Fatalf("the kernel fired %v, want %s to %s", fired, action, to)
	}
	// A read again is marked, so that it uses no attempt of the gate (decision
	// 0525); an escalation is not.
	if fired[0].GetChecksPending() != again {
		t.Errorf("the transition fired has checks_pending %v, want %v", fired[0].GetChecksPending(), again)
	}
	requested := requestedOf(t, c)
	if len(requested) != reads {
		t.Fatalf("the kernel requested %d invocations, want %d", len(requested), reads)
	}
	if again && requested[0].GetForgeAction().GetKind() != harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS {
		t.Errorf("the kernel requested %v, want a new read", requested[0])
	}
	raised := slices.ContainsFunc(c.appended, func(e *cloudeventsv1.CloudEvent) bool { return e.GetType() == events.TypeEscalationRaised })
	if raised == again {
		t.Errorf("the kernel raised an escalation: %v, want %v", raised, !again)
	}
}

// outsideGate is a control plane whose outsideChecks gate passes when every
// required check passed on the head commit that the decision names, from the
// check.ingested events that ingested holds.
type outsideGate struct {
	*scriptClient
	required []string
	ingested []*eventsv1alpha1.CheckIngested
}

func (g *outsideGate) Decide(ctx context.Context, req *controlplanev1alpha1.DecideRequest) (*controlplanev1alpha1.DecideResponse, error) {
	if req.GetAction() == "outsideChecks" {
		passed := map[string]bool{}
		for _, c := range g.ingested {
			if c.GetCommit() == req.GetKeys().GetHeadCommit() {
				passed[c.GetCheck()] = c.GetResult() == eventsv1alpha1.CheckIngested_RESULT_PASSED
			}
		}
		g.deny = map[string]bool{"outsideChecks": slices.ContainsFunc(g.required, func(c string) bool { return !passed[c] })}
	}
	return g.scriptClient.Decide(ctx, req)
}

// TestAPersonsResultCountsInTheDecisionOnTheNextRead: a person's check.ingested
// for the head commit fires nothing while the plan reads, and counts in the
// decision on the next read's result.
//
// Verifies: CIR-007
func TestAPersonsResultCountsInTheDecisionOnTheNextRead(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := pushKernel(t, c)
	manual := &eventsv1alpha1.CheckIngested{Commit: "head-" + inputTree, Check: "manual", Result: eventsv1alpha1.CheckIngested_RESULT_PASSED}
	gate := &outsideGate{scriptClient: c, required: []string{"ci", "manual"}, ingested: []*eventsv1alpha1.CheckIngested{manual}}
	k.cfg.Client = gate
	r.state = "outside-checks"
	e, err := events.New(manual, events.Attributes{ID: "ingested-manual", Source: "/person", Subject: "a1", Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	if err := k.fireFor(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	if len(c.appended) != 0 {
		t.Fatalf("a person's result fired %v while the plan reads, want nothing", c.appended)
	}
	gate.ingested = append(gate.ingested, &eventsv1alpha1.CheckIngested{Commit: "head-" + inputTree, Check: "ci", Result: eventsv1alpha1.CheckIngested_RESULT_PASSED})
	finishRead(t, k, r, "outside-checks", checkResultsJSON("ci", "PASSED"))
	if fired := firedOf(t, c); len(fired) != 1 || fired[0].GetToState() != "report-coverage" || fired[0].GetAction() != "outsideChecks" {
		t.Errorf("the kernel fired %v, want outsideChecks to report-coverage", fired)
	}
}

// Verifies: MRG-008
func TestACheckIngestedThatPassesTheLastRequiredCheckMovesTheEscalatedPlanOn(t *testing.T) {
	t.Parallel()
	k, r := headCommitKernel(t, &headCommitWriter{}, "", "c0")
	rec := &appendRecorder{}
	k.cfg.Client = rec
	r.state = "outside-checks-escalated"
	result(t, k, r, "dco", `{}`)
	ingested, err := events.New(&eventsv1alpha1.CheckIngested{Commit: "head-" + inputTree, Check: "ci", Result: eventsv1alpha1.CheckIngested_RESULT_PASSED},
		events.Attributes{ID: "ingested-1", Source: "/person", Subject: "p1", Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	k.index(&controlplanev1alpha1.Entry{Event: ingested, Position: 10})
	k.index(&controlplanev1alpha1.Entry{Event: madeBy(t, modeEnforced, "d1", ingested.GetId(), "outsideChecks", eventsv1alpha1.DecisionMade_OUTCOME_ALLOW, "gate.outsideChecks"), Position: 11})
	if err := k.fireFor(t.Context(), ingested); err != nil {
		t.Fatal(err)
	}
	var to string
	for _, e := range rec.appended {
		var tf eventsv1alpha1.TransitionFired
		if e.GetType() == events.TypeTransitionFired && unpack(e, &tf) == nil {
			to = tf.GetToState()
		}
	}
	if to != "report-coverage" {
		t.Errorf("a check.ingested that passed the last required check moved the plan to %q, want report-coverage", to)
	}
}
