// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
)

// TestAPersonsAnswerReachesTheNextAgentRun: after a person answers the plan's
// escalation, the task of the plan's next agent run gives the answer, also the
// retry of a run that stopped with no output; a check in between leaves the
// answer for the next agent run (decision 0170).
func TestAPersonsAnswerReachesTheNextAgentRun(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	if got := taskOfState(t, k, r, "planning"); strings.Contains(got, "## A person's answer") {
		t.Errorf("the first planning task holds an answer:\n%s", got)
	}
	follow(t, k, &eventsv1alpha1.EscalationResolved{Escalation: "escalation-1", Person: "michael",
		Answer: "Declare api/workflow_test.go.\nKeep JDG-010 to profiles."}, "answer-1")
	want := strings.Join([]string{
		"",
		"## A person's answer",
		"",
		"The plan stopped and waited for a person, who answered as follows. Follow the answer in this run:",
		"",
		"> Declare api/workflow_test.go.",
		"> Keep JDG-010 to profiles.",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "planning"); !strings.HasSuffix(got, want) {
		t.Errorf("the planning task after the answer =\n%s\nwant it to end with\n%s", got, want)
	}
	result(t, k, r, "spec", `{"specValid":{"tree":"`+inputTree+`","value":true}}`)
	if got := taskOfState(t, k, r, "planning"); !strings.HasSuffix(got, want) {
		t.Errorf("the planning task after a check that followed the answer =\n%s\nwant it to end with\n%s", got, want)
	}
	// A run that stops with no output, as at a cap, leaves the answer for its
	// retry, which continues its work.
	req, err := r.request(t.Context(), "planning", k.states["planning"].GetInvoke(), "cause")
	if err != nil {
		t.Fatal(err)
	}
	if err := k.follow(req); err != nil {
		t.Fatal(err)
	}
	follow(t, k, &eventsv1alpha1.InvocationResult{Invocation: r.invocation}, "capped-"+r.invocation)
	if got := taskOfState(t, k, r, "planning"); !strings.HasSuffix(got, want) {
		t.Errorf("the planning task after a run that stopped with no output =\n%s\nwant it to end with\n%s", got, want)
	}
	// Every later planning task gives the answer until plan review passes the
	// plan (decision 0768); another agent run's gives it no more.
	planned(t, k, r, `{"plan":"Build it."}`)
	if got := taskOfState(t, k, r, "planning"); !strings.HasSuffix(got, want) {
		t.Errorf("the planning task after a planning output =\n%s\nwant it to end with\n%s", got, want)
	}
	if got := taskOfState(t, k, r, "plan-review"); strings.Contains(got, answerHeading) {
		t.Errorf("plan review's task holds the answer that planning used:\n%s", got)
	}
}

// passPlanReview lets the log of the plan say that plan review passed it, and
// that it went on to implementing.
func (d *disputed) passPlanReview() {
	d.t.Helper()
	e, err := events.New(&eventsv1alpha1.TransitionFired{Plan: "p1", FromState: "plan-review", ToState: "implementing", Trigger: "result"},
		events.Attributes{ID: fmt.Sprintf("passed-%d", len(d.log)), Source: Source, Subject: "p1", Tenant: "kernel", Cause: d.log[len(d.log)-1].GetId()})
	if err != nil {
		d.t.Fatal(err)
	}
	d.follow(e)
	d.r.state = "implementing"
}

// stoppedAfterPlanReview lets the plan plan, pass plan review and implement,
// whose run stops with a question for a person.
func stoppedAfterPlanReview(d *disputed) {
	d.t.Helper()
	d.request("planning")
	d.finish(proved(`{"plan":"Build it.","declaredPaths":["internal/cli/**"]}`, opus))
	d.passPlanReview()
	d.askFor("implementing", questionOutput, "tree-stop")
}

// TestEveryAnswerStaysInThePlanningTasksUntilPlanReviewPasses: the planning
// tasks give every answer of a person since the plan was last open, oldest
// first, and none once plan review passed the plan; an answer given after that
// is in the tasks only until an agent run reports an output (decision 0768).
func TestEveryAnswerStaysInThePlanningTasksUntilPlanReviewPasses(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	d.follow(answerOf(t, "answer-1", "Use SQLite.", ""))
	d.request("planning")
	d.finish(proved(`{"plan":"Build it."}`, opus))
	d.follow(answerOf(t, "answer-empty", "", ""))
	if n := strings.Count(d.nextTask("planning"), "who answered as follows"); n != 1 {
		t.Errorf("the planning task gives %d answers after an empty one, want the first alone", n)
	}
	d.follow(answerOf(t, "answer-2", "Keep the old flag.", ""))
	d.request("planning")
	d.finish(proved(`{"plan":"Build it again."}`, opus))
	task := d.nextTask("planning")
	checkTask(t, task, "> Use SQLite.", "> Keep the old flag.", "Where two answers differ, follow the later one.")
	if strings.Index(task, "Use SQLite.") > strings.Index(task, "Keep the old flag.") {
		t.Errorf("the planning task gives the later answer first:\n%s", task)
	}
	d.passPlanReview()
	checkNoSection(t, d.nextTask("planning"), answerHeading)
	d.follow(answerOf(t, "answer-3", "Go on.", ""))
	checkTask(t, d.nextTask("planning"), "> Go on.")
	d.request("implementing")
	d.finish(proved(`{"summary":"Adds it."}`, opus))
	checkNoSection(t, d.nextTask("planning"), answerHeading)
}

// TestAReplanAnswerStaysInThePlanningTasks: after f31 answer --replan, every
// planning task gives the implementer's question and the answer, with a later
// answer after it, also after a second opinion and a restart, until plan review
// passes the plan again (decision 0768).
func TestAReplanAnswerStaysInThePlanningTasks(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	stoppedAfterPlanReview(d)
	answerStop(d, "Yes; add internal/shared.", true)
	// The planning run stopped with no output, and a person said to go on.
	d.follow(answerOf(t, "answer-go-on", "Try again.", ""))
	if n := strings.Count(d.nextTask("planning"), stopQuestion); n != 1 {
		t.Errorf("the planning task gives the implementer's question %d times, want once, with the replan answer", n)
	}
	d.finish(proved(twoQuestions, opus))
	d.request("second-opinion")
	d.finish(proved(`{"answers":[{"questionId":"q1","answer":"yes",`+proofJSON+`}]}`, opus))
	checkTask(t, d.nextTask("planning"), stopQuestion, "> Yes; add internal/shared.")
	d.follow(answerOf(t, "answer-later", "Keep q2 as it is.", ""))
	d.request("planning")
	d.finish(proved(`{"plan":"Build it."}`, opus))
	task := d.nextTask("planning")
	checkTask(t, task, "> Yes; add internal/shared.", "> Keep q2 as it is.")
	if n := strings.Count(task, stopQuestion); n != 1 {
		t.Errorf("the planning task gives the implementer's question %d times, want once:\n%s", n, task)
	}
	again := newDispute(t, nil)
	d.restartInto(again)
	checkTask(t, again.nextTask("planning"), stopQuestion, "> Yes; add internal/shared.", "> Keep q2 as it is.")
	d.passPlanReview()
	checkNoSection(t, d.nextTask("planning"), answerHeading)
}

// TestADeniedReplanAnswerIsNotKeptForPlanning: a replan answer whose
// transition was denied did not send the plan back, so a planning run that a
// later answer leads to does not get it (decision 0768).
func TestADeniedReplanAnswerIsNotKeptForPlanning(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	stoppedAfterPlanReview(d)
	e := answerWith(t, "Yes; add internal/shared.", true)
	d.follow(e)
	d.fire(e, "resume")
	d.follow(answerOf(t, "answer-plain", "No; keep it.", ""))
	d.request("implementing")
	d.finish(proved(`{"summary":"Adds it."}`, opus))
	checkNoSection(t, d.nextTask("planning"), answerHeading)
}

// TestAnApprovalAnswerIsNotKeptForPlanning: the yes or no to a granted
// exception is in the sections on exceptions, so the planning tasks do not keep
// it as an answer (decision 0768).
func TestAnApprovalAnswerIsNotKeptForPlanning(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	d.r.waitingApproval = true // as in the state exception-approving
	d.follow(answerOf(t, "answer-1", "yes", ""))
	d.r.waitingApproval = false
	d.request("planning")
	d.finish(proved(`{"plan":"Build it."}`, opus))
	checkNoSection(t, d.nextTask("planning"), answerHeading)
}

// TestEveryLaterPlanningTaskGivesTheLastPlanningOutput: once the plan has a
// planning output, each planning task gives the whole of it, whatever sent the
// plan back to planning, because the next output replaces it whole (decision
// 0768).
func TestEveryLaterPlanningTaskGivesTheLastPlanningOutput(t *testing.T) {
	t.Parallel()
	const out = `{"title":"Adds X","plan":"Build it.","declaredPaths":["internal/cli/**"],` +
		`"changes":[{"id":"c1","change":"Drop a point."}],"questions":[{"id":"q1","text":"Is a?","agentAnswer":"yes, a"}],` +
		`"noTest":[{"requirementId":"WFL-002","reason":"Shown by hand."}],"tasksForAPerson":[{"task":"4.1","text":"Edit the Makefile."}],` +
		`"commands":[{"command":"go test","reason":"runs one test","task":"2.1"}]}`
	wants := []string{lastPlanHeading, "> Adds X", "> Build it.", "`internal/cli/**`", "`c1`", "Drop a point.", "- `WFL-002`: Shown by hand.", "- `4.1`: Edit the Makefile.", "`go test`"}
	openQuestion := "- `q1`: Is a?; the planning agent's answer: yes, a"
	for _, tc := range []struct {
		name, state, out string
	}{
		{"after the output alone", "", ""},
		{"after the spec gate", "spec", `{"specValid":{"value":false},"findings":["no scenario"]}`},
		{"after a second opinion that was not compared", "second-opinion", `{"answers":[{"questionId":"q1","answer":"no",` + proofJSON + `}]}`},
		{"after plan review", "plan-review", `{"verdict":"VERDICT_FAIL","reason":"no"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
			checkNoSection(t, taskOfState(t, k, r, "planning"), lastPlanHeading)
			planned(t, k, r, out)
			if tc.state != "" {
				result(t, k, r, tc.state, tc.out)
			}
			question := openQuestion + "\n"
			if tc.state == "second-opinion" {
				question = openQuestion + "; the second opinion's answer: no\n"
			}
			last, ok := sectionOf(taskOfState(t, k, r, "planning"), lastPlanHeading)
			if !ok {
				t.Fatal("the planning task has no section on the last planning output")
			}
			checkTask(t, last, append(slices.Clone(wants[1:]), question)...)
			for _, state := range []string{"plan-review", "implementing", "second-opinion"} {
				checkNoSection(t, taskOfState(t, k, r, state), lastPlanHeading)
			}
		})
	}
	t.Run("after a second opinion", func(t *testing.T) {
		t.Parallel()
		k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
		planned(t, k, r, out)
		result(t, k, r, "second-opinion", `{"answers":[{"questionId":"q1","answer":"no",`+proofJSON+`}]}`)
		result(t, k, r, "comparing", `{"comparisons":[{"questionId":"q1","agree":false,"reason":"Yes versus no."}],`+provedJSON+`}`)
		task := taskOfState(t, k, r, "planning")
		checkTask(t, task, wants...)
		// The section on the second opinion gives the question with both answers.
		if last, _ := sectionOf(task, lastPlanHeading); strings.Contains(last, openQuestion) {
			t.Errorf("the planning task gives a question that the second opinion answered as open:\n%s", task)
		}
	})
}
