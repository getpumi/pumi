// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/cedar-policy/cedar-go"
	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/controlplane/projections"
)

// ruled returns the arbitration.ruled of plan-a for the matter on tree-1.
func ruled(matter string, forWork, otherMakers bool) *eventsv1alpha1.ArbitrationRuled {
	return &eventsv1alpha1.ArbitrationRuled{
		Plan: "plan-a", Matter: matter, Tree: "tree-1", Disputed: "i-2",
		CaseInvocation: "i-3", ChallengeInvocation: "i-4", RulingInvocation: "i-5",
		ForWork: forWork, Reason: "r", Models: []string{"challenger", "arbitrator"}, OtherMakers: otherMakers,
	}
}

// arbitrationRuns returns the transition of plan-a into the advocating state and
// the three runs of an arbitration, i-3 to i-5.
func arbitrationRuns(t *testing.T) []proto.Message {
	t.Helper()
	evs := []proto.Message{entered("")}
	evs = append(evs, judgeRun(t, "i-3", "form31.workflow.v1alpha1.ArbitrationCase", "advocate", &workflowv1alpha1.ArbitrationCase{Claim: "c"})...)
	evs = append(evs, judgeRun(t, "i-4", "form31.workflow.v1alpha1.ArbitrationChallenge", "challenger", &workflowv1alpha1.ArbitrationChallenge{Summary: "s"})...)
	return append(evs, judgeRun(t, "i-5", "form31.workflow.v1alpha1.ArbitrationRuling", "arbitrator", &workflowv1alpha1.ArbitrationRuling{Reason: "r"})...)
}

// planReviewDispute returns a service whose log has plan-a in the plan review
// state, with a planning run that lists the change c1, to the decision when it
// is not empty, and a plan review round that passed the plan and did not agree
// with c1.
func planReviewDispute(t *testing.T, decision string) *Service {
	t.Helper()
	s := gateService(t)
	usageFact(s)
	s.cfg.Settings.WarningsCap = 10
	s.cfg.Settings.MaxAttempts = map[string]int64{"planReview": 1}
	planning := &workflowv1alpha1.PlanningOutput{Plan: "p", Changes: []*workflowv1alpha1.PlanningOutput_Change{{Id: "c1", Change: "x", Decision: decision}}}
	review := &workflowv1alpha1.PlanReviewOutput{
		Verdict: workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, Points: passed(),
		Agreements: []*workflowv1alpha1.PlanReviewOutput_Agreement{{ChangeId: "c1", Agrees: false, Evidence: proof()}},
	}
	write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}, entered("planReview"))
	write(t, s, "plan-a", judgeRun(t, "i-1", "form31.workflow.v1alpha1.PlanningOutput", "planner", planning)...)
	write(t, s, "plan-a", judgeRun(t, "i-2", "form31.workflow.v1alpha1.PlanReviewOutput", "plan-reviewer", review)...)
	return s
}

// disputeKeys are the keys of a decision in the plan review state, and
// rulingKeys those of a decision after the arbitrator's run.
var (
	disputeKeys = projections.Keys{Invocation: "i-2", HeadTree: "tree-1"}
	rulingKeys  = projections.Keys{Invocation: "i-5", HeadTree: "tree-1"}
)

// checkDecision decides action for plan-a with keys, appending the decision and
// any warning, and fails the test unless it is allowed as allow says, by the
// policies.
func checkDecision(t *testing.T, s *Service, action string, keys projections.Keys, allow bool, policies ...string) {
	t.Helper()
	got, data := decideAndAppend(t, s, question{action: action, plan: "plan-a", keys: keys})
	if got.Allow != allow || !slices.Equal(data.GetDeterminingPolicies(), policies) {
		t.Errorf("%s: allow %v by %q (reasons %q), want %v by %q", action, got.Allow, data.GetDeterminingPolicies(), got.Reasons, allow, policies)
	}
}

// Verifies: ARB-010
func TestARulingForTheWorkPassesTheDisputedGate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		otherMakers bool
		warningsCap int64
		allow       bool
		policies    []string
		warned      []string
	}{
		{"from other makers", true, 10, true, []string{"core.arbitration"}, nil},
		{"from the same maker", false, 10, true, []string{"core.arbitration.sameMaker"}, []string{"planReview"}},
		{"from the same maker at the warnings cap", false, 0, false, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := planReviewDispute(t, "")
			s.cfg.Settings.WarningsCap = tt.warningsCap
			write(t, s, "plan-a", arbitrationRuns(t)...)
			write(t, s, "plan-a", ruled("planReview", true, tt.otherMakers))
			checkDecision(t, s, "planReview", rulingKeys, tt.allow, tt.policies...)
			if got := warnedGates(t, s); !slices.Equal(got, tt.warned) {
				t.Errorf("the warnings name %q, want %q", got, tt.warned)
			}
			warnings, ids := warningsIn(t, s)
			for _, id := range ids {
				if m := warnings[id].GetMessage(); !strings.Contains(m, "challenger and arbitrator are not known to be of other makers") {
					t.Errorf("the warning's message is %q", m)
				}
			}
		})
	}
}

// Verifies: ARB-011
func TestARulingAgainstTheWorkReworks(t *testing.T) {
	t.Parallel()
	s := planReviewDispute(t, "")
	write(t, s, "plan-a", ruled("conformance", true, true))
	write(t, s, "plan-a", arbitrationRuns(t)...)
	write(t, s, "plan-a", ruled("planReview", false, true))
	checkDecision(t, s, "planReview", rulingKeys, false, "gate.arbitration.lost")
	checkDecision(t, s, "rework", rulingKeys, true, "core.rework")
}

// Verifies: ARB-011
func TestReworkReadsTheMatterOfThePlansOwnLastRuling(t *testing.T) {
	t.Parallel()
	s := planReviewDispute(t, "")
	write(t, s, "plan-a", arbitrationRuns(t)...)
	write(t, s, "plan-a", ruled("planReview", false, true))
	other := ruled("conformance", true, true)
	other.Plan = "plan-b"
	write(t, s, "plan-b", &eventsv1alpha1.PlanAdded{Plan: "plan-b", Track: "main"}, other)
	checkDecision(t, s, "rework", rulingKeys, true, "core.rework")
}

// Verifies: ARB-011
func TestARulingForTheWorkIsNotReworked(t *testing.T) {
	t.Parallel()
	s := planReviewDispute(t, "")
	write(t, s, "plan-a", arbitrationRuns(t)...)
	write(t, s, "plan-a", ruled("planReview", true, true))
	checkDecision(t, s, "rework", rulingKeys, false)
}

// reversal returns the ruling.reversed of plan-a on the tree of the ruling with
// the id ruling.
func reversal(ruling, tree string) *eventsv1alpha1.RulingReversed {
	return &eventsv1alpha1.RulingReversed{Plan: "plan-a", Ruling: ruling, Person: "michael@example.com", Reason: "the plan misses FOO-002", Tree: tree}
}

// Verifies: RVS-004
func TestReverseReadsTheReversedMatter(t *testing.T) {
	t.Parallel()
	t.Run("a gate", func(t *testing.T) {
		t.Parallel()
		s := planReviewDispute(t, "")
		write(t, s, "plan-a", arbitrationRuns(t)...)
		write(t, s, "plan-a", ruled("planReview", true, true))
		id := requestIDs(t, s, events.TypeArbitrationRuled)[0]
		// Another matter's ruling comes last, so that the reversal is the one
		// that names the matter, not the plan's last ruling.
		write(t, s, "plan-a", ruled("conformance", true, true))
		checkDecision(t, s, "reverse", rulingKeys, false)
		write(t, s, "plan-a", reversal(id, "tree-1"))
		checkDecision(t, s, "reverse", rulingKeys, true, "core.reverse")
	})
	t.Run("a request", func(t *testing.T) {
		t.Parallel()
		s := planReviewDispute(t, "")
		write(t, s, "plan-a", &eventsv1alpha1.GrantRequested{
			Plan: "plan-a", Invocation: "i-2", ModelRole: "plan-reviewer", State: "plan-review",
			Commands: []*eventsv1alpha1.GrantRequested_Command{{Command: "go test ./x"}},
		})
		request := requestIDs(t, s, events.TypeGrantRequested)[0]
		write(t, s, "plan-a", ruled(request, false, true))
		write(t, s, "plan-a", reversal(requestIDs(t, s, events.TypeArbitrationRuled)[0], "tree-1"))
		checkDecision(t, s, "reverse", rulingKeys, true, "core.reverse")
	})
	t.Run("another tree", func(t *testing.T) {
		t.Parallel()
		s := planReviewDispute(t, "")
		write(t, s, "plan-a", ruled("planReview", true, true))
		write(t, s, "plan-a", reversal(requestIDs(t, s, events.TypeArbitrationRuled)[0], "tree-0"))
		checkDecision(t, s, "reverse", rulingKeys, false)
	})
	t.Run("another plan's reversal", func(t *testing.T) {
		t.Parallel()
		s := planReviewDispute(t, "")
		write(t, s, "plan-a", ruled("planReview", true, true))
		other := reversal(requestIDs(t, s, events.TypeArbitrationRuled)[0], "tree-1")
		other.Plan = "plan-b"
		write(t, s, "plan-b", &eventsv1alpha1.PlanAdded{Plan: "plan-b", Track: "main"}, other)
		checkDecision(t, s, "reverse", rulingKeys, false)
	})
	t.Run("another plan's later reversal", func(t *testing.T) {
		t.Parallel()
		s := planReviewDispute(t, "")
		write(t, s, "plan-a", ruled("planReview", true, true))
		write(t, s, "plan-a", reversal(requestIDs(t, s, events.TypeArbitrationRuled)[0], "tree-1"))
		// plan-b's reversal of its own ruling on another matter comes last; the
		// decision for plan-a still reads plan-a's reversal.
		theirs := ruled("conformance", true, true)
		theirs.Plan = "plan-b"
		write(t, s, "plan-b", &eventsv1alpha1.PlanAdded{Plan: "plan-b", Track: "main"}, theirs)
		other := reversal(requestIDs(t, s, events.TypeArbitrationRuled)[1], "tree-1")
		other.Plan = "plan-b"
		write(t, s, "plan-b", other)
		checkDecision(t, s, "reverse", rulingKeys, true, "core.reverse")
	})
	t.Run("over a hard cap", func(t *testing.T) {
		t.Parallel()
		s := planReviewDispute(t, "")
		write(t, s, "plan-a", ruled("planReview", true, true))
		write(t, s, "plan-a", reversal(requestIDs(t, s, events.TypeArbitrationRuled)[0], "tree-1"))
		p := fixed("usage", &factsv1alpha1.Usage{Invocation: "i-2", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: policy.DefaultHardCaps().Tokens + 1}})
		s.projections[p.Fact] = p
		checkDecision(t, s, "reverse", rulingKeys, false, "invariant.caps")
	})
}

// Verifies: RVS-003
func TestAReversedRulingStillCountsForTheOnceRule(t *testing.T) {
	t.Parallel()
	s := planReviewDispute(t, "")
	write(t, s, "plan-a", ruled("planReview", true, true))
	write(t, s, "plan-a", reversal(requestIDs(t, s, events.TypeArbitrationRuled)[0], "tree-1"))
	checkDecision(t, s, "arbitrate", disputeKeys, false, "core.arbitration.once")
}

// Verifies: ARB-012
func TestAGateIsArguedOutOncePerPlan(t *testing.T) {
	t.Parallel()
	t.Run("before and after a ruling", func(t *testing.T) {
		t.Parallel()
		s := planReviewDispute(t, "")
		checkDecision(t, s, "arbitrate", disputeKeys, true, "core.arbitrate")
		other := ruled("planReview", false, true)
		other.Tree = "tree-0"
		write(t, s, "plan-a", other)
		checkDecision(t, s, "arbitrate", disputeKeys, false, "core.arbitration.once")
	})
	t.Run("another gate's ruling", func(t *testing.T) {
		t.Parallel()
		s := planReviewDispute(t, "")
		write(t, s, "plan-a", ruled("conformance", false, true))
		checkDecision(t, s, "arbitrate", disputeKeys, true, "core.arbitrate")
	})
}

// requestIDs returns the ids of the events of the type typ that the log holds.
func requestIDs(t *testing.T, s *Service, typ string) []string {
	t.Helper()
	found, _, err := s.log.Read(embeddedlog.Filter{Types: []string{typ}})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range found {
		ids = append(ids, e.Event.GetId())
	}
	return ids
}

// Verifies: EXC-005
func TestARequestIsArguedOnItsOwnMatter(t *testing.T) {
	t.Parallel()
	s := planReviewDispute(t, "")
	write(t, s, "plan-a", ruled("planReview", false, true))
	checkDecision(t, s, "arbitrate", disputeKeys, false, "core.arbitration.once")
	// A plan review run asks for a command within the ceiling after the gate was
	// argued out: arbitrate reads the arbitration of the request, of which there
	// is none.
	write(t, s, "plan-a", &eventsv1alpha1.GrantRequested{
		Plan: "plan-a", Invocation: "i-2", ModelRole: "plan-reviewer", State: "plan-review",
		Commands: []*eventsv1alpha1.GrantRequested_Command{{Command: "go test ./x"}},
	})
	checkDecision(t, s, "arbitrate", disputeKeys, true, "core.arbitrate")
	// Once the request is ruled, its arbitration exists: the arbitration is
	// keyed by the id of the request's event.
	ids := requestIDs(t, s, events.TypeGrantRequested)
	if len(ids) != 1 {
		t.Fatalf("the log holds %d grant requests, want 1", len(ids))
	}
	write(t, s, "plan-a", ruled(ids[0], true, true))
	checkDecision(t, s, "arbitrate", disputeKeys, false, "core.arbitration.once")
	// With no request after the plan's last transition, arbitrate reads the gate
	// of the state, as before; the plan's exception request counts the same.
	write(t, s, "plan-a", entered("planReview"))
	checkDecision(t, s, "arbitrate", disputeKeys, false, "core.arbitration.once")
	write(t, s, "plan-a", &eventsv1alpha1.ExceptionRequested{Plan: "plan-a", Invocation: "i-2", ModelRole: "plan-reviewer", State: "plan-review"})
	checkDecision(t, s, "arbitrate", disputeKeys, true, "core.arbitrate")
	// The plan's next transition ends the request, and a grant request with no
	// model role, which no agent run made, is no request to argue: arbitrate
	// reads the gate again.
	write(t, s, "plan-a", entered("planReview"))
	write(t, s, "plan-a", &eventsv1alpha1.GrantRequested{Plan: "plan-a", Invocation: "i-3"})
	checkDecision(t, s, "arbitrate", disputeKeys, false, "core.arbitration.once")
}

// Verifies: ARB-013, PRQ-005
func TestARecordedDecisionIsNotArgued(t *testing.T) {
	t.Parallel()
	t.Run("no arbitration", func(t *testing.T) {
		t.Parallel()
		s := planReviewDispute(t, "0277")
		checkDecision(t, s, "arbitrate", disputeKeys, false, "core.arbitration.decisions")
	})
	for _, response := range []string{Enforce, Warn} {
		t.Run("a ruling with a recorded decision under "+response, func(t *testing.T) {
			t.Parallel()
			s := planReviewDispute(t, "0277")
			s.cfg.Settings.Responses = map[string]string{"planReview": response}
			write(t, s, "plan-a", arbitrationRuns(t)...)
			write(t, s, "plan-a", ruled("planReview", true, true))
			checkDecision(t, s, "planReview", rulingKeys, false, "gate.arbitration.lost")
			checkDecision(t, s, "rework", rulingKeys, false)
			if got := warnedGates(t, s); len(got) != 0 {
				t.Errorf("the warnings name %q, want none", got)
			}
		})
	}
}

// Verifies: ARB-014
func TestAMissingJudgmentIsDeniedAtEveryLevel(t *testing.T) {
	t.Parallel()
	inAudit := func(t *testing.T) *Service {
		t.Helper()
		s := gateService(t)
		usageFact(s)
		s.cfg.Settings.WarningsCap = 10
		s.cfg.Settings.Responses = map[string]string{"conformance": Warn}
		write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}, entered("conformance"))
		write(t, s, "plan-a", judgeRun(t, "i-2", "form31.events.v1alpha1.VerdictRecorded", "auditor", nil)...)
		return s
	}
	t.Run("a warned gate with no audit", func(t *testing.T) {
		t.Parallel()
		s := inAudit(t)
		checkDecision(t, s, "conformance", disputeKeys, false, "core.arbitration.unjudged")
		if got := warnedGates(t, s); len(got) != 0 {
			t.Errorf("the warnings name %q, want none", got)
		}
	})
	t.Run("over a hard cap", func(t *testing.T) {
		t.Parallel()
		s := inAudit(t)
		p := fixed("usage", &factsv1alpha1.Usage{Invocation: "i-2", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: policy.DefaultHardCaps().Tokens + 1}})
		s.projections[p.Fact] = p
		checkDecision(t, s, "arbitrate", disputeKeys, false, "invariant.caps")
		write(t, s, "plan-a", ruled("conformance", false, true))
		checkDecision(t, s, "rework", disputeKeys, false, "invariant.caps")
	})
}

// arbitrationActions are the actions whose policies and contexts may read an
// arbitration.
var arbitrationActions = []string{"ambiguity", "arbitrate", "conformance", "planReview", "reverse", "rework"}

// checkNamedActions fails the test unless the policy p, whose Cedar text is
// text, names actions, and only those of arbitrationActions.
func checkNamedActions(t *testing.T, p *cedar.Policy, text string) {
	t.Helper()
	names := regexp.MustCompile(`Form31::Action::"([A-Za-z]+)"`).FindAllStringSubmatch(text, -1)
	if len(names) == 0 {
		t.Errorf("the policy %s reads arbitration and names no action", p.Annotations()["id"])
	}
	for _, n := range names {
		if !slices.Contains(arbitrationActions, n[1]) {
			t.Errorf("the policy %s reads arbitration and names the action %s", p.Annotations()["id"], n[1])
		}
	}
}

// Verifies: ARB-010
func TestNoRulingPassesAMeasuredGate(t *testing.T) {
	t.Parallel()
	list, err := cedar.NewPolicyListFromBytes("core.cedar", []byte(policy.Core))
	if err != nil {
		t.Fatal(err)
	}
	reading := 0
	for _, p := range list {
		text := string(p.MarshalCedar())
		if strings.Contains(text, "context.arbitration") || strings.Contains(text, "context has arbitration") {
			reading++
			checkNamedActions(t, p, text)
		}
	}
	if reading == 0 {
		t.Error("no core policy reads arbitration")
	}
	d, err := NewDecider(policy.Schema)
	if err != nil {
		t.Fatal(err)
	}
	var given []string
	for uid, ctx := range d.contexts {
		if _, ok := ctx["arbitration"]; ok {
			given = append(given, string(uid.ID))
		}
	}
	slices.Sort(given)
	if !slices.Equal(given, arbitrationActions) {
		t.Errorf("the schema gives arbitration to %q, want %q", given, arbitrationActions)
	}
}

// expectArbitrate fails the test unless the core policies allow arbitrate for
// plan-a with keys.
func expectArbitrate(t *testing.T, s *Service, keys projections.Keys) {
	t.Helper()
	got, data := decideAsKernel(t, s, question{action: "arbitrate", plan: "plan-a", keys: keys})
	if !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"core.arbitrate"}) {
		t.Errorf("arbitrate: allow %v by %q (reasons %q), want an allow by core.arbitrate", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
}
