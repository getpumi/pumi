// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/controlplane/projections"
)

// specService returns a service with the public set's policies, whose spec
// adapter reports the spec of plan-a's tree tree-1 valid or not, with the
// overrides given, the usage tokens given, and plan-a added. The profile
// gives the spec gate the response and the approval requirement given,
// and a warnings cap of 2.
func specService(t *testing.T, valid bool, response string, approval bool, overrides []string, tokens int64) *Service {
	t.Helper()
	s := gateService(t,
		fixed("spec.valid", &factsv1alpha1.SpecValid{Tree: "tree-1", SpecAdapterVersion: "v", Value: valid}),
		fixed("overrides", &factsv1alpha1.Overrides{Plan: "plan-a", Tree: "tree-1", Value: overrides}),
		fixed("usage", &factsv1alpha1.Usage{Invocation: "i", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: tokens}}),
	)
	s.cfg.Settings.MaxAttempts = map[string]int64{"spec": 2}
	s.cfg.Settings.WarningsCap = 2
	s.cfg.Settings.Responses = map[string]string{"spec": response}
	s.cfg.Settings.ApprovalRequired = map[string]bool{"spec": approval}
	write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
	return s
}

// specQuestion is the kernel's question of the spec gate for plan-a's tree
// tree-1.
var specQuestion = question{action: "spec", plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: "tree-1"}}

// decideAndAppend decides q as the kernel and appends the decision as the
// Decide handler does, and returns the decision and its decision.made.
func decideAndAppend(t *testing.T, s *Service, q question) (Decision, *eventsv1alpha1.DecisionMade) {
	t.Helper()
	d, _, err := s.decideAndAppend(t.Context(), principal{caller: CallerKernel, id: "kernel"}, q)
	if err != nil {
		t.Fatal(err)
	}
	var data eventsv1alpha1.DecisionMade
	if err := d.event.GetProtoData().UnmarshalTo(&data); err != nil {
		t.Fatal(err)
	}
	return d.decision, &data
}

// warningsIn returns the warning.raised events of the log with their ids.
func warningsIn(t *testing.T, s *Service) (map[string]*eventsv1alpha1.WarningRaised, []string) {
	t.Helper()
	found, _, err := s.log.Read(embeddedlog.Filter{Types: []string{events.TypeWarningRaised}})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*eventsv1alpha1.WarningRaised{}
	ids := []string{}
	for _, e := range found {
		var w eventsv1alpha1.WarningRaised
		if err := e.Event.GetProtoData().UnmarshalTo(&w); err != nil {
			t.Fatal(err)
		}
		out[e.Event.GetId()] = &w
		ids = append(ids, e.Event.GetId())
	}
	return out, ids
}

// decisionID returns the id of the last decision.made of the log.
func decisionID(t *testing.T, s *Service) string {
	t.Helper()
	found, _, err := s.log.Read(embeddedlog.Filter{Types: []string{events.TypeDecisionMade}})
	if err != nil || len(found) == 0 {
		t.Fatalf("the log has no decision.made: %v", err)
	}
	return found[len(found)-1].Event.GetId()
}

// TestAWarnedGateLetsTheWorkGoOn: a warned spec gate passes a spec that is
// not valid while no warning is open, and the control plane appends a
// warning.raised with the decision that names the gate, the plan, the tree,
// the project and the decision.
//
// Verifies: WRN-002
func TestAWarnedGateLetsTheWorkGoOn(t *testing.T) {
	t.Parallel()
	s := specService(t, false, "warn", false, nil, 10)
	got, data := decideAndAppend(t, s, specQuestion)
	if !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.warn"}) {
		t.Fatalf("allow %v by %q (reasons %q), want an allow by gate.warn", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
	warnings, ids := warningsIn(t, s)
	if len(ids) != 1 {
		t.Fatalf("the log has %d warnings, want 1", len(ids))
	}
	w := warnings[ids[0]]
	if w.GetGate() != "spec" || w.GetPlan() != "plan-a" || w.GetTree() != "tree-1" || w.GetProject() != "form31" ||
		w.GetDecision() != decisionID(t, s) || w.GetMessage() == "" {
		t.Errorf("the warning is %v, want the spec gate, plan-a, tree-1, the project form31, the decision and a message", w)
	}
	// The message says what the gate warns about: the gate's own fact that
	// its policy did not pass, and not the facts every gate reads.
	if !strings.Contains(w.GetMessage(), `spec.valid {"tree":"tree-1","specAdapterVersion":"v","value":false}`) ||
		strings.Contains(w.GetMessage(), "usage") || strings.Contains(w.GetMessage(), "overrides") {
		t.Errorf("the warning's message is %q, want it to name the fact spec.valid with its value, and no fact that every gate reads", w.GetMessage())
	}
	if !strings.Contains(w.GetMessage(), "the gate spec did not pass the tree tree-1") {
		t.Errorf("the warning's message is %q, want it to say that the gate did not pass the tree", w.GetMessage())
	}
}

// TestOnlyAWarnedGateThatTheCheckFailsRecordsAWarning: a warned gate that
// its own policy passes, or that a person overrode, records no warning; an
// enforced gate that fails denies with none; and the hard caps still deny a
// warned gate.
//
// Verifies: WRN-009
func TestOnlyAWarnedGateThatTheCheckFailsRecordsAWarning(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name      string
		valid     bool
		response  string
		overrides []string
		tokens    int64
		allow     bool
		by        []string
	}{
		{"a warned check that passes", true, "warn", nil, 10, true, []string{"gate.spec", "gate.warn"}},
		{"a warned check that a person overrode", false, "warn", []string{"spec"}, 10, true, []string{"gate.spec", "gate.warn"}},
		{"an enforced check that fails", false, "enforce", nil, 10, false, nil},
		{"a warned check over a hard cap", false, "warn", nil, 6_000_000, false, []string{"invariant.caps"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := specService(t, tt.valid, tt.response, false, tt.overrides, tt.tokens)
			got, data := decideAndAppend(t, s, specQuestion)
			if got.Allow != tt.allow || !slices.Equal(data.GetDeterminingPolicies(), tt.by) {
				t.Errorf("allow %v by %q, want %v by %q", got.Allow, data.GetDeterminingPolicies(), tt.allow, tt.by)
			}
			if _, ids := warningsIn(t, s); len(ids) != 0 {
				t.Errorf("the log has %d warnings, want none", len(ids))
			}
		})
	}
}

// raise appends a warning of the spec gate for plan-b and returns its id.
func raise(t *testing.T, s *Service) string {
	t.Helper()
	e, err := events.New(&eventsv1alpha1.WarningRaised{Gate: "spec", Tree: "tree-b", Message: "m", Project: "form31", Plan: "plan-b"},
		events.Attributes{ID: newID(), Source: source, Subject: "plan-b", Tenant: embeddedlog.Tenant})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.log.Append([]*cloudeventsv1.CloudEvent{e}, nil); err != nil {
		t.Fatal(err)
	}
	return e.GetId()
}

// TestTooManyOpenWarningsStopTheWorkAgain: with the warnings cap of 2
// reached, a warned spec gate denies a spec that is not valid and records
// no warning, and the retry is allowed as for an enforced gate; once a
// person reviews one warning, the gate passes with a new warning.
//
// Verifies: WRN-003
func TestTooManyOpenWarningsStopTheWorkAgain(t *testing.T) {
	t.Parallel()
	s := specService(t, false, "warn", false, nil, 10)
	first := raise(t, s)
	raise(t, s)
	got, data := decideAndAppend(t, s, specQuestion)
	if got.Allow || len(data.GetDeterminingPolicies()) != 0 {
		t.Errorf("at the cap: allow %v by %q, want a deny that no policy determines", got.Allow, data.GetDeterminingPolicies())
	}
	if _, ids := warningsIn(t, s); len(ids) != 2 {
		t.Errorf("at the cap the log has %d warnings, want 2", len(ids))
	}
	write(t, s, "plan-a", &eventsv1alpha1.TransitionFired{Plan: "plan-a", FromState: "planning", ToState: "spec", Trigger: "t", Gate: "spec"})
	if got, _ := decideAsKernel(t, s, question{action: "retry", plan: "plan-a", keys: specQuestion.keys}); !got.Allow {
		t.Errorf("the retry at the cap is denied: %q", got.Reasons)
	}
	write(t, s, "plan-a", &eventsv1alpha1.WarningReviewed{Warning: first, Person: "michael"})
	if got, _ := decideAndAppend(t, s, specQuestion); !got.Allow {
		t.Errorf("after a review the warned gate denies: %q", got.Reasons)
	}
	if _, ids := warningsIn(t, s); len(ids) != 3 {
		t.Errorf("after a review the log has %d warnings, want 3", len(ids))
	}
}

// TestTwoDecisionsAtTheEdgeOfTheCapDecideAgain: when another warning is
// appended after the control plane decided a warned gate with one place
// left under the cap and before it appended, it decides again at the new
// head, denies, and the open warnings never exceed the cap.
//
// Verifies: WRN-003
func TestTwoDecisionsAtTheEdgeOfTheCapDecideAgain(t *testing.T) {
	t.Parallel()
	s := specService(t, false, "warn", false, nil, 10)
	raise(t, s)
	decisions := 0
	s.trace = func(step string) {
		if step != "decided" {
			return
		}
		decisions++
		if decisions == 1 {
			raise(t, s)
		}
	}
	got, _ := decideAndAppend(t, s, specQuestion)
	if decisions != 2 {
		t.Errorf("the control plane decided %d times, want 2", decisions)
	}
	if got.Allow {
		t.Error("the gate passed although the other warning took the last place under the cap")
	}
	if _, ids := warningsIn(t, s); len(ids) != 2 {
		t.Errorf("the log has %d warnings, want 2, the cap", len(ids))
	}
}

// TestADecisionRecordsItsActionAndPlan: the decision.made of a gate and of a
// workflow action names the action and the plan.
//
// Verifies: WRN-011
func TestADecisionRecordsItsActionAndPlan(t *testing.T) {
	t.Parallel()
	s := specService(t, true, "enforce", false, nil, 10)
	for _, action := range []string{"spec", "escalate"} {
		q := specQuestion
		q.action = action
		if _, data := decideAndAppend(t, s, q); data.GetAction() != action || data.GetPlan() != "plan-a" {
			t.Errorf("the decision.made names the action %q and the plan %q, want %q and plan-a", data.GetAction(), data.GetPlan(), action)
		}
	}
}

// approve appends michael's approval of tree.
func approve(t *testing.T, s *Service, tree string) {
	t.Helper()
	write(t, s, "plan-a", &eventsv1alpha1.ApprovalRecorded{Person: "michael", Tree: tree, Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED})
}

// TestAGateThatRequiresApprovalWaitsForOne: a spec gate that requires a
// person's approval denies a valid spec nobody approved with gate.approval,
// also when it is warned and records no warning then; its retry is denied
// while the tree has no approval; a person's override passes it in place of
// an approval; and an approval of the tree lets its own policy pass it.
//
// Verifies: WRN-006, WRN-013
func TestAGateThatRequiresApprovalWaitsForOne(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name      string
		valid     bool
		response  string
		overrides []string
		approved  bool
		allow     bool
		by        []string
	}{
		{"a valid spec nobody approved", true, "enforce", nil, false, false, []string{"gate.approval"}},
		{"a warned spec that is not valid", false, "warn", nil, false, false, []string{"gate.approval"}},
		{"an override in place of an approval", false, "enforce", []string{"spec"}, false, true, []string{"gate.spec"}},
		{"a valid spec a person approved", true, "enforce", nil, true, true, []string{"gate.spec"}},
		{"an approved spec that is not valid", false, "enforce", nil, true, false, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := specService(t, tt.valid, tt.response, true, tt.overrides, 10)
			if tt.approved {
				approve(t, s, "tree-1")
			}
			got, data := decideAndAppend(t, s, specQuestion)
			if got.Allow != tt.allow || !slices.Equal(data.GetDeterminingPolicies(), tt.by) {
				t.Errorf("allow %v by %q, want %v by %q", got.Allow, data.GetDeterminingPolicies(), tt.allow, tt.by)
			}
			if _, ids := warningsIn(t, s); len(ids) != 0 {
				t.Errorf("the log has %d warnings, want none", len(ids))
			}
		})
	}
}

// TestARetryWaitsForTheApprovalOfTheTree: the retry of a gate that requires
// approval is denied by gate.approval.retry while nobody approved the tree,
// and allowed once a person approved it; an approval of another tree does
// not count.
//
// Verifies: WRN-006, WRN-013
func TestARetryWaitsForTheApprovalOfTheTree(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name     string
		approved string
		allow    bool
		by       []string
	}{
		{"no approval", "", false, []string{"gate.approval.retry"}},
		{"an approval of another tree", "tree-0", false, []string{"gate.approval.retry"}},
		{"an approval of the tree", "tree-1", true, []string{"core.workflow-actions"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := specService(t, true, "enforce", true, nil, 10)
			if tt.approved != "" {
				approve(t, s, tt.approved)
			}
			write(t, s, "plan-a", &eventsv1alpha1.TransitionFired{Plan: "plan-a", FromState: "planning", ToState: "spec", Trigger: "t", Gate: "spec"})
			got, data := decideAsKernel(t, s, question{action: "retry", plan: "plan-a", keys: specQuestion.keys})
			if got.Allow != tt.allow || !slices.Equal(data.GetDeterminingPolicies(), tt.by) {
				t.Errorf("allow %v by %q (reasons %q), want %v by %q", got.Allow, data.GetDeterminingPolicies(), got.Reasons, tt.allow, tt.by)
			}
		})
	}
}

// failingFacts are, for each settable gate that has no override permit of
// its own, its own facts as a check that fails would give them for plan-a's
// tree tree-1 and head commit commit-1.
var failingFacts = map[string]projections.Projection{
	"ambiguity": fixed("ambiguity.opinions", &factsv1alpha1.AmbiguityOpinions{Plan: "plan-a", Invocation: "i", Value: &factsv1alpha1.AmbiguityOpinions_Opinions{
		Questions: 1, Disagreed: []string{"q"}, Models: []string{"m"},
	}}),
	"budgets":       fixed("budgets.breached", &factsv1alpha1.BudgetsBreached{Tree: "tree-1", MetricsAdapterVersion: "v", Value: []string{"size"}}),
	"conformance":   fixed("conformance.audit", &factsv1alpha1.ConformanceAudit{Plan: "plan-a", Tree: "tree-1", Value: &factsv1alpha1.ConformanceAudit_Counts{Fail: 1}}),
	"dco":           fixed("dco.signed", &factsv1alpha1.DcoSigned{HeadCommit: "commit-1", Value: false}),
	"outsideChecks": fixed("outside.checks", &factsv1alpha1.OutsideChecks{HeadCommit: "commit-1"}),
	"scope":         fixed("paths.outside", &factsv1alpha1.PathsOutside{Plan: "plan-a", HeadTree: "tree-1", Value: []string{"x"}}),
	"mergeApproval": fixed("overrides", &factsv1alpha1.Overrides{}),
	"door":          fixed("narratives.valid", &factsv1alpha1.NarrativesValid{Tree: "tree-1", SpecAdapterVersion: "v", Value: false}),
	"spec":          fixed("spec.valid", &factsv1alpha1.SpecValid{Tree: "tree-1", SpecAdapterVersion: "v", Value: false}),
	"planReview":    fixed("plan.review", &factsv1alpha1.PlanReview{Plan: "plan-a", Tree: "tree-1", Value: &factsv1alpha1.PlanReview_Counts{Fail: 1, Models: []string{"m"}}}),
	// refinementCheck is optional: with no check, its own policy does not
	// pass the plan.
	"refinementCheck": {},
}

// otherFacts are the facts beside its own that a gate reads and that no
// projection of the log gives in these tests.
var otherFacts = []projections.Projection{
	fixed("usage", &factsv1alpha1.Usage{Invocation: "i", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: 10}}),
	fixed("plan.changes", &factsv1alpha1.PlanChanges{Plan: "plan-a", Invocation: "i", Value: &factsv1alpha1.PlanChanges_Changes{}}),
}

// failingGate returns a service whose gate's own check fails for plan-a's
// tree tree-1 and head commit commit-1, with plan-a added and the events
// given, whose profile gives the gate the response and the approval
// requirement given, a warnings cap of 5 and 2 attempts.
func failingGate(t *testing.T, gate, response string, approval bool, data ...proto.Message) *Service {
	t.Helper()
	s := gateService(t, otherFacts...)
	if f := failingFacts[gate]; f.Fact != "" && f.Fact != "overrides" {
		s.projections[f.Fact] = f
	}
	s.cfg.Settings.MaxAttempts = map[string]int64{gate: 2}
	// The level checks the metric that the budgets gate's fact says is over,
	// so that the budgets gate's own check fails (metrics MTR-008).
	s.cfg.Settings.MetricThresholds = map[string]int64{"size": 1}
	// The level requires the outside check ci, which no result passed, so that
	// the outside checks gate's own check fails (merge gates MRG-008).
	s.cfg.Settings.OutsideChecksEnforced = []string{"ci"}
	s.cfg.Settings.WarningsCap = 5
	s.cfg.Settings.Responses = map[string]string{gate: response}
	s.cfg.Settings.ApprovalRequired = map[string]bool{gate: approval}
	write(t, s, "plan-a", append([]proto.Message{&eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}}, data...)...)
	return s
}

// gateQuestion is the kernel's question of gate for plan-a's tree tree-1.
func gateQuestion(gate string) question {
	return question{action: gate, plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: "tree-1", HeadCommit: "commit-1"}}
}

// TestEverySettableGateWarnsAndWaitsForApproval: for every settable gate
// whose own check fails, the response warn passes it with gate.warn and a
// warning, an approval requirement denies it with gate.approval, and with
// the approval required a person's override of the gate passes it, while
// an override of another gate does not.
//
// Verifies: WRN-002, WRN-005, WRN-006
func TestEverySettableGateWarnsAndWaitsForApproval(t *testing.T) {
	t.Parallel()
	for _, gate := range policy.SettableGates() {
		t.Run(gate, func(t *testing.T) {
			t.Parallel()
			checkWarned(t, gate)
			checkWaitsForApproval(t, gate)
			other := "scope"
			if gate == other {
				other = "budgets"
			}
			checkOverriddenWithApproval(t, gate, gate, true)
			checkOverriddenWithApproval(t, gate, other, false)
		})
	}
}

// checkWarned checks that the warned gate, whose own check fails, passes
// with gate.warn and one warning.
func checkWarned(t *testing.T, gate string) {
	t.Helper()
	s := failingGate(t, gate, Warn, false)
	if got, data := decideAndAppend(t, s, gateQuestion(gate)); !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.warn"}) {
		t.Errorf("warned: allow %v by %q (reasons %q), want an allow by gate.warn", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
	if _, ids := warningsIn(t, s); len(ids) != 1 {
		t.Errorf("warned: the log has %d warnings, want 1", len(ids))
	}
}

// checkWaitsForApproval checks that the gate, whose own check fails and
// which requires approval, is denied by gate.approval.
func checkWaitsForApproval(t *testing.T, gate string) {
	t.Helper()
	s := failingGate(t, gate, Enforce, true)
	if got, data := decideAndAppend(t, s, gateQuestion(gate)); got.Allow || !slices.Contains(data.GetDeterminingPolicies(), "gate.approval") {
		t.Errorf("approval required: allow %v by %q, want a deny by gate.approval", got.Allow, data.GetDeterminingPolicies())
	}
}

// checkOverriddenWithApproval checks that the gate, whose own check fails
// and which requires approval, passes when a person overrode it and not
// when a person overrode only another gate.
func checkOverriddenWithApproval(t *testing.T, gate, overridden string, allow bool) {
	t.Helper()
	s := failingGate(t, gate, Enforce, true,
		&eventsv1alpha1.OverrideRecorded{Person: "michael", Decision: "d", Gate: overridden, Tree: "tree-1", Reason: "r", Plan: "plan-a"})
	if got, data := decideAndAppend(t, s, gateQuestion(gate)); got.Allow != allow {
		t.Errorf("approval required, %s overridden: allow %v by %q (reasons %q), want %v", overridden, got.Allow, data.GetDeterminingPolicies(), got.Reasons, allow)
	}
}

// TestACancelledDecisionAppendsNothing: a decision whose request is
// cancelled fails with CodeCanceled and appends nothing.
//
// Verifies: WRN-003
func TestACancelledDecisionAppendsNothing(t *testing.T) {
	t.Parallel()
	s := specService(t, false, "warn", false, nil, 10)
	before, _ := s.log.Snapshot()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _, err := s.decideAndAppend(ctx, principal{caller: CallerKernel, id: "kernel"}, specQuestion)
	var ce *connect.Error
	if !errors.As(err, &ce) || ce.Code() != connect.CodeCanceled {
		t.Errorf("the cancelled decision returned %v, want CodeCanceled", err)
	}
	if after, _ := s.log.Snapshot(); after != before {
		t.Errorf("the cancelled decision moved the head from %d to %d", before, after)
	}
}

// TestAnOverridePassesEverySettableGate: a person's override of a settable
// gate for the tree passes it although its own check failed, and it does
// not pass another tree of the plan.
//
// Verifies: WRN-005
func TestAnOverridePassesEverySettableGate(t *testing.T) {
	t.Parallel()
	for _, gate := range []string{"ambiguity", "budgets", "conformance", "dco", "mergeApproval", "outsideChecks", "scope"} {
		t.Run(gate, func(t *testing.T) {
			t.Parallel()
			checkOverride(t, gate, "tree-1", true)
			checkOverride(t, gate, "tree-2", false)
		})
	}
}

// checkOverride decides the gate for plan-a's tree, with its own check
// failed and a person's override of the gate for tree-1, and checks that
// it is allowed by gate.override when allow is true, and denied otherwise.
func checkOverride(t *testing.T, gate, tree string, allow bool) {
	t.Helper()
	s := gateService(t, fixed("usage", &factsv1alpha1.Usage{Invocation: "i", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: 10}}))
	if f := failingFacts[gate]; f.Fact != "overrides" {
		s.projections[f.Fact] = f
	}
	s.cfg.Settings.MaxAttempts = map[string]int64{gate: 2}
	s.cfg.Settings.MetricThresholds = map[string]int64{"size": 1}
	s.cfg.Settings.OutsideChecksEnforced = []string{"ci"}
	write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"},
		&eventsv1alpha1.OverrideRecorded{Person: "michael", Decision: "d", Gate: gate, Tree: "tree-1", Reason: "r", Plan: "plan-a"})
	q := question{action: gate, plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: tree, HeadCommit: "commit-1"}}
	got, data := decideAsKernel(t, s, q)
	if got.Allow != allow {
		t.Errorf("%s: allow %v by %q (reasons %q), want %v", tree, got.Allow, data.GetDeterminingPolicies(), got.Reasons, allow)
	}
	if allow && !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.override"}) {
		t.Errorf("%s: allowed by %q, want gate.override", tree, data.GetDeterminingPolicies())
	}
}
