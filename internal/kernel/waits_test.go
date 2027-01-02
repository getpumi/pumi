// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"testing"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/kernel/workflow"
)

// finishedAs lets the plan of r enter state, follows the invocation.requested
// of its run and the invocation.finished with outcome, and returns the
// invocation.finished.
func finishedAs(t *testing.T, k *kernel, r *planRun, state string, outcome eventsv1alpha1.InvocationFinished_Outcome) *cloudeventsv1.CloudEvent {
	t.Helper()
	r.state = state
	if err := k.follow(mustRequest(t, r, state, k.states[state].GetInvoke())); err != nil {
		t.Fatal(err)
	}
	fin, err := events.New(&eventsv1alpha1.InvocationFinished{Invocation: r.invocation, Outcome: outcome},
		events.Attributes{ID: "finished-" + r.invocation, Source: "/runner", Subject: r.invocation, Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	if err := k.follow(fin); err != nil {
		t.Fatal(err)
	}
	return fin
}

// causesOf returns the wait cause of each transition.fired of evs, with the
// state it entered, and the cause of each escalation.raised, in order.
func causesOf(t *testing.T, evs []*cloudeventsv1.CloudEvent) (fired map[string]eventsv1alpha1.WaitCause, order []string, raised []eventsv1alpha1.WaitCause) {
	t.Helper()
	fired = map[string]eventsv1alpha1.WaitCause{}
	for _, e := range evs {
		switch e.GetType() {
		case events.TypeTransitionFired:
			var tf eventsv1alpha1.TransitionFired
			if err := unpack(e, &tf); err != nil {
				t.Fatal(err)
			}
			fired[tf.GetToState()] = tf.GetWaitCause()
			order = append(order, tf.GetToState())
		case events.TypeEscalationRaised:
			var er eventsv1alpha1.EscalationRaised
			if err := unpack(e, &er); err != nil {
				t.Fatal(err)
			}
			raised = append(raised, er.GetWaitCause())
		}
	}
	return fired, order, raised
}

// grantRun fires the finish of the run of state with outcome, in a kernel of the
// first workflow with the client c, and returns what the kernel appended.
func grantRun(t *testing.T, c *scriptClient, state string, outcome eventsv1alpha1.InvocationFinished_Outcome) []*cloudeventsv1.CloudEvent {
	t.Helper()
	k, r := grantKernel(t, c)
	if err := k.fireFor(t.Context(), finishedAs(t, k, r, state, outcome)); err != nil {
		t.Fatal(err)
	}
	return c.appended
}

// reviewedWith fires the result of plan review, a plan with one maker, with the
// policies that name who denied each action, which the actions of deny are
// denied by, and returns what the kernel appended.
func reviewedWith(t *testing.T, policies map[string][]string, deny ...string) []*cloudeventsv1.CloudEvent {
	t.Helper()
	d := newDispute(t, modelsOf(nil))
	d.request("planning")
	d.finish(proved(changingPlan, opus))
	d.request("plan-review")
	fin := d.finish(proved(soundReview, opus))
	d.c.policies = policies
	return d.fire(fin, deny...)
}

// waitCase is a plan that waits for a person: the state it goes to, the cause
// that the transition.fired into it and the escalation.raised have, whether the
// transition escalates, and what runs the plan to the wait.
type waitCase struct {
	name      string
	to        string
	want      eventsv1alpha1.WaitCause
	escalates bool
	run       func(t *testing.T) []*cloudeventsv1.CloudEvent
}

const (
	retryAction  = "retry"
	reviewAction = "planReview"
)

// waitCases hold a case for each cause of requirement WAI-002 and for each kind
// of wait of requirement WAI-001.
var waitCases = []waitCase{
	{"a cap reached", "implementing-escalated", eventsv1alpha1.WaitCause_WAIT_CAUSE_CAP, true, func(t *testing.T) []*cloudeventsv1.CloudEvent {
		return grantRun(t, &scriptClient{}, "implementing", eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED)
	}},
	{"a retry denied by the caps", "implementing-escalated", eventsv1alpha1.WaitCause_WAIT_CAUSE_CAP, true, func(t *testing.T) []*cloudeventsv1.CloudEvent {
		c := &scriptClient{deny: map[string]bool{retryAction: true}, policies: map[string][]string{retryAction: {"invariant.caps"}}}
		return grantRun(t, c, "implementing", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED)
	}},
	{"in doubt", "plan-review-escalated", eventsv1alpha1.WaitCause_WAIT_CAUSE_IN_DOUBT, true, func(t *testing.T) []*cloudeventsv1.CloudEvent {
		c := &scriptClient{deny: map[string]bool{retryAction: true}, policies: map[string][]string{retryAction: {"core.attempts-left"}}}
		k, r := grantKernel(t, c)
		if err := k.fireFor(t.Context(), askRun(t, k, r, "plan-review", provedReview, "")); err != nil {
			t.Fatal(err)
		}
		return c.appended
	}},
	{"a request for commands", "implementing-asking", eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL, false, func(t *testing.T) []*cloudeventsv1.CloudEvent {
		c := &scriptClient{}
		k, r := grantKernel(t, c)
		fin := askRun(t, k, r, "implementing", asking("", [3]string{"make license", "r", "3.1"}), "")
		if err := k.fireFor(t.Context(), fin); err != nil {
			t.Fatal(err)
		}
		return c.appended
	}},
	{"awaiting the approval of the tree", "awaiting-approval", eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL, false, func(t *testing.T) []*cloudeventsv1.CloudEvent {
		d := newDispute(t, modelsOf(nil))
		d.request("conformance-audit")
		return d.fire(d.finish(proved(provedReview, opus)))
	}},
	{"a gate denied by the approval policy", "plan-review-escalated", eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL, true, func(t *testing.T) []*cloudeventsv1.CloudEvent {
		return reviewedWith(t, map[string][]string{reviewAction: {"gate.approval"}, retryAction: {"gate.approval.retry"}}, reviewAction, retryAction)
	}},
	{"a retry denied for no attempts left", "plan-review-escalated", eventsv1alpha1.WaitCause_WAIT_CAUSE_ATTEMPTS, true, func(t *testing.T) []*cloudeventsv1.CloudEvent {
		return reviewedWith(t, map[string][]string{reviewAction: {"gate.planReview.changes"}, retryAction: {"core.attempts-left"}}, reviewAction, retryAction)
	}},
	{"a failed run whose retry no policy of the causes denied", "implementing-escalated", eventsv1alpha1.WaitCause_WAIT_CAUSE_FAILED, true, func(t *testing.T) []*cloudeventsv1.CloudEvent {
		c := &scriptClient{deny: map[string]bool{retryAction: true}, policies: map[string][]string{retryAction: {"gate.other"}}}
		return grantRun(t, c, "implementing", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED)
	}},
	{"an exception that cannot be argued", "implementing-escalated", eventsv1alpha1.WaitCause_WAIT_CAUSE_QUESTION, true, func(t *testing.T) []*cloudeventsv1.CloudEvent {
		d := exceptionDispute(t)
		d.k.cfg.Models = modelsOf(nil)
		d.c.policies = map[string][]string{"requestGrant": {"core.request-grant"}}
		return d.askFor("implementing", licenseOut, "", "requestGrant")
	}},
	{"the tasks for a person", tasksWait, eventsv1alpha1.WaitCause_WAIT_CAUSE_QUESTION, true, func(t *testing.T) []*cloudeventsv1.CloudEvent {
		return implemented(newDispute(t, nil), planWithTasks)
	}},
}

// checkWait fails the test unless the transition.fired into the state of c has
// its cause, no other transition.fired of evs has one, and the escalation.raised
// holds the same cause when the transition escalates and there is none
// otherwise.
func checkWait(t *testing.T, c waitCase, evs []*cloudeventsv1.CloudEvent) {
	t.Helper()
	fired, order, raised := causesOf(t, evs)
	if got, ok := fired[c.to]; !ok || got != c.want {
		t.Fatalf("the transition.fired into %s has the cause %v (fired %v), want %v", c.to, got, order, c.want)
	}
	for state, cause := range fired {
		if state != c.to && cause != eventsv1alpha1.WaitCause_WAIT_CAUSE_UNSPECIFIED {
			t.Errorf("the transition.fired into %s has the cause %v, want none", state, cause)
		}
	}
	if c.escalates && (len(raised) != 1 || raised[0] != c.want) {
		t.Errorf("the escalations hold the causes %v, want %v", raised, c.want)
	}
	if !c.escalates && len(raised) != 0 {
		t.Errorf("the kernel raised the escalations %v, want none", raised)
	}
}

// TestAWaitForAPersonHasItsCause: the transition.fired into a wait for a person
// has its cause, by the first rule of WAI-002 that holds, and the
// escalation.raised that follows it holds the same cause.
//
// Verifies: WAI-001, WAI-002, WAI-003
func TestAWaitForAPersonHasItsCause(t *testing.T) {
	t.Parallel()
	for _, c := range waitCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			checkWait(t, c, c.run(t))
		})
	}
}

// causeCase is a transition and the cause that waitCause gives it: the trigger,
// the transition's action and target, and the policies that denied the
// transitions tried before it.
type causeCase struct {
	name     string
	trigger  string
	action   string
	target   string
	policies []string
	want     eventsv1alpha1.WaitCause
}

// causeStates are the states that the causeCases go to: one with no gate, one
// for each gate that waits for an approval, the wait for the approval of an
// exception and a plain wait.
var causeStates = map[string]*workflowv1alpha1.State{
	"plain":   {Name: "plain"},
	"merge":   {Name: "merge", Gate: mergeApprovalGate},
	"confirm": {Name: "confirm", Gate: confirmationGate},
	"exc":     {Name: "exc", Entry: &workflowv1alpha1.State_Wait{Wait: &workflowv1alpha1.Wait{ExceptionApproval: true}}},
	"wait":    {Name: "wait", Entry: &workflowv1alpha1.State_Wait{Wait: &workflowv1alpha1.Wait{}}},
}

// causeCases hold a case for each approval alternative of waitCause and for each
// pair of causes that the order of requirement WAI-002 decides between.
var causeCases = []causeCase{
	{"a transition that is not into a wait", "result", "retry", "plain", nil, eventsv1alpha1.WaitCause_WAIT_CAUSE_UNSPECIFIED},
	{"a denial by the caps of a transition that is not into a wait", "result", "retry", "plain", []string{capsPolicy}, eventsv1alpha1.WaitCause_WAIT_CAUSE_UNSPECIFIED},
	{"a cap reached", string(workflow.CapReached), escalate, "wait", nil, eventsv1alpha1.WaitCause_WAIT_CAUSE_CAP},
	{"a cap reached before an approval", string(workflow.CapReached), escalate, "merge", nil, eventsv1alpha1.WaitCause_WAIT_CAUSE_CAP},
	{"the caps denied before an approval gate", "result", "mergeApproval", "merge", []string{capsPolicy}, eventsv1alpha1.WaitCause_WAIT_CAUSE_CAP},
	{"the caps denied before a request for commands", "result", requestGrantAction, "wait", []string{capsPolicy}, eventsv1alpha1.WaitCause_WAIT_CAUSE_CAP},
	{"the caps denied in doubt", InDoubt, escalate, "wait", []string{capsPolicy}, eventsv1alpha1.WaitCause_WAIT_CAUSE_CAP},
	{"in doubt", InDoubt, escalate, "wait", nil, eventsv1alpha1.WaitCause_WAIT_CAUSE_IN_DOUBT},
	{"in doubt before an approval", InDoubt, requestGrantAction, "wait", nil, eventsv1alpha1.WaitCause_WAIT_CAUSE_IN_DOUBT},
	{"in doubt before attempts used up", InDoubt, escalate, "wait", []string{attemptsLeftPolicy}, eventsv1alpha1.WaitCause_WAIT_CAUSE_IN_DOUBT},
	{"a request for commands", "asked", requestGrantAction, "wait", nil, eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL},
	{"the merge approval gate", "result", escalate, "merge", nil, eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL},
	{"the confirmation gate", "result", "confirm", "confirm", nil, eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL},
	{"the wait for the approval of an exception", "result", escalate, "exc", nil, eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL},
	{"a denial by the approval policy", "result", escalate, "wait", []string{gateApprovalPolicy}, eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL},
	{"a denial by the approval policy of the retry", "failed", escalate, "wait", []string{gateApprovalRetryID}, eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL},
	{"an approval before attempts used up", "failed", escalate, "merge", []string{attemptsLeftPolicy}, eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL},
	{"an approval before a failed run", "failed", requestGrantAction, "wait", nil, eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL},
	{"attempts used up", "result", escalate, "wait", []string{attemptsLeftPolicy}, eventsv1alpha1.WaitCause_WAIT_CAUSE_ATTEMPTS},
	{"attempts used up before a failed run", string(workflow.Failed), escalate, "wait", []string{attemptsLeftPolicy}, eventsv1alpha1.WaitCause_WAIT_CAUSE_ATTEMPTS},
	{"a failed run", string(workflow.Failed), escalate, "wait", []string{"gate.other"}, eventsv1alpha1.WaitCause_WAIT_CAUSE_FAILED},
	{"a question", "result", escalate, "wait", nil, eventsv1alpha1.WaitCause_WAIT_CAUSE_QUESTION},
}

// TestTheCauseIsTheFirstRuleThatHolds: waitCause gives the cause of the first
// rule of WAI-002 that holds, and none for a transition that is not into a wait
// for a person, for each approval alternative and each pair of causes in the
// order of the rules.
//
// Verifies: WAI-001, WAI-002
func TestTheCauseIsTheFirstRuleThatHolds(t *testing.T) {
	t.Parallel()
	r := &planRun{states: causeStates}
	for _, c := range causeCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := r.waitCause(c.trigger, workflow.Transition{Action: c.action, Target: c.target}, c.policies)
			if got != c.want {
				t.Errorf("waitCause(%q, %s into %s, %v) = %v, want %v", c.trigger, c.action, c.target, c.policies, got, c.want)
			}
		})
	}
}

// TestAMoveThatDoesNotWaitHasNoCause: a transition.fired that is not into a wait
// for a person has no wait cause.
//
// Verifies: WAI-001
func TestAMoveThatDoesNotWaitHasNoCause(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	d.request("planning")
	// The plan asks for no commands, so requestGrant, which the policies allow
	// only while a grant is pending, is denied and the plan advances.
	evs := d.fire(d.finish(&eventsv1alpha1.InvocationResult{Output: `{"plan":"Build it.","declaredPaths":["internal/**"]}`, Tree: "tree-plan"}), "requestGrant")
	fired, order, raised := causesOf(t, evs)
	if len(order) == 0 {
		t.Fatal("the plan fired no transition")
	}
	for state, cause := range fired {
		if cause != eventsv1alpha1.WaitCause_WAIT_CAUSE_UNSPECIFIED {
			t.Errorf("the transition.fired into %s has the cause %v, want none", state, cause)
		}
	}
	if len(raised) != 0 {
		t.Errorf("the plan raised the escalations %v, want none", raised)
	}
}
