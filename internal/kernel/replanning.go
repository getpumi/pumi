// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"strings"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/internal/kernel/workflow"
)

// This file holds how a plan is planned again: when planning may still change
// the plan, and what each later planning run is given of the planning before it
// (decisions 0768 and 0769): the plan's last planning output, which the run's output
// replaces whole, and the answers that a person gave while the plan was open. The
// kernel keeps nothing of it that it cannot rebuild from the log.

// answerHeading is the heading of the section of an agent task that gives a
// person's answer.
const answerHeading = "## A person's answer"

// lastPlanHeading is the heading of the section of a planning task that gives
// the plan's last planning output.
const lastPlanHeading = "## Your last planning output"

// openSpecHeading is the heading of the section of a planning task that says that
// the plan's requirements are open again.
const openSpecHeading = "## The requirements are open again"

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

// keepAnswer keeps the person's answer a for the planning tasks: one that sends
// the plan back to planning as the first of the new planning, with the question
// that it answers, and any other while the plan is open. While the plan is not
// open, any other answer drops a replan answer whose transition was denied. An
// answer to the approval of an exception is left out, because the sections on
// exceptions give it. It runs after followReplan, which reads whether a sends
// the plan back.
func (r *planRun) keepAnswer(a *eventsv1alpha1.EscalationResolved) {
	kept := planAnswer{answer: a.GetAnswer()}
	if r.replan {
		kept.question = r.stopQuestion
	}
	switch {
	case r.replan:
		r.planAnswers = []planAnswer{kept}
	case !r.planOpen():
		r.planAnswers = nil
	case !r.waitingApproval && kept.answer != "":
		r.planAnswers = append(r.planAnswers, kept)
	}
}

// fixedPaths returns the path patterns that the agent run that inv asks for may
// not write once plan review has passed the plan: the requirements of the plan's
// change, in the spec deltas under openspec/changes/<plan>/specs/ (decision
// 0328). It returns none before that, and none for a planning run after a replan
// answer, until plan review passes the plan again (decision 0769).
func (r *planRun) fixedPaths(inv *workflowv1alpha1.Invoke) []string {
	if !r.reviewed || (r.reopened && inv.GetOutputMessage() == string(planningOutput)) {
		return nil
	}
	return []string{"openspec/changes/" + r.plan + "/specs/**"}
}

// followMove records that the plan fired a planReview transition or one for a
// replan answer, which the kernel finds by the transition's from-state, trigger
// and to-state in the workflow, so that it also finds one fired before a restart
// (decisions 0328 and 0768).
func (k *kernel) followMove(tf *eventsv1alpha1.TransitionFired) {
	r, ok := k.plans[tf.GetPlan()]
	if !ok || r.refinement {
		return
	}
	for _, t := range k.cfg.Workflow.Transitions() {
		if (t.Action == planReviewAction || t.Replan) && t.Target == tf.GetToState() && string(t.Trigger) == tf.GetTrigger() && k.inState(tf.GetFromState(), t.State) {
			r.followPlanMove(t)
			return
		}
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

// answerSection returns the section of the task of an agent run of the plan
// after a person answered its escalation, until an agent run reports an
// output: the person's answer (decision 0170).
func (r *planRun) answerSection() string {
	var b strings.Builder
	b.WriteString(answerHeading + "\n")
	quoteAnswer(&b, r.stopQuestion, r.answer)
	return b.String()
}

// quoteAnswer writes a person's answer, after the question of the implementing
// run that it answers, unless that is empty.
func quoteAnswer(b *strings.Builder, question, answer string) {
	if question != "" {
		quote(b, "An implementing run of the plan stopped with this question for a person (decision 0631):", question)
	}
	quote(b, "The plan stopped and waited for a person, who answered as follows. Follow the answer in this run:", answer)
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
	b.WriteString(answerHeading + "\n")
	for _, a := range r.planAnswers {
		quoteAnswer(&b, a.question, a.answer)
	}
	if len(r.planAnswers) > 1 {
		b.WriteString("\nWhere two answers differ, follow the later one.\n")
	}
	return b.String()
}

// openSpecSection returns the section of a planning task after a replan answer
// that says that the run may change the requirements that plan review fixed,
// which the task text says no agent may write again (decision 0769).
func openSpecSection() string {
	return openSpecHeading + "\n\n" +
		"Plan review passed an earlier plan, and a person's answer has sent the plan back to planning since. " +
		"In place of the rule that no agent may write the requirements again after plan review passes the plan, " +
		"you may change the requirements and scenarios in the change's spec deltas where the person's answer needs it, until plan review passes the new plan. " +
		"Keep the spec deltas, the change's `tasks.md` and your plan in agreement.\n"
}

// lastPlanSection returns the section of a planning task that gives the plan's
// last planning output whole, with the open questions until a compare run
// compared the second opinion's answers; the section on the second opinion gives
// them after that (decision 0768).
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
		list(&b, "The open questions, each with the second opinion's answer when it gave one that no compare run has compared yet:", r.uncomparedQuestions())
	}
	return b.String()
}

// uncomparedQuestions returns one line about each open question of the plan's
// last planning output: the planning agent's answer, and the second opinion's
// when it gave one, as after a compare run that reported no result.
func (r *planRun) uncomparedQuestions() []string {
	answers := r.opinionAnswers()
	items := make([]string, 0, len(r.questions))
	for _, q := range r.questions {
		item := questionItem(q)
		if a, ok := answers[q.GetId()]; ok {
			item += "; the second opinion's answer: " + oneLine(a.GetAnswer())
		}
		items = append(items, item)
	}
	return items
}
