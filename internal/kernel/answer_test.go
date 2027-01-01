// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"strings"
	"testing"

	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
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

const answerHeading = "## A person's answer"

// planReviewPassed lets the log say that plan review passed the plan p1.
func planReviewPassed(t *testing.T, k *kernel) {
	t.Helper()
	follow(t, k, &eventsv1alpha1.TransitionFired{Plan: "p1", FromState: "plan-review", ToState: "implementing", Trigger: "result"}, "passed")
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
	d.follow(answerOf(t, "answer-2", "Keep the old flag.", ""))
	d.request("planning")
	d.finish(proved(`{"plan":"Build it again."}`, opus))
	task := d.nextTask("planning")
	checkTask(t, task, "> Use SQLite.", "> Keep the old flag.", "Where two answers differ, follow the later one.")
	if strings.Index(task, "Use SQLite.") > strings.Index(task, "Keep the old flag.") {
		t.Errorf("the planning task gives the later answer first:\n%s", task)
	}
	planReviewPassed(t, d.k)
	checkNoSection(t, d.nextTask("planning"), answerHeading)
	d.follow(answerOf(t, "answer-3", "Go on.", ""))
	d.request("implementing")
	d.finish(proved(`{"summary":"Adds it."}`, opus))
	checkNoSection(t, d.nextTask("planning"), answerHeading)
}

// TestAReplanAnswerStaysInThePlanningTasks: after pumi answer --replan, every
// planning task gives the implementer's question and the answer, with a later
// answer after it, also after a second opinion and a restart, until plan review
// passes the plan again (decision 0768).
func TestAReplanAnswerStaysInThePlanningTasks(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	stoppedIn(d, questionOutput)
	planReviewPassed(t, d.k)
	answerStop(d, "Yes; add internal/shared.", true)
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
	planReviewPassed(t, again.k)
	again.r.state = "implementing" // the state of the run that stopped, which the log of this test does not give
	d.restartInto(again)
	checkTask(t, again.nextTask("planning"), stopQuestion, "> Yes; add internal/shared.", "> Keep q2 as it is.")
	planReviewPassed(t, d.k)
	checkNoSection(t, d.nextTask("planning"), answerHeading)
}

// TestADeniedReplanAnswerIsNotKeptForPlanning: a replan answer whose
// transition was denied did not send the plan back, so a planning run that a
// later answer leads to does not get it (decision 0768).
func TestADeniedReplanAnswerIsNotKeptForPlanning(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	stoppedIn(d, questionOutput)
	planReviewPassed(t, d.k)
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
	d.r.waitingApproval = true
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
	openQuestion := "- `q1`: Is a?; the planning agent's answer: yes, a\n"
	for _, tc := range []struct {
		name, state, out string
	}{
		{"after the output alone", "", ""},
		{"after the spec gate", "spec", `{"specValid":{"value":false},"findings":["no scenario"]}`},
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
			checkTask(t, taskOfState(t, k, r, "planning"), append(wants, openQuestion)...)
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
		if strings.Contains(task, openQuestion) {
			t.Errorf("the planning task gives a question that the second opinion answered as open:\n%s", task)
		}
	})
}
