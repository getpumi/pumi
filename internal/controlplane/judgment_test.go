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
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/internal/controlplane/projections"
)

// proof is the evidence of a point or an answer: a quote.
func proof() []*harnessv1alpha1.Evidence {
	return []*harnessv1alpha1.Evidence{{Quote: &harnessv1alpha1.Evidence_Quote{Path: "main.go", FirstLine: 1, LastLine: 1, Text: "package main"}}}
}

// passed is a list of one passing point with its evidence.
func passed() []*harnessv1alpha1.Point {
	return []*harnessv1alpha1.Point{{Point: "A point.", Outcome: harnessv1alpha1.Point_OUTCOME_PASS, Evidence: proof()}}
}

// judgeRun returns the events of the invocation inv of plan-a, which runs the output
// message output in the gate role as the model role role on the input tree
// tree-1, and, when out is not nil, its result with out as its output and an
// evidence check with no problem.
func judgeRun(t *testing.T, inv, output, role string, out proto.Message) []proto.Message {
	t.Helper()
	req, err := events.InvocationRequested("plan-a", &runnerv1alpha1.Invocation{
		Invocation: inv, IdempotencyKey: inv, Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN, Name: "agent", Version: "1"},
		Input:         &harnessv1alpha1.Input{Repo: "r", Tree: "tree-1"},
		OutputMessage: output, ModelRole: role,
	})
	if err != nil {
		t.Fatal(err)
	}
	evs := []proto.Message{req}
	if out != nil {
		text, err := protojson.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		evs = append(evs, &eventsv1alpha1.InvocationResult{Invocation: inv, Output: string(text), EvidenceCheck: &eventsv1alpha1.InvocationResult_EvidenceCheck{}})
	}
	return evs
}

// entered is the transition of plan-a into the state of the gate.
func entered(gate string) proto.Message {
	return &eventsv1alpha1.TransitionFired{Plan: "plan-a", FromState: "from", ToState: "to", Trigger: "t", Gate: gate}
}

// auditRun returns the events of the audit run inv with the verdict v.
func auditRun(t *testing.T, inv string, v eventsv1alpha1.VerdictRecorded_Verdict) []proto.Message {
	t.Helper()
	return judgeRun(t, inv, "form31.events.v1alpha1.VerdictRecorded", "auditor", &eventsv1alpha1.VerdictRecorded{Verdict: v, Points: passed()})
}

// writeRounds writes the runs of round, each the events of one run, for plan-a
// and returns the keys of a decision about the last run on the head tree
// tree-1.
func writeRounds(t *testing.T, s *Service, round [][]proto.Message) projections.Keys {
	t.Helper()
	last := ""
	for _, r := range round {
		write(t, s, "plan-a", r...)
		if req, ok := r[0].(*eventsv1alpha1.InvocationRequested); ok {
			last = req.GetInvocation()
		}
	}
	return projections.Keys{Invocation: last, HeadTree: "tree-1"}
}

// TestTheConformanceGateDecidesOnTheAudit: with the public set's policies and
// the projection of conformance.audit, the conformance gate allows an audit
// that has at least one passing verdict, at least as many as the reviewers
// setting and none failing; a failing audit is retried while the gate has
// attempts and with none goes to arbitration; an audit with no verdict is denied
// and not retried, and goes to arbitration.
//
// Verifies: JDG-002
func TestTheConformanceGateDecidesOnTheAudit(t *testing.T) {
	t.Parallel()
	pass, fail := eventsv1alpha1.VerdictRecorded_VERDICT_PASS, eventsv1alpha1.VerdictRecorded_VERDICT_FAIL
	tests := []struct {
		name         string
		round        [][]proto.Message
		reviewers    int64
		maxAttempts  int64
		gate         bool
		gatePolicies []string
		retry        bool
		retryBy      []string
	}{
		{
			"the audit passes the tree", [][]proto.Message{auditRun(t, "i-1", pass)}, 1, 2,
			true, []string{"gate.conformance"}, false, []string{"gate.conformance.retry"},
		},
		{
			"the audit fails the tree with attempts left", [][]proto.Message{auditRun(t, "i-1", fail)}, 1, 2,
			false, nil, true, []string{"core.workflow-actions"},
		},
		{
			"the audit fails the tree with no attempts left", [][]proto.Message{auditRun(t, "i-1", fail)}, 1, 1,
			false, nil, false, nil,
		},
		{
			"the audit gives no verdict", [][]proto.Message{auditRun(t, "i-1", 0)}, 1, 2,
			false, nil, false, []string{"gate.conformance.retry"},
		},
		{
			"fewer passing verdicts than the reviewers", [][]proto.Message{auditRun(t, "i-1", pass)}, 2, 2,
			false, nil, false, []string{"gate.conformance.retry"},
		},
		{
			"as many passing verdicts as the reviewers", [][]proto.Message{auditRun(t, "i-1", pass), auditRun(t, "i-2", pass)}, 2, 2,
			true, []string{"gate.conformance"}, false, []string{"gate.conformance.retry"},
		},
		{
			"a passing verdict beside a failing one", [][]proto.Message{auditRun(t, "i-1", pass), auditRun(t, "i-2", fail)}, 1, 2,
			false, nil, true, []string{"core.workflow-actions"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := gateService(t)
			usageFact(s)
			s.cfg.Settings.MaxAttempts = map[string]int64{"conformance": tt.maxAttempts}
			s.cfg.Settings.Reviewers = map[string]int64{"conformance": tt.reviewers}
			write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}, entered("conformance"))
			keys := writeRounds(t, s, tt.round)
			got, data := decideAsKernel(t, s, question{action: "conformance", plan: "plan-a", keys: keys})
			if got.Allow != tt.gate || !slices.Equal(data.GetDeterminingPolicies(), tt.gatePolicies) {
				t.Errorf("the gate: allow %v by %q (reasons %q), want %v by %q", got.Allow, data.GetDeterminingPolicies(), got.Reasons, tt.gate, tt.gatePolicies)
			}
			got, data = decideAsKernel(t, s, question{action: "retry", plan: "plan-a", keys: keys})
			if got.Allow != tt.retry || (tt.retryBy != nil && !slices.Equal(data.GetDeterminingPolicies(), tt.retryBy)) {
				t.Errorf("the retry: allow %v by %q (reasons %q), want %v by %q", got.Allow, data.GetDeterminingPolicies(), got.Reasons, tt.retry, tt.retryBy)
			}
			if !tt.gate && !tt.retry {
				expectArbitrate(t, s, keys)
			}
		})
	}
}

// TestARetryOutsideTheAuditsStateIsNotGivenTheAudit: the retry of another
// gate's state reads no conformance.audit, so the audit's policy does not
// forbid it.
//
// Verifies: JDG-001, JDG-002
func TestARetryOutsideTheAuditsStateIsNotGivenTheAudit(t *testing.T) {
	t.Parallel()
	s := gateService(t)
	usageFact(s)
	s.cfg.Settings.MaxAttempts = map[string]int64{"mergeApproval": 2}
	write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}, entered("conformance"))
	write(t, s, "plan-a", auditRun(t, "i-1", eventsv1alpha1.VerdictRecorded_VERDICT_PASS)...)
	write(t, s, "plan-a", entered("mergeApproval"))
	got, data := decideAsKernel(t, s, question{action: "retry", plan: "plan-a", keys: projections.Keys{Invocation: "i-1", HeadTree: "tree-1"}})
	if !got.Allow || !slices.Equal(data.GetDeterminingPolicies(), []string{"core.workflow-actions"}) {
		t.Errorf("the retry: allow %v by %q (reasons %q), want an allow by core.workflow-actions", got.Allow, data.GetDeterminingPolicies(), got.Reasons)
	}
}

// secondOpinion returns the events of a planning run that lists the questions
// q1 and q2, of the second opinion that answers them as answers say, and of the
// compare run that compares them as comparisons say.
func secondOpinion(t *testing.T, answers []*workflowv1alpha1.SecondOpinion_Answer, comparisons ...*workflowv1alpha1.AnswerComparison_Comparison) []proto.Message {
	t.Helper()
	planning := &workflowv1alpha1.PlanningOutput{Plan: "p", Questions: []*workflowv1alpha1.PlanningOutput_Question{
		{Id: "q1", Text: "a?", AgentAnswer: "a"}, {Id: "q2", Text: "b?", AgentAnswer: "b"},
	}}
	evs := judgeRun(t, "i-1", "form31.workflow.v1alpha1.PlanningOutput", "planner", planning)
	evs = append(evs, judgeRun(t, "i-2", "form31.workflow.v1alpha1.SecondOpinion", "second-opinion", &workflowv1alpha1.SecondOpinion{Answers: answers})...)
	return append(evs, judgeRun(t, "i-3", "form31.workflow.v1alpha1.AnswerComparison", "comparer", &workflowv1alpha1.AnswerComparison{Comparisons: comparisons})...)
}

// TestTheAmbiguityGateDecidesOnTheCompareRun: with the public set's policies
// and the projection of ambiguity.opinions, the ambiguity gate allows a compare
// run that reports with evidence that the second opinion agrees with the
// planning agent on every question, denies one that reports a difference or a
// question that the second opinion did not answer, and a person's override
// passes it.
//
// Verifies: JDG-006
func TestTheAmbiguityGateDecidesOnTheCompareRun(t *testing.T) {
	t.Parallel()
	answer := func(id string) *workflowv1alpha1.SecondOpinion_Answer {
		return &workflowv1alpha1.SecondOpinion_Answer{QuestionId: id, Answer: "x", Evidence: proof()}
	}
	compare := func(id string, agrees bool) *workflowv1alpha1.AnswerComparison_Comparison {
		return &workflowv1alpha1.AnswerComparison_Comparison{QuestionId: id, Agree: agrees, Reason: "r", Evidence: proof()}
	}
	both := []*workflowv1alpha1.SecondOpinion_Answer{answer("q1"), answer("q2")}
	tests := []struct {
		name        string
		answers     []*workflowv1alpha1.SecondOpinion_Answer
		comparisons []*workflowv1alpha1.AnswerComparison_Comparison
		overrides   bool
		allow       bool
		policies    []string
	}{
		{"the opinions agree", both, []*workflowv1alpha1.AnswerComparison_Comparison{compare("q1", true), compare("q2", true)}, false, true, []string{"gate.ambiguity"}},
		{"the opinions disagree", both, []*workflowv1alpha1.AnswerComparison_Comparison{compare("q1", true), compare("q2", false)}, false, false, nil},
		{"a question is not answered", both[:1], []*workflowv1alpha1.AnswerComparison_Comparison{compare("q1", true), compare("q2", true)}, false, false, nil},
		{"a person overrides", both, []*workflowv1alpha1.AnswerComparison_Comparison{compare("q1", false)}, true, true, []string{"gate.override"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := gateService(t)
			usageFact(s)
			write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}, entered("ambiguity"))
			write(t, s, "plan-a", secondOpinion(t, tt.answers, tt.comparisons...)...)
			if tt.overrides {
				write(t, s, "plan-a", &eventsv1alpha1.OverrideRecorded{Person: "michael", Decision: "d", Gate: "ambiguity", Tree: "tree-1", Reason: "r", Plan: "plan-a"})
			}
			keys := projections.Keys{Invocation: "i-3", HeadTree: "tree-1"}
			got, data := decideAsKernel(t, s, question{action: "ambiguity", plan: "plan-a", keys: keys})
			if got.Allow != tt.allow || !slices.Equal(data.GetDeterminingPolicies(), tt.policies) {
				t.Errorf("allow %v by %q (reasons %q), want %v by %q", got.Allow, data.GetDeterminingPolicies(), got.Reasons, tt.allow, tt.policies)
			}
			if !tt.allow {
				expectArbitrate(t, s, keys)
			}
		})
	}
}
