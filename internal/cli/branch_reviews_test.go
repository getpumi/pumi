// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"testing"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
)

// TestTheTreeOfAProposingRunIsNotThePlans: the plan's tree, which f31 branch
// writes, is not the tree of a run that proposes follow-ups.
//
// Verifies: RVW-010
func TestTheTreeOfAProposingRunIsNotThePlans(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "a1", Track: "t"}, f.next()))
	for invocation, run := range []struct{ id, output, tree string }{
		{"a1/1", "form31.workflow.v1alpha1.ImplementationOutput", "tree-1"},
		{"a1/2", "form31.workflow.v1alpha1.FollowUpProposals", "tree-9"},
	} {
		req, err := events.InvocationRequested("a1", &runnerv1alpha1.Invocation{
			Invocation: run.id, IdempotencyKey: run.id, Role: harnessv1alpha1.Role_ROLE_AGENT,
			Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN},
			Input:         &harnessv1alpha1.Input{Tree: "tree-0", BaseTree: "tree-0"},
			OutputMessage: run.output,
		})
		if err != nil {
			t.Fatalf("invocation %d: %v", invocation, err)
		}
		f.add(events.New(req, f.next()))
		f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: run.id, Tree: run.tree}, f.next()))
		f.add(events.New(&eventsv1alpha1.InvocationFinished{Invocation: run.id, Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED}, f.next()))
	}
	got, _, err := readTrees(t.Context(), &Session{Client: f}, "a1")
	if err != nil {
		t.Fatal(err)
	}
	if got.tree != "tree-1" || got.invocation != "a1/1" {
		t.Errorf("the plan's tree is %s of %s, want tree-1 of a1/1", got.tree, got.invocation)
	}
}
