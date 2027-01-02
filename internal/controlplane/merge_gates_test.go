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

// mergeKeys are the keys of the decisions of the dco, outsideChecks and
// mergeApproval gates about plan-a at its head tree tree-1 and its head commit
// h1 (merge gates MRG-004).
var mergeKeys = projections.Keys{Invocation: "i", HeadTree: "tree-1", HeadCommit: "h1"}

// dcoChecking returns the events of the DCO check of plan-a on the tree
// tree-1, whose result reports dco.signed value for the head commit commit.
func dcoChecking(t *testing.T, commit string, value bool) []proto.Message {
	t.Helper()
	const inv = "d1"
	requested, err := events.InvocationRequested("plan-a", &runnerv1alpha1.Invocation{
		Invocation: inv, IdempotencyKey: "key-" + inv, Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "checks", Version: "1"},
		Input:         &harnessv1alpha1.Input{Repo: "r", Tree: "tree-1", BaseTree: basicsBase, Task: "check-dco"},
		OutputMessage: "form31.workflow.v1alpha1.CheckingOutput",
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := protojson.Marshal(&workflowv1alpha1.CheckingOutput{DcoSigned: &factsv1alpha1.DcoSigned{HeadCommit: commit, Value: value}})
	if err != nil {
		t.Fatal(err)
	}
	return []proto.Message{requested, &eventsv1alpha1.InvocationResult{Invocation: inv, Output: string(raw)}}
}

// ingest returns the check.ingested of the check for the commit h1.
func ingest(check string, result eventsv1alpha1.CheckIngested_Result) proto.Message {
	return &eventsv1alpha1.CheckIngested{Commit: "h1", Check: check, Result: result}
}

// mergeService returns a service that decides with the public set's policies
// and the real projections over the log, but for usage, whose log holds plan-a
// and the events given. The profile gives the gate the response and the
// approval requirement given, 2 attempts, a warnings cap of 2 and the required
// outside checks enforced and warned.
func mergeService(t *testing.T, gate, response string, approval bool, enforced, warned []string, log ...proto.Message) *Service {
	t.Helper()
	s := gateService(t,
		fixed("usage", &factsv1alpha1.Usage{Invocation: "i", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: 10}}),
	)
	s.cfg.Settings.MaxAttempts = map[string]int64{gate: 2}
	s.cfg.Settings.WarningsCap = 2
	s.cfg.Settings.Responses = map[string]string{gate: response}
	s.cfg.Settings.ApprovalRequired = map[string]bool{gate: approval}
	s.cfg.Settings.OutsideChecksEnforced, s.cfg.Settings.OutsideChecksWarned = enforced, warned
	write(t, s, "plan-a", append([]proto.Message{&eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}}, log...)...)
	return s
}

// decideGate decides the gate of plan-a as the kernel and appends the decision.
func decideGate(t *testing.T, s *Service, gate string) (Decision, *eventsv1alpha1.DecisionMade) {
	t.Helper()
	return decideAndAppend(t, s, question{action: gate, plan: "plan-a", keys: mergeKeys})
}

// warnedGates returns the gates that the log's warnings name.
func warnedGates(t *testing.T, s *Service) []string {
	t.Helper()
	warnings, ids := warningsIn(t, s)
	var gates []string
	for _, id := range ids {
		gates = append(gates, warnings[id].GetGate())
	}
	return gates
}

// Verifies: MRG-005
func TestTheDcoGatePassesAHeadCommitThatAPersonSignedOff(t *testing.T) {
	t.Parallel()
	s := mergeService(t, "dco", "enforce", false, nil, nil, dcoChecking(t, "h1", true)...)
	got, data := decideGate(t, s, "dco")
	if !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.dco"}) {
		t.Errorf("allow %v by %q (reasons %q), want an allow by gate.dco", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
}

// Verifies: MRG-005
func TestTheDcoGateDeniesAHeadCommitThatNoPersonSignedOffUnderEnforce(t *testing.T) {
	t.Parallel()
	s := mergeService(t, "dco", "enforce", false, nil, nil, dcoChecking(t, "h1", false)...)
	if got, data := decideGate(t, s, "dco"); got.Allow {
		t.Errorf("allowed by %q, want a denial", data.GetDeterminingPolicies())
	}
	if gates := warnedGates(t, s); len(gates) != 0 {
		t.Errorf("the log has the warnings %q, want none", gates)
	}
}

// Verifies: MRG-005
func TestTheDcoGateDeniesWhenTheCheckWasForAnotherHeadCommit(t *testing.T) {
	t.Parallel()
	s := mergeService(t, "dco", "enforce", false, nil, nil, dcoChecking(t, "h0", true)...)
	if got, data := decideGate(t, s, "dco"); got.Allow {
		t.Errorf("allowed by %q, want a denial because the fact is for another commit", data.GetDeterminingPolicies())
	}
	s = mergeService(t, "dco", "enforce", false, nil, nil)
	if got, data := decideGate(t, s, "dco"); got.Allow {
		t.Errorf("with no DCO check allowed by %q, want a denial because the fact is missing", data.GetDeterminingPolicies())
	}
}

// Verifies: MRG-008
func TestTheOutsideChecksGatePassesWhenEveryRequiredCheckPassed(t *testing.T) {
	t.Parallel()
	s := mergeService(t, "outsideChecks", "enforce", false, []string{"ci"}, []string{"lint"},
		ingest("ci", eventsv1alpha1.CheckIngested_RESULT_PASSED), ingest("lint", eventsv1alpha1.CheckIngested_RESULT_PASSED))
	got, data := decideGate(t, s, "outsideChecks")
	if !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.outsideChecks"}) {
		t.Errorf("allow %v by %q (reasons %q), want an allow by gate.outsideChecks", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
	if gates := warnedGates(t, s); len(gates) != 0 {
		t.Errorf("the log has the warnings %q, want none", gates)
	}
}

// Verifies: MRG-008
func TestTheOutsideChecksGatePassesWhenTheLevelRequiresNoCheck(t *testing.T) {
	t.Parallel()
	s := mergeService(t, "outsideChecks", "enforce", false, nil, nil)
	if got, data := decideGate(t, s, "outsideChecks"); !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.outsideChecks"}) {
		t.Errorf("allow %v by %q (reasons %q), want an allow by gate.outsideChecks", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
}

// Verifies: MRG-008
func TestTheOutsideChecksGateDeniesAnEnforcedCheckThatFailedOrHasNoResult(t *testing.T) {
	t.Parallel()
	for name, log := range map[string][]proto.Message{
		"a failed check":                   {ingest("ci", eventsv1alpha1.CheckIngested_RESULT_FAILED)},
		"a check that passed, then failed": {ingest("ci", eventsv1alpha1.CheckIngested_RESULT_PASSED), ingest("ci", eventsv1alpha1.CheckIngested_RESULT_FAILED)},
		"a pending check":                  {ingest("ci", eventsv1alpha1.CheckIngested_RESULT_PENDING)},
		"no result":                        nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := mergeService(t, "outsideChecks", "enforce", false, []string{"ci"}, nil, log...)
			if got, data := decideGate(t, s, "outsideChecks"); got.Allow {
				t.Errorf("allowed by %q, want a denial", data.GetDeterminingPolicies())
			}
		})
	}
}

// Verifies: MRG-008
func TestAWarnedOutsideCheckWithNoResultPassesWithAWarningUnderTheCap(t *testing.T) {
	t.Parallel()
	s := mergeService(t, "outsideChecks", "enforce", false, []string{"ci"}, []string{"lint"}, ingest("ci", eventsv1alpha1.CheckIngested_RESULT_PASSED))
	got, data := decideGate(t, s, "outsideChecks")
	if !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.outsideChecks.warned"}) {
		t.Fatalf("allow %v by %q (reasons %q), want an allow by gate.outsideChecks.warned", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
	if gates := warnedGates(t, s); !slices.Equal(gates, []string{"outsideChecks"}) {
		t.Errorf("the log has the warnings %q, want one that names the outsideChecks gate", gates)
	}
	// At the cap the same gate is denied.
	raise(t, s)
	raise(t, s)
	if got, _ := decideGate(t, s, "outsideChecks"); got.Allow {
		t.Error("the outside checks gate passed a missing warned check at the warnings cap")
	}
}

// Verifies: MRG-008
func TestTheOutsideChecksGateIsDecidedAgainAfterACheckIngested(t *testing.T) {
	t.Parallel()
	s := mergeService(t, "outsideChecks", "enforce", false, []string{"ci"}, nil, ingest("ci", eventsv1alpha1.CheckIngested_RESULT_PENDING))
	if got, _ := decideGate(t, s, "outsideChecks"); got.Allow {
		t.Fatal("the outside checks gate passed a pending check")
	}
	write(t, s, "plan-a", ingest("ci", eventsv1alpha1.CheckIngested_RESULT_PASSED))
	if got, data := decideGate(t, s, "outsideChecks"); !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.outsideChecks"}) {
		t.Errorf("after the result passed: allow %v by %q (reasons %q), want an allow by gate.outsideChecks", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
}

// Verifies: MRG-009
func TestTheMergeApprovalGatePassesATreeAPersonApproved(t *testing.T) {
	t.Parallel()
	s := mergeService(t, "mergeApproval", "enforce", true, nil, nil)
	if got, _ := decideGate(t, s, "mergeApproval"); got.Allow {
		t.Fatal("the merge approval gate passed a tree nobody approved")
	}
	approve(t, s, "tree-1")
	got, data := decideGate(t, s, "mergeApproval")
	if !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.mergeApproval"}) {
		t.Errorf("allow %v by %q (reasons %q), want an allow by gate.mergeApproval", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
}

// TestAnApprovalOfAnEarlierTreeDoesNotPassTheGateForTheUpdatedTree: a person's
// approval of the tree tree-1 does not pass the mergeApproval gate decided for
// tree-2, to which an update brought the plan, and an approval of tree-2 does.
//
// Verifies: UPD-007
func TestAnApprovalOfAnEarlierTreeDoesNotPassTheGateForTheUpdatedTree(t *testing.T) {
	t.Parallel()
	s := mergeService(t, "mergeApproval", "enforce", true, nil, nil)
	approve(t, s, "tree-1")
	updated := question{action: "mergeApproval", plan: "plan-a", keys: projections.Keys{Invocation: "i", HeadTree: "tree-2", HeadCommit: "h2"}}
	if got, data := decideAndAppend(t, s, updated); got.Allow {
		t.Fatalf("the gate for tree-2 was allowed by %q after an approval of tree-1 only", data.GetDeterminingPolicies())
	}
	approve(t, s, "tree-2")
	got, data := decideAndAppend(t, s, updated)
	if !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.mergeApproval"}) {
		t.Errorf("allow %v by %q (reasons %q), want an allow by gate.mergeApproval after an approval of tree-2", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
}

// Verifies: MRG-009
func TestTheMergeApprovalGateDeniesATreeThatAPersonRejected(t *testing.T) {
	t.Parallel()
	rejection := &eventsv1alpha1.ApprovalRecorded{Person: "michael", Tree: "tree-1", Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED}
	s := mergeService(t, "mergeApproval", "enforce", false, nil, nil, rejection)
	if got, data := decideGate(t, s, "mergeApproval"); got.Allow {
		t.Errorf("allowed by %q, want a denial after a rejection", data.GetDeterminingPolicies())
	}
}

// Verifies: MRG-010
func TestAWarnedDcoGatePassesAnUnsignedHeadCommitWithAWarning(t *testing.T) {
	t.Parallel()
	s := mergeService(t, "dco", "warn", false, nil, nil, dcoChecking(t, "h1", false)...)
	got, data := decideGate(t, s, "dco")
	if !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.warn"}) {
		t.Fatalf("allow %v by %q (reasons %q), want an allow by gate.warn", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
	if gates := warnedGates(t, s); !slices.Equal(gates, []string{"dco"}) {
		t.Errorf("the log has the warnings %q, want one that names the dco gate", gates)
	}
}

// Verifies: MRG-010
func TestAWarnedMergeApprovalGateAndOutsideChecksGatePassWithAWarning(t *testing.T) {
	t.Parallel()
	s := mergeService(t, "mergeApproval", "warn", false, nil, nil)
	if got, data := decideGate(t, s, "mergeApproval"); !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.warn"}) {
		t.Errorf("merge approval: allow %v by %q, want an allow by gate.warn", got.Allow, data.GetDeterminingPolicies())
	}
	s = mergeService(t, "outsideChecks", "warn", false, []string{"ci"}, nil, ingest("ci", eventsv1alpha1.CheckIngested_RESULT_FAILED))
	if got, data := decideGate(t, s, "outsideChecks"); !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.warn"}) {
		t.Errorf("outside checks: allow %v by %q, want an allow by gate.warn", got.Allow, data.GetDeterminingPolicies())
	}
	if gates := warnedGates(t, s); !slices.Equal(gates, []string{"outsideChecks"}) {
		t.Errorf("the log has the warnings %q, want one that names the outsideChecks gate", gates)
	}
}

// Verifies: MRG-010
func TestAnOverridePassesAFailedOutsideCheckWithNoWarning(t *testing.T) {
	t.Parallel()
	override := &eventsv1alpha1.OverrideRecorded{Person: "michael", Decision: "d", Gate: "outsideChecks", Tree: "tree-1", Reason: "r", Plan: "plan-a"}
	s := mergeService(t, "outsideChecks", "enforce", false, []string{"ci"}, nil, ingest("ci", eventsv1alpha1.CheckIngested_RESULT_FAILED), override)
	got, data := decideGate(t, s, "outsideChecks")
	if !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"gate.override"}) {
		t.Errorf("allow %v by %q (reasons %q), want an allow by gate.override", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
	if gates := warnedGates(t, s); len(gates) != 0 {
		t.Errorf("the log has the warnings %q, want none", gates)
	}
}

// Verifies: MRG-010
func TestTheApprovalRequiredForTheDcoGateDeniesASignedTreeNobodyApproved(t *testing.T) {
	t.Parallel()
	s := mergeService(t, "dco", "enforce", true, nil, nil, dcoChecking(t, "h1", true)...)
	got, data := decideGate(t, s, "dco")
	if got.Allow || !slices.Contains(data.GetDeterminingPolicies(), "gate.approval") {
		t.Errorf("allow %v by %q, want a denial by gate.approval", got.Allow, data.GetDeterminingPolicies())
	}
	approve(t, s, "tree-1")
	if got, _ := decideGate(t, s, "dco"); !got.Allow {
		t.Errorf("after the approval the dco gate denies: %q", got.Reasons)
	}
}
