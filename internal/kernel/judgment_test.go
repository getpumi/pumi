// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	controlplanev1alpha1 "getpumi.dev/pumi/api/gen/pumi/controlplane/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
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

// entered lets the kernel follow the transition of p1 into the state to, which
// starts a new round of its runs.
func entered(t *testing.T, k *kernel, to string) {
	t.Helper()
	follow(t, k, &eventsv1alpha1.TransitionFired{Plan: "p1", FromState: "from", ToState: to, Trigger: "result"}, fmt.Sprintf("entered-%s-%d", to, len(k.documents)))
}

// Verifies: JDG-003
func TestImplementingAfterAFailingAuditGetsItsReasons(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, auditHeading) {
		t.Errorf("the first implementing task holds the audit's findings:\n%s", got)
	}
	entered(t, k, "conformance-audit")
	result(t, k, r, "conformance-audit", `{"verdict":"VERDICT_FAIL","reason":"FOO-002 has no code"}`)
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
	entered(t, k, "conformance-audit")
	result(t, k, r, "conformance-audit", `{"verdict":"VERDICT_PASS"}`)
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, auditHeading) {
		t.Errorf("the implementing task after a later round passed holds the audit's findings:\n%s", got)
	}
}

// Verifies: JDG-003
func TestAFailingAuditWithNoReasonSaysNoneWasGiven(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	result(t, k, r, "conformance-audit", `{"verdict":"VERDICT_FAIL"}`)
	if got := taskOfState(t, k, r, "implementing"); !strings.Contains(got, auditHeading+"\n") || !strings.Contains(got, "\n- none given\n") {
		t.Errorf("the implementing task after a failing audit with no reason =\n%s\nwant the section with none given", got)
	}
}

// Verifies: JDG-003
func TestOnlyTheFailingVerdictsOfTheRoundGiveReasons(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	k.cfg.Reviewers = map[string]int64{"conformance": 2}
	entered(t, k, "conformance-audit")
	result(t, k, r, "conformance-audit", `{"verdict":"VERDICT_PASS","reason":"all good"}`)
	result(t, k, r, "conformance-audit", `{"verdict":"VERDICT_FAIL","reason":"BAR-001 has no test"}`)
	got := taskOfState(t, k, r, "implementing")
	if !strings.Contains(got, "\n- BAR-001 has no test\n") || strings.Contains(got, "all good") {
		t.Errorf("the implementing task after one pass and one fail =\n%s\nwant only the failing verdict's reason", got)
	}
}

// Verifies: JDG-004
func TestTheSecondOpinionTaskListsTheOpenQuestions(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	planned(t, k, r, twoQuestions)
	want := strings.Join([]string{
		"",
		"## The open questions",
		"",
		"Answer each question by its id, and say whether your answer agrees with the planning agent's answer:",
		"",
		"- `q1`: Is a?; the planning agent's answer: yes, a",
		"- `q2`: Is b?; the planning agent's answer: no, b",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "second-opinion"); !strings.Contains(got, want) {
		t.Errorf("the second opinion task =\n%s\nwant it to hold\n%s", got, want)
	}
	for _, state := range []string{"planning", "plan-review", "implementing", "conformance-audit"} {
		if got := taskOfState(t, k, r, state); strings.Contains(got, questionsHeading) {
			t.Errorf("the task of %s holds the open questions:\n%s", state, got)
		}
	}
}

// Verifies: JDG-007
func TestPlanningAfterTheSecondOpinionGetsItsAnswers(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	if got := taskOfState(t, k, r, "planning"); strings.Contains(got, secondOpinionHeading) {
		t.Errorf("the first planning task holds the second opinion:\n%s", got)
	}
	planned(t, k, r, twoQuestions)
	if got := taskOfState(t, k, r, "planning"); strings.Contains(got, secondOpinionHeading) {
		t.Errorf("the planning task before the second opinion holds it:\n%s", got)
	}
	result(t, k, r, "second-opinion", `{"answers":[{"questionId":"q1","answer":"yes","agrees":true},{"questionId":"q2","answer":"maybe"}]}`)
	want := strings.Join([]string{
		"",
		"## The second opinion",
		"",
		"The second opinion answered each open question of your last plan. Take its answers into account and plan again:",
		"",
		"- `q1`: Is a?; the planning agent's answer: yes, a; the second opinion's answer: yes; they agree",
		"- `q2`: Is b?; the planning agent's answer: no, b; the second opinion's answer: maybe; they do not agree",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "planning"); !strings.Contains(got, want) {
		t.Errorf("the planning task after the second opinion =\n%s\nwant it to hold\n%s", got, want)
	}
	for _, state := range []string{"plan-review", "implementing", "second-opinion"} {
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
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	planned(t, k, r, twoQuestions)
	result(t, k, r, "second-opinion", `{"answers":[{"questionId":"q1","answer":"yes","agrees":true}]}`)
	want := "- `q2`: Is b?; the planning agent's answer: no, b; the second opinion gave no answer; they do not agree\n"
	if got := taskOfState(t, k, r, "planning"); !strings.Contains(got, want) {
		t.Errorf("the planning task =\n%s\nwant it to hold\n%s", got, want)
	}
}

// Verifies: JDG-011
func TestTheChecksNameThePlansChange(t *testing.T) {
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
