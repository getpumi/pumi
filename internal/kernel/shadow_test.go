// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"context"
	"testing"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// shadowLog is a plan review that passed, whose enforced decision allowed and
// whose warning and shadow decision, which denies, follow it in the same write.
type shadowLog struct {
	trigger, decision, warning, shadow *cloudeventsv1.CloudEvent
}

// newShadowLog returns the events of the log for the plan p1 in the state
// plan-review.
func newShadowLog(t *testing.T, k *kernel, r *planRun) shadowLog {
	t.Helper()
	r.state = "plan-review"
	result(t, k, r, "plan-review", provedReview)
	trigger, err := events.New(&eventsv1alpha1.InvocationFinished{Invocation: r.invocation, Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED},
		events.Attributes{ID: "finished-" + r.invocation, Source: "/runner", Subject: r.invocation, Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	decision := madeBy(t, modeEnforced, "d1", trigger.GetId(), "planReview", eventsv1alpha1.DecisionMade_OUTCOME_ALLOW, "gate.planReview")
	warning, err := events.New(&eventsv1alpha1.WarningRaised{Gate: "planReview", Tree: "t", Plan: "p1", Decision: "d1"},
		events.Attributes{ID: "w-d1", Source: "/controlplane", Subject: "p1", Tenant: "kernel", Cause: "d1"})
	if err != nil {
		t.Fatal(err)
	}
	return shadowLog{
		trigger: trigger, decision: decision, warning: warning,
		shadow: madeBy(t, modeShadow, "d1-shadow", "d1", "planReview", eventsv1alpha1.DecisionMade_OUTCOME_DENY),
	}
}

// index lets k read the log, from the position first.
func (l shadowLog) index(k *kernel, first uint64) {
	for i, e := range []*cloudeventsv1.CloudEvent{l.trigger, l.decision, l.warning, l.shadow} {
		k.index(&controlplanev1alpha1.Entry{Event: e, Position: first + uint64(i)})
	}
}

// Verifies: SHD-003
func TestAShadowDenyMovesThePlanOnAsWithoutIt(t *testing.T) {
	t.Parallel()
	// A live kernel indexes the decision as it decides, and then reads the whole
	// write; a restarted kernel reads the log from its start only.
	for name, live := range map[string]bool{"live": true, "after a restart": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rec := &appendRecorder{}
			k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
			k.cfg.Client = rec
			log := newShadowLog(t, k, r)
			if live {
				k.index(&controlplanev1alpha1.Entry{Event: log.decision, Position: 11})
			}
			log.index(k, 10)
			checkShadowNotIndexed(t, k, log)
			if err := k.fireFor(t.Context(), log.trigger); err != nil {
				t.Fatal(err)
			}
			checkMovedOn(t, rec.appended, "d1")
		})
	}
}

// checkShadowNotIndexed fails the test when k took the shadow decision of log
// for a denial of the gate or for a decision made for anything.
func checkShadowNotIndexed(t *testing.T, k *kernel, log shadowLog) {
	t.Helper()
	if k.denied[planGate{"p1", "planReview"}] {
		t.Error("the kernel took the shadow deny for a denial of the gate")
	}
	if got := k.madeFor(log.trigger.GetId()); len(got) != 1 || got[0].id != "d1" || !got[0].allow {
		t.Errorf("the decisions made for the trigger are %+v, want the enforced allow alone", got)
	}
	if got := k.madeFor("d1"); len(got) != 0 {
		t.Errorf("the decisions made for the enforced decision are %+v, want none", got)
	}
}

// checkMovedOn fails the test unless appended holds a transition allowed by the
// decision, and fails it when it holds an escalation.
func checkMovedOn(t *testing.T, appended []*cloudeventsv1.CloudEvent, decision string) {
	t.Helper()
	moved := false
	for _, e := range appended {
		var tf eventsv1alpha1.TransitionFired
		switch {
		case e.GetType() == events.TypeEscalationRaised:
			t.Error("the kernel escalated the plan for a shadow deny")
		case e.GetType() == events.TypeTransitionFired && unpack(e, &tf) == nil && tf.GetDecision() == decision:
			moved = true
		}
	}
	if !moved {
		t.Errorf("the kernel appended %d events and none is a transition allowed by the decision %s", len(appended), decision)
	}
}

// writeClient is a client of the control plane whose log holds the write of one
// decision, and that answers a Query as the control plane does, up to its limit.
type writeClient struct {
	fakeClient
	log []*controlplanev1alpha1.Entry
}

func (c *writeClient) Decide(context.Context, *controlplanev1alpha1.DecideRequest) (*controlplanev1alpha1.DecideResponse, error) {
	return &controlplanev1alpha1.DecideResponse{Position: c.log[0].GetPosition(), Outcome: eventsv1alpha1.DecisionMade_OUTCOME_ALLOW}, nil
}

func (c *writeClient) Query(_ context.Context, req *controlplanev1alpha1.QueryRequest) (*controlplanev1alpha1.QueryResponse, error) {
	res := &controlplanev1alpha1.QueryResponse{}
	for _, e := range c.log {
		if e.GetPosition() > req.GetAfter() && (req.GetLimit() == 0 || len(res.Events) < int(req.GetLimit())) {
			res.Events = append(res.Events, e)
		}
	}
	return res, nil
}

// Verifies: SHD-003
func TestTheKernelReadsTheWholeWriteOfAWarnedDecisionWithAShadowDecision(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	log := newShadowLog(t, k, r)
	k.cfg.Client = &writeClient{log: []*controlplanev1alpha1.Entry{
		{Event: log.decision, Position: 7}, {Event: log.warning, Position: 8}, {Event: log.shadow, Position: 9},
	}}
	var wrote []uint64
	k.cfg.Wrote = func(position uint64) { wrote = append(wrote, position) }
	if _, err := r.decide(t.Context(), "planReview", "cause"); err != nil {
		t.Fatal(err)
	}
	if len(wrote) != 1 || wrote[0] != 9 {
		t.Errorf("the kernel took the write to end at %v, want 9, the shadow decision after the warning", wrote)
	}
}
