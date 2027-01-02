// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package projections

import (
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// planReviewGate is the matter of a plan review dispute, whose ruling lists the
// recorded decisions of the plan's changes.
const planReviewGate = "planReview"

// arbitrationTypes are the event types that the arbitration fact reads: the
// rulings and a person's reversals of them, and the plan's invocations with
// their results, whose planning output lists the changes.
var arbitrationTypes = slices.Concat(invocationTypes, []string{events.TypeArbitrationRuled, events.TypeRulingReversed})

// arbitration projects arbitration: the ruling of the plan's last
// arbitration.ruled of the matter (requirement ARB-009, decision 0430). For the
// matter planReview it lists the recorded decisions that the changes of the
// plan's last planning output before the ruling are to (ARB-013). It is
// missing when the plan has no ruling of the matter.
func arbitration() Projection {
	return Projection{
		Fact:  "arbitration",
		Types: arbitrationTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			if ok, err := planned(keys.Plan, evs); err != nil || !ok || keys.Matter == "" {
				return nil, err
			}
			ruling, before, err := lastRuling(keys, evs)
			if err != nil || ruling == nil {
				return nil, err
			}
			value := &factsv1alpha1.Arbitration_Ruling{
				ForWork: ruling.GetForWork(), OtherMakers: ruling.GetOtherMakers(), Tree: ruling.GetTree(), Models: ruling.GetModels(),
			}
			if keys.Matter == planReviewGate {
				if value.Decisions, err = decisionsBefore(keys, evs[:before]); err != nil {
					return nil, err
				}
			}
			// A person's reversal of this ruling turns it, with the tree that
			// the reversal is bound to (ARB-009).
			reversal, err := lastReversal(keys.Plan, evs[before].GetId(), evs[before+1:])
			if err != nil {
				return nil, err
			}
			if reversal != nil {
				value.ForWork, value.Reversed, value.ReversalTree = !value.ForWork, true, reversal.GetTree()
			}
			return &factsv1alpha1.Arbitration{Plan: keys.Plan, Matter: keys.Matter, Value: value}, nil
		},
	}
}

// lastRuling returns the plan's last arbitration.ruled of the matter of keys
// and its index in evs, or nil when there is none.
func lastRuling(keys Keys, evs []*cloudeventsv1.CloudEvent) (*eventsv1alpha1.ArbitrationRuled, int, error) {
	var last *eventsv1alpha1.ArbitrationRuled
	at := 0
	for i, e := range evs {
		if e.GetType() != events.TypeArbitrationRuled {
			continue
		}
		var a eventsv1alpha1.ArbitrationRuled
		if err := data(e, &a); err != nil {
			return nil, 0, err
		}
		if a.GetPlan() == keys.Plan && a.GetMatter() == keys.Matter {
			last, at = &a, i
		}
	}
	return last, at, nil
}

// lastReversal returns the last ruling.reversed of the plan in evs that names
// the ruling with the id ruling, or nil when there is none.
func lastReversal(plan, ruling string, evs []*cloudeventsv1.CloudEvent) (*eventsv1alpha1.RulingReversed, error) {
	var last *eventsv1alpha1.RulingReversed
	for _, e := range evs {
		if e.GetType() != events.TypeRulingReversed {
			continue
		}
		var r eventsv1alpha1.RulingReversed
		if err := data(e, &r); err != nil {
			return nil, err
		}
		if r.GetPlan() == plan && r.GetRuling() == ruling {
			last = &r
		}
	}
	return last, nil
}

// decisionsBefore returns the recorded decisions that the changes of the plan's
// last planning output in evs are to, sorted and each once.
func decisionsBefore(keys Keys, evs []*cloudeventsv1.CloudEvent) ([]string, error) {
	// No invocation is named, so that every planning run of evs is read.
	planning, err := lastPlanningBefore(Keys{Plan: keys.Plan}, evs)
	if err != nil {
		return nil, err
	}
	var decisions []string
	for _, c := range planning.GetChanges() {
		if d := strings.TrimSpace(c.GetDecision()); d != "" {
			decisions = append(decisions, d)
		}
	}
	slices.Sort(decisions)
	return slices.Compact(decisions), nil
}
