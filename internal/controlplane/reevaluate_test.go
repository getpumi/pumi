// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	"form31.dev/form31/internal/controlplane/projections"
)

// mergeDecided returns the decision.made of a merge of plan-a at tree-1 that a
// control plane made, allowed, with the level that it also returns.
func mergeDecided(t *testing.T) (Config, *eventsv1alpha1.DecisionMade) {
	t.Helper()
	s := gateService(t)
	// gateService swaps the policies after New, so the digest is taken again.
	s.digest = Digest(s.cfg)
	log := append([]proto.Message{&eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}}, checkingEvents(t, "c1", "tree-1", true, nil)...)
	write(t, s, "plan-a", append(log, headReading(t, "h", "commit-1", "tree-1", true)...)...)
	keys := projections.Keys{Invocation: "h", HeadTree: "tree-1", HeadCommit: "commit-1", BaseTree: basicsBase}
	got, data := decideAsKernel(t, s, question{action: "merge", plan: "plan-a", keys: keys})
	if !got.Allow {
		t.Fatalf("the merge is denied by %q (%q)", got.DeterminingPolicies, got.Reasons)
	}
	return s.cfg, data
}

// withVerifyPassed returns a copy of d whose basis holds verify.passed as
// passed for tree-1.
func withVerifyPassed(t *testing.T, d *eventsv1alpha1.DecisionMade, passed bool) *eventsv1alpha1.DecisionMade {
	t.Helper()
	out := proto.CloneOf(d)
	for i, packed := range out.GetBasis().GetFacts() {
		var v factsv1alpha1.VerifyPassed
		if !packed.MessageIs(&v) {
			continue
		}
		if err := packed.UnmarshalTo(&v); err != nil {
			t.Fatal(err)
		}
		v.Value = passed
		changed, err := anypb.New(&v)
		if err != nil {
			t.Fatal(err)
		}
		out.Basis.Facts[i] = changed
		return out
	}
	t.Fatal("the basis holds no verify.passed")
	return nil
}

// TestAMergeDecisionIsAllowedAgainWithItsLevel: the decision that the control
// plane made is allowed again with the level that made it, its tree and its
// basis.
//
// Verifies: TRK-004
func TestAMergeDecisionIsAllowedAgainWithItsLevel(t *testing.T) {
	t.Parallel()
	cfg, data := mergeDecided(t)
	got, err := Reevaluate(cfg, data, "tree-1")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Allow || !slices.Contains(got.DeterminingPolicies, "core.merge") {
		t.Errorf("allow %v by %q (%q), want an allow by core.merge", got.Allow, got.DeterminingPolicies, got.Reasons)
	}
}

// TestAMergeDecisionWhoseBasisOrTreeDoesNotAllowItIsDenied: with verify.passed
// false in the basis, or for another tree, the evaluation denies and names the
// policies.
//
// Verifies: TRK-004
func TestAMergeDecisionWhoseBasisOrTreeDoesNotAllowItIsDenied(t *testing.T) {
	t.Parallel()
	cfg, data := mergeDecided(t)
	for name, tt := range map[string]struct {
		decision *eventsv1alpha1.DecisionMade
		tree     string
	}{
		"verify.passed false": {withVerifyPassed(t, data, false), "tree-1"},
		"another tree":        {data, "tree-2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := Reevaluate(cfg, tt.decision, tt.tree)
			if err != nil {
				t.Fatal(err)
			}
			if got.Allow || len(got.DeterminingPolicies) == 0 {
				t.Errorf("allow %v by %q (%q), want a deny that names its policies", got.Allow, got.DeterminingPolicies, got.Reasons)
			}
		})
	}
}

// TestADecisionIsNotEvaluatedWithAnotherLevel: a level of another digest is an
// error that names both digests.
//
// Verifies: TRK-004
func TestADecisionIsNotEvaluatedWithAnotherLevel(t *testing.T) {
	t.Parallel()
	cfg, data := mergeDecided(t)
	other := cfg
	other.Lock = PolicyFile{Name: "lock", Text: "another"}
	_, err := Reevaluate(other, data, "tree-1")
	if err == nil {
		t.Fatal("a level of another digest evaluated the decision")
	}
	for _, digest := range []string{Digest(cfg), Digest(other)} {
		if !strings.Contains(err.Error(), digest) {
			t.Errorf("the error %q does not name %s", err, digest)
		}
	}
}
