// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"slices"
	"strings"
	"testing"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	"getpumi.dev/pumi/internal/kernel/workflow"
)

// The stops of an implementing run (decisions 0631 to 0633).

const (
	stopQuestion = "May internal/shared be added to the declared paths?"
	stopLeft     = "TestAttempts still fails: the shared rule is not written."
	// questionOutput and leftOutput are implementation outputs that stop with
	// the question and with what is left, beside a summary that is not used.
	questionOutput = `{"summary":"NOT FINISHED","followUps":[{"work":"w","reason":"r"}],"stop":{"question":"` + stopQuestion + `"}}`
	leftOutput     = `{"summary":"NOT FINISHED","stop":{"left":"` + stopLeft + `"}}`
)

// stoppedIn lets the plan plan and then implement, whose run reports out with
// the tree tree-stop, and fires the transitions on that result, denying the
// actions of deny. It returns what the kernel appended for the result.
func stoppedIn(d *disputed, out string, deny ...string) []*cloudeventsv1.CloudEvent {
	d.t.Helper()
	d.request("planning")
	d.finish(proved(`{"plan":"Build it.","declaredPaths":["internal/cli/**"]}`, opus))
	return d.askFor("implementing", out, "tree-stop", deny...)
}

// answerStop follows a person's answer to the plan's escalation, with replan
// as pumi answer --replan gives it, and fires its transition.
func answerStop(d *disputed, answer string, replan bool) []*cloudeventsv1.CloudEvent {
	d.t.Helper()
	e := answerWith(d.t, answer, replan)
	d.follow(e)
	return d.fire(e)
}

// answerWith returns a person's answer to the escalation of p1, with replan as
// pumi answer --replan gives it.
func answerWith(t *testing.T, answer string, replan bool) *cloudeventsv1.CloudEvent {
	t.Helper()
	e, err := events.New(&eventsv1alpha1.EscalationResolved{Escalation: "raised", Person: "michael", Answer: answer, Replan: replan},
		events.Attributes{ID: "answer-stop", Source: "/person/michael", Subject: "p1", Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// triggersOf returns the trigger of each transition.fired of evs.
func triggersOf(t *testing.T, evs []*cloudeventsv1.CloudEvent) []string {
	t.Helper()
	var out []string
	for _, e := range evs {
		if e.GetType() == events.TypeTransitionFired {
			var f eventsv1alpha1.TransitionFired
			if err := unpack(e, &f); err != nil {
				t.Fatal(err)
			}
			out = append(out, f.GetTrigger())
		}
	}
	return out
}

func TestAnImplementersQuestionEscalatesToAPersonAtOnce(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	evs := stoppedIn(d, questionOutput)
	to, question := firedTo(t, evs)
	if to != "implementing-escalated" {
		t.Fatalf("after the question the plan went to %q, want implementing-escalated", to)
	}
	if got := triggersOf(t, evs); !slices.Equal(got, []string{"questioned"}) {
		t.Errorf("the transitions fired on %v, want questioned", got)
	}
	if !strings.Contains(question, stopQuestion) {
		t.Errorf("the escalation's question does not hold the run's question:\n%s", question)
	}
	if slices.Contains(d.c.calls, "decide:retry") {
		t.Errorf("the kernel decided retry for a question: %v", d.c.calls)
	}
	if d.r.summary != "" || len(d.r.followUps) != 0 {
		t.Errorf("the plan kept the summary %q and the follow-ups %v of a stopped run, want neither", d.r.summary, d.r.followUps)
	}
}

func TestAQuestionInAStateWithNoTransitionOnItFailsTheRun(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := recoveryKernel(t, c)
	// A person answered an earlier escalation, so the next task gives that
	// answer, which must not read as the answer to this question.
	r.answer = "An earlier answer."
	if err := k.fireFor(t.Context(), askRun(t, k, r, "implementing", questionOutput, "tree-stop")); err != nil {
		t.Fatal(err)
	}
	fired := firedOf(t, c)
	if len(fired) == 0 || fired[0].GetTrigger() != "failed" {
		t.Fatalf("the kernel fired %v, want a transition on failed", fired)
	}
	// No person saw the question, so the retry's task does not give it as
	// answered, and says it could not be asked.
	task := taskOfState(t, k, r, "implementing")
	if strings.Contains(task, "a person answered") || strings.Contains(task, "stopped with this question for a person") {
		t.Errorf("the retry's task gives the question as answered:\n%s", task)
	}
	checkTask(t, task, "stopped with a question that its state cannot ask: "+stopQuestion)
}

func TestAStopWithBothAQuestionAndWhatIsLeftAsksTheQuestionAndSaysWhatIsLeft(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	both := `{"stop":{"question":"` + stopQuestion + `","left":"` + stopLeft + `"}}`
	evs := stoppedIn(d, both)
	to, question := firedTo(t, evs)
	if to != "implementing-escalated" {
		t.Fatalf("after a stop with both the plan went to %q, want implementing-escalated", to)
	}
	for _, want := range []string{stopQuestion, stopLeft} {
		if !strings.Contains(question, want) {
			t.Errorf("the escalation's question does not hold %q:\n%s", want, question)
		}
	}
}

func TestOnlyAReplanAnswerTakesTheReplanTransitionAndSkipsTheOthersButEscalate(t *testing.T) {
	t.Parallel()
	resolved := string(workflow.Event(events.TypeEscalationResolved))
	replan := workflow.Transition{Replan: true, Action: "resume"}
	plain := workflow.Transition{Action: "resume"}
	other := workflow.Transition{Action: "retry"}
	esc := workflow.Transition{Action: escalate}
	for _, c := range []struct {
		name    string
		replan  bool
		t       workflow.Transition
		trigger string
		skips   bool
	}{
		{"a plain answer skips the replan transition", false, replan, resolved, true},
		{"a plain answer takes the plain transition", false, plain, resolved, false},
		{"a replan answer takes the replan transition", true, replan, resolved, false},
		{"a replan answer skips the plain transition", true, plain, resolved, true},
		{"a replan answer skips a transition of another action", true, other, resolved, true},
		{"a replan answer keeps escalate", true, esc, resolved, false},
		{"a later trigger after a replan answer is not skipped", true, plain, string(workflow.Failed), false},
	} {
		r := &planRun{replan: c.replan}
		if got := r.skipsReplan(c.t, c.trigger); got != c.skips {
			t.Errorf("%s: skipsReplan = %v, want %v", c.name, got, c.skips)
		}
	}
}

func TestWhatIsLeftFailsTheRunAndTheRetryContinuesItsTree(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	evs := stoppedIn(d, leftOutput)
	if to, _ := firedTo(t, evs); to != "implementing" {
		t.Fatalf("after what is left the plan went to %q, want implementing by retry", to)
	}
	if got := triggersOf(t, evs); !slices.Equal(got, []string{"failed"}) {
		t.Errorf("the transitions fired on %v, want failed", got)
	}
	if got := documentOfState(t, d.k, d.r, "implementing").GetInput().GetTree(); got != "tree-stop" {
		t.Errorf("the retry starts from %q, want the stopped run's tree tree-stop", got)
	}
	checkTask(t, d.nextTask("implementing"), stopLeft)
}

func TestWhatIsLeftIsInTheQuestionWhenTheRetryIsDenied(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	to, question := firedTo(t, stoppedIn(d, leftOutput, "retry"))
	if to != "implementing-escalated" {
		t.Fatalf("after a denied retry the plan went to %q, want implementing-escalated", to)
	}
	if !strings.Contains(question, stopLeft) {
		t.Errorf("the escalation's question does not say what is left:\n%s", question)
	}
}

func TestAnAnswerResumesImplementingFromTheStoppedTree(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	stoppedIn(d, questionOutput)
	if to, _ := firedTo(t, answerStop(d, "No; keep the rule in internal/cli.", false)); to != "implementing" {
		t.Fatalf("after the answer the plan went to %q, want implementing", to)
	}
	if got := documentOfState(t, d.k, d.r, "implementing").GetInput().GetTree(); got != "tree-stop" {
		t.Errorf("the next run starts from %q, want the stopped run's tree tree-stop", got)
	}
	checkTask(t, d.nextTask("implementing"), stopQuestion, "No; keep the rule in internal/cli.", "stopped with a question, which a person answered,")
}

func TestAReplanAnswerSendsThePlanBackToPlanning(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	stoppedIn(d, questionOutput)
	if to, _ := firedTo(t, answerStop(d, "Yes; add internal/shared.", true)); to != "planning" {
		t.Fatalf("after the answer with replan the plan went to %q, want planning", to)
	}
	if got := documentOfState(t, d.k, d.r, "planning").GetInput().GetTree(); got != "tree-stop" {
		t.Errorf("planning starts from %q, want the stopped run's tree tree-stop", got)
	}
	checkTask(t, d.nextTask("planning"), stopQuestion, "Yes; add internal/shared.")
}

func TestADeniedReplanDoesNotResumeImplementing(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	stoppedIn(d, questionOutput)
	e, err := events.New(&eventsv1alpha1.EscalationResolved{Escalation: "raised", Person: "michael", Answer: "Yes.", Replan: true},
		events.Attributes{ID: "answer-stop", Source: "/person/michael", Subject: d.r.plan, Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	d.follow(e)
	if to, _ := firedTo(t, d.fire(e, "resume")); to != "implementing-escalated" {
		t.Errorf("after a denied replan the plan went to %q, want implementing-escalated", to)
	}
}

func TestAStopWithNeitherAQuestionNorWhatIsLeftIsNoStop(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	evs := stoppedIn(d, `{"summary":"Adds the rule.","stop":{}}`)
	if got := triggersOf(t, evs); !slices.Equal(got, []string{"result"}) {
		t.Errorf("the transitions fired on %v, want result", got)
	}
	if d.r.summary != "Adds the rule." {
		t.Errorf("the plan kept the summary %q, want the run's", d.r.summary)
	}
}

func TestAQuestionWithNoTreeContinuesFromTheRunsInputTree(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	d.request("planning")
	d.finish(proved(`{"plan":"Build it.","declaredPaths":["internal/cli/**"]}`, opus))
	d.askFor("implementing", questionOutput, "")
	input := d.k.documents[d.r.invocation].GetInput().GetTree()
	answerStop(d, "No.", false)
	if got := documentOfState(t, d.k, d.r, "implementing").GetInput().GetTree(); got != input || got == "" {
		t.Errorf("the next run starts from %q, want the stopped run's input tree %q", got, input)
	}
}

func TestAnArchivedImplementersQuestionDoesNotOfferAReplan(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	d.request("planning")
	d.finish(proved(`{"plan":"Build it.","declaredPaths":["internal/cli/**"]}`, opus))
	to, question := firedTo(t, d.askFor("archived-implementing", questionOutput, "tree-stop"))
	if to != "archived-implementing-escalated" {
		t.Fatalf("after the question the plan went to %q, want archived-implementing-escalated", to)
	}
	if strings.Contains(question, "--replan") {
		t.Errorf("the question offers --replan in a state that cannot go back to planning:\n%s", question)
	}
}

func TestTheQuestionLeavesTheTasksOnceARunUsedTheAnswer(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	stoppedIn(d, questionOutput)
	answerStop(d, "No.", false)
	d.request("implementing")
	d.finish(proved(`{"summary":"Adds the rule."}`, opus))
	d.follow(answerOf(t, "answer-later", "Go on.", ""))
	task := d.nextTask("implementing")
	checkTask(t, task, "Go on.")
	if strings.Contains(task, stopQuestion) {
		t.Errorf("the task still holds the question that an earlier run used:\n%s", task)
	}
}

// archivedThenStopped lets the plan plan, notes that an archive step of the
// plan succeeded with the tree tree-archived, as under the archive step
// after implementing a rejected plan goes back to implementing with its
// change archived, and lets implementing stop with a question. It returns
// the question.
func archivedThenStopped(d *disputed) string {
	d.t.Helper()
	d.request("planning")
	d.finish(proved(`{"plan":"Build it.","declaredPaths":["internal/cli/**"]}`, opus))
	d.r.archived = "tree-archived"
	to, question := firedTo(d.t, d.askFor("implementing", questionOutput, "tree-stop"))
	if to != "implementing-escalated" {
		d.t.Fatalf("after the question the plan went to %q, want implementing-escalated", to)
	}
	return question
}

func TestAQuestionAfterTheArchiveStepDoesNotOfferAReplan(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	if question := archivedThenStopped(d); strings.Contains(question, "--replan") {
		t.Errorf("the question offers --replan for a plan whose change is archived (decision 0672):\n%s", question)
	}
}

func TestAReplanAnswerAfterTheArchiveStepDoesNotSendThePlanBackToPlanning(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	archivedThenStopped(d)
	if to, _ := firedTo(t, answerStop(d, "Yes; change the delta.", true)); to != "implementing" {
		t.Errorf("after a replan answer to a plan whose change is archived the plan went to %q, want implementing (decision 0672)", to)
	}
}
