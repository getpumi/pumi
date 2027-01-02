// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"slices"
	"strings"
	"testing"

	"github.com/cedar-policy/cedar-go"
	"google.golang.org/protobuf/proto"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
)

const (
	planningMessage     = "form31.workflow.v1alpha1.PlanningOutput"
	implementingMessage = "form31.workflow.v1alpha1.ImplementationOutput"
	planReviewMessage   = "form31.workflow.v1alpha1.PlanReviewOutput"
)

// byMaker sets the maker that the results among evs record, and returns evs.
func byMaker(maker string, evs []proto.Message) []proto.Message {
	for _, e := range evs {
		if r, ok := e.(*eventsv1alpha1.InvocationResult); ok {
			r.Maker = maker
		}
	}
	return evs
}

// plannedByAnthropic is the planning run i-0 with a result that lists the
// question q1 and records the maker Anthropic.
func plannedByAnthropic(t *testing.T) []proto.Message {
	t.Helper()
	out := &workflowv1alpha1.PlanningOutput{Plan: "p", Questions: []*workflowv1alpha1.PlanningOutput_Question{{Id: "q1", Text: "a?", AgentAnswer: "a"}}}
	return byMaker("Anthropic", judgeRun(t, "i-0", planningMessage, "planner", out))
}

// implementedByAnthropic is the implementing run i-0 with a result that
// records the maker Anthropic.
func implementedByAnthropic(t *testing.T) []proto.Message {
	t.Helper()
	return byMaker("Anthropic", judgeRun(t, "i-0", implementingMessage, "implementer", &workflowv1alpha1.ImplementationOutput{Summary: "s"}))
}

// reviewBy is a plan review run inv with the verdict v that records the maker.
func reviewBy(t *testing.T, inv, maker string, v workflowv1alpha1.PlanReviewOutput_Verdict) []proto.Message {
	t.Helper()
	return byMaker(maker, judgeRun(t, inv, planReviewMessage, "plan-reviewer", &workflowv1alpha1.PlanReviewOutput{Verdict: v, Points: passed()}))
}

// auditBy is an audit run inv with the verdict v that records the maker.
func auditBy(t *testing.T, inv, maker string, v eventsv1alpha1.VerdictRecorded_Verdict) []proto.Message {
	t.Helper()
	return byMaker(maker, auditRun(t, inv, v))
}

// opinionBy is the round of the second opinion run i-1, which answers q1 and
// records the maker, and of the compare run i-2, which reports that the answers
// to q1 agree.
func opinionBy(t *testing.T, maker string) [][]proto.Message {
	t.Helper()
	answers := []*workflowv1alpha1.SecondOpinion_Answer{{QuestionId: "q1", Answer: "a", Evidence: proof()}}
	compared := &workflowv1alpha1.AnswerComparison{Comparisons: []*workflowv1alpha1.AnswerComparison_Comparison{{QuestionId: "q1", Agree: true, Reason: "r", Evidence: proof()}}}
	return [][]proto.Message{
		byMaker(maker, judgeRun(t, "i-1", "form31.workflow.v1alpha1.SecondOpinion", "second-opinion", &workflowv1alpha1.SecondOpinion{Answers: answers})),
		judgeRun(t, "i-2", "form31.workflow.v1alpha1.AnswerComparison", "comparer", compared),
	}
}

// makerCase is a gate of plan-a that the profile's maker settings decide: plan-a
// has the work runs, enters the gate and has the runs of the round.
type makerCase struct {
	name string
	gate string
	// otherMaker is the gate's otherMaker, empty when the profile gives none,
	// distinct its distinctMakers, reviewers its reviewers setting and warnCap
	// the profile's warnings cap.
	otherMaker string
	distinct   bool
	reviewers  int64
	warnCap    int64
	// open is the number of warnings that are open before the decision.
	open int
	// response is the gate's response, empty when the profile gives none.
	response string
	work     []proto.Message
	round    [][]proto.Message
	// allow is whether the gate allows, by the policies that determine it, and
	// warnings the gates that the log's warnings name after the decision, which
	// are those of a warned decision.
	allow    bool
	by       []string
	warnings []string
	// message is a text that the message of each warning of the case's gate
	// holds, when it is not empty.
	message string
	// retry is "allowed" or "denied" when the retry of the gate's state is
	// asked as well, and empty when it is not.
	retry string
}

// run decides the case's gate and fails the test unless the decision is the
// case's.
func (c makerCase) run(t *testing.T) {
	t.Helper()
	s := gateService(t)
	usageFact(s)
	s.cfg.Settings.MaxAttempts = map[string]int64{c.gate: 2}
	s.cfg.Settings.Reviewers = map[string]int64{c.gate: max(c.reviewers, 1)}
	s.cfg.Settings.WarningsCap = c.warnCap
	if c.otherMaker != "" {
		s.cfg.Settings.OtherMaker = map[string]string{c.gate: c.otherMaker}
	}
	if c.response != "" {
		s.cfg.Settings.Responses = map[string]string{c.gate: c.response}
	}
	if c.distinct {
		s.cfg.Settings.DistinctMakers = map[string]bool{c.gate: true}
	}
	write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
	write(t, s, "plan-a", c.work...)
	write(t, s, "plan-a", entered(c.gate))
	keys := writeRounds(t, s, c.round)
	for range c.open {
		raise(t, s)
	}
	got, data := decideAndAppend(t, s, question{action: c.gate, plan: "plan-a", keys: keys})
	if got.Allow != c.allow || !slices.Equal(data.GetDeterminingPolicies(), c.by) {
		t.Errorf("the gate: allow %v by %q (reasons %q), want %v by %q", got.Allow, data.GetDeterminingPolicies(), got.Reasons, c.allow, c.by)
	}
	if got.Warned != (len(c.warnings) > 0) {
		t.Errorf("the decision is warned: %v, want %v", got.Warned, len(c.warnings) > 0)
	}
	c.checkWarnings(t, s)
	if c.retry != "" {
		retry, _ := decideAsKernel(t, s, question{action: "retry", plan: "plan-a", keys: keys})
		if retry.Allow != (c.retry == "allowed") {
			t.Errorf("the retry: allow %v (reasons %q), want %s", retry.Allow, retry.Reasons, c.retry)
		}
	}
}

// checkWarnings fails the test unless the log's warnings of the case's gate
// are the case's warnings, each holding the case's message when it has one.
func (c makerCase) checkWarnings(t *testing.T, s *Service) {
	t.Helper()
	var warned []string
	for _, gate := range warnedGates(t, s) {
		if gate == c.gate {
			warned = append(warned, gate)
		}
	}
	if !slices.Equal(warned, c.warnings) {
		t.Errorf("the log has the warnings of %q, want %q", warned, c.warnings)
	}
	if c.message == "" {
		return
	}
	found, _ := warningsIn(t, s)
	for _, w := range found {
		if w.GetGate() == c.gate && !strings.Contains(w.GetMessage(), c.message) {
			t.Errorf("the warning's message is %q, want it to hold %q", w.GetMessage(), c.message)
		}
	}
}

// runMakerCases runs each case as a test of its own.
func runMakerCases(t *testing.T, cases []makerCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, c.run)
	}
}

// Verifies: MKR-005
func TestAGateThatEnforcesAnotherMakerDoesNotCountASameMakerPass(t *testing.T) {
	t.Parallel()
	pass, fail := workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, workflowv1alpha1.PlanReviewOutput_VERDICT_FAIL
	auditPass, auditFail := eventsv1alpha1.VerdictRecorded_VERDICT_PASS, eventsv1alpha1.VerdictRecorded_VERDICT_FAIL
	enforce := func(c makerCase) makerCase {
		c.otherMaker, c.warnCap = "enforce", 2
		return c
	}
	runMakerCases(t, []makerCase{
		enforce(makerCase{
			name: "a plan review from the same maker", gate: "planReview", reviewers: 1,
			work: plannedByAnthropic(t), round: [][]proto.Message{reviewBy(t, "i-1", "Anthropic", pass)},
			retry: "denied",
		}),
		enforce(makerCase{
			name: "a plan review from another maker", gate: "planReview", reviewers: 1, allow: true, by: []string{"gate.planReview"},
			work: plannedByAnthropic(t), round: [][]proto.Message{reviewBy(t, "i-1", "OpenAI", pass)},
		}),
		enforce(makerCase{
			name: "a same-maker audit fails the tree", gate: "conformance", reviewers: 2,
			work: implementedByAnthropic(t), round: [][]proto.Message{auditBy(t, "i-1", "OpenAI", auditPass), auditBy(t, "i-2", "Anthropic", auditFail)},
			retry: "allowed",
		}),
		enforce(makerCase{
			name: "an audit from the same maker that passes", gate: "conformance", reviewers: 1,
			work: implementedByAnthropic(t), round: [][]proto.Message{auditBy(t, "i-1", "Anthropic", auditPass)},
			retry: "denied",
		}),
		enforce(makerCase{
			name: "a same-maker review that fails the plan", gate: "planReview", reviewers: 1,
			work: plannedByAnthropic(t), round: [][]proto.Message{reviewBy(t, "i-1", "Anthropic", fail)},
			retry: "allowed",
		}),
		enforce(makerCase{
			name: "a second opinion from the same maker", gate: "ambiguity",
			work: plannedByAnthropic(t), round: opinionBy(t, "Anthropic"),
		}),
		enforce(makerCase{
			name: "a second opinion from another maker", gate: "ambiguity", allow: true, by: []string{"gate.ambiguity"},
			work: plannedByAnthropic(t), round: opinionBy(t, "OpenAI"),
		}),
	})
}

// Verifies: MKR-006
func TestAGateThatWarnsOnASameMakerPassCountsItWithAWarning(t *testing.T) {
	t.Parallel()
	pass, fail := workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, workflowv1alpha1.PlanReviewOutput_VERDICT_FAIL
	auditPass := eventsv1alpha1.VerdictRecorded_VERDICT_PASS
	warn := func(c makerCase) makerCase {
		c.otherMaker = "warn"
		if c.warnCap == 0 {
			c.warnCap = 2
		}
		return c
	}
	sameMaker := func(gate string) []string { return []string{"gate." + gate + ".sameMaker"} }
	// The warning says that the gate passed the tree, but that not every
	// judge that passed it is known to be of another maker, rather than that
	// it did not pass it.
	const passedBySameMaker = "passed the tree tree-1 of the plan plan-a, but not every judge that passed it is known to be of another maker than the work's"
	runMakerCases(t, []makerCase{
		warn(makerCase{
			name: "a plan review from the same maker", gate: "planReview", reviewers: 1, allow: true, by: sameMaker("planReview"), warnings: []string{"planReview"},
			message: passedBySameMaker,
			work:    plannedByAnthropic(t), round: [][]proto.Message{reviewBy(t, "i-1", "Anthropic", pass)},
		}),
		warn(makerCase{
			name: "a plan review from the same maker at a warned gate", gate: "planReview", response: "warn", reviewers: 1, allow: true,
			by: []string{"gate.planReview.sameMaker", "gate.warn"}, warnings: []string{"planReview"}, message: passedBySameMaker,
			work: plannedByAnthropic(t), round: [][]proto.Message{reviewBy(t, "i-1", "Anthropic", pass)},
		}),
		warn(makerCase{
			name: "a plan review from another maker", gate: "planReview", reviewers: 1, allow: true, by: []string{"gate.planReview"},
			work: plannedByAnthropic(t), round: [][]proto.Message{reviewBy(t, "i-1", "OpenAI", pass)},
		}),
		warn(makerCase{
			name: "an audit from another maker", gate: "conformance", reviewers: 1, allow: true, by: []string{"gate.conformance"},
			work: implementedByAnthropic(t), round: [][]proto.Message{auditBy(t, "i-1", "OpenAI", auditPass)},
		}),
		warn(makerCase{
			name: "an audit from the same maker", gate: "conformance", reviewers: 1, allow: true, by: sameMaker("conformance"), warnings: []string{"conformance"},
			message: passedBySameMaker,
			work:    implementedByAnthropic(t), round: [][]proto.Message{auditBy(t, "i-1", "Anthropic", auditPass)},
		}),
		warn(makerCase{
			name: "the warnings are at the cap", gate: "conformance", reviewers: 1, warnCap: 1, open: 1,
			work: implementedByAnthropic(t), round: [][]proto.Message{auditBy(t, "i-1", "Anthropic", auditPass)},
		}),
		warn(makerCase{
			name: "a second opinion from the same maker", gate: "ambiguity", allow: true, by: sameMaker("ambiguity"), warnings: []string{"ambiguity"},
			message: passedBySameMaker,
			work:    plannedByAnthropic(t), round: opinionBy(t, "Anthropic"),
		}),
		warn(makerCase{
			name: "a second opinion from another maker", gate: "ambiguity", allow: true, by: []string{"gate.ambiguity"},
			work: plannedByAnthropic(t), round: opinionBy(t, "OpenAI"),
		}),
		warn(makerCase{
			name: "a same-maker review fails the plan", gate: "planReview", reviewers: 1, retry: "allowed",
			work: plannedByAnthropic(t), round: [][]proto.Message{reviewBy(t, "i-1", "Anthropic", fail)},
		}),
		warn(makerCase{
			name: "a judge that recorded no maker", message: passedBySameMaker, gate: "planReview", reviewers: 1, allow: true, by: sameMaker("planReview"), warnings: []string{"planReview"},
			work: plannedByAnthropic(t), round: [][]proto.Message{reviewBy(t, "i-1", "", pass)},
		}),
		warn(makerCase{
			name: "two reviews, one from another maker", message: passedBySameMaker, gate: "planReview", reviewers: 2, allow: true, by: sameMaker("planReview"), warnings: []string{"planReview"},
			work: plannedByAnthropic(t), round: [][]proto.Message{reviewBy(t, "i-1", "Anthropic", pass), reviewBy(t, "i-2", "OpenAI", pass)},
		}),
	})
}

// Verifies: MKR-007
func TestADistinctMakersGateNeedsPassesFromEnoughMakers(t *testing.T) {
	t.Parallel()
	pass := workflowv1alpha1.PlanReviewOutput_VERDICT_PASS
	audit := eventsv1alpha1.VerdictRecorded_VERDICT_PASS
	two := func(c makerCase, otherMaker string, distinct bool) makerCase {
		c.otherMaker, c.distinct, c.reviewers, c.warnCap = otherMaker, distinct, 2, 2
		return c
	}
	reviews := func(first, second string) [][]proto.Message {
		return [][]proto.Message{reviewBy(t, "i-1", first, pass), reviewBy(t, "i-2", second, pass)}
	}
	audits := [][]proto.Message{auditBy(t, "i-1", "OpenAI", audit), auditBy(t, "i-2", "OpenAI", audit)}
	runMakerCases(t, []makerCase{
		two(makerCase{
			name: "two reviews from one maker", gate: "planReview",
			work: plannedByAnthropic(t), round: reviews("OpenAI", "OpenAI"),
		}, "off", true),
		two(makerCase{
			name: "two reviews from two makers", gate: "planReview", allow: true, by: []string{"gate.planReview"},
			work: plannedByAnthropic(t), round: reviews("Anthropic", "OpenAI"),
		}, "off", true),
		two(makerCase{
			name: "distinct makers not required", gate: "conformance", allow: true, by: []string{"gate.conformance"},
			work: implementedByAnthropic(t), round: audits,
		}, "off", false),
		two(makerCase{
			name: "distinct makers required of the audits", gate: "conformance",
			work: implementedByAnthropic(t), round: audits,
		}, "off", true),
		two(makerCase{
			name: "under enforce two passes from another maker that recorded the same maker", gate: "planReview",
			work: plannedByAnthropic(t), round: reviews("OpenAI", "OpenAI"),
		}, "enforce", true),
		two(makerCase{
			name: "under enforce only one pass is from another maker", gate: "planReview",
			work: plannedByAnthropic(t), round: reviews("Anthropic", "OpenAI"),
		}, "enforce", true),
		two(makerCase{
			name: "under enforce two other makers", gate: "planReview", allow: true, by: []string{"gate.planReview"},
			work: plannedByAnthropic(t), round: reviews("Google", "OpenAI"),
		}, "enforce", true),
		two(makerCase{
			name: "under warn two makers, one of the work's maker", gate: "planReview", allow: true,
			by: []string{"gate.planReview.sameMaker"}, warnings: []string{"planReview"},
			work: plannedByAnthropic(t), round: reviews("Anthropic", "OpenAI"),
		}, "warn", true),
	})
}

// Verifies: MKR-001
func TestWithNoMakerSettingTheDecisionsReadOtherMakerOffAndNoDistinctMakers(t *testing.T) {
	t.Parallel()
	values := Settings{}.values("planReview")
	if got := values["otherMaker"]; got != cedar.String("off") {
		t.Errorf("otherMaker = %v, want off", got)
	}
	if got := values["distinctMakers"]; got != cedar.Boolean(false) {
		t.Errorf("distinctMakers = %v, want false", got)
	}
	set := Settings{OtherMaker: map[string]string{"planReview": "enforce"}, DistinctMakers: map[string]bool{"planReview": true}}
	if got := set.values("planReview"); got["otherMaker"] != cedar.String("enforce") || got["distinctMakers"] != cedar.Boolean(true) {
		t.Errorf("otherMaker %v and distinctMakers %v, want enforce and true", got["otherMaker"], got["distinctMakers"])
	}
	if got := set.values("conformance"); got["otherMaker"] != cedar.String("off") || got["distinctMakers"] != cedar.Boolean(false) {
		t.Errorf("otherMaker %v and distinctMakers %v of a gate with no setting, want off and false", got["otherMaker"], got["distinctMakers"])
	}
	// With the settings of no profile, a same-maker pass counts and records no
	// warning.
	runMakerCases(t, []makerCase{{
		name: "a same-maker pass with no profile", gate: "planReview", reviewers: 1, warnCap: 2, allow: true, by: []string{"gate.planReview"},
		work: plannedByAnthropic(t), round: [][]proto.Message{reviewBy(t, "i-1", "Anthropic", workflowv1alpha1.PlanReviewOutput_VERDICT_PASS)},
	}})
}
