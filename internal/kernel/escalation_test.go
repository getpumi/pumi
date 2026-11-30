// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"context"
	"strings"
	"testing"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	controlplanev1alpha1 "getpumi.dev/pumi/api/gen/pumi/controlplane/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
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

// madeBy returns a decision.made of action for p1 with the outcome and the
// determining policies, caused by cause.
func madeBy(t *testing.T, id, cause, action string, outcome eventsv1alpha1.DecisionMade_Outcome, policies ...string) *cloudeventsv1.CloudEvent {
	t.Helper()
	e, err := events.New(&eventsv1alpha1.DecisionMade{
		Outcome: outcome, DeterminingPolicies: policies, Action: action, Plan: "p1",
	}, events.Attributes{ID: id, Source: "/control-plane", Subject: "p1", Tenant: "kernel", Cause: cause})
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
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	rec := &appendRecorder{}
	k.cfg.Client = rec
	r.state = "plan-review"
	result(t, k, r, "plan-review", `{"agreement":"AGREEMENT_AGREE"}`)
	trigger, err := events.New(&eventsv1alpha1.InvocationFinished{Invocation: r.invocation, Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED},
		events.Attributes{ID: "finished-" + r.invocation, Source: "/runner", Subject: r.invocation, Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	k.index(&controlplanev1alpha1.Entry{Event: trigger, Position: 10})
	for i, e := range []*cloudeventsv1.CloudEvent{
		madeBy(t, "d1", trigger.GetId(), "planReview", eventsv1alpha1.DecisionMade_OUTCOME_DENY, "gate.approval"),
		madeBy(t, "d2", trigger.GetId(), "retry", eventsv1alpha1.DecisionMade_OUTCOME_DENY, "gate.approval.retry"),
		madeBy(t, "d3", trigger.GetId(), "escalate", eventsv1alpha1.DecisionMade_OUTCOME_ALLOW, "core.workflow-actions"),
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

// TestADenialNoPolicyDeterminedSaysSo: a denial that no policy determined,
// because no policy permits the action, says so in the question.
//
// Verifies: WRN-012
func TestADenialNoPolicyDeterminedSaysSo(t *testing.T) {
	if got, want := denial("spec", nil), "spec denied, as no policy permits it"; got != want {
		t.Errorf("denial = %q, want %q", got, want)
	}
	if got, want := denial("spec", []string{"a", "b"}), "spec denied by a and b"; got != want {
		t.Errorf("denial = %q, want %q", got, want)
	}
}
