// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"slices"
	"testing"

	"connectrpc.com/connect/v2"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/controlplane/projections"
)

// TestTheSpecGateIsDecidedByItsPolicy: with no policy of the wiring, the
// spec gate allows when spec.valid is true or the spec gate is overridden
// for the tree, and denies otherwise, and over a hard cap (decisions 0142
// and 0299).
func TestTheSpecGateIsDecidedByItsPolicy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		valid     bool
		overrides []string
		usage     int64
		allow     bool
		policies  []string
	}{
		{"a valid spec", true, nil, 10, true, []string{"gate.spec"}},
		{"a spec that is not valid", false, nil, 10, false, nil},
		{"a spec that is not valid, overridden", false, []string{"spec"}, 10, true, []string{"gate.spec"}},
		{"a spec that is not valid, another gate overridden", false, []string{"scope"}, 10, false, nil},
		{"a valid spec over the token cap", true, nil, policy.DefaultHardCaps().Tokens + 1, false, []string{"invariant.caps"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := testService(t)
			s.cfg.Policies = publicPolicies(t)
			d, err := NewDecider(policy.Schema, policyFiles(s.cfg)...)
			if err != nil {
				t.Fatal(err)
			}
			s.decider = d
			for _, p := range []projections.Projection{
				fixed("spec.valid", &factsv1alpha1.SpecValid{Tree: "tree-1", SpecAdapterVersion: "v", Value: tt.valid}),
				fixed("overrides", &factsv1alpha1.Overrides{Plan: "plan-a", Tree: "tree-1", Value: tt.overrides}),
				fixed("usage", &factsv1alpha1.Usage{Invocation: "i", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: tt.usage}}),
			} {
				s.projections[p.Fact] = p
			}
			write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
			got, data := decideAsKernel(t, s, question{action: "spec", plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: "tree-1"}})
			if got.Allow != tt.allow || !slices.Equal(data.GetDeterminingPolicies(), tt.policies) {
				t.Errorf("allow %v by %q (reasons %q), want %v by %q", got.Allow, data.GetDeterminingPolicies(), got.Reasons, tt.allow, tt.policies)
			}
		})
	}
}

// publicPolicies returns the policy files of the public set that the
// release bundles, named as the wiring names them.
func publicPolicies(t *testing.T) []PolicyFile {
	t.Helper()
	b, err := policy.Public.ReadFile("public/gates.cedar")
	if err != nil {
		t.Fatal(err)
	}
	return []PolicyFile{{Name: "public/gates.cedar", Text: string(b)}}
}

// gateService returns a service whose decider loads the invariants, the
// core policies and the public set's policies, with the projections of
// facts fixed.
func gateService(t *testing.T, fixedFacts ...projections.Projection) *Service {
	t.Helper()
	s := testService(t)
	s.cfg.Policies = publicPolicies(t)
	d, err := NewDecider(policy.Schema, policyFiles(s.cfg)...)
	if err != nil {
		t.Fatal(err)
	}
	s.decider = d
	for _, p := range fixedFacts {
		s.projections[p.Fact] = p
	}
	return s
}

// TestTheDoorGateIsDecidedByItsPolicy: with no policy of the wiring, the
// door gate allows when narratives.valid is true or the door gate is
// overridden for the tree, and denies otherwise, and over a hard cap
// (decisions 0318 and 0327).
//
// Verifies: PRQ-001
func TestTheDoorGateIsDecidedByItsPolicy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		valid     bool
		overrides []string
		usage     int64
		allow     bool
		policies  []string
	}{
		{"valid narratives", true, nil, 10, true, []string{"gate.door"}},
		{"narratives that are not valid", false, nil, 10, false, nil},
		{"narratives that are not valid, overridden", false, []string{"door"}, 10, true, []string{"gate.door"}},
		{"narratives that are not valid, the spec gate overridden", false, []string{"spec"}, 10, false, nil},
		{"valid narratives over the token cap", true, nil, policy.DefaultHardCaps().Tokens + 1, false, []string{"invariant.caps"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := gateService(t,
				fixed("narratives.valid", &factsv1alpha1.NarrativesValid{Tree: "tree-1", SpecAdapterVersion: "v", Value: tt.valid}),
				fixed("overrides", &factsv1alpha1.Overrides{Plan: "plan-a", Tree: "tree-1", Value: tt.overrides}),
				fixed("usage", &factsv1alpha1.Usage{Invocation: "i", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: tt.usage}}),
			)
			write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
			got, data := decideAsKernel(t, s, question{action: "door", plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: "tree-1"}})
			if got.Allow != tt.allow || !slices.Equal(data.GetDeterminingPolicies(), tt.policies) {
				t.Errorf("allow %v by %q (reasons %q), want %v by %q", got.Allow, data.GetDeterminingPolicies(), got.Reasons, tt.allow, tt.policies)
			}
		})
	}
}

// TestTheRefinementCheckGateIsDecidedByItsPolicy: with no policy of the
// wiring, the refinementCheck gate allows a check that passed the epic, or a
// person's override also when the check gave no fact, and denies otherwise,
// and over a hard cap (decisions 0322 and 0323).
//
// Verifies: NCK-007, NCK-008
func TestTheRefinementCheckGateIsDecidedByItsPolicy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		fact      *factsv1alpha1.RefinementCheck_Verdict
		overrides []string
		usage     int64
		allow     bool
		policies  []string
	}{
		{"a pass", &factsv1alpha1.RefinementCheck_Verdict{Pass: true}, nil, 10, true, []string{"gate.refinementCheck"}},
		{"a send-back that holds", &factsv1alpha1.RefinementCheck_Verdict{SendBack: true}, nil, 10, false, nil},
		{"a verdict that does not hold", &factsv1alpha1.RefinementCheck_Verdict{}, nil, 10, false, nil},
		{"a verdict that does not hold, overridden", &factsv1alpha1.RefinementCheck_Verdict{}, []string{"refinementCheck"}, 10, true, []string{"gate.refinementCheck.override"}},
		{"no fact", nil, nil, 10, false, nil},
		{"no fact, overridden", nil, []string{"refinementCheck"}, 10, true, []string{"gate.refinementCheck.override"}},
		{"no fact, another gate overridden", nil, []string{"planReview"}, 10, false, nil},
		{"a pass over the token cap", &factsv1alpha1.RefinementCheck_Verdict{Pass: true}, nil, policy.DefaultHardCaps().Tokens + 1, false, []string{"invariant.caps"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			fixedFacts := []projections.Projection{
				fixed("overrides", &factsv1alpha1.Overrides{Plan: "plan-a", Tree: "tree-1", Value: tt.overrides}),
				fixed("usage", &factsv1alpha1.Usage{Invocation: "i", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: tt.usage}}),
			}
			if tt.fact != nil {
				tt.fact.Models = []string{"refinement-checker"}
				fixedFacts = append(fixedFacts, fixed("refinement.check", &factsv1alpha1.RefinementCheck{Plan: "plan-a", Invocation: "i", Value: tt.fact}))
			}
			s := gateService(t, fixedFacts...)
			write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
			got, data := decideAsKernel(t, s, question{action: "refinementCheck", plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: "tree-1"}})
			if got.Allow != tt.allow || !slices.Equal(data.GetDeterminingPolicies(), tt.policies) {
				t.Errorf("allow %v by %q (reasons %q), want %v by %q", got.Allow, data.GetDeterminingPolicies(), got.Reasons, tt.allow, tt.policies)
			}
		})
	}
}

// TestSendBackIsAllowedOnlyForASendBackThatHolds: the sendBack action allows
// only a send-back that holds, denies a pass, a verdict that does not hold
// and a missing fact, and reads no usage, so a hard cap does not stop it, as
// it does not stop a cancel (decisions 0164 and 0322).
//
// Verifies: NCK-005, NCK-007
func TestSendBackIsAllowedOnlyForASendBackThatHolds(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		fact     *factsv1alpha1.RefinementCheck_Verdict
		allow    bool
		policies []string
	}{
		{"a send-back that holds", &factsv1alpha1.RefinementCheck_Verdict{SendBack: true}, true, []string{"gate.refinementCheck.sendBack"}},
		{"a pass", &factsv1alpha1.RefinementCheck_Verdict{Pass: true}, false, nil},
		{"a verdict that does not hold", &factsv1alpha1.RefinementCheck_Verdict{}, false, nil},
		{"no fact", nil, false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var fixedFacts []projections.Projection
			if tt.fact != nil {
				tt.fact.Models = []string{"refinement-checker"}
				fixedFacts = append(fixedFacts, fixed("refinement.check", &factsv1alpha1.RefinementCheck{Plan: "plan-a", Invocation: "i", Value: tt.fact}))
			}
			s := gateService(t, fixedFacts...)
			write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
			got, data := decideAsKernel(t, s, question{action: "sendBack", plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: "tree-1"}})
			if got.Allow != tt.allow || !slices.Equal(data.GetDeterminingPolicies(), tt.policies) {
				t.Errorf("allow %v by %q (reasons %q), want %v by %q", got.Allow, data.GetDeterminingPolicies(), got.Reasons, tt.allow, tt.policies)
			}
		})
	}
}

// TestTheConfirmationGateIsDecidedByItsPolicy: with no policy of the
// wiring, the confirmation gate allows the kernel to move a refinement plan
// to refined when a person approved the tree its decisions are keyed to,
// and denies it otherwise (decision 0345).
//
// Verifies: PLN-002, PLN-005
func TestTheConfirmationGateIsDecidedByItsPolicy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		approved []string
		allow    bool
		policies []string
	}{
		{"a person approved", []string{"michael@example.com"}, true, []string{"gate.confirmation"}},
		{"nobody approved", nil, false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := gateService(t, fixed("approved.by", &factsv1alpha1.ApprovedBy{Tree: "tree-1", Value: tt.approved}))
			write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
			got, data := decideAsKernel(t, s, question{action: "confirmation", plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: "tree-1"}})
			if got.Allow != tt.allow || !slices.Equal(data.GetDeterminingPolicies(), tt.policies) {
				t.Errorf("allow %v by %q (reasons %q), want %v by %q", got.Allow, data.GetDeterminingPolicies(), got.Reasons, tt.allow, tt.policies)
			}
		})
	}
}

// reviewFacts returns fixed projections of plan.review and plan.changes for
// the plan review invocation i of plan-a.
func reviewFacts(pass, fail int64, disagreed, decisions []string) []projections.Projection {
	return []projections.Projection{
		fixed("plan.review", &factsv1alpha1.PlanReview{Plan: "plan-a", Tree: "tree-1", Value: &factsv1alpha1.PlanReview_Counts{
			Pass: pass, Fail: fail, Models: []string{"plan-reviewer"},
		}}),
		fixed("plan.changes", &factsv1alpha1.PlanChanges{Plan: "plan-a", Invocation: "i", Value: &factsv1alpha1.PlanChanges_Changes{
			Disagreed: disagreed, Decisions: decisions, Models: []string{"plan-reviewer"},
		}}),
	}
}

// TestThePlanReviewGateIsDecidedByItsPolicy: with no policy of the wiring,
// the planReview gate allows a passing review with none failing that agrees
// with every listed change when no change is to a recorded decision, or a
// person's override, and denies otherwise (decisions 0326 and 0333).
//
// Verifies: PRQ-003, PRQ-004, PRQ-005
func TestThePlanReviewGateIsDecidedByItsPolicy(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name                 string
		pass, fail           int64
		disagreed, decisions []string
		overrides            []string
		allow                bool
		policies             []string
	}{
		{"a passing review that agrees with every change", 1, 0, nil, nil, nil, true, []string{"gate.planReview"}},
		{"a passing review that does not agree with a change", 1, 0, []string{"c1"}, nil, nil, false, []string{"gate.planReview.changes"}},
		{"a passing review that agrees with a change to a recorded decision", 1, 0, nil, []string{"0277"}, nil, false, []string{"gate.planReview.changes"}},
		{"a failing review", 0, 1, nil, nil, nil, false, nil},
		{"a review with no verdict", 0, 0, nil, nil, nil, false, nil},
		{"a disagreement that a person overrode", 1, 0, []string{"c1"}, []string{"0277"}, []string{"planReview"}, true, []string{"gate.planReview.override"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := gateService(t, append(reviewFacts(tt.pass, tt.fail, tt.disagreed, tt.decisions),
				fixed("overrides", &factsv1alpha1.Overrides{Plan: "plan-a", Tree: "tree-1", Value: tt.overrides}),
				fixed("usage", &factsv1alpha1.Usage{Invocation: "i", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: 10}}),
			)...)
			write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
			got, data := decideAsKernel(t, s, question{action: "planReview", plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: "tree-1"}})
			if got.Allow != tt.allow || !slices.Equal(data.GetDeterminingPolicies(), tt.policies) {
				t.Errorf("allow %v by %q (reasons %q), want %v by %q", got.Allow, data.GetDeterminingPolicies(), got.Reasons, tt.allow, tt.policies)
			}
		})
	}
}

// TestAWarnedPlanReviewStillLeavesItsChangesToAPerson: with the public set's
// policies, the response warn for planReview and a warnings cap of 10, a review
// that disagrees with a listed change, or a plan that lists a change to a
// recorded decision, is denied by gate.planReview.changes with no warning and
// the retry is denied, unless a person overrode the gate; a review that fails a
// plan with no such change passes by gate.warn with a warning; and the enforced
// gate is denied as before, by the same policy (plan-requirements PRQ-007).
// Where the retry is denied, a disagreement then goes to arbitration, and a
// change to a recorded decision waits for a person (arbitration ARB-001 and
// ARB-013).
//
// Verifies: PRQ-004, PRQ-007
func TestAWarnedPlanReviewStillLeavesItsChangesToAPerson(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name                 string
		response             string
		pass, fail           int64
		disagreed, decisions []string
		overrides            []string
		allow                bool
		policies             []string
		warnings             int
		retryDenied          bool
	}{
		{"a warned review that disagrees with a change", "warn", 1, 0, []string{"c1"}, nil, nil,
			false, []string{"gate.planReview.changes"}, 0, true},
		{"a warned review of a change to a recorded decision", "warn", 1, 0, nil, []string{"0277"}, nil,
			false, []string{"gate.planReview.changes"}, 0, true},
		{"a person overrode the gate", "warn", 1, 0, []string{"c1"}, nil, []string{"planReview"},
			true, []string{"gate.planReview.override", "gate.warn"}, 0, false},
		{"a warned review that fails a plan with no such change", "warn", 0, 1, nil, nil, nil,
			true, []string{"gate.warn"}, 1, false},
		{"an enforced gate", "enforce", 1, 0, []string{"c1"}, nil, nil,
			false, []string{"gate.planReview.changes"}, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := warnedReviewService(t, tt.response, tt.overrides, reviewFacts(tt.pass, tt.fail, tt.disagreed, tt.decisions))
			got, data := decideAndAppend(t, s, question{action: "planReview", plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: "tree-1"}})
			if got.Allow != tt.allow || !slices.Equal(data.GetDeterminingPolicies(), tt.policies) {
				t.Errorf("allow %v by %q (reasons %q), want %v by %q", got.Allow, data.GetDeterminingPolicies(), got.Reasons, tt.allow, tt.policies)
			}
			expectPlanReviewWarnings(t, s, tt.warnings)
			if tt.retryDenied {
				expectNoRetry(t, s, len(tt.decisions) == 0)
			}
		})
	}
}

// expectNoRetry fails the test unless the retry of the plan review of plan-a is
// denied, and arbitrate is then allowed when argue is true and denied when it
// is false.
func expectNoRetry(t *testing.T, s *Service, argue bool) {
	t.Helper()
	keys := projections.Keys{Invocation: "i", HeadTree: "tree-1"}
	retried, _ := decideAndAppend(t, s, question{action: "retry", plan: "plan-a", keys: keys})
	if retried.Allow {
		t.Errorf("the retry is allowed by %q, want it denied so that the plan goes on to arbitration", retried.DeterminingPolicies)
	}
	argued, _ := decideAndAppend(t, s, question{action: "arbitrate", plan: "plan-a", keys: keys})
	if argued.Allow != argue {
		t.Errorf("arbitrate: allow %v by %q (reasons %q), want %v", argued.Allow, argued.DeterminingPolicies, argued.Reasons, argue)
	}
}

// expectPlanReviewWarnings fails the test unless the log of s holds n warnings,
// each for the planReview gate.
func expectPlanReviewWarnings(t *testing.T, s *Service, n int) {
	t.Helper()
	warnings, ids := warningsIn(t, s)
	if len(ids) != n {
		t.Errorf("the log has %d warnings, want %d", len(ids), n)
	}
	for _, w := range warnings {
		if w.GetGate() != "planReview" {
			t.Errorf("the warning is for the gate %q, want planReview", w.GetGate())
		}
	}
}

// warnedReviewService returns a service with the public set's policies, the
// facts of a plan review, the overrides given and a usage far under the caps,
// whose profile gives planReview 3 attempts, the response given and a warnings
// cap of 10, with plan-a added and in its plan review state.
func warnedReviewService(t *testing.T, response string, overrides []string, review []projections.Projection) *Service {
	t.Helper()
	s := gateService(t, append(review,
		fixed("overrides", &factsv1alpha1.Overrides{Plan: "plan-a", Tree: "tree-1", Value: overrides}),
		fixed("usage", &factsv1alpha1.Usage{Invocation: "i", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: 10}}),
	)...)
	s.cfg.Settings.MaxAttempts = map[string]int64{"planReview": 3}
	s.cfg.Settings.WarningsCap = 10
	s.cfg.Settings.Responses = map[string]string{"planReview": response}
	write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"},
		&eventsv1alpha1.TransitionFired{Plan: "plan-a", FromState: "planning", ToState: "plan-review", Trigger: "t", Gate: "planReview"})
	return s
}

// TestARetryAfterPlanReviewIsForbiddenUnlessTheReviewFailed: a plan whose
// plan review failed it goes back to planning, while a review that did not
// fail it, or a change to a recorded decision, sends it to a person, and a
// retry with no plan review is not affected (decisions 0326 and 0333).
//
// Verifies: PRQ-003, PRQ-004, PRQ-005
func TestARetryAfterPlanReviewIsForbiddenUnlessTheReviewFailed(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name                 string
		review               bool
		pass, fail           int64
		disagreed, decisions []string
		allow                bool
		policies             []string
	}{
		{"a failing review", true, 0, 1, []string{"c1"}, nil, true, []string{"core.workflow-actions"}},
		{"a passing review that does not agree with a change", true, 1, 0, []string{"c1"}, nil, false, []string{"gate.planReview.retry"}},
		{"a review with no verdict", true, 0, 0, nil, nil, false, []string{"gate.planReview.retry"}},
		{"a failing review with a change to a recorded decision", true, 0, 1, nil, []string{"0277"}, false, []string{"gate.planReview.retry-decision"}},
		{"no plan review", false, 0, 0, nil, nil, true, []string{"core.workflow-actions"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var review []projections.Projection
			if tt.review {
				review = reviewFacts(tt.pass, tt.fail, tt.disagreed, tt.decisions)
			}
			s := gateService(t, review...)
			s.cfg.Settings.MaxAttempts = map[string]int64{"planReview": 3}
			usageFact(s)
			write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"},
				&eventsv1alpha1.TransitionFired{Plan: "plan-a", FromState: "planning", ToState: "plan-review", Trigger: "t", Gate: "planReview"})
			got, data := decideAsKernel(t, s, question{action: "retry", plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: "tree-1"}})
			if got.Allow != tt.allow || !slices.Equal(data.GetDeterminingPolicies(), tt.policies) {
				t.Errorf("allow %v by %q (reasons %q), want %v by %q", got.Allow, data.GetDeterminingPolicies(), got.Reasons, tt.allow, tt.policies)
			}
		})
	}
}

// TestAPersonsApprovalIsPermittedByTheCorePolicies: with no policy of the
// wiring, a person's approval is appended, permitted by core.person-approve,
// and the kernel's is refused by invariant.people-decide (decision 0345).
//
// Verifies: PLN-002
func TestAPersonsApprovalIsPermittedByTheCorePolicies(t *testing.T) {
	t.Parallel()
	approval := func() *cloudeventsv1.CloudEvent {
		e, err := events.New(&eventsv1alpha1.ApprovalRecorded{
			Person: "michael@example.com", Tree: "tree-1", Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED,
		}, events.Attributes{ID: newID(), Source: "/person/michael@example.com", Subject: "plan-a", Tenant: embeddedlog.Tenant})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	s := gateService(t)
	write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
	person := principal{caller: CallerPerson, id: "michael@example.com"}
	if _, err := s.appendAs(t.Context(), person, []*cloudeventsv1.CloudEvent{approval()}, nil); err != nil {
		t.Fatalf("a person's approval: %v", err)
	}
	found, _, err := s.log.Read(embeddedlog.Filter{Types: []string{events.TypeDecisionMade}})
	if err != nil {
		t.Fatal(err)
	}
	var data eventsv1alpha1.DecisionMade
	if len(found) != 1 || found[0].Event.GetProtoData().UnmarshalTo(&data) != nil ||
		!slices.Equal(data.GetDeterminingPolicies(), []string{"core.person-approve"}) {
		t.Fatalf("the log holds %d decisions, the first by %q, want one by core.person-approve", len(found), data.GetDeterminingPolicies())
	}
	kernel := principal{caller: CallerKernel, id: "kernel"}
	if _, err := s.appendAs(t.Context(), kernel, []*cloudeventsv1.CloudEvent{approval()}, nil); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("the kernel's approval: %v, want permission denied", err)
	}
}
