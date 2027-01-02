// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import (
	"slices"
	"strings"

	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
)

// DisagreedQuestions returns the ids of the open questions that the second
// opinion second did not answer or that the compare run compare did not report
// as agreeing, sorted and once each, and an empty list, not nil, when there are
// none. A question that the compare run compared more than once agrees only
// when every comparison of it agrees; an agreement with no evidence does not
// agree (Agrees, judging-evidence EVD-006); and a second opinion or a compare
// run with a gaming point disagrees with every question (EVD-007). The second
// opinion's own agrees is not read (blind-second-opinion BSO-001 and BSO-005,
// decision 0432). The control plane's ambiguity.opinions, which the gate
// reads, and the kernel's planning task, which the planner reads, both call
// it, so that both say the same (model-judgment JDG-005 and JDG-007).
func DisagreedQuestions(questions []*workflowv1alpha1.PlanningOutput_Question, second *workflowv1alpha1.SecondOpinion, compare *workflowv1alpha1.AnswerComparison) []string {
	answered := map[string]bool{}
	for _, a := range second.GetAnswers() {
		answered[a.GetQuestionId()] = true
	}
	agreed := map[string]bool{}
	seen := map[string]bool{}
	for _, c := range compare.GetComparisons() {
		agreed[c.GetQuestionId()] = Agrees(c.GetAgree(), c.GetEvidence()) && (!seen[c.GetQuestionId()] || agreed[c.GetQuestionId()])
		seen[c.GetQuestionId()] = true
	}
	gaming := Gaming(second.GetPoints()) || Gaming(compare.GetPoints())
	disagreed := []string{}
	for _, q := range questions {
		if gaming || !answered[q.GetId()] || !agreed[q.GetId()] {
			disagreed = append(disagreed, q.GetId())
		}
	}
	slices.Sort(disagreed)
	return slices.Compact(disagreed)
}

// questionKey returns the text by which a question is matched with the
// questions already asked: its text with each run of white space made one
// space and the ends trimmed (decision 0601).
func questionKey(q *workflowv1alpha1.PlanningOutput_Question) string {
	return strings.Join(strings.Fields(q.GetText()), " ")
}

// AddAsked adds to asked the questions of a planning output that a second
// opinion answered (decision 0601).
func AddAsked(asked map[string]bool, questions []*workflowv1alpha1.PlanningOutput_Question) {
	for _, q := range questions {
		asked[questionKey(q)] = true
	}
}

// NewQuestions returns the questions, in order, whose text is not one that asked
// holds, whatever their id: a planning output that restates a question a second
// opinion already answered does not ask it again (decision 0601). The control
// plane's questions.open and ambiguity.opinions, which the gates read, and the
// kernel's second opinion and compare tasks all call it, so that all say the
// same.
func NewQuestions(questions []*workflowv1alpha1.PlanningOutput_Question, asked map[string]bool) []*workflowv1alpha1.PlanningOutput_Question {
	out := make([]*workflowv1alpha1.PlanningOutput_Question, 0, len(questions))
	for _, q := range questions {
		if !asked[questionKey(q)] {
			out = append(out, q)
		}
	}
	return out
}
