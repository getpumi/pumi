// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"maps"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/controlplane/projections"
)

// withShadow gives s the shadow settings that change returns for a copy of the
// settings of the profile in use, and returns s.
func withShadow(t *testing.T, s *Service, change func(*Settings)) *Service {
	t.Helper()
	shadow := s.cfg.Settings
	shadow.MaxAttempts = maps.Clone(s.cfg.Settings.MaxAttempts)
	shadow.Reviewers = maps.Clone(s.cfg.Settings.Reviewers)
	shadow.Responses = maps.Clone(s.cfg.Settings.Responses)
	shadow.ApprovalRequired = maps.Clone(s.cfg.Settings.ApprovalRequired)
	shadow.MetricThresholds = maps.Clone(s.cfg.Settings.MetricThresholds)
	change(&shadow)
	s.cfg.Shadow = &shadow
	return s
}

// logTail returns the last n events of the log with their data, as decision.made
// where they are one.
func logTail(t *testing.T, s *Service, n int) []*cloudeventsv1.CloudEvent {
	t.Helper()
	found, _, err := s.log.Read(embeddedlog.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) < n {
		t.Fatalf("the log has %d events, want at least %d", len(found), n)
	}
	out := []*cloudeventsv1.CloudEvent{}
	for _, e := range found[len(found)-n:] {
		out = append(out, e.Event)
	}
	return out
}

// shadowDecisions returns the decision.made events of the log with MODE_SHADOW,
// with their data.
func shadowDecisions(t *testing.T, s *Service) ([]*cloudeventsv1.CloudEvent, []*eventsv1alpha1.DecisionMade) {
	t.Helper()
	found, _, err := s.log.Read(embeddedlog.Filter{Types: []string{events.TypeDecisionMade}})
	if err != nil {
		t.Fatal(err)
	}
	var evs []*cloudeventsv1.CloudEvent
	var data []*eventsv1alpha1.DecisionMade
	for _, e := range found {
		var d eventsv1alpha1.DecisionMade
		if err := e.Event.GetProtoData().UnmarshalTo(&d); err != nil {
			t.Fatal(err)
		}
		if d.GetMode() == eventsv1alpha1.DecisionMade_MODE_SHADOW {
			evs, data = append(evs, e.Event), append(data, &d)
		}
	}
	return evs, data
}

// onlyShadow returns the one shadow decision of the log.
func onlyShadow(t *testing.T, s *Service) *eventsv1alpha1.DecisionMade {
	t.Helper()
	_, data := shadowDecisions(t, s)
	if len(data) != 1 {
		t.Fatalf("the log has %d shadow decisions, want 1", len(data))
	}
	return data[0]
}

// Verifies: SHD-002
func TestAGateDecisionIsFollowedByAShadowDecisionAfterItsWarning(t *testing.T) {
	t.Parallel()
	s := withShadow(t, scopeService(t, "warn", false, outsideCheck(t, "Makefile")...), func(shadow *Settings) {
		shadow.Responses = map[string]string{"scope": "enforce"}
	})
	got, data := decideScope(t, s)
	if !got.Allow || data.GetMode() != eventsv1alpha1.DecisionMade_MODE_ENFORCED {
		t.Fatalf("the enforced decision allow %v mode %v, want an enforced allow with a warning", got.Allow, data.GetMode())
	}
	tail := logTail(t, s, 3)
	types := []string{tail[0].GetType(), tail[1].GetType(), tail[2].GetType()}
	if !slices.Equal(types, []string{events.TypeDecisionMade, events.TypeWarningRaised, events.TypeDecisionMade}) {
		t.Fatalf("the log ends with %q, want the decision, its warning and the shadow decision", types)
	}
	var shadow eventsv1alpha1.DecisionMade
	if err := tail[2].GetProtoData().UnmarshalTo(&shadow); err != nil {
		t.Fatal(err)
	}
	if shadow.GetMode() != eventsv1alpha1.DecisionMade_MODE_SHADOW || shadow.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_DENY ||
		shadow.GetAction() != "scope" || shadow.GetPlan() != "plan-a" ||
		shadow.GetPolicySetDigest() != data.GetPolicySetDigest() || shadow.GetLogHead() != data.GetLogHead() {
		t.Errorf("the shadow decision is %v, want a shadow deny of scope for plan-a with the digest and log head of %v", &shadow, data)
	}
	if cause := tail[2].GetAttributes()[events.ExtensionCause].GetCeString(); cause != tail[0].GetId() {
		t.Errorf("the shadow decision's cause is %q, want the enforced decision %q", cause, tail[0].GetId())
	}
	if len(shadow.GetBasis().GetFacts()) == 0 {
		t.Error("the shadow decision has no basis")
	}
}

// Verifies: SHD-002
func TestOnlyAGateDecisionGetsAShadowDecision(t *testing.T) {
	t.Parallel()
	s := withShadow(t, scopeService(t, "enforce", false, outsideCheck(t)...), func(*Settings) {})
	decideAndAppend(t, s, question{action: "merge", plan: "plan-a", keys: mergeKeys})
	decideAndAppend(t, s, question{action: "retry", plan: "plan-a", keys: scopeKeys})
	if evs, _ := shadowDecisions(t, s); len(evs) != 0 {
		t.Errorf("the log has %d shadow decisions after a merge and a retry, want none", len(evs))
	}
	decideScope(t, s)
	if evs, _ := shadowDecisions(t, s); len(evs) != 1 {
		t.Errorf("the log has %d shadow decisions after a gate, want 1", len(evs))
	}
}

// Verifies: SHD-002
func TestWithNoShadowSettingsTheLogHoldsOnlyTheEnforcedDecisionAndItsWarning(t *testing.T) {
	t.Parallel()
	s := scopeService(t, "warn", false, outsideCheck(t, "Makefile")...)
	decideScope(t, s)
	tail := logTail(t, s, 2)
	if tail[0].GetType() != events.TypeDecisionMade || tail[1].GetType() != events.TypeWarningRaised {
		t.Errorf("the log ends with %s and %s, want the decision and its warning", tail[0].GetType(), tail[1].GetType())
	}
	if evs, _ := shadowDecisions(t, s); len(evs) != 0 {
		t.Errorf("the log has %d shadow decisions, want none", len(evs))
	}
}

// Verifies: SHD-003
func TestAShadowProfileThatWarnsRaisesNoWarning(t *testing.T) {
	t.Parallel()
	s := withShadow(t, scopeService(t, "enforce", false, outsideCheck(t, "Makefile")...), func(shadow *Settings) {
		shadow.Responses = map[string]string{"scope": "warn"}
	})
	got, data := decideScope(t, s)
	if got.Allow || data.GetMode() != eventsv1alpha1.DecisionMade_MODE_ENFORCED {
		t.Errorf("the decision allow %v mode %v, want the enforced deny", got.Allow, data.GetMode())
	}
	if shadow := onlyShadow(t, s); shadow.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_ALLOW {
		t.Errorf("the shadow decision is %v, want an allow, because the shadow profile warns", shadow.GetOutcome())
	}
	if _, ids := warningsIn(t, s); len(ids) != 0 {
		t.Errorf("the log has %d warnings, want none", len(ids))
	}
	if open := openWarningsOf(t, s); open != 0 {
		t.Errorf("warnings.open is %d, want 0", open)
	}
}

// openWarningsOf returns the open warnings of the project as the control plane
// projects them.
func openWarningsOf(t *testing.T, s *Service) int64 {
	t.Helper()
	at, _ := s.log.Snapshot()
	msg, err := s.project(at, s.catalog["warningsOpen"], projections.Keys{Project: s.cfg.Project.Name, Head: at})
	if err != nil || msg == nil {
		t.Fatalf("warnings.open: %v, %v", msg, err)
	}
	open, ok := msg.(*factsv1alpha1.WarningsOpen)
	if !ok {
		t.Fatalf("warnings.open is %T", msg)
	}
	return open.GetValue()
}

// Verifies: SHD-004
func TestAShadowDenyThatLacksADeclaredFactIsNotEvaluated(t *testing.T) {
	t.Parallel()
	s := withShadow(t, budgetsService(t, nil, "enforce", false), func(shadow *Settings) {
		shadow.MetricThresholds = map[string]int64{"function.parameters": 7}
	})
	got, _ := decideBudgets(t, s)
	if !got.Allow {
		t.Fatalf("the enforced decision denies: %q", got.Reasons)
	}
	shadow := onlyShadow(t, s)
	if shadow.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_NOT_EVALUATED || !slices.Equal(shadow.GetMissingFacts(), []string{"budgets.breached"}) {
		t.Errorf("the shadow decision is %v naming %q, want not evaluated naming budgets.breached", shadow.GetOutcome(), shadow.GetMissingFacts())
	}
}

// Verifies: SHD-004
func TestAShadowAllowWithoutTheMissingFactIsAnAllow(t *testing.T) {
	t.Parallel()
	s := withShadow(t, budgetsService(t, nil, "enforce", false), func(*Settings) {})
	decideBudgets(t, s)
	shadow := onlyShadow(t, s)
	if shadow.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_ALLOW || len(shadow.GetMissingFacts()) != 0 {
		t.Errorf("the shadow decision is %v naming %q, want an allow naming none", shadow.GetOutcome(), shadow.GetMissingFacts())
	}
}

// breachedIn returns the value of the budgets.breached fact in the basis of d.
func breachedIn(t *testing.T, d *eventsv1alpha1.DecisionMade) []string {
	t.Helper()
	for _, f := range d.GetBasis().GetFacts() {
		var b factsv1alpha1.BudgetsBreached
		if f.MessageIs(&b) {
			if err := f.UnmarshalTo(&b); err != nil {
				t.Fatal(err)
			}
			return b.GetValue()
		}
	}
	t.Fatalf("the basis %v has no budgets.breached", d.GetBasis())
	return nil
}

// Verifies: SHD-005
func TestTheShadowBudgetsDecisionComparesTheReportWithItsOwnThresholds(t *testing.T) {
	t.Parallel()
	inUse := map[string]int64{"function.parameters": 16}
	s := withShadow(t, budgetsService(t, inUse, "enforce", false, measurement(t, "tree-1", inUse, 3, 9)...), func(shadow *Settings) {
		shadow.MetricThresholds = map[string]int64{"function.parameters": 7}
	})
	got, _ := decideBudgets(t, s)
	if !got.Allow {
		t.Fatalf("the enforced decision denies: %q", got.Reasons)
	}
	shadow := onlyShadow(t, s)
	if shadow.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_DENY || !slices.Equal(breachedIn(t, shadow), []string{"function.parameters"}) {
		t.Errorf("the shadow decision is %v with the breaches %q, want a deny naming function.parameters", shadow.GetOutcome(), breachedIn(t, shadow))
	}
}

// Verifies: SHD-005
func TestAMetricBothCheckAndTheReportLacksIsABreachNotAMissingFact(t *testing.T) {
	t.Parallel()
	// The report has no unit with function.nesting, which the profile in use
	// checks too: its measurement was asked for it, so the lack is a breach
	// (metrics MTR-007), as the enforced decision reads it.
	inUse := map[string]int64{"function.parameters": 16, "function.nesting": 5}
	s := withShadow(t, budgetsService(t, inUse, "enforce", false, measurement(t, "tree-1", inUse, 3, 9)...), func(shadow *Settings) {
		shadow.MetricThresholds = map[string]int64{"function.parameters": 16, "function.nesting": 4}
	})
	if got, _ := decideBudgets(t, s); got.Allow {
		t.Fatal("the enforced decision allows a metric that no unit gives")
	}
	shadow := onlyShadow(t, s)
	if shadow.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_DENY || !slices.Equal(breachedIn(t, shadow), []string{"function.nesting"}) {
		t.Errorf("the shadow decision is %v with the breaches %q, want a deny naming function.nesting", shadow.GetOutcome(), breachedIn(t, shadow))
	}
}

// Verifies: SHD-005
func TestAMetricOnlyTheShadowChecksAndTheReportHasIsComparedNotMissing(t *testing.T) {
	t.Parallel()
	inUse := map[string]int64{"function.parameters": 16}
	s := withShadow(t, budgetsService(t, inUse, "enforce", false, measurement(t, "tree-1", inUse, 3, 9)...), func(shadow *Settings) {
		shadow.MetricThresholds = map[string]int64{"function.parameters": 16, "function.cyclomatic_complexity": 2}
	})
	if got, _ := decideBudgets(t, s); !got.Allow {
		t.Fatalf("the enforced decision denies: %q", got.Reasons)
	}
	shadow := onlyShadow(t, s)
	if shadow.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_DENY || !slices.Equal(breachedIn(t, shadow), []string{"function.cyclomatic_complexity"}) {
		t.Errorf("the shadow decision is %v with the breaches %q, want a deny naming function.cyclomatic_complexity", shadow.GetOutcome(), breachedIn(t, shadow))
	}
}

// Verifies: SHD-005
func TestAMetricOnlyTheShadowChecksAndTheReportLacksIsNotEvaluated(t *testing.T) {
	t.Parallel()
	inUse := map[string]int64{"function.parameters": 16}
	s := withShadow(t, budgetsService(t, inUse, "enforce", false, measurement(t, "tree-1", inUse, 3, 9)...), func(shadow *Settings) {
		shadow.MetricThresholds = map[string]int64{"function.parameters": 16, "function.nesting": 5}
	})
	got, _ := decideBudgets(t, s)
	if !got.Allow {
		t.Fatalf("the enforced decision denies: %q", got.Reasons)
	}
	shadow := onlyShadow(t, s)
	if shadow.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_NOT_EVALUATED || !slices.Equal(shadow.GetMissingFacts(), []string{"budgets.breached"}) {
		t.Errorf("the shadow decision is %v naming %q, want not evaluated naming budgets.breached", shadow.GetOutcome(), shadow.GetMissingFacts())
	}
}

// reviewedService returns a service whose plan-a entered the gate and was
// reviewed by one judge that passed the tree, or failed it when fails is true,
// with the profile in use needing the reviewers given and the shadow profile the
// shadowReviewers given.
func reviewedService(t *testing.T, gate string, reviewers, shadowReviewers int64, fails bool) (*Service, projections.Keys) {
	t.Helper()
	verdict, audit := workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, eventsv1alpha1.VerdictRecorded_VERDICT_PASS
	if fails {
		verdict, audit = workflowv1alpha1.PlanReviewOutput_VERDICT_FAIL, eventsv1alpha1.VerdictRecorded_VERDICT_FAIL
	}
	s := gateService(t,
		fixed("usage", &factsv1alpha1.Usage{Invocation: "i", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: 10}}),
	)
	s.cfg.Settings.Reviewers = map[string]int64{gate: reviewers}
	write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}, entered(gate))
	var run []proto.Message
	if gate == "planReview" {
		run = judgeRun(t, "i-1", "form31.workflow.v1alpha1.PlanReviewOutput", "reviewer",
			&workflowv1alpha1.PlanReviewOutput{Verdict: verdict, Points: passed()})
	} else {
		run = auditRun(t, "i-1", audit)
	}
	keys := writeRounds(t, s, [][]proto.Message{run})
	withShadow(t, s, func(shadow *Settings) { shadow.Reviewers = map[string]int64{gate: shadowReviewers} })
	return s, keys
}

// Verifies: SHD-006
func TestMoreShadowReviewersAreNotEvaluatedNamingTheVerdictsFact(t *testing.T) {
	t.Parallel()
	for gate, fact := range map[string]string{"planReview": projections.FactPlanReview, "conformance": projections.FactConformanceAudit} {
		t.Run(gate, func(t *testing.T) {
			t.Parallel()
			s, keys := reviewedService(t, gate, 1, 2, false)
			got, _ := decideAndAppend(t, s, question{action: gate, plan: "plan-a", keys: keys})
			if !got.Allow {
				t.Fatalf("the enforced decision denies: %q", got.Reasons)
			}
			shadow := onlyShadow(t, s)
			if shadow.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_NOT_EVALUATED || !slices.Equal(shadow.GetMissingFacts(), []string{fact}) {
				t.Errorf("the shadow decision is %v naming %q, want not evaluated naming %s", shadow.GetOutcome(), shadow.GetMissingFacts(), fact)
			}
			if got := s.cfg.Shadow.Reviewers[gate]; got != 2 {
				t.Errorf("the shadow settings need %d reviewers after the decision, want 2: the decision left them as they were", got)
			}
		})
	}
}

// Verifies: SHD-006
func TestAShadowDenyThatMoreReviewersDoNotCauseStaysADeny(t *testing.T) {
	t.Parallel()
	for _, gate := range []string{"planReview", "conformance"} {
		t.Run(gate, func(t *testing.T) {
			t.Parallel()
			s, keys := reviewedService(t, gate, 1, 2, true)
			if got, _ := decideAndAppend(t, s, question{action: gate, plan: "plan-a", keys: keys}); got.Allow {
				t.Fatal("the enforced decision allows a review that failed the tree")
			}
			shadow := onlyShadow(t, s)
			if shadow.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_DENY || len(shadow.GetMissingFacts()) != 0 {
				t.Errorf("the shadow decision is %v naming %q, want a deny naming none: one reviewer would have denied too", shadow.GetOutcome(), shadow.GetMissingFacts())
			}
		})
	}
}

// Verifies: SHD-006
func TestFewerShadowReviewersAllowWhereTheEnforcedDecisionDenies(t *testing.T) {
	t.Parallel()
	s, keys := reviewedService(t, "planReview", 2, 1, false)
	got, _ := decideAndAppend(t, s, question{action: "planReview", plan: "plan-a", keys: keys})
	if got.Allow {
		t.Fatal("the enforced decision allows one review where two are needed")
	}
	if shadow := onlyShadow(t, s); shadow.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_ALLOW {
		t.Errorf("the shadow decision is %v, want an allow", shadow.GetOutcome())
	}
}

// Verifies: SHD-006
func TestAnOutsideCheckOnlyTheShadowRequiresIsNotEvaluated(t *testing.T) {
	t.Parallel()
	s := withShadow(t, mergeService(t, "outsideChecks", "enforce", false, nil, nil), func(shadow *Settings) {
		shadow.OutsideChecksEnforced = []string{"e2e"}
	})
	got, _ := decideGate(t, s, "outsideChecks")
	if !got.Allow {
		t.Fatalf("the enforced decision denies: %q", got.Reasons)
	}
	shadow := onlyShadow(t, s)
	if shadow.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_NOT_EVALUATED || !slices.Equal(shadow.GetMissingFacts(), []string{projections.FactOutsideChecks}) {
		t.Errorf("the shadow decision is %v naming %q, want not evaluated naming outside.checks", shadow.GetOutcome(), shadow.GetMissingFacts())
	}
}

// Verifies: SHD-006
func TestAStricterResponseToACheckBothRequireIsADenyNotAMissingFact(t *testing.T) {
	t.Parallel()
	// The profile in use only warns about lint, which the shadow profile enforces,
	// and the shadow profile requires e2e besides. Neither check passed.
	s := withShadow(t, mergeService(t, "outsideChecks", "enforce", false, nil, []string{"lint"}), func(shadow *Settings) {
		shadow.OutsideChecksEnforced, shadow.OutsideChecksWarned = []string{"lint", "e2e"}, nil
	})
	if got, _ := decideGate(t, s, "outsideChecks"); !got.Allow {
		t.Fatalf("the enforced decision denies: %q", got.Reasons)
	}
	shadow := onlyShadow(t, s)
	if shadow.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_DENY || len(shadow.GetMissingFacts()) != 0 {
		t.Errorf("the shadow decision is %v naming %q, want a deny naming none: lint alone denies it", shadow.GetOutcome(), shadow.GetMissingFacts())
	}
}

// Verifies: SHD-002
func TestAGateDecisionOfAPlanThatWasNeverAddedHasAShadowDenyToo(t *testing.T) {
	t.Parallel()
	s := withShadow(t, scopeService(t, "enforce", false, outsideCheck(t)...), func(*Settings) {})
	got, _ := decideAndAppend(t, s, question{action: "scope", plan: "plan-never", keys: scopeKeys})
	if got.Allow {
		t.Fatal("the decision allows a plan that was never added")
	}
	evs, data := shadowDecisions(t, s)
	if len(data) != 1 {
		t.Fatalf("the log has %d shadow decisions, want 1", len(data))
	}
	if data[0].GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_DENY || data[0].GetPlan() != "plan-never" ||
		data[0].GetAction() != "scope" || len(data[0].GetMissingFacts()) != 0 {
		t.Errorf("the shadow decision is %v, want a deny of scope for plan-never naming no fact", data[0])
	}
	tail := logTail(t, s, 2)
	if cause := evs[0].GetAttributes()[events.ExtensionCause].GetCeString(); cause != tail[0].GetId() {
		t.Errorf("the shadow decision's cause is %q, want the enforced decision before it, %q", cause, tail[0].GetId())
	}
}
