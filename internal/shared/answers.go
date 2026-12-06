// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package shared

import (
	"slices"

	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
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
