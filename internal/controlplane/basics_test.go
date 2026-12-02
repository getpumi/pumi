// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package controlplane

import (
	"slices"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"getpumi.dev/pumi/api/events"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	factsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/facts/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/api/policy"
	"getpumi.dev/pumi/internal/controlplane/projections"
)

// basicsBase is the base tree of the checks of these tests.
const basicsBase = "base"

// checkingEvents returns the events of a check of plan-a, with the
// invocation inv: its request, whose input has the base tree basicsBase, and
// its result, which reports verify.passed and paths.protected for the head
// tree tree, with the paths protected.
func checkingEvents(t *testing.T, inv, tree string, passed bool, protected []string) []proto.Message {
	t.Helper()
	requested, err := events.InvocationRequested("plan-a", &runnerv1alpha1.Invocation{
		Invocation: inv, IdempotencyKey: "key-" + inv, Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "checks", Version: "1"},
		Input:         &harnessv1alpha1.Input{Repo: "r", Tree: tree, BaseTree: basicsBase, Task: "run-checks"},
		OutputMessage: "pumi.workflow.v1alpha1.CheckingOutput",
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := protojson.Marshal(&workflowv1alpha1.CheckingOutput{
		VerifyPassed:   &factsv1alpha1.VerifyPassed{Tree: tree, GateVersion: "v1", Value: passed},
		PathsProtected: &factsv1alpha1.PathsProtected{BaseTree: basicsBase, HeadTree: tree, Value: protected},
	})
	if err != nil {
		t.Fatal(err)
	}
	return []proto.Message{requested, &eventsv1alpha1.InvocationResult{Invocation: inv, Output: string(raw)}}
}

// basicsService returns a service that decides with the invariants, the core
// and the public set's policies, and with a policy of the wiring that
// permits a merge, because the public set has none; its projections of
// verify.passed and paths.protected are the real ones, over the log, and
// the facts of head.state and usage are fixed.
func basicsService(t *testing.T, headTree string, upToDate bool, tokens int64) *Service {
	t.Helper()
	s := gateService(t,
		fixed("head.state", &factsv1alpha1.HeadState{Change: "1", Value: &factsv1alpha1.HeadState_State{Commit: "commit-1", Tree: headTree, UpToDate: upToDate}}),
		fixed("usage", &factsv1alpha1.Usage{Invocation: "i", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: tokens}}),
	)
	s.cfg.Policies = append(s.cfg.Policies, PolicyFile{Name: "permit-merge.cedar", Text: "@id(\"own.merge\")\npermit (principal, action == Pumi::Action::\"merge\", resource);\n"})
	d, err := NewDecider(policy.Schema, policyFiles(s.cfg)...)
	if err != nil {
		t.Fatal(err)
	}
	s.decider = d
	return s
}

// basicsKeys are the keys of the decisions about the checks of plan-a at its
// head tree tree-1.
var basicsKeys = projections.Keys{Invocation: "i", HeadTree: "tree-1", BaseTree: basicsBase}

// want is what a decision is expected to be: allowed or denied, and, when
// by is not empty, the policy that decides it, which a denial names among
// the policies that determine it.
type want struct {
	allow bool
	by    string
}

// expectDecision fails the test unless the kernel's decision of action for
// plan-a at the service s is w.
func expectDecision(t *testing.T, s *Service, action string, w want) {
	t.Helper()
	got, data := decideAsKernel(t, s, question{action: action, plan: "plan-a", keys: basicsKeys})
	if got.Allow != w.allow {
		t.Errorf("%s: allow %v by %q (reasons %q), want %v", action, got.Allow, data.GetDeterminingPolicies(), got.Reasons, w.allow)
	}
	if w.by != "" && !slices.Contains(data.GetDeterminingPolicies(), w.by) {
		t.Errorf("%s decided by %q, want %s among them", action, data.GetDeterminingPolicies(), w.by)
	}
}

// TestTheChecksGateAndTheMergeAreDecidedByTheLastChecks: with the public
// set's policies and the projections of the log, the checks gate and the
// merge pass only when the plan's last check for the head tree found VERIFY
// passed and no protected path changed; the merge also needs the head up to
// date at that tree, and both are denied over a hard cap, and with no
// check, or only a check of another tree, because the fact is then missing.
//
// Verifies: BAS-005, BAS-008, BAS-009
func TestTheChecksGateAndTheMergeAreDecidedByTheLastChecks(t *testing.T) {
	passed := checkingEvents(t, "c1", "tree-1", true, nil)
	tests := []struct {
		name     string
		log      []proto.Message
		headTree string
		upToDate bool
		tokens   int64
		gate     want
		merge    want
	}{
		{"the checks passed", passed, "tree-1", true, 10, want{true, "core.checks"}, want{true, ""}},
		{"the tests failed", checkingEvents(t, "c1", "tree-1", false, nil), "tree-1", true, 10,
			want{false, "invariant.verify"}, want{false, "invariant.verify"}},
		{"a protected path changed", checkingEvents(t, "c1", "tree-1", true, []string{".github/workflows/x.yml"}), "tree-1", true, 10,
			want{false, "invariant.protected-paths"}, want{false, "invariant.protected-paths"}},
		{"the last check passed after a failing one",
			slices.Concat(checkingEvents(t, "c1", "tree-1", false, nil), checkingEvents(t, "c2", "tree-1", true, nil)),
			"tree-1", true, 10, want{true, "core.checks"}, want{true, ""}},
		{"the last check failed after a passing one",
			slices.Concat(checkingEvents(t, "c1", "tree-1", true, nil), checkingEvents(t, "c2", "tree-1", false, nil)),
			"tree-1", true, 10, want{false, "invariant.verify"}, want{false, "invariant.verify"}},
		{"the only check is for another tree", checkingEvents(t, "c1", "tree-0", true, nil), "tree-1", true, 10, want{false, ""}, want{false, ""}},
		{"no check ran", nil, "tree-1", true, 10, want{false, ""}, want{false, ""}},
		{"the head is not up to date", passed, "tree-1", false, 10, want{true, "core.checks"}, want{false, "invariant.approved-head"}},
		{"the head is at another tree", passed, "tree-2", true, 10, want{true, "core.checks"}, want{false, "invariant.approved-head"}},
		{"usage is over a hard cap", passed, "tree-1", true, policy.DefaultHardCaps().Tokens + 1,
			want{false, "invariant.caps"}, want{false, "invariant.caps"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := basicsService(t, tt.headTree, tt.upToDate, tt.tokens)
			write(t, s, "plan-a", append([]proto.Message{&eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}}, tt.log...)...)
			expectDecision(t, s, "checks", tt.gate)
			expectDecision(t, s, "merge", tt.merge)
		})
	}
}

// TestNoProfileOrOverrideLoosensTheChecksGate: a person's override of the
// merge approval, or of the gate checks, does not pass the checks gate or
// the merge when VERIFY failed, because the invariants do not read
// overrides (decisions 0139 and 0375). Nor does a profile that warns every
// settable gate, with every settable gate overridden and the tree approved:
// the checks gate is denied and no warning is raised.
//
// Verifies: BAS-006
func TestNoProfileOrOverrideLoosensTheChecksGate(t *testing.T) {
	failed := checkingEvents(t, "c1", "tree-1", false, nil)
	for _, gate := range []string{"checks", "mergeApproval"} {
		t.Run(gate, func(t *testing.T) {
			s := basicsService(t, "tree-1", true, 10)
			write(t, s, "plan-a", append([]proto.Message{
				&eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"},
				&eventsv1alpha1.OverrideRecorded{Person: "michael", Decision: "d", Gate: gate, Tree: "tree-1", Reason: "r", Plan: "plan-a"},
			}, failed...)...)
			expectDecision(t, s, "checks", want{false, "invariant.verify"})
			expectDecision(t, s, "merge", want{false, "invariant.verify"})
		})
	}
	t.Run("a profile that warns every settable gate", func(t *testing.T) {
		s := basicsService(t, "tree-1", true, 10)
		s.cfg.Settings.Responses = map[string]string{}
		s.cfg.Settings.WarningsCap = 100
		log := []proto.Message{&eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}}
		for _, gate := range policy.SettableGates() {
			s.cfg.Settings.Responses[gate] = Warn
			log = append(log, &eventsv1alpha1.OverrideRecorded{Person: "michael", Decision: "d", Gate: gate, Tree: "tree-1", Reason: "r", Plan: "plan-a"})
		}
		log = append(log, &eventsv1alpha1.ApprovalRecorded{Person: "michael", Tree: "tree-1", Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED})
		write(t, s, "plan-a", append(log, failed...)...)
		for _, action := range []string{"checks", "merge"} {
			got, data := decideAndAppend(t, s, question{action: action, plan: "plan-a", keys: basicsKeys})
			if got.Allow || !slices.Contains(data.GetDeterminingPolicies(), "invariant.verify") {
				t.Errorf("%s: allow %v by %q (reasons %q), want a denial by invariant.verify", action, got.Allow, data.GetDeterminingPolicies(), got.Reasons)
			}
		}
		if _, ids := warningsIn(t, s); len(ids) != 0 {
			t.Errorf("the log has %d warnings, want none", len(ids))
		}
	})
}
