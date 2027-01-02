// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package projections_test

import (
	"testing"

	"google.golang.org/protobuf/proto"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane/projections"
)

// Verifies: ARB-009
func TestTheArbitrationFact(t *testing.T) {
	t.Parallel()
	planAdded := func(t *testing.T) *cloudeventsv1.CloudEvent {
		t.Helper()
		return event(t, 1, &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
	}
	ruling := func(t *testing.T, n int, plan, matter, tree string, forWork bool) *cloudeventsv1.CloudEvent {
		t.Helper()
		return event(t, n, &eventsv1alpha1.ArbitrationRuled{
			Plan: plan, Matter: matter, Tree: tree, ForWork: forWork, OtherMakers: true,
			Models: []string{"challenger", "arbitrator"},
		})
	}
	planning := func(t *testing.T, n int, invocation string, decisions ...string) []*cloudeventsv1.CloudEvent {
		t.Helper()
		out := &workflowv1alpha1.PlanningOutput{Plan: "p"}
		for _, d := range decisions {
			out.Changes = append(out.Changes, &workflowv1alpha1.PlanningOutput_Change{Id: "c" + d, Decision: d})
		}
		return []*cloudeventsv1.CloudEvent{
			requested(t, n, "plan-a", invocation, "form31.workflow.v1alpha1.PlanningOutput"),
			result(t, n+1, invocation, nil, out),
		}
	}
	want := func(matter, tree string, forWork bool, decisions ...string) proto.Message {
		return &factsv1alpha1.Arbitration{Plan: "plan-a", Matter: matter, Value: &factsv1alpha1.Arbitration_Ruling{
			ForWork: forWork, OtherMakers: true, Tree: tree, Models: []string{"challenger", "arbitrator"}, Decisions: decisions,
		}}
	}
	tests := []struct {
		name   string
		matter string
		events func(t *testing.T) []*cloudeventsv1.CloudEvent
		want   proto.Message
	}{
		{"a plan with a ruling", "conformance", func(t *testing.T) []*cloudeventsv1.CloudEvent {
			return []*cloudeventsv1.CloudEvent{planAdded(t), ruling(t, 2, "plan-a", "conformance", "tree-1", false)}
		}, want("conformance", "tree-1", false)},
		{"another matter", "planReview", func(t *testing.T) []*cloudeventsv1.CloudEvent {
			return []*cloudeventsv1.CloudEvent{planAdded(t), ruling(t, 2, "plan-a", "conformance", "tree-1", false)}
		}, nil},
		{"another plan", "conformance", func(t *testing.T) []*cloudeventsv1.CloudEvent {
			return []*cloudeventsv1.CloudEvent{planAdded(t), ruling(t, 2, "plan-b", "conformance", "tree-1", false)}
		}, nil},
		{"the last ruling of the matter", "conformance", func(t *testing.T) []*cloudeventsv1.CloudEvent {
			return []*cloudeventsv1.CloudEvent{
				planAdded(t), ruling(t, 2, "plan-a", "conformance", "tree-1", false), ruling(t, 3, "plan-a", "conformance", "tree-2", true),
			}
		}, want("conformance", "tree-2", true)},
		{"the decisions of the last planning output before a planReview ruling", "planReview", func(t *testing.T) []*cloudeventsv1.CloudEvent {
			evs := []*cloudeventsv1.CloudEvent{planAdded(t)}
			evs = append(evs, planning(t, 2, "i-1", "0100")...)
			evs = append(evs, planning(t, 4, "i-2", "0277", "0100", "0277")...)
			evs = append(evs, ruling(t, 6, "plan-a", "planReview", "tree-1", true))
			return append(evs, planning(t, 7, "i-3", "0999")...)
		}, want("planReview", "tree-1", true, "0100", "0277")},
		{"no decisions for another matter", "ambiguity", func(t *testing.T) []*cloudeventsv1.CloudEvent {
			evs := []*cloudeventsv1.CloudEvent{planAdded(t)}
			evs = append(evs, planning(t, 2, "i-1", "0277")...)
			return append(evs, ruling(t, 4, "plan-a", "ambiguity", "tree-1", true))
		}, want("ambiguity", "tree-1", true)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := project(t, byFact(t, "arbitration"), projections.Keys{Plan: "plan-a", Matter: tt.matter}, tt.events(t))
			if !proto.Equal(got, tt.want) {
				t.Errorf("arbitration = %v, want %v", got, tt.want)
			}
		})
	}
}
