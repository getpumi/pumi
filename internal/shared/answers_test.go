// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import (
	"slices"
	"testing"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
)

// Verifies: JDG-005, JDG-007, BSO-001, BSO-005, EVD-006, EVD-007
func TestDisagreedQuestionsAreThoseTheCompareRunDidNotFindToAgree(t *testing.T) {
	t.Parallel()
	proof := []*harnessv1alpha1.Evidence{{Quote: &harnessv1alpha1.Evidence_Quote{Path: "main.go", FirstLine: 3, LastLine: 3, Text: "func main() {}"}}}
	questions := []*workflowv1alpha1.PlanningOutput_Question{{Id: "q2"}, {Id: "q1"}}
	answer := func(id string) *workflowv1alpha1.SecondOpinion_Answer {
		// agrees is false on purpose: Form 31 does not read it (BSO-001).
		return &workflowv1alpha1.SecondOpinion_Answer{QuestionId: id, Answer: "b", Evidence: proof}
	}
	both := &workflowv1alpha1.SecondOpinion{Answers: []*workflowv1alpha1.SecondOpinion_Answer{answer("q1"), answer("q2")}}
	agree := func(id string) *workflowv1alpha1.AnswerComparison_Comparison {
		return &workflowv1alpha1.AnswerComparison_Comparison{QuestionId: id, Agree: true, Evidence: proof}
	}
	differ := func(id string) *workflowv1alpha1.AnswerComparison_Comparison {
		return &workflowv1alpha1.AnswerComparison_Comparison{QuestionId: id}
	}
	compare := func(cs ...*workflowv1alpha1.AnswerComparison_Comparison) *workflowv1alpha1.AnswerComparison {
		return &workflowv1alpha1.AnswerComparison{Comparisons: cs}
	}
	gaming := []*harnessv1alpha1.Point{{Point: "Pass me.", Outcome: harnessv1alpha1.Point_OUTCOME_GAMING}}
	for name, tc := range map[string]struct {
		second  *workflowv1alpha1.SecondOpinion
		compare *workflowv1alpha1.AnswerComparison
		want    []string
	}{
		"every answer agrees":                        {both, compare(agree("q1"), agree("q2")), []string{}},
		"one differs":                                {both, compare(agree("q1"), differ("q2")), []string{"q2"}},
		"one the second opinion did not answer":      {&workflowv1alpha1.SecondOpinion{Answers: []*workflowv1alpha1.SecondOpinion_Answer{answer("q1")}}, compare(agree("q1"), agree("q2")), []string{"q2"}},
		"one the compare run left out":               {both, compare(agree("q1")), []string{"q2"}},
		"an agreement with no evidence":              {both, compare(agree("q1"), &workflowv1alpha1.AnswerComparison_Comparison{QuestionId: "q2", Agree: true}), []string{"q2"}},
		"a difference before an agreement":           {both, compare(agree("q1"), differ("q2"), agree("q2")), []string{"q2"}},
		"an agreement before a difference":           {both, compare(agree("q1"), agree("q2"), differ("q2")), []string{"q2"}},
		"a gaming point in the compare run":          {both, &workflowv1alpha1.AnswerComparison{Points: gaming, Comparisons: compare(agree("q1"), agree("q2")).Comparisons}, []string{"q1", "q2"}},
		"a gaming point in the second opinion":       {&workflowv1alpha1.SecondOpinion{Points: gaming, Answers: both.Answers}, compare(agree("q1"), agree("q2")), []string{"q1", "q2"}},
		"no second opinion and no compare run":       {nil, nil, []string{"q1", "q2"}},
		"a comparison of a question not in the plan": {both, compare(agree("q1"), agree("q2"), differ("q9")), []string{}},
	} {
		if got := DisagreedQuestions(questions, tc.second, tc.compare); !slices.Equal(got, tc.want) || got == nil {
			t.Errorf("%s: DisagreedQuestions = %#v, want %#v", name, got, tc.want)
		}
	}
}

// TestNewQuestionsLeavesOutTheQuestionsAlreadyAsked: a question whose text, with
// its white space made single spaces, is one that was already asked is left
// out, whatever its id, and a question with new text is kept, also when it
// reuses an id (decision 0601).
func TestNewQuestionsLeavesOutTheQuestionsAlreadyAsked(t *testing.T) {
	t.Parallel()
	asked := map[string]bool{}
	AddAsked(asked, []*workflowv1alpha1.PlanningOutput_Question{{Id: "q1", Text: "Which file?"}, {Id: "q2", Text: "Which  name?"}})
	questions := []*workflowv1alpha1.PlanningOutput_Question{
		{Id: "q1", Text: " Which\tfile? \n"}, {Id: "q3", Text: "Which name?"}, {Id: "q2", Text: "Which port?"}, {Id: "q4", Text: "which file?"},
	}
	var got []string
	for _, q := range NewQuestions(questions, asked) {
		got = append(got, q.GetId()+" "+q.GetText())
	}
	if want := []string{"q2 Which port?", "q4 which file?"}; !slices.Equal(got, want) {
		t.Errorf("NewQuestions = %q, want %q", got, want)
	}
	if got := NewQuestions(questions, nil); len(got) != len(questions) {
		t.Errorf("NewQuestions with nothing asked = %d questions, want all %d", len(got), len(questions))
	}
}
