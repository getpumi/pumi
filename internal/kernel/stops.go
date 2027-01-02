// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"fmt"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/internal/kernel/workflow"
)

// What an implementing run's stop does to a plan: a question for a person
// escalates at once, what is left of an unfinished change fails the run
// (decision 0631), and the person's answer resumes implementing or sends the
// plan back to planning (decision 0632), whose next run starts from the tree
// the run stopped with (decision 0633).

// stopOf returns the stop of the output out, of the message named message,
// or nil when the message has no field stop, the output does not parse or its
// stop holds neither a question nor what is left.
func stopOf(message, out string) *workflowv1alpha1.Stop {
	mt, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName(message))
	if err != nil {
		return nil
	}
	fd := mt.Descriptor().Fields().ByName("stop")
	if fd == nil || fd.Message() == nil || fd.Message().FullName() != (&workflowv1alpha1.Stop{}).ProtoReflect().Descriptor().FullName() {
		return nil
	}
	m := mt.New().Interface()
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal([]byte(out), m); err != nil || !m.ProtoReflect().Has(fd) {
		return nil
	}
	s, _ := m.ProtoReflect().Get(fd).Message().Interface().(*workflowv1alpha1.Stop)
	if s.GetQuestion() == "" && s.GetLeft() == "" {
		return nil
	}
	return s
}

// followStop records the stop of res, the result of the invocation whose
// document is doc, and reports true when the output of an agent run has one.
// Such an output is a request, and the rest of it is only as far as the work
// got, so the plan keeps none of it (decision 0631).
func (k *kernel) followStop(res *eventsv1alpha1.InvocationResult, doc *runnerv1alpha1.Invocation) bool {
	if doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_AGENT_RUN {
		return false
	}
	s := stopOf(doc.GetOutputMessage(), res.GetOutput())
	if s == nil {
		return false
	}
	k.stops[res.GetInvocation()] = s
	return true
}

// markStopped records the run invocation of state, which succeeded with a stop,
// as the plan's stopped run, with its tree, or its input tree when it has none,
// so that the next run of the state continues from it (decisions 0348 and
// 0633), and reports whether it had a stop. Its tree is not the plan's tree.
func (r *planRun) markStopped(invocation, state, tree string, haveTree bool) bool {
	s := r.k.stops[invocation]
	if s == nil {
		return false
	}
	if !haveTree {
		tree = r.k.documents[invocation].GetInput().GetTree()
	}
	questioned := r.asksQuestion(state, s)
	r.stopped = &stoppedRun{invocation: invocation, tree: tree, outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, state: state, stop: s, questioned: questioned}
	if questioned {
		r.stopQuestion = s.GetQuestion()
	}
	return true
}

// asksQuestion reports whether the stop s of a run of state goes to a person
// as a question: it has one and the state has a transition on questioned
// (decision 0631). A stop that has both a question and what is left asks the
// question.
func (r *planRun) asksQuestion(state string, s *workflowv1alpha1.Stop) bool {
	return s.GetQuestion() != "" && r.canTry(state, workflow.Questioned, "")
}

// checkStop returns the trigger that the stop s of the plan's last invocation
// fires: questioned for a question when the plan's state has a transition on
// it, and otherwise failed, so that what is left is retried and a question that
// the state cannot ask fails the run (decision 0631).
func (r *planRun) checkStop(s *workflowv1alpha1.Stop) workflow.Trigger {
	if r.asksQuestion(r.state, s) {
		return workflow.Questioned
	}
	return workflow.Failed
}

// followReplan takes the person's answer a: with replan, the plan goes back to
// planning, which starts from the tree that the stopped run left, so that the
// plan's next implementing run starts from that tree too (decisions 0632 and
// 0633). A planning run that succeeds from that tree credits the stopped run
// with its work, as a retry that continues it does (decision 0532).
//
// Once an archive step of the plan succeeded, its change is archived, and
// an answer with replan resumes the state as one without it (decision 0672).
func (r *planRun) followReplan(a *eventsv1alpha1.EscalationResolved) {
	r.replan = a.GetReplan() && r.replanOpen()
	if r.replan && r.stopped != nil {
		r.head = r.stopped.tree
	}
}

// skipsReplan reports whether the kernel skips the transition t on trigger:
// one for an answer that sends the plan back to planning, unless the plan's
// last answer did, and, after such an answer, every other transition on it
// but escalate (decision 0632).
func (r *planRun) skipsReplan(t workflow.Transition, trigger string) bool {
	if t.Replan {
		return !r.replan
	}
	return r.replan && trigger == string(workflow.Event(events.TypeEscalationResolved)) && t.Action != escalate
}

// canReplan reports whether the state has a transition for an answer that
// sends the plan back to planning (decision 0632), while no archive step of
// the plan has succeeded (decision 0672).
func (r *planRun) canReplan(state string) bool {
	if !r.replanOpen() {
		return false
	}
	for _, t := range r.wf.Transitions() {
		if t.Replan && t.State == state && t.Holds(r.k.cfg.Project.ArchiveStep) {
			return true
		}
	}
	return false
}

// replanOpen reports whether an answer may still send the plan back to
// planning: not once an archive step of the plan succeeded, because its
// change is archived (decision 0672).
func (r *planRun) replanOpen() bool {
	return r.archived == ""
}

// stopReason returns the question of an escalation into target on trigger
// after a stop of the plan's last invocation, or "" when there is none: the
// run's question with how to answer it, or what the run said is left
// (decisions 0631 and 0632).
func (r *planRun) stopReason(trigger, target string) string {
	s := r.k.stops[r.invocation]
	switch {
	case s == nil:
		return ""
	case trigger == string(workflow.Questioned):
		q := fmt.Sprintf("The invocation %s of the state %s stopped with a question for a person (decision 0631): %s Answer with `f31 answer %s <answer>`, which goes to the next run of the state",
			r.invocation, r.state, s.GetQuestion(), r.plan)
		if r.canReplan(target) {
			q += fmt.Sprintf(", or with `f31 answer --replan %s <answer>`, which sends the plan back to planning with the question and the answer (decision 0632)", r.plan)
		}
		return q + "." + leftReason(s)
	case trigger == string(workflow.Failed) && s.GetQuestion() != "":
		return " The run stopped with a question, but its state cannot ask one: " + s.GetQuestion() + " (decision 0631)." + leftReason(s)
	case trigger == string(workflow.Failed):
		return leftReason(s)
	}
	return ""
}

// leftReason returns the sentence of an escalation's question that says what
// the stop s said is left, or "" when it said nothing (decision 0631).
func leftReason(s *workflowv1alpha1.Stop) string {
	if s.GetLeft() == "" {
		return ""
	}
	return " The run said what is left: " + s.GetLeft() + " (decision 0631)."
}
