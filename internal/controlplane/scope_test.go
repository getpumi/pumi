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
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/internal/controlplane/projections"
)

// scopeKeys are the keys of the scope gate's decisions about plan-a at its
// head tree tree-1.
var scopeKeys = projections.Keys{Invocation: "i", HeadTree: "tree-1", BaseTree: basicsBase}

// scopeChecking returns the events of a check of plan-a, with the invocation
// c1: its request, whose input has the base tree basicsBase, and its result,
// which reports verify.passed for the head tree tree and paths.outside for the
// plan plan, the base tree base and the head tree outsideTree, with the paths.
func scopeChecking(t *testing.T, tree, plan, base, outsideTree string, paths []string) []proto.Message {
	t.Helper()
	const inv = "c1"
	requested, err := events.InvocationRequested("plan-a", &runnerv1alpha1.Invocation{
		Invocation: inv, IdempotencyKey: "key-" + inv, Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "checks", Version: "1"},
		Input:         &harnessv1alpha1.Input{Repo: "r", Tree: tree, BaseTree: basicsBase, Task: "run-checks"},
		OutputMessage: "form31.workflow.v1alpha1.CheckingOutput",
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := protojson.Marshal(&workflowv1alpha1.CheckingOutput{
		VerifyPassed: &factsv1alpha1.VerifyPassed{Tree: tree, GateVersion: "v1", Value: true},
		PathsOutside: &factsv1alpha1.PathsOutside{Plan: plan, BaseTree: base, HeadTree: outsideTree, Value: paths},
	})
	if err != nil {
		t.Fatal(err)
	}
	return []proto.Message{requested, &eventsv1alpha1.InvocationResult{Invocation: inv, Output: string(raw)}}
}

// outsideCheck is the check of plan-a's tree tree-1 that reports the paths
// outside the plan.
func outsideCheck(t *testing.T, paths ...string) []proto.Message {
	t.Helper()
	return scopeChecking(t, "tree-1", "plan-a", basicsBase, "tree-1", paths)
}

// scopeService returns a service that decides with the public set's policies
// and the real projections over the log, but for usage, whose log holds plan-a
// and the events given. The profile gives the scope gate the response and the
// approval requirement given, 2 attempts and a warnings cap of 2.
func scopeService(t *testing.T, response string, approval bool, log ...proto.Message) *Service {
	t.Helper()
	s := gateService(t,
		fixed("usage", &factsv1alpha1.Usage{Invocation: "i", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: 10}}),
	)
	s.cfg.Settings.MaxAttempts = map[string]int64{"scope": 2}
	s.cfg.Settings.WarningsCap = 2
	s.cfg.Settings.Responses = map[string]string{"scope": response}
	s.cfg.Settings.ApprovalRequired = map[string]bool{"scope": approval}
	write(t, s, "plan-a", append([]proto.Message{&eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}}, log...)...)
	return s
}

// decideScope decides the scope gate of plan-a as the kernel and appends the
// decision, as the Decide handler does.
func decideScope(t *testing.T, s *Service) (Decision, *eventsv1alpha1.DecisionMade) {
	t.Helper()
	return decideAndAppend(t, s, question{action: "scope", plan: "plan-a", keys: scopeKeys})
}

// Verifies: SCP-004
func TestTheScopeGatePassesATreeWithNoPathOutside(t *testing.T) {
	t.Parallel()
	s := scopeService(t, "enforce", false, outsideCheck(t)...)
	got, data := decideScope(t, s)
	if !got.Allow || !slices.Contains(data.GetDeterminingPolicies(), "gate.scope") {
		t.Errorf("allow %v by %q (reasons %q), want an allow by gate.scope", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
	if _, ids := warningsIn(t, s); len(ids) != 0 {
		t.Errorf("the log has %d warnings, want none", len(ids))
	}
}

// Verifies: SCP-004, SCP-005
func TestTheScopeGateDeniesAPathOutsideUnderEnforce(t *testing.T) {
	t.Parallel()
	s := scopeService(t, "enforce", false, outsideCheck(t, "Makefile")...)
	got, data := decideScope(t, s)
	if got.Allow || slices.Contains(data.GetDeterminingPolicies(), "gate.scope") {
		t.Errorf("allow %v by %q, want a denial", got.Allow, data.GetDeterminingPolicies())
	}
	if _, ids := warningsIn(t, s); len(ids) != 0 {
		t.Errorf("the log has %d warnings, want none", len(ids))
	}
}

// Verifies: SCP-005
func TestAPathOutsidePassesWarnedUnderTheWarnResponse(t *testing.T) {
	t.Parallel()
	s := scopeService(t, "warn", false, outsideCheck(t, "Makefile")...)
	got, data := decideScope(t, s)
	if !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.warn"}) {
		t.Fatalf("allow %v by %q (reasons %q), want an allow by gate.warn", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
	warnings, ids := warningsIn(t, s)
	if len(ids) != 1 {
		t.Fatalf("the log has %d warnings, want 1", len(ids))
	}
	if w := warnings[ids[0]]; w.GetGate() != "scope" || w.GetPlan() != "plan-a" || w.GetTree() != "tree-1" {
		t.Errorf("the warning is %v, want the scope gate, plan-a and tree-1", w)
	}
}

// Verifies: SCP-005
func TestAPathOutsideIsDeniedUnderTheWarnResponseAtTheWarningsCap(t *testing.T) {
	t.Parallel()
	s := scopeService(t, "warn", false, outsideCheck(t, "Makefile")...)
	raise(t, s)
	raise(t, s)
	got, _ := decideScope(t, s)
	if got.Allow {
		t.Error("the scope gate passed at the warnings cap")
	}
	if _, ids := warningsIn(t, s); len(ids) != 2 {
		t.Errorf("the log has %d warnings, want 2", len(ids))
	}
}

// Verifies: SCP-005
func TestAPersonsOverridePassesAPathOutsideWithNoWarning(t *testing.T) {
	t.Parallel()
	log := append(outsideCheck(t, "Makefile"),
		&eventsv1alpha1.OverrideRecorded{Person: "michael", Decision: "d", Gate: "scope", Tree: "tree-1", Reason: "r", Plan: "plan-a"})
	s := scopeService(t, "enforce", false, log...)
	got, data := decideScope(t, s)
	if !got.Allow || !slices.Contains(data.GetDeterminingPolicies(), "gate.override") {
		t.Errorf("allow %v by %q (reasons %q), want an allow by gate.override", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
	if _, ids := warningsIn(t, s); len(ids) != 0 {
		t.Errorf("the log has %d warnings, want none", len(ids))
	}
}

// Verifies: SCP-005
func TestTheApprovalRequiredForTheScopeGateDeniesATreeNobodyApproved(t *testing.T) {
	t.Parallel()
	s := scopeService(t, "enforce", true, outsideCheck(t)...)
	got, data := decideScope(t, s)
	if got.Allow || !slices.Contains(data.GetDeterminingPolicies(), "gate.approval") {
		t.Errorf("allow %v by %q, want a denial by gate.approval", got.Allow, data.GetDeterminingPolicies())
	}
	approve(t, s, "tree-1")
	if got, _ := decideScope(t, s); !got.Allow {
		t.Errorf("after the approval the scope gate denies: %q", got.Reasons)
	}
}

// Verifies: SCP-004
func TestTheScopeGateDeniesWithNoCheckOfTheHeadTreeForThePlanAndBaseTree(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		log  []proto.Message
	}{
		{"no check", nil},
		{"a check of another tree", scopeChecking(t, "tree-0", "plan-a", basicsBase, "tree-0", nil)},
		{"a fact for another plan", scopeChecking(t, "tree-1", "plan-b", basicsBase, "tree-1", nil)},
		{"a fact for another base tree", scopeChecking(t, "tree-1", "plan-a", "other-base", "tree-1", nil)},
		{"a fact for another head tree", scopeChecking(t, "tree-1", "plan-a", basicsBase, "tree-0", nil)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := scopeService(t, "enforce", false, tt.log...)
			if got, data := decideScope(t, s); got.Allow {
				t.Errorf("allowed by %q, want a denial because the fact is missing", data.GetDeterminingPolicies())
			}
		})
	}
}

// Verifies: SCP-004
func TestARetryAfterAScopeDenialNeedsAttemptsLeft(t *testing.T) {
	t.Parallel()
	into := &eventsv1alpha1.TransitionFired{Plan: "plan-a", FromState: "implementing", ToState: "scope", Trigger: "t", Gate: "scope"}
	s := scopeService(t, "enforce", false, append(outsideCheck(t, "Makefile"), into)...)
	if got, _ := decideAsKernel(t, s, question{action: "retry", plan: "plan-a", keys: scopeKeys}); !got.Allow {
		t.Errorf("the retry with an attempt left is denied: %q", got.Reasons)
	}
	write(t, s, "plan-a", into)
	if got, data := decideAsKernel(t, s, question{action: "retry", plan: "plan-a", keys: scopeKeys}); got.Allow ||
		!slices.Contains(data.GetDeterminingPolicies(), "core.attempts-left") {
		t.Errorf("the retry with no attempt left: allow %v by %q, want a denial by core.attempts-left", got.Allow, data.GetDeterminingPolicies())
	}
}
