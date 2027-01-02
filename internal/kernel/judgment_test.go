// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// auditHeading and secondOpinionHeading are the headings of the sections that
// the audit's findings and the second opinion's answers give a task.
const (
	auditHeading         = "## The conformance audit's findings"
	secondOpinionHeading = "## The second opinion"
	questionsHeading     = "## The open questions"
)

// twoQuestions is a planning output with two open questions.
const twoQuestions = `{"plan":"p","questions":[` +
	`{"id":"q1","text":"Is a?","agentAnswer":"yes, a"},` +
	`{"id":"q2","text":"Is b?","agentAnswer":"no, b"}]}`

// enteredAudit lets the kernel follow the transition of p1 into
// conformance-audit, which starts a new round of its runs.
func enteredAudit(t *testing.T, k *kernel) {
	t.Helper()
	follow(t, k, &eventsv1alpha1.TransitionFired{Plan: "p1", FromState: "from", ToState: "conformance-audit", Trigger: "result"},
		fmt.Sprintf("entered-conformance-audit-%d", len(k.documents)))
}

// gateDecided lets the kernel index a decision of the conformance gate for p1,
// which allows the plan's tree when allow is true and denies it otherwise.
func gateDecided(t *testing.T, k *kernel, allow bool) {
	t.Helper()
	outcome := eventsv1alpha1.DecisionMade_OUTCOME_DENY
	if allow {
		outcome = eventsv1alpha1.DecisionMade_OUTCOME_ALLOW
	}
	id := fmt.Sprintf("decision-%d", len(k.positionOf))
	e, err := events.New(&eventsv1alpha1.DecisionMade{Outcome: outcome, Action: conformanceAction, Plan: "p1"},
		events.Attributes{ID: id, Source: "/controlplane", Subject: "p1", Tenant: "kernel", Cause: "result-" + id})
	if err != nil {
		t.Fatal(err)
	}
	k.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(1000 + len(k.positionOf))})
}

// Verifies: JDG-003
func TestImplementingAfterAFailingAuditGetsItsReasons(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, auditHeading) {
		t.Errorf("the first implementing task holds the audit's findings:\n%s", got)
	}
	enteredAudit(t, k)
	result(t, k, r, "conformance-audit", `{"verdict":"VERDICT_FAIL","reason":"FOO-002 has no code"}`)
	gateDecided(t, k, false)
	want := strings.Join([]string{
		"",
		"## The conformance audit's findings",
		"",
		"The conformance audit failed the tree as the last implementing run left it. Fix each finding, then report the change again:",
		"",
		"- FOO-002 has no code",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "implementing"); !strings.Contains(got, want) {
		t.Errorf("the implementing task after a failing audit =\n%s\nwant it to hold\n%s", got, want)
	}
	for _, state := range []string{"planning", "plan-review", "conformance-audit", "second-opinion"} {
		if got := taskOfState(t, k, r, state); strings.Contains(got, auditHeading) {
			t.Errorf("the task of %s holds the audit's findings:\n%s", state, got)
		}
	}
	enteredAudit(t, k)
	result(t, k, r, "conformance-audit", `{"verdict":"VERDICT_PASS",`+provedJSON+`}`)
	gateDecided(t, k, true)
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, auditHeading) {
		t.Errorf("the implementing task after a later round passed holds the audit's findings:\n%s", got)
	}
}

// Verifies: JDG-003
func TestAFailingAuditWithNoReasonSaysNoneWasGiven(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	result(t, k, r, "conformance-audit", `{"verdict":"VERDICT_FAIL"}`)
	gateDecided(t, k, false)
	if got := taskOfState(t, k, r, "implementing"); !strings.Contains(got, auditHeading+"\n") || !strings.Contains(got, "\n- none given\n") {
		t.Errorf("the implementing task after a failing audit with no reason =\n%s\nwant the section with none given", got)
	}
}

// Verifies: JDG-003
func TestOnlyTheFailingVerdictsOfTheRoundGiveReasons(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	k.cfg.Reviewers = map[string]int64{"conformance": 2}
	enteredAudit(t, k)
	result(t, k, r, "conformance-audit", `{"verdict":"VERDICT_PASS","reason":"all good",`+provedJSON+`}`)
	result(t, k, r, "conformance-audit", `{"verdict":"VERDICT_FAIL","reason":"BAR-001 has no test"}`)
	gateDecided(t, k, false)
	got := taskOfState(t, k, r, "implementing")
	if !strings.Contains(got, "\n- BAR-001 has no test\n") || strings.Contains(got, "all good") {
		t.Errorf("the implementing task after one pass and one fail =\n%s\nwant only the failing verdict's reason", got)
	}
}

// Verifies: JDG-004
func TestTheSecondOpinionTaskListsTheOpenQuestions(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	planned(t, k, r, twoQuestions)
	want := strings.Join([]string{
		"",
		"## The open questions",
		"",
		"Answer each question by its id, on your own, with your answer and the evidence for it:",
		"",
		"- `q1`: Is a?",
		"- `q2`: Is b?",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "second-opinion"); !strings.Contains(got, want) {
		t.Errorf("the second opinion task =\n%s\nwant it to hold\n%s", got, want)
	}
	for _, state := range []string{"planning", "plan-review", "implementing", "conformance-audit", "comparing"} {
		if got := taskOfState(t, k, r, state); strings.Contains(got, questionsHeading) {
			t.Errorf("the task of %s holds the open questions:\n%s", state, got)
		}
	}
}

// TestTheSecondOpinionTaskLeavesOutQuestionsAlreadyAsked: after a second
// opinion answered the questions of a planning output, the next planning
// output's questions with the same text are not asked again, and the second
// opinion's task lists only the new one (decision 0601).
func TestTheSecondOpinionTaskLeavesOutQuestionsAlreadyAsked(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	planned(t, k, r, twoQuestions)
	result(t, k, r, "second-opinion", `{"answers":[{"questionId":"q1","answer":"yes",`+proofJSON+`},{"questionId":"q2","answer":"no",`+proofJSON+`}]}`)
	planned(t, k, r, `{"plan":"p","questions":[`+
		`{"id":"q1","text":"Is  a?","agentAnswer":"yes, a"},`+
		`{"id":"q2","text":"Is c?","agentAnswer":"no, c"}]}`)
	got, ok := sectionOf(taskOfState(t, k, r, "second-opinion"), questionsHeading)
	if !ok || strings.Contains(got, "Is a?") || !strings.Contains(got, "- `q2`: Is c?") {
		t.Errorf("the second opinion task after a restated question has the open questions\n%s\nwant only q2, Is c?", got)
	}
}

// TestTheSecondOpinionTaskKeepsQuestionsNoSecondOpinionAnswered: with no second
// opinion between two planning outputs, as after a person refused a command, the
// questions were never answered and the second opinion is asked them (decision
// 0601).
func TestTheSecondOpinionTaskKeepsQuestionsNoSecondOpinionAnswered(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	planned(t, k, r, twoQuestions)
	planned(t, k, r, twoQuestions)
	if got, _ := sectionOf(taskOfState(t, k, r, "second-opinion"), questionsHeading); !strings.Contains(got, "- `q1`: Is a?") || !strings.Contains(got, "- `q2`: Is b?") {
		t.Errorf("the second opinion task after two planning outputs with no second opinion has the open questions\n%s\nwant q1 and q2", got)
	}
}

// Verifies: BSO-001
func TestTheSecondOpinionIsBlind(t *testing.T) {
	t.Parallel()
	const answer = "File order."
	const planOutput = `{"plan":"p","questions":[{"id":"q1","text":"Which order?","agentAnswer":"File order."}]}`
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	planned(t, k, r, planOutput)
	check := func(when string) {
		t.Helper()
		if got := taskOfState(t, k, r, "second-opinion"); strings.Contains(got, answer) || !strings.Contains(got, "Which order?") {
			t.Errorf("the second opinion's task %s =\n%s\nwant the question and not the planning agent's answer %q", when, got, answer)
		}
	}
	check("by default")
	r.answer = "Use the order of the files."
	check("after a person's answer")
	r.answer = ""
	r.uncounted["second-opinion"] = []string{"the quote of go.mod did not hold"}
	check("after a result that was no verdict")
	delete(r.uncounted, "second-opinion")
	r.rework = &workflowv1alpha1.ArbitrationRuling{Reason: "The answers differ."}
	check("after a ruling against the work")
}

// Verifies: BSO-002, JDG-004
func TestAShownSecondOpinionSeesTheAnswers(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	k.cfg.AnswersShown = true
	planned(t, k, r, twoQuestions)
	want := strings.Join([]string{
		"",
		"## The open questions",
		"",
		"Answer each question by its id, on your own, with your answer and the evidence for it:",
		"",
		"- `q1`: Is a?; the planning agent's answer: yes, a",
		"- `q2`: Is b?; the planning agent's answer: no, b",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "second-opinion"); !strings.Contains(got, want) {
		t.Errorf("the second opinion task =\n%s\nwant it to hold\n%s", got, want)
	}
}

// Verifies: BSO-004
func TestTheCompareRunSeesBothAnswers(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	planOutput := `{"plan":"p","questions":[` +
		`{"id":"q1","text":"Which order?","agentAnswer":"File order."},` +
		`{"id":"q2","text":"Is b?","agentAnswer":"no, b"}]}`
	planned(t, k, r, planOutput)
	result(t, k, r, "second-opinion", `{"answers":[{"questionId":"q1","answer":"Name order.",`+proofJSON+`}]}`)
	got, ok := sectionOf(taskOfState(t, k, r, "comparing"), "## The answers to compare")
	if !ok {
		t.Fatalf("the compare run's task has no section on the answers to compare:\n%s", taskOfState(t, k, r, "comparing"))
	}
	for _, want := range []string{
		"`q1`", "Which order?", "File order.", "Name order.", "go.mod",
		"`q2`", "no, b", "the second opinion gave no answer",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the section on the answers to compare lacks %q:\n%s", want, got)
		}
	}
	for _, state := range []string{"second-opinion", "planning", "plan-review"} {
		if task := taskOfState(t, k, r, state); strings.Contains(task, "## The answers to compare") {
			t.Errorf("the task of %s holds the answers to compare", state)
		}
	}

	// A second opinion with no verdict is left out, so every question says it
	// gave none.
	k, r = firstWorkflowKernel(t, Project{}, treeFiles{})
	planned(t, k, r, planOutput)
	got, _ = sectionOf(taskOfState(t, k, r, "comparing"), "## The answers to compare")
	if strings.Count(got, "the second opinion gave no answer") != 2 {
		t.Errorf("with no second opinion, the section on the answers to compare is:\n%s\nwant both questions to say it gave none", got)
	}
}

// Verifies: JDG-007
func TestPlanningAfterTheCompareRunGetsBothAnswers(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	if got := taskOfState(t, k, r, "planning"); strings.Contains(got, secondOpinionHeading) {
		t.Errorf("the first planning task holds the second opinion:\n%s", got)
	}
	planned(t, k, r, twoQuestions)
	result(t, k, r, "second-opinion", `{"answers":[{"questionId":"q1","answer":"yes",`+proofJSON+`},{"questionId":"q2","answer":"maybe"}]}`)
	if got := taskOfState(t, k, r, "planning"); strings.Contains(got, secondOpinionHeading) {
		t.Errorf("the planning task after the second opinion and before the compare run holds it:\n%s", got)
	}
	result(t, k, r, "comparing", `{"comparisons":[{"questionId":"q1","agree":true,"reason":"Both say yes.",`+proofJSON+`},{"questionId":"q2","agree":false,"reason":"No versus maybe."}],`+provedJSON+`}`)
	want := strings.Join([]string{
		"",
		"## The second opinion",
		"",
		"The second opinion answered each open question of your last plan, and a compare run said whether the two answers agree. Take its answers into account and plan again:",
		"",
		"- `q1`: Is a?; the planning agent's answer: yes, a; the second opinion's answer: yes; they agree",
		"- `q2`: Is b?; the planning agent's answer: no, b; the second opinion's answer: maybe; they do not agree",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "planning"); !strings.Contains(got, want) {
		t.Errorf("the planning task after the compare run =\n%s\nwant it to hold\n%s", got, want)
	}
	for _, state := range []string{"plan-review", "implementing", "second-opinion", "comparing"} {
		if got := taskOfState(t, k, r, state); strings.Contains(got, secondOpinionHeading) {
			t.Errorf("the task of %s holds the second opinion:\n%s", state, got)
		}
	}
	planned(t, k, r, `{"plan":"p"}`)
	if got := taskOfState(t, k, r, "planning"); strings.Contains(got, secondOpinionHeading) {
		t.Errorf("the planning task after a later planning output holds the second opinion:\n%s", got)
	}
}

// Verifies: JDG-007
func TestAQuestionTheSecondOpinionDidNotAnswerDoesNotAgree(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	planned(t, k, r, twoQuestions)
	result(t, k, r, "second-opinion", `{"answers":[{"questionId":"q1","answer":"yes",`+proofJSON+`}]}`)
	result(t, k, r, "comparing", `{"comparisons":[{"questionId":"q1","agree":true,"reason":"Same.",`+proofJSON+`},{"questionId":"q2","agree":true,"reason":"Same.",`+proofJSON+`}]}`)
	want := "- `q2`: Is b?; the planning agent's answer: no, b; the second opinion gave no answer; they do not agree\n"
	if got := taskOfState(t, k, r, "planning"); !strings.Contains(got, want) {
		t.Errorf("the planning task =\n%s\nwant it to hold\n%s", got, want)
	}
}

// Verifies: JDG-011
func TestTheChecksNameThePlansChange(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, basicsProject(0), treeFiles{})
	req, err := r.request(t.Context(), "checking", k.states["checking"].GetInvoke(), "cause")
	if err != nil {
		t.Fatal(err)
	}
	doc := documentOf(t, req)
	if got := doc.GetInput().GetProjectChecks().GetChange(); got != "p1" {
		t.Errorf("the check's change is %q, want the plan p1", got)
	}
}

// reviewKernel returns a kernel of the first workflow, with the client c and
// the reviewers setting of the planReview gate reviewers (none when it is 0),
// whose plan p1 is in plan-review.
func reviewKernel(t *testing.T, c *scriptClient, reviewers int64) (*kernel, *planRun) {
	t.Helper()
	k, r := grantKernel(t, c)
	if reviewers > 0 {
		k.cfg.Reviewers = map[string]int64{"planReview": reviewers}
	}
	r.state = "plan-review"
	return k, r
}

// requestsCausedBy returns the invocation.requested events that c appended,
// caused by the event cause.
func requestsCausedBy(c *scriptClient, cause string) []*cloudeventsv1.CloudEvent {
	var out []*cloudeventsv1.CloudEvent
	for _, e := range c.appended {
		if e.GetType() == events.TypeInvocationRequested && e.GetAttributes()[events.ExtensionCause].GetCeString() == cause {
			out = append(out, e)
		}
	}
	return out
}

// Verifies: JDG-008
func TestTwoReviewersTheSecondReviewIsCausedByTheFirstResult(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := reviewKernel(t, c, 2)
	evs := succeeded(t, k, r, "plan-review", "", "tree-2")
	first := evs[2]
	if err := k.fireFor(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(c.calls, func(s string) bool { return strings.HasPrefix(s, "decide:") }) {
		t.Errorf("the kernel decided after the first review's result: %v", c.calls)
	}
	reqs := requestsCausedBy(c, first.GetId())
	if len(reqs) != 1 || len(c.appended) != 1 {
		t.Fatalf("the kernel appended %d events, %d of them requests caused by the first result, want 1 and 1: %v", len(c.appended), len(reqs), c.calls)
	}
	doc := documentOf(t, reqs[0])
	if doc.GetInput().GetTree() != inputTree || doc.GetModelRole() != "plan-reviewer" || doc.GetRole().String() != "ROLE_GATE" {
		t.Errorf("the second review's tree is %q, model role %q and role %s, want %q, plan-reviewer and ROLE_GATE (the same tree as the first review)",
			doc.GetInput().GetTree(), doc.GetModelRole(), doc.GetRole(), inputTree)
	}
	// The second review's result decides the gate.
	if err := k.follow(reqs[0]); err != nil {
		t.Fatal(err)
	}
	second := finishedOf(t, r)
	if err := k.follow(second); err != nil {
		t.Fatal(err)
	}
	if err := k.fireFor(t.Context(), second); err != nil {
		t.Fatal(err)
	}
	if len(requestsCausedBy(c, second.GetId())) != 0 {
		t.Errorf("the kernel requested a third review: %v", c.calls)
	}
	if !slices.Contains(c.calls, "decide:planReview") {
		t.Errorf("the kernel's calls are %v, want planReview decided after the second result", c.calls)
	}
}

// Verifies: JDG-008
func TestNoReviewersSettingMeansOneRun(t *testing.T) {
	t.Parallel()
	for name, reviewers := range map[string]int64{"no setting": 0, "one reviewer": 1} {
		c := &scriptClient{}
		k, r := reviewKernel(t, c, reviewers)
		evs := succeeded(t, k, r, "plan-review", "", "")
		if err := k.fireFor(t.Context(), evs[2]); err != nil {
			t.Fatal(err)
		}
		if len(requestsCausedBy(c, evs[2].GetId())) != 0 || !slices.Contains(c.calls, "decide:planReview") {
			t.Errorf("%s: the kernel's calls are %v, want planReview decided on the first result and no second run", name, c.calls)
		}
	}
}

// Verifies: JDG-008
func TestARestartInTheMiddleOfARoundRequestsNoOtherReview(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := reviewKernel(t, c, 2)
	evs := succeeded(t, k, r, "plan-review", "", "")
	if err := k.fireFor(t.Context(), evs[2]); err != nil {
		t.Fatal(err)
	}
	if len(c.appended) != 1 {
		t.Fatalf("the first kernel appended %d events, want the second review's request", len(c.appended))
	}
	log := append(slices.Clone(evs), c.appended...)

	// A new kernel reads the log: the first review's request, result and
	// finish, and the second review's request, which the first kernel appended.
	c2 := &scriptClient{}
	k2, r2 := reviewKernel(t, c2, 2)
	for i, e := range log {
		k2.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(100 + i)})
	}
	for i, e := range log {
		if err := k2.handle(t.Context(), &controlplanev1alpha1.Entry{Event: e, Position: uint64(100 + i)}); err != nil {
			t.Fatal(err)
		}
	}
	if len(c2.appended) != 0 || len(c2.calls) != 0 {
		t.Errorf("after a restart the kernel's calls are %v, want none until the second review's result", c2.calls)
	}
	if r2.requests != 2 {
		t.Errorf("after a restart the plan has %d invocations, want the two of the log", r2.requests)
	}
}

// Verifies: JDG-008
func TestAFailedReviewFiresItsOwnTriggerAndRequestsNoSecondReview(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := reviewKernel(t, c, 2)
	req, err := r.request(t.Context(), "plan-review", k.states["plan-review"].GetInvoke(), "cause")
	if err != nil {
		t.Fatal(err)
	}
	if err := k.follow(req); err != nil {
		t.Fatal(err)
	}
	failed, err := events.New(&eventsv1alpha1.InvocationFinished{Invocation: r.invocation, Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_FAILED},
		events.Attributes{ID: "failed-" + r.invocation, Source: "/runner", Subject: r.invocation, Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	if err := k.follow(failed); err != nil {
		t.Fatal(err)
	}
	if err := k.fireFor(t.Context(), failed); err != nil {
		t.Fatal(err)
	}
	if got := requestsCausedBy(c, failed.GetId()); len(got) != 0 {
		t.Errorf("the kernel requested %d reviews on a failed review, want none", len(got))
	}
	if !slices.Contains(c.calls, "decide:retry") {
		t.Errorf("the kernel's calls are %v, want the retry on failed decided", c.calls)
	}
}

// auditKernel returns a kernel of the first workflow with the client c, which
// denies each action in deny, whose plan p1 is in conformance-audit.
func auditKernel(t *testing.T, c *scriptClient, deny ...string) (*kernel, *planRun) {
	t.Helper()
	k, r := grantKernel(t, c)
	c.deny = map[string]bool{}
	for _, a := range deny {
		c.deny[a] = true
	}
	enteredAudit(t, k)
	r.state = "conformance-audit"
	return k, r
}

// audited lets the kernel follow one audit of p1 with the output out and fire
// the transition of its result, and returns the events that the kernel
// appended for it.
func audited(t *testing.T, k *kernel, r *planRun, c *scriptClient, out string) []*cloudeventsv1.CloudEvent {
	t.Helper()
	before := len(c.appended)
	evs := succeeded(t, k, r, "conformance-audit", out, "")
	if err := k.fireFor(t.Context(), evs[2]); err != nil {
		t.Fatal(err)
	}
	return c.appended[before:]
}

// implementingTask returns the task of the implementing run that evs request,
// or fails the test when they request none.
func implementingTask(t *testing.T, evs []*cloudeventsv1.CloudEvent) string {
	t.Helper()
	for _, e := range evs {
		if e.GetType() != events.TypeInvocationRequested {
			continue
		}
		if doc := documentOf(t, e); doc.GetModelRole() == "implementer" {
			return doc.GetInput().GetTask()
		}
	}
	t.Fatalf("the kernel requested no implementing run: %v", evs)
	return ""
}

// The tests below show that the next implementing task gets the audit's
// findings after the conformance gate denied the plan's tree, whatever the
// verdicts, and not after the gate allowed it (requirement JDG-003).

// Verifies: JDG-003
func TestAFailingAuditThatTheGateDeniesGivesItsReasons(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := auditKernel(t, c, "conformance")
	got := implementingTask(t, audited(t, k, r, c, `{"verdict":"VERDICT_FAIL","reason":"FOO-002 has no code"}`))
	if !strings.Contains(got, auditHeading+"\n") || !strings.Contains(got, "\n- FOO-002 has no code\n") {
		t.Errorf("the implementing task after the gate denied the tree =\n%s\nwant the audit's findings with the reason", got)
	}
}

// Verifies: JDG-003
func TestTheAuditsFindingsAfterARestart(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := auditKernel(t, c, "conformance")
	log := succeeded(t, k, r, "conformance-audit", `{"verdict":"VERDICT_FAIL","reason":"FOO-002 has no code"}`, "")
	if err := k.fireFor(t.Context(), log[2]); err != nil {
		t.Fatal(err)
	}
	for i := range uint64(len(c.made)) {
		log = append(log, c.made[i+1])
	}
	log = append(log, c.appended...)
	// A new kernel reads the log: the audit, the decisions and the
	// transition to implementing.
	k2, r2 := auditKernel(t, &scriptClient{})
	for i, e := range log {
		k2.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(100 + i)})
	}
	for _, e := range log {
		if err := k2.follow(e); err != nil {
			t.Fatal(err)
		}
	}
	if got := taskOfState(t, k2, r2, "implementing"); !strings.Contains(got, "\n- FOO-002 has no code\n") {
		t.Errorf("the implementing task after a restart =\n%s\nwant the audit's findings with the reason", got)
	}
}

// Verifies: JDG-003
func TestAPassingAuditThatTheGateDeniesGivesTheSection(t *testing.T) {
	t.Parallel()
	// A project set's policy can deny a round that the public set passes.
	c := &scriptClient{}
	k, r := auditKernel(t, c, "conformance")
	got := implementingTask(t, audited(t, k, r, c, `{"verdict":"VERDICT_PASS","reason":"all good",`+provedJSON+`}`))
	if !strings.Contains(got, auditHeading+"\n") || !strings.Contains(got, "\n- none given\n") {
		t.Errorf("the implementing task after the gate denied a passing round =\n%s\nwant the audit's findings with none given", got)
	}
}

// Verifies: JDG-003
func TestAFailingAuditThatTheGateAllowsGivesNoSection(t *testing.T) {
	t.Parallel()
	// A gate in warn mode lets the plan go on; a person can still send it
	// back to implementing later.
	c := &scriptClient{}
	k, r := auditKernel(t, c)
	audited(t, k, r, c, `{"verdict":"VERDICT_FAIL","reason":"FOO-002 has no code"}`)
	if !slices.Contains(c.calls, "decide:conformance") {
		t.Fatalf("the kernel's calls are %v, want the conformance gate decided", c.calls)
	}
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, auditHeading) {
		t.Errorf("the implementing task after the gate allowed the tree holds the audit's findings:\n%s", got)
	}
}

// Verifies: JDG-003
func TestAnOverrideAfterADeniedGateGivesNoSection(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := auditKernel(t, c, "conformance", "retry")
	audited(t, k, r, c, `{"verdict":"VERDICT_FAIL","reason":"FOO-002 has no code"}`)
	if r.state != "conformance-audit-escalated" {
		t.Fatalf("the plan is in %s after the gate and the retry were denied, want conformance-audit-escalated", r.state)
	}
	c.deny = map[string]bool{}
	override, err := events.New(&eventsv1alpha1.OverrideRecorded{Person: "p", Gate: "conformance", Tree: inputTree, Reason: "fine", Plan: "p1"},
		events.Attributes{ID: "override-p1", Source: "/person", Subject: "p1", Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	if err := k.follow(override); err != nil {
		t.Fatal(err)
	}
	if err := k.fireFor(t.Context(), override); err != nil {
		t.Fatal(err)
	}
	if r.state != "awaiting-approval" {
		t.Fatalf("the plan is in %s after the override, want awaiting-approval", r.state)
	}
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, auditHeading) {
		t.Errorf("the implementing task after an override allowed the gate holds the audit's findings:\n%s", got)
	}
}

// Verifies: JDG-008
func TestReviewAPassingFirstAuditRequestsTheSecond(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := grantKernel(t, c)
	k.cfg.Reviewers = map[string]int64{"conformance": 2}
	r.state = "conformance-audit"
	evs := succeeded(t, k, r, "conformance-audit", `{"verdict":"VERDICT_PASS",`+provedJSON+`}`, "")
	if err := k.fireFor(t.Context(), evs[2]); err != nil {
		t.Fatal(err)
	}
	if got := requestsCausedBy(c, evs[2].GetId()); len(got) != 1 {
		t.Errorf("after a passing first audit the kernel requested %d audits, want 1; calls %v", len(got), c.calls)
	}
}

// Verifies: JDG-008
func TestOnlyAStateJudgedInTheGateRoleCountsJudges(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, state, gate, action, out string
	}{
		{name: "an agent run in the agent role", state: "second-opinion", gate: "ambiguity", action: "advance", out: `{"answers":[]}`},
		{name: "a check in the gate role", state: "checking", gate: "checks", action: "checks", out: `{"verifyPassed":{"value":true}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sc := &scriptClient{}
			k, r := grantKernel(t, sc)
			k.cfg.Reviewers = map[string]int64{c.gate: 2}
			r.state = c.state
			evs := succeeded(t, k, r, c.state, c.out, "")
			if err := k.fireFor(t.Context(), evs[2]); err != nil {
				t.Fatal(err)
			}
			if got := requestsCausedBy(sc, evs[2].GetId()); len(got) != 0 {
				t.Errorf("the kernel requested a second run of %s: %v", c.state, sc.calls)
			}
			if !slices.Contains(sc.calls, "decide:"+c.action) {
				t.Errorf("the kernel's calls are %v, want %s decided on the first result", sc.calls, c.action)
			}
		})
	}
}

// Verifies: JDG-005, JDG-007
func TestThePlanningTaskSaysWhatTheGateCounted(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	planned(t, k, r, twoQuestions)
	result(t, k, r, "second-opinion", `{"answers":[{"questionId":"q1","answer":"yes",`+proofJSON+`},{"questionId":"q2","answer":"no",`+proofJSON+`}]}`)
	// q1 is compared twice, first as differing; q2 is left out. The gate counts
	// both as disagreed (shared.DisagreedQuestions), so the planner is told so.
	result(t, k, r, "comparing", `{"comparisons":[{"questionId":"q1","agree":false,"reason":"No."},{"questionId":"q1","agree":true,"reason":"Same.",`+proofJSON+`}],`+provedJSON+`}`)
	got := taskOfState(t, k, r, "planning")
	for _, want := range []string{
		"- `q1`: Is a?; the planning agent's answer: yes, a; the second opinion's answer: yes; they do not agree\n",
		"- `q2`: Is b?; the planning agent's answer: no, b; the second opinion's answer: no; they do not agree\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the planning task =\n%s\nwant it to hold\n%s", got, want)
		}
	}
}
