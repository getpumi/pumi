// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"testing"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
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
			raised = append(raised, er.GetCause())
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
