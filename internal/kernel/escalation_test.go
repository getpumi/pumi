// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"context"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// appendRecorder is a client of the control plane that records the
// events the kernel appends.
type appendRecorder struct {
	fakeClient
	appended []*cloudeventsv1.CloudEvent
}

func (a *appendRecorder) Append(_ context.Context, req *controlplanev1alpha1.AppendRequest) (*controlplanev1alpha1.AppendResponse, error) {
	res := &controlplanev1alpha1.AppendResponse{}
	for _, e := range req.GetEvents() {
		a.appended = append(a.appended, e)
		res.Positions = append(res.Positions, uint64(100+len(a.appended)))
	}
	return res, nil
}

// The modes that a test's decision.made is made in.
const (
	modeEnforced = eventsv1alpha1.DecisionMade_MODE_ENFORCED
	modeShadow   = eventsv1alpha1.DecisionMade_MODE_SHADOW
)

// madeBy returns a decision.made in the mode of action for p1 with the outcome
// and the determining policies, caused by cause.
func madeBy(t *testing.T, mode eventsv1alpha1.DecisionMade_Mode, id, cause, action string, outcome eventsv1alpha1.DecisionMade_Outcome, policies ...string) *cloudeventsv1.CloudEvent {
	t.Helper()
	e, err := events.New(&eventsv1alpha1.DecisionMade{
		Outcome: outcome, DeterminingPolicies: policies, Action: action, Plan: "p1", Mode: mode,
	}, events.Attributes{ID: id, Source: "/controlplane", Subject: "p1", Tenant: "kernel", Cause: cause})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// TestAnEscalationNamesThePoliciesThatDenied: the question of an
// escalation names, for each denied action, the policies that denied it,
// also when the kernel reads the decisions back from the log.
//
// Verifies: WRN-012
func TestAnEscalationNamesThePoliciesThatDenied(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	rec := &appendRecorder{}
	k.cfg.Client = rec
	r.state = "plan-review"
	result(t, k, r, "plan-review", provedReview)
	trigger, err := events.New(&eventsv1alpha1.InvocationFinished{Invocation: r.invocation, Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED},
		events.Attributes{ID: "finished-" + r.invocation, Source: "/runner", Subject: r.invocation, Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	k.index(&controlplanev1alpha1.Entry{Event: trigger, Position: 10})
	for i, e := range []*cloudeventsv1.CloudEvent{
		madeBy(t, modeEnforced, "d1", trigger.GetId(), "planReview", eventsv1alpha1.DecisionMade_OUTCOME_DENY, "gate.approval"),
		madeBy(t, modeEnforced, "d2", trigger.GetId(), "retry", eventsv1alpha1.DecisionMade_OUTCOME_DENY, "gate.approval.retry"),
		madeBy(t, modeEnforced, "d3", trigger.GetId(), "escalate", eventsv1alpha1.DecisionMade_OUTCOME_ALLOW, "core.workflow-actions"),
	} {
		k.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(11 + i)})
	}
	if err := k.fireFor(t.Context(), trigger); err != nil {
		t.Fatal(err)
	}
	var question string
	for _, e := range rec.appended {
		var raised eventsv1alpha1.EscalationRaised
		if e.GetType() == events.TypeEscalationRaised && unpack(e, &raised) == nil {
			question = raised.GetQuestion()
		}
	}
	if want := "planReview denied by gate.approval, then retry denied by gate.approval.retry"; !strings.Contains(question, want) {
		t.Errorf("the escalation's question is %q, want it to name %q", question, want)
	}
}

// TestADenialNamesTheActionAndThePoliciesThatDeniedIt: a denial names the
// action and the policies that denied it, joined with "and", and says that
// no policy permits the action when no policy determined it.
//
// Verifies: WRN-012
func TestADenialNamesTheActionAndThePoliciesThatDeniedIt(t *testing.T) {
	t.Parallel()
	if got, want := denial("spec", nil), "spec denied, as no policy permits it"; got != want {
		t.Errorf("denial = %q, want %q", got, want)
	}
	if got, want := denial("spec", []string{"a", "b"}), "spec denied by a and b"; got != want {
		t.Errorf("denial = %q, want %q", got, want)
	}
}

// TestADecisionsWriteEndsAtItsWarning: the write of a decision ends at the
// shadow decision that the control plane appended last with it (shadow-profile
// SHD-002), or else at the warning.raised that it appended with it, and
// otherwise at the decision itself: a later event, such as another decision's
// warning or shadow decision, or an event of another type, is not part of it
// (decision 0352).
//
// Verifies: WRN-002, SHD-003
func TestADecisionsWriteEndsAtItsWarning(t *testing.T) {
	t.Parallel()
	decision := madeBy(t, modeEnforced, "d1", "cause", "spec", eventsv1alpha1.DecisionMade_OUTCOME_ALLOW, "gate.warn")
	shadow := func(cause string) *cloudeventsv1.CloudEvent {
		return madeBy(t, modeShadow, cause+"-shadow", cause, "spec", eventsv1alpha1.DecisionMade_OUTCOME_DENY)
	}
	warning := func(cause string) *cloudeventsv1.CloudEvent {
		e, err := events.New(&eventsv1alpha1.WarningRaised{Gate: "spec", Tree: "t", Plan: "p1", Decision: cause},
			events.Attributes{ID: "w-" + cause, Source: "/controlplane", Subject: "p1", Tenant: "kernel", Cause: cause})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	other := madeBy(t, modeEnforced, "d2", "d1", "retry", eventsv1alpha1.DecisionMade_OUTCOME_DENY)
	at := func(e *cloudeventsv1.CloudEvent, n uint64) *controlplanev1alpha1.Entry {
		return &controlplanev1alpha1.Entry{Event: e, Position: n}
	}
	for _, c := range []struct {
		name    string
		entries []*controlplanev1alpha1.Entry
		want    uint64
	}{
		{"with its warning", []*controlplanev1alpha1.Entry{at(decision, 7), at(warning("d1"), 8)}, 8},
		{"alone", []*controlplanev1alpha1.Entry{at(decision, 7)}, 7},
		{"before another decision's warning", []*controlplanev1alpha1.Entry{at(decision, 7), at(warning("d0"), 8)}, 7},
		{"before an event caused by it that is no warning", []*controlplanev1alpha1.Entry{at(decision, 7), at(other, 8)}, 7},
		{"with its warning and its shadow decision", []*controlplanev1alpha1.Entry{at(decision, 7), at(warning("d1"), 8), at(shadow("d1"), 9)}, 9},
		{"with its shadow decision and no warning", []*controlplanev1alpha1.Entry{at(decision, 7), at(shadow("d1"), 8)}, 8},
		{"before the shadow decision of another decision", []*controlplanev1alpha1.Entry{at(decision, 7), at(shadow("d0"), 8)}, 7},
		{"with its warning before the shadow decision of another decision", []*controlplanev1alpha1.Entry{at(decision, 7), at(warning("d1"), 8), at(shadow("d0"), 9)}, 8},
	} {
		if got := writeEnd(c.entries); got != c.want {
			t.Errorf("%s: the write ends at %d, want %d", c.name, got, c.want)
		}
	}
}
