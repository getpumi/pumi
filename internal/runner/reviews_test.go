// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
)

// reviewsFixture returns a fixture whose invocation is a read of the reviews of
// the head commit h2, which the fake forge adapter answers with out, with the
// rejections of the plan a1 when rejects is true.
func reviewsFixture(t *testing.T, out string, rejects bool) *fixture {
	t.Helper()
	f := newFixture(t, forgeReadMode)
	setFake(t, fakeAdapterOutput, out)
	f.withForge(t)
	f.cfg.Forge.Reviewers = map[string]string{"octo": "octo@example.com"}
	f.externalAction()
	f.doc.OutputMessage = "form31.forge.v1alpha1.Reviews"
	f.doc.ForgeAction = &harnessv1alpha1.ForgeAction{
		Kind: harnessv1alpha1.ForgeAction_KIND_REVIEWS, HeadCommit: &harnessv1alpha1.Commit{Name: "h2"}, Trunk: "main",
	}
	if rejects {
		f.doc.Rejections = &runnerv1alpha1.Invocation_Rejections{Plan: "a1", RecordedReviews: []string{"seen"}}
	}
	return f
}

const mappedReview = `{"id":"r1","login":"octo","state":"STATE_CHANGES_REQUESTED","body":"Split this",` +
	`"comments":[{"id":"c1","path":"a.go","line":12,"lines":"x","body":"Too long","author":"octo"}]}`

// Verifies: RVW-002
func TestAReadWithRejectionsWaitsUntilTheReviewsAreAvailable(t *testing.T) {
	t.Parallel()
	f := reviewsFixture(t, `{"headCommit":"h2"}`, true)
	f.cfg.CheckInterval = time.Hour
	var available time.Time
	claimed := time.Now()
	f.service.availableWhen = func() bool {
		if time.Since(claimed) < 300*time.Millisecond {
			return false
		}
		if available.IsZero() {
			available = time.Now()
		}
		return true
	}
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	if _, err := RunOne(ctx, f.cfg); err != nil {
		t.Fatalf("RunOne: %v", err)
	}
	if report := f.service.report(t); report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Fatalf("the outcome is %v; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if started := adapterStart(t, f.service.log()); available.IsZero() || started.Before(available) {
		t.Errorf("the adapter started at %v, before the reviews were available at %v", started, available)
	}
}

// Verifies: RVW-002
func TestAReadWithNoRejectionsStartsAtOnce(t *testing.T) {
	t.Parallel()
	f := reviewsFixture(t, `{"headCommit":"h2"}`, false)
	f.cfg.CheckInterval = time.Hour
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	if _, err := RunOne(ctx, f.cfg); err != nil {
		t.Fatalf("RunOne: %v", err)
	}
	if report := f.service.report(t); report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Errorf("the outcome is %v; the log is\n%s", report.GetOutcome(), f.service.log())
	}
}

// Verifies: RVW-003
func TestAReviewThatRequestsChangesIsARejection(t *testing.T) {
	t.Parallel()
	others := []string{
		`{"id":"r2","login":"octo","state":"STATE_COMMENTED","body":"b"}`,
		`{"id":"r3","login":"octo","state":"STATE_APPROVED"}`,
		`{"id":"r4","login":"stranger","state":"STATE_CHANGES_REQUESTED","body":"b"}`,
		`{"id":"r5","login":"octo","state":"STATE_DISMISSED","body":"b"}`,
		`{"id":"seen","login":"octo","state":"STATE_CHANGES_REQUESTED","body":"b"}`,
	}
	out := `{"headCommit":"h2","reviews":[` + strings.Join(append([]string{mappedReview}, others...), ",") + `]}`
	f := reviewsFixture(t, out, true)
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Fatalf("the outcome is %v; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if len(report.GetEvents()) != 1 {
		t.Fatalf("the report holds %v, want one rejection", report.GetEvents())
	}
	e := report.GetEvents()[0]
	var a eventsv1alpha1.ApprovalRecorded
	if e.GetType() != events.TypeApprovalRecorded || e.GetProtoData().UnmarshalTo(&a) != nil {
		t.Fatalf("the event is %v", e)
	}
	if e.GetAttributes()["subject"].GetCeString() != "a1" || e.GetId() != "plan-1/1/rejection/1" ||
		a.GetPerson() != "octo@example.com" || a.GetAnswer() != eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED ||
		a.GetTree() != f.doc.GetInput().GetTree() || a.GetReview() != "r1" || a.GetInvocation() != "plan-1/1" ||
		a.GetComment() != "Split this" || len(a.GetLineComments()) != 1 || a.GetLineComments()[0].GetLine() != 12 {
		t.Errorf("the rejection is %v of %v", &a, e)
	}

	after := reviewsFixture(t, `{"headCommit":"h2","reviews":[`+mappedReview+`]}`, false)
	if report := after.runOne(t); len(report.GetEvents()) != 0 || report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Errorf("a read after the merge reported %v with %v", report.GetOutcome(), report.GetEvents())
	}
}

// Verifies: RVW-004
func TestAReadWithAWrongReviewFails(t *testing.T) {
	t.Parallel()
	of := func(review string) string {
		return `{"headCommit":"h2","reviews":[` + mappedReview + `,` + review + `]}`
	}
	for name, tc := range map[string]struct{ out, why string }{
		"another head commit": {`{"headCommit":"h1"}`, "another commit"},
		"no id":               {of(`{"login":"a","state":"STATE_COMMENTED"}`), "review 2 has no id"},
		"no login":            {of(`{"id":"r9","state":"STATE_COMMENTED"}`), "no login"},
		"no state":            {of(`{"id":"r9","login":"a"}`), "r9"},
		"an unknown state":    {of(`{"id":"r9","login":"a","state":9}`), "r9"},
		"no path":             {of(`{"id":"r9","login":"a","state":"STATE_COMMENTED","comments":[{"line":1}]}`), "no path"},
		"a line below 1":      {of(`{"id":"r9","login":"a","state":"STATE_COMMENTED","comments":[{"path":"a.go"}]}`), "line"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			reviewsFixture(t, tc.out, true).checkFailsWithNothing(t, tc.why)
		})
	}
}

// Verifies: FRG-001, RVW-014
func TestACommentWithNoIDFails(t *testing.T) {
	t.Parallel()
	f := reviewsFixture(t, `{}`, false)
	f.doc.OutputMessage = "form31.forge.v1alpha1.CommentPosted"
	f.doc.ForgeAction.Kind = harnessv1alpha1.ForgeAction_KIND_COMMENT
	f.checkFailsWithNothing(t, "no id")
}
