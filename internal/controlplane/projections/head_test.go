// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package projections_test

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane/projections"
)

// headRead returns the invocation.requested of a read of the head state of the
// head commit commit, as the invocation of the plan.
func headRead(t *testing.T, n int, plan, invocation, commit string) *cloudeventsv1.CloudEvent {
	t.Helper()
	data, err := events.InvocationRequested(plan, &runnerv1alpha1.Invocation{
		Invocation: invocation, IdempotencyKey: "key-" + invocation, Role: harnessv1alpha1.Role_ROLE_AGENT,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_EXTERNAL_ACTION, Name: "forge", Version: "1"},
		Input:         &harnessv1alpha1.Input{Repo: "r", Tree: "tree-1", Task: "read-head"},
		OutputMessage: "form31.facts.v1alpha1.HeadState",
		ForgeAction: &harnessv1alpha1.ForgeAction{
			Kind: harnessv1alpha1.ForgeAction_KIND_HEAD_STATE, HeadCommit: &harnessv1alpha1.Commit{Name: commit}, Trunk: "main",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return event(t, n, data)
}

// headStateAt returns the head state of the commit, up to date or not.
func headStateAt(commit string, upToDate bool) *factsv1alpha1.HeadState {
	return &factsv1alpha1.HeadState{Change: "1", Value: &factsv1alpha1.HeadState_State{Commit: commit, Tree: "tree-1", UpToDate: upToDate}}
}

// ended returns the invocation.finished of the invocation with the outcome.
func ended(t *testing.T, n int, invocation string, outcome eventsv1alpha1.InvocationFinished_Outcome) *cloudeventsv1.CloudEvent {
	t.Helper()
	return event(t, n, &eventsv1alpha1.InvocationFinished{Invocation: invocation, Outcome: outcome})
}

// TestHeadStateIsTheLastSucceededReadOfTheHeadCommit: head.state is the value of
// the plan's last head state read that succeeded and whose document names the
// head commit of the keys, and it is missing otherwise.
//
// Verifies: AMG-002
func TestHeadStateIsTheLastSucceededReadOfTheHeadCommit(t *testing.T) {
	t.Parallel()
	p := byFact(t, "head.state")
	const succeeded, failed = eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		added(t, 2, "plan-b"),
		headRead(t, 3, "plan-a", "inv-1", "h1"),
		result(t, 4, "inv-1", nil, headStateAt("h1", false)),
		ended(t, 5, "inv-1", succeeded),
		headRead(t, 6, "plan-a", "inv-2", "h1"),
		result(t, 7, "inv-2", nil, headStateAt("h1", true)),
		ended(t, 8, "inv-2", succeeded),
		// A later read that failed does not count, whatever it wrote.
		headRead(t, 9, "plan-a", "inv-3", "h1"),
		result(t, 10, "inv-3", nil, headStateAt("h1", false)),
		ended(t, 11, "inv-3", failed),
		// Another plan's read.
		headRead(t, 12, "plan-b", "inv-4", "h2"),
		result(t, 13, "inv-4", nil, headStateAt("h2", true)),
		ended(t, 14, "inv-4", succeeded),
	}
	want := headStateAt("h1", true)
	if got := project(t, p, projections.Keys{Plan: "plan-a", HeadTree: "tree-1", HeadCommit: "h1"}, log); !proto.Equal(got, want) {
		t.Errorf("head.state = %v, want %v", got, want)
	}
	for name, keys := range map[string]projections.Keys{
		"another head commit": {Plan: "plan-a", HeadTree: "tree-1", HeadCommit: "h2"},
		"no head commit":      {Plan: "plan-a", HeadTree: "tree-1"},
		"a plan never added":  {Plan: "plan-c", HeadTree: "tree-1", HeadCommit: "h1"},
	} {
		if got := project(t, p, keys, log); got != nil {
			t.Errorf("head.state with %s = %v, want no fact", name, got)
		}
	}
	if got := project(t, p, projections.Keys{Plan: "plan-a", HeadTree: "tree-1", HeadCommit: "h1"}, log[:3]); got != nil {
		t.Errorf("head.state with no result = %v, want no fact", got)
	}
}
