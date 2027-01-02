// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"slices"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	"form31.dev/form31/internal/controlplane/projections"
)

// headReading returns the events of a succeeded read of the head state of
// plan-a, as the invocation inv, for the head commit commit, which reports the
// commit's tree tree and whether it is up to date.
func headReading(t *testing.T, inv, commit, tree string, upToDate bool) []proto.Message {
	t.Helper()
	requested, err := events.InvocationRequested("plan-a", &runnerv1alpha1.Invocation{
		Invocation: inv, IdempotencyKey: "key-" + inv, Role: harnessv1alpha1.Role_ROLE_AGENT,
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
	raw, err := protojson.Marshal(&factsv1alpha1.HeadState{Change: "1", Value: &factsv1alpha1.HeadState_State{Commit: commit, Tree: tree, UpToDate: upToDate}})
	if err != nil {
		t.Fatal(err)
	}
	return []proto.Message{
		requested, &eventsv1alpha1.InvocationResult{Invocation: inv, Output: string(raw)},
		&eventsv1alpha1.InvocationFinished{Invocation: inv, Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED},
	}
}

// TestTheMergeIsDecidedByTheHeadStateRead: with the public set's and the core
// policies, no extra projection and no policy of the test, the merge is allowed
// for a read that reports the head commit up to date at the decided tree, with
// VERIFY passed and no protected path changed; it is denied by
// invariant.approved-head when the head is behind or at another tree, and
// denied with no read of the head commit.
//
// Verifies: AMG-002
func TestTheMergeIsDecidedByTheHeadStateRead(t *testing.T) {
	t.Parallel()
	passed := checkingEvents(t, "c1", "tree-1", true, nil)
	keys := projections.Keys{Invocation: "h", HeadTree: "tree-1", HeadCommit: "commit-1", BaseTree: basicsBase}
	for _, tt := range []struct {
		name  string
		read  []proto.Message
		allow bool
		by    string
	}{
		{"up to date at the tree", headReading(t, "h", "commit-1", "tree-1", true), true, "core.merge"},
		{"behind the trunk", headReading(t, "h", "commit-1", "tree-1", false), false, "invariant.approved-head"},
		{"at another tree", headReading(t, "h", "commit-1", "tree-2", true), false, "invariant.approved-head"},
		{"a read of another commit", headReading(t, "h", "commit-0", "tree-1", true), false, ""},
		{"no read", nil, false, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := gateService(t)
			log := append([]proto.Message{&eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}}, passed...)
			write(t, s, "plan-a", append(log, tt.read...)...)
			got, data := decideAsKernel(t, s, question{action: "merge", plan: "plan-a", keys: keys})
			if got.Allow != tt.allow {
				t.Fatalf("allow %v by %q (reasons %q), want %v", got.Allow, data.GetDeterminingPolicies(), got.Reasons, tt.allow)
			}
			if tt.by != "" && !slices.Contains(data.GetDeterminingPolicies(), tt.by) {
				t.Errorf("decided by %q, want %s", data.GetDeterminingPolicies(), tt.by)
			}
			if tt.allow {
				checkBasisHoldsTheHead(t, data)
			}
		})
	}
}

// checkBasisHoldsTheHead fails the test unless the basis of the decision holds
// the head state of commit-1 at tree-1, up to date.
func checkBasisHoldsTheHead(t *testing.T, data *eventsv1alpha1.DecisionMade) {
	t.Helper()
	want := &factsv1alpha1.HeadState{Change: "1", Value: &factsv1alpha1.HeadState_State{Commit: "commit-1", Tree: "tree-1", UpToDate: true}}
	for _, packed := range data.GetBasis().GetFacts() {
		var got factsv1alpha1.HeadState
		if packed.MessageIs(&got) {
			if err := packed.UnmarshalTo(&got); err != nil {
				t.Fatal(err)
			}
			if !proto.Equal(&got, want) {
				t.Errorf("the basis holds %v, want %v", &got, want)
			}
			return
		}
	}
	t.Errorf("the basis %v holds no head.state", data.GetBasis())
}
