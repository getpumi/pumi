// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"fmt"
	"slices"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	metricsv1alpha1 "form31.dev/form31/api/gen/form31/metrics/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane/projections"
)

// budgetsKeys are the keys of the budgets gate's decisions about plan-a at its
// head tree tree-1.
var budgetsKeys = projections.Keys{Invocation: "m1", HeadTree: "tree-1", BaseTree: basicsBase}

// bothThresholds are the thresholds of the public set's profile default.
var bothThresholds = map[string]int64{"function.cyclomatic_complexity": 15, "function.parameters": 7}

// measurement returns the events of a measurement of plan-a by a metrics
// adapter: its request, a check of the tree under the thresholds, and its
// result, a report of the tree whose one unit has the values given.
func measurement(t *testing.T, tree string, thresholds map[string]int64, cyclomatic, params int64) []proto.Message {
	t.Helper()
	requested, err := events.InvocationRequested("plan-a", &runnerv1alpha1.Invocation{
		Invocation: "m1", IdempotencyKey: "key-m1", Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:        &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "metrics", Version: "1"},
		Input:            &harnessv1alpha1.Input{Repo: "r", Tree: tree, Task: "measure"},
		OutputMessage:    "form31.metrics.v1alpha1.Report",
		MetricThresholds: thresholds,
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := protojson.Marshal(&metricsv1alpha1.Report{
		Tree: tree, Adapter: "lizard", AdapterVersion: "1.0", Files: []string{"src/a.go"},
		Units: []*metricsv1alpha1.Unit{{File: "src/a.go", Line: 3, Name: "Run", Values: map[string]int64{
			"function.cyclomatic_complexity": cyclomatic, "function.parameters": params,
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return []proto.Message{requested, &eventsv1alpha1.InvocationResult{Invocation: "m1", Output: string(raw)}}
}

// budgetsService returns a service that decides with the public set's
// policies and the real projections over the log, but for usage, whose log
// holds plan-a and the events given. The level checks the thresholds, and the
// profile gives the budgets gate the response and the approval requirement
// given, 2 attempts and a warnings cap of 2.
func budgetsService(t *testing.T, thresholds map[string]int64, response string, approval bool, log ...proto.Message) *Service {
	t.Helper()
	s := gateService(t,
		fixed("usage", &factsv1alpha1.Usage{Invocation: "i", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: 10}}),
	)
	s.cfg.Settings.MaxAttempts = map[string]int64{"budgets": 2}
	s.cfg.Settings.WarningsCap = 2
	s.cfg.Settings.Responses = map[string]string{"budgets": response}
	s.cfg.Settings.ApprovalRequired = map[string]bool{"budgets": approval}
	s.cfg.Settings.MetricThresholds = thresholds
	write(t, s, "plan-a", append([]proto.Message{&eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}}, log...)...)
	return s
}

// decideBudgets decides the budgets gate of plan-a as the kernel and appends
// the decision, as the Decide handler does.
func decideBudgets(t *testing.T, s *Service) (Decision, *eventsv1alpha1.DecisionMade) {
	t.Helper()
	return decideAndAppend(t, s, question{action: "budgets", plan: "plan-a", keys: budgetsKeys})
}

// Verifies: MTR-008
func TestTheBudgetsGatePassesATreeUnderEveryThreshold(t *testing.T) {
	t.Parallel()
	s := budgetsService(t, bothThresholds, "enforce", false, measurement(t, "tree-1", bothThresholds, 15, 7)...)
	got, data := decideBudgets(t, s)
	if !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.budgets"}) {
		t.Errorf("allow %v by %q (reasons %q), want an allow by gate.budgets", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
	if _, ids := warningsIn(t, s); len(ids) != 0 {
		t.Errorf("the log has %d warnings, want none", len(ids))
	}
}

// Verifies: MTR-008
func TestTheBudgetsGateDeniesAMetricOverItsThresholdUnderEnforce(t *testing.T) {
	t.Parallel()
	s := budgetsService(t, bothThresholds, "enforce", false, measurement(t, "tree-1", bothThresholds, 3, 9)...)
	got, data := decideBudgets(t, s)
	if got.Allow || slices.Contains(data.GetDeterminingPolicies(), "gate.budgets") {
		t.Errorf("allow %v by %q, want a denial", got.Allow, data.GetDeterminingPolicies())
	}
	if _, ids := warningsIn(t, s); len(ids) != 0 {
		t.Errorf("the log has %d warnings, want none", len(ids))
	}
}

// Verifies: MTR-008
func TestAMetricOverItsThresholdPassesWarnedUnderTheWarnResponse(t *testing.T) {
	t.Parallel()
	s := budgetsService(t, bothThresholds, "warn", false, measurement(t, "tree-1", bothThresholds, 3, 9)...)
	got, data := decideBudgets(t, s)
	if !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.warn"}) {
		t.Fatalf("allow %v by %q (reasons %q), want an allow by gate.warn", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
	warnings, ids := warningsIn(t, s)
	if len(ids) != 1 {
		t.Fatalf("the log has %d warnings, want 1", len(ids))
	}
	if w := warnings[ids[0]]; w.GetGate() != "budgets" || w.GetPlan() != "plan-a" || w.GetTree() != "tree-1" {
		t.Errorf("the warning is %v, want the budgets gate, plan-a and tree-1", w)
	}
}

// Verifies: MTR-008
func TestAMetricOverItsThresholdIsDeniedUnderTheWarnResponseAtTheWarningsCap(t *testing.T) {
	t.Parallel()
	s := budgetsService(t, bothThresholds, "warn", false, measurement(t, "tree-1", bothThresholds, 3, 9)...)
	raise(t, s)
	raise(t, s)
	got, _ := decideBudgets(t, s)
	if got.Allow {
		t.Error("the budgets gate passed at the warnings cap")
	}
	if _, ids := warningsIn(t, s); len(ids) != 2 {
		t.Errorf("the log has %d warnings, want 2", len(ids))
	}
}

// Verifies: MTR-008
func TestAPersonsOverridePassesAMetricOverItsThresholdWithNoWarning(t *testing.T) {
	t.Parallel()
	log := append(measurement(t, "tree-1", bothThresholds, 3, 9),
		&eventsv1alpha1.OverrideRecorded{Person: "michael", Decision: "d", Gate: "budgets", Tree: "tree-1", Reason: "r", Plan: "plan-a"})
	s := budgetsService(t, bothThresholds, "enforce", false, log...)
	got, data := decideBudgets(t, s)
	if !got.Allow || !slices.Contains(data.GetDeterminingPolicies(), "gate.override") {
		t.Errorf("allow %v by %q (reasons %q), want an allow by gate.override", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
	if _, ids := warningsIn(t, s); len(ids) != 0 {
		t.Errorf("the log has %d warnings, want none", len(ids))
	}
}

// Verifies: MTR-008
func TestTheApprovalRequiredForTheBudgetsGateDeniesATreeNobodyApproved(t *testing.T) {
	t.Parallel()
	s := budgetsService(t, bothThresholds, "enforce", true, measurement(t, "tree-1", bothThresholds, 1, 1)...)
	got, data := decideBudgets(t, s)
	if got.Allow || !slices.Contains(data.GetDeterminingPolicies(), "gate.approval") {
		t.Errorf("allow %v by %q, want a denial by gate.approval", got.Allow, data.GetDeterminingPolicies())
	}
	approve(t, s, "tree-1")
	if got, _ := decideBudgets(t, s); !got.Allow {
		t.Errorf("after the approval the budgets gate denies: %q", got.Reasons)
	}
}

// Verifies: MTR-008
func TestTheBudgetsGateDeniesATreeThatWasNotMeasuredAlsoUnderWarn(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		log  []proto.Message
	}{
		{"no measurement", nil},
		{"a measurement of another tree", measurement(t, "tree-0", bothThresholds, 1, 1)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := budgetsService(t, bothThresholds, "warn", false, tt.log...)
			got, data := decideBudgets(t, s)
			if got.Allow || !slices.Contains(data.GetDeterminingPolicies(), "gate.budgets.unmeasured") {
				t.Errorf("allow %v by %q, want a denial by gate.budgets.unmeasured", got.Allow, data.GetDeterminingPolicies())
			}
			if _, ids := warningsIn(t, s); len(ids) != 0 {
				t.Errorf("the log has %d warnings, want none", len(ids))
			}
		})
	}
}

// Verifies: MTR-008
func TestTheBudgetsGatePassesALevelThatChecksNoMetricWithNoMeasurement(t *testing.T) {
	t.Parallel()
	s := budgetsService(t, nil, "enforce", false)
	got, data := decideBudgets(t, s)
	if !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.budgets"}) {
		t.Errorf("allow %v by %q (reasons %q), want an allow by gate.budgets", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
}

// lostRunEvents returns the events of the n-th agent run of plan-a that a stop
// of Form 31 cut off after 1,000 recorded tokens.
func lostRunEvents(t *testing.T, n int) []proto.Message {
	t.Helper()
	invocation := fmt.Sprintf("plan-a/%d", n)
	requested, err := events.InvocationRequested("plan-a", &runnerv1alpha1.Invocation{
		Invocation: invocation, IdempotencyKey: invocation, Role: harnessv1alpha1.Role_ROLE_AGENT,
		Component: &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN, Name: "agent", Version: "1"},
		Budget:    &harnessv1alpha1.Usage{Tokens: 100000, CostMicrodollars: 1000, Seconds: 100},
	})
	if err != nil {
		t.Fatal(err)
	}
	return []proto.Message{requested,
		&eventsv1alpha1.LeaseGranted{Lease: invocation, Number: 1},
		&eventsv1alpha1.UsageRecorded{Invocation: invocation, LeaseNumber: 1, Usage: &eventsv1alpha1.InvocationResult_Usage{Tokens: 1000}},
		&eventsv1alpha1.LeaseExpired{Lease: invocation, Number: 1, ProcessEnded: true},
	}
}

// A plan whose agent run a stop of Form 31 cut off again and again is allowed the
// first runs again with no in-doubt attempt used, and is denied one by the hard
// cap once the lost runs in a row together are over it. A run of the step that
// ends with a result between them ends the row (decision 0761).
//
// Verifies: SVC-008
// Verifies: SPD-003
func TestARepeatedLostRunStopsAtTheHardCap(t *testing.T) {
	t.Parallel()
	for name, result := range map[string]bool{"three in a row": false, "a result before the third": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := testService(t)
			s.cfg.Settings.MaxAttempts["in-doubt"] = 2
			s.cfg.HardCaps = policy.Caps{Tokens: 2500, CostMicrodollars: 1_000_000, Seconds: 3600}
			write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
			for n := 1; n <= 3; n++ {
				if n == 3 && result {
					write(t, s, "plan-a", reportedRunEvents(t, 20)...)
				}
				checkRetryOfLostRun(t, s, n, n < 3 || result)
			}
		})
	}
}

// checkRetryOfLostRun writes the n-th lost run of plan-a and the transition that
// runs it again, and fails the test unless the retry is allowed as want says,
// denied only by the hard cap, with no in-doubt attempt used.
func checkRetryOfLostRun(t *testing.T, s *Service, n int, want bool) {
	t.Helper()
	write(t, s, "plan-a", lostRunEvents(t, n)...)
	keys := projections.Keys{Invocation: fmt.Sprintf("plan-a/%d", n)}
	got, data := decideAsKernel(t, s, question{action: "retry", plan: "plan-a", keys: keys})
	if got.Allow != want {
		t.Fatalf("the retry after the lost run %d: allow %v by %q (reasons %q), want %v", n, got.Allow, data.GetDeterminingPolicies(), got.Reasons, want)
	}
	if !want && !slices.Contains(data.GetDeterminingPolicies(), "invariant.caps") {
		t.Errorf("the retry after the lost run %d is denied by %q, want invariant.caps", n, data.GetDeterminingPolicies())
	}
	if fact := attemptsIn(t, data); fact == nil || fact.GetValue() != 0 {
		t.Errorf("the in-doubt attempts are %v after %d lost runs, want 0", fact, n)
	}
	write(t, s, "plan-a", &eventsv1alpha1.TransitionFired{
		Plan: "plan-a", FromState: "implementing", ToState: "implementing", Trigger: projections.InDoubt, LostRun: true,
	})
}

// A run that a stop of Form 31 cut off runs again also when the plan used every
// attempt before it, of its state's gate or of the runs again with no gate. The
// same run in doubt for another reason does not.
//
// Verifies: SVC-008
// Verifies: SVC-009
func TestALostRunRunsAgainAfterTheLastAttempt(t *testing.T) {
	t.Parallel()
	for name, gate := range map[string]string{"no gate": "", "a gate": "planReview"} {
		for _, ended := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, the process ended %v", name, ended), func(t *testing.T) {
				t.Parallel()
				s := testService(t)
				s.cfg.Settings.MaxAttempts["in-doubt"], s.cfg.Settings.MaxAttempts["planReview"] = 2, 2
				s.cfg.HardCaps = policy.Caps{Tokens: 1_000_000, CostMicrodollars: 1_000_000, Seconds: 3600}
				again := &eventsv1alpha1.TransitionFired{Plan: "plan-a", FromState: "s", ToState: "s", Trigger: projections.Failed, Gate: gate}
				write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}, again, again)
				lost := lostRunEvents(t, 1)
				lost[3] = &eventsv1alpha1.LeaseExpired{Lease: "plan-a/1", Number: 1, ProcessEnded: ended}
				write(t, s, "plan-a", lost...)
				got, data := decideAsKernel(t, s, question{action: "retry", plan: "plan-a", keys: projections.Keys{Invocation: "plan-a/1"}})
				if got.Allow != ended {
					t.Errorf("the retry: allow %v by %q (reasons %q), want %v", got.Allow, data.GetDeterminingPolicies(), got.Reasons, ended)
				}
			})
		}
	}
}

// reportedRunEvents returns the events of the n-th agent run of plan-a, which
// reports 500 tokens, and of the plan's return to the step that ran it.
func reportedRunEvents(t *testing.T, n int) []proto.Message {
	t.Helper()
	lost := lostRunEvents(t, n)
	invocation := fmt.Sprintf("plan-a/%d", n)
	return []proto.Message{lost[0], lost[1],
		&eventsv1alpha1.InvocationResult{Invocation: invocation, Usage: &eventsv1alpha1.InvocationResult_Usage{Tokens: 500}},
		&eventsv1alpha1.LeaseReleased{Lease: invocation, Number: 1},
		&eventsv1alpha1.TransitionFired{Plan: "plan-a", FromState: "implementing", ToState: "checking", Trigger: "result"},
		&eventsv1alpha1.TransitionFired{Plan: "plan-a", FromState: "checking", ToState: "implementing", Trigger: "result"},
	}
}

// Verifies: MTR-008
func TestARetryAfterABudgetsDenialNeedsAttemptsLeft(t *testing.T) {
	t.Parallel()
	into := &eventsv1alpha1.TransitionFired{Plan: "plan-a", FromState: "scope", ToState: "budgets", Trigger: "t", Gate: "budgets"}
	s := budgetsService(t, bothThresholds, "enforce", false, append(measurement(t, "tree-1", bothThresholds, 3, 9), into)...)
	if got, _ := decideAsKernel(t, s, question{action: "retry", plan: "plan-a", keys: budgetsKeys}); !got.Allow {
		t.Errorf("the retry with an attempt left is denied: %q", got.Reasons)
	}
	write(t, s, "plan-a", into)
	if got, data := decideAsKernel(t, s, question{action: "retry", plan: "plan-a", keys: budgetsKeys}); got.Allow ||
		!slices.Contains(data.GetDeterminingPolicies(), "core.attempts-left") {
		t.Errorf("the retry with no attempt left: allow %v by %q, want a denial by core.attempts-left", got.Allow, data.GetDeterminingPolicies())
	}
}
