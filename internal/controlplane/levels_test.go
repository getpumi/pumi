// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"slices"
	"testing"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane/projections"
)

// TestWithNoPinnedSetTheSpecGateDenies: the control plane adds no gate
// policy of its own, so with only the invariants and the core policies a
// valid spec does not pass the spec gate, and with the public set's
// policies it passes by gate.spec.
//
// Verifies: LVL-001
func TestWithNoPinnedSetTheSpecGateDenies(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		policies []PolicyFile
		allow    bool
		by       []string
	}{
		{"no pinned set", nil, false, nil},
		{"the public set", publicPolicies(t), true, []string{"gate.spec"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := testService(t)
			s.cfg.Policies = tt.policies
			d, err := NewDecider(policy.Schema, policyFiles(s.cfg)...)
			if err != nil {
				t.Fatal(err)
			}
			s.decider = d
			for _, p := range []projections.Projection{
				fixed("spec.valid", &factsv1alpha1.SpecValid{Tree: "tree-1", SpecAdapterVersion: "v", Value: true}),
				fixed("overrides", &factsv1alpha1.Overrides{Plan: "plan-a", Tree: "tree-1"}),
				fixed("usage", &factsv1alpha1.Usage{Invocation: "i", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: 10}}),
			} {
				s.projections[p.Fact] = p
			}
			write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
			got, data := decideAsKernel(t, s, question{action: "spec", plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: "tree-1"}})
			if got.Allow != tt.allow || !slices.Equal(data.GetDeterminingPolicies(), tt.by) {
				t.Errorf("allow %v by %q, want %v by %q", got.Allow, data.GetDeterminingPolicies(), tt.allow, tt.by)
			}
		})
	}
}

// TestReviewersAreTheGatesOwn: the reviewers setting is set for each gate,
// and a decision about plan review reads plan review's.
//
// Verifies: LVL-004
func TestReviewersAreTheGatesOwn(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name      string
		reviewers map[string]int64
		allow     bool
	}{
		{"plan review needs 2 reviewers", map[string]int64{"planReview": 2, "conformance": 1}, false},
		{"plan review needs 1 reviewer", map[string]int64{"planReview": 1, "conformance": 2}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := gateService(t, append(reviewFacts(1, 0, nil, nil),
				fixed("overrides", &factsv1alpha1.Overrides{Plan: "plan-a", Tree: "tree-1"}),
				fixed("usage", &factsv1alpha1.Usage{Invocation: "i", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: 10}}),
			)...)
			s.cfg.Settings.Reviewers = tt.reviewers
			write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
			got, _ := decideAsKernel(t, s, question{action: "planReview", plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: "tree-1"}})
			if got.Allow != tt.allow {
				t.Errorf("one passing review: allow %v, want %v (reasons %q)", got.Allow, tt.allow, got.Reasons)
			}
		})
	}
}

// TestTheDigestCoversTheLock: two wirings with the same policy files and
// locks that choose different profiles record different policy set digests,
// and a wiring with no lock records the digest of its files alone.
//
// Verifies: LVL-006
func TestTheDigestCoversTheLock(t *testing.T) {
	t.Parallel()
	files := Config{Policies: []PolicyFile{{Name: "public/gates.cedar", Text: "x"}}}
	strict, loose := files, files
	strict.Lock = PolicyFile{Name: "form31.lock.txtpb", Text: `profile: "strict"`}
	loose.Lock = PolicyFile{Name: "form31.lock.txtpb", Text: `profile: "loose"`}
	if Digest(strict) == Digest(loose) {
		t.Error("two locks that choose different profiles give the same digest")
	}
	if Digest(files) != policySetDigest(policyFiles(files)) {
		t.Error("a wiring with no lock does not give the digest of its files")
	}
	if Digest(strict) == Digest(files) {
		t.Error("a lock does not change the digest")
	}
}

// TestTheTrunksAttemptsDecideARetry: with the trunk's level giving plan
// review 1 attempt, a plan's first failing plan review is not retried and
// escalates, while a level that gives 5 retries it. The level a plan
// brings in its tree is not the wiring's (choose-how-strict LVL-005), so
// only the first case is the one a loosening plan meets.
//
// Verifies: LVL-007, LVL-004
func TestTheTrunksAttemptsDecideARetry(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		attempts int64
		retry    bool
	}{
		{"the trunk gives 1 attempt", 1, false},
		{"a level that gives 5 attempts", 5, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := gateService(t, reviewFacts(0, 1, nil, nil)...)
			s.cfg.Settings.MaxAttempts = map[string]int64{"planReview": tt.attempts}
			usageFact(s)
			write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"},
				&eventsv1alpha1.TransitionFired{Plan: "plan-a", FromState: "planning", ToState: "plan-review", Trigger: "t", Gate: "planReview"})
			q := question{plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: "tree-1"}}
			q.action = "retry"
			if got, _ := decideAsKernel(t, s, q); got.Allow != tt.retry {
				t.Errorf("the retry after one failing review: allow %v, want %v (reasons %q)", got.Allow, tt.retry, got.Reasons)
			}
			q.action = "escalate"
			if got, _ := decideAsKernel(t, s, q); !got.Allow {
				t.Errorf("the escalation is denied: %q", got.Reasons)
			}
		})
	}
}

// TestAProjectSetsForbidDeniesTheSpecGate: a project's own set that
// forbids the spec gate for plans of its project denies a valid spec, and
// the decision names its policy.
//
// Verifies: LVL-009
func TestAProjectSetsForbidDeniesTheSpecGate(t *testing.T) {
	t.Parallel()
	s := testService(t)
	s.cfg.Policies = append(publicPolicies(t), PolicyFile{Name: "own/forbid.cedar", Text: `@id("own.no-spec")
forbid (
  principal,
  action == Form31::Action::"spec",
  resource
)
when { resource in Form31::Project::"form31" };
`})
	d, err := NewDecider(policy.Schema, policyFiles(s.cfg)...)
	if err != nil {
		t.Fatal(err)
	}
	s.decider = d
	for _, p := range []projections.Projection{
		fixed("spec.valid", &factsv1alpha1.SpecValid{Tree: "tree-1", SpecAdapterVersion: "v", Value: true}),
		fixed("overrides", &factsv1alpha1.Overrides{Plan: "plan-a", Tree: "tree-1"}),
	} {
		s.projections[p.Fact] = p
	}
	usageFact(s)
	write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
	got, data := decideAsKernel(t, s, question{action: "spec", plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: "tree-1"}})
	if got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"own.no-spec"}) {
		t.Errorf("allow %v by %q, want a deny by own.no-spec", got.Allow, data.GetDeterminingPolicies())
	}
}
