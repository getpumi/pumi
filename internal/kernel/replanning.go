// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"strings"

	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/kernel/workflow"
)

// This file holds what a planning run that is not the plan's first is given of
// the planning before it (decision 0768): the plan's last planning output, which
// the run's output replaces whole, and the answers that a person gave while the
// plan was open. The kernel keeps nothing of it that it cannot rebuild from the
// log.

// lastPlanHeading is the heading of the section of a planning task that gives
// the plan's last planning output.
const lastPlanHeading = "## Your last planning output"

// planAnswer is a person's answer that the planning tasks give, and the
// question of the implementing run that it answers, or "" for the answer to
// any other escalation.
type planAnswer struct {
	question, answer string
}

// planOpen reports whether planning may still change the plan: plan review has
// not passed it, or a replan answer sent it back to planning since.
func (r *planRun) planOpen() bool {
	return !r.reviewed || r.reopened
}

// keepAnswer keeps the person's answer a for the planning tasks when the plan is
// open, or when a, as the first of the new planning, sends it back to planning.
// Any other answer also drops a replan answer whose transition was denied. An
// answer to the approval of an exception is left out, because the sections on
// exceptions give it. It runs after followReplan, which reads whether a sends
// the plan back.
func (r *planRun) keepAnswer(a *eventsv1alpha1.EscalationResolved) {
	kept := planAnswer{answer: a.GetAnswer()}
	if r.replan {
		kept.question = r.stopQuestion
	}
	switch {
	case !r.planOpen() && r.replan:
		r.planAnswers = []planAnswer{kept}
	case !r.planOpen():
		r.planAnswers = nil
	case !r.waitingApproval && kept.answer != "":
		r.planAnswers = append(r.planAnswers, kept)
	}
}

// followPlanMove records that the plan fired t: a planReview transition closes
// the plan, and its kept answers go, and a transition for a replan answer opens
// it again (decisions 0328 and 0768). The kernel calls it as it fires the
// transition, because the run that the transition requests is the first that it
// holds for, and again as it reads it from the log; the second call changes
// nothing.
func (r *planRun) followPlanMove(t workflow.Transition) {
	switch {
	case t.Action == planReviewAction:
		r.reviewed, r.reopened, r.planAnswers = true, false, nil
	case t.Replan:
		r.reopened = true
	}
}

// answersSection returns the section of an agent task that gives a person's
// answers, after a blank line: for a planning run, the kept ones, oldest first,
// each with the implementer's question that it answers, if any (decision 0768);
// for any other run, or with none kept, the answer that no agent run has used
// yet (decision 0170). It returns nothing when there is none.
func (r *planRun) answersSection(inv *workflowv1alpha1.Invoke) string {
	if inv.GetOutputMessage() != string(planningOutput) || len(r.planAnswers) == 0 {
		if r.answer == "" {
			return ""
		}
		return "\n" + r.answerSection()
	}
	var b strings.Builder
	b.WriteString("\n")
	b.WriteString("## A person's answer\n")
	for _, a := range r.planAnswers {
		quoteAnswer(&b, a.question, a.answer)
	}
	if len(r.planAnswers) > 1 {
		b.WriteString("\nWhere two answers differ, follow the later one.\n")
	}
	return b.String()
}

// lastPlanSection returns the section of a planning task that gives the plan's
// last planning output whole, with the open questions that no second opinion
// answered yet; the section on the second opinion gives the others (decision
// 0768).
func (r *planRun) lastPlanSection() string {
	var b strings.Builder
	b.WriteString(lastPlanHeading + "\n")
	b.WriteString("\nAn earlier planning run of this plan reported the output below. Your output replaces it whole, so give again everything in it that still holds, not only what you change.\n")
	r.writePlan(&b, "The changes to the rough definition of done and to the background:")
	var noTest, tasks []string
	for _, n := range r.noTest {
		noTest = append(noTest, code(n.GetRequirementId())+": "+oneLine(n.GetReason()))
	}
	for _, t := range r.tasksForAPerson {
		tasks = append(tasks, code(t.GetTask())+": "+oneLine(t.GetText()))
	}
	list(&b, "The requirements with no test, each with the reason:", noTest)
	list(&b, "The tasks for a person:", tasks)
	if !r.comparisonFresh {
		questions := make([]string, 0, len(r.questions))
		for _, q := range r.questions {
			questions = append(questions, questionItem(q))
		}
		list(&b, "The open questions that no second opinion has answered:", questions)
	}
	return b.String()
}
