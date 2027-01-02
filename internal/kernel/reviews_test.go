// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/kernel/firstworkflow"
	"form31.dev/form31/internal/shared"
)

// logClient is a control plane that keeps the log in memory, with the
// decisions it makes.
type logClient struct {
	fakeClient
	log  []*controlplanev1alpha1.Entry
	deny map[string]bool
}

func (c *logClient) add(e *cloudeventsv1.CloudEvent) uint64 {
	position := uint64(len(c.log) + 1)
	c.log = append(c.log, &controlplanev1alpha1.Entry{Event: e, Position: position})
	return position
}

func (c *logClient) Append(_ context.Context, req *controlplanev1alpha1.AppendRequest) (*controlplanev1alpha1.AppendResponse, error) {
	res := &controlplanev1alpha1.AppendResponse{}
	for _, e := range req.GetEvents() {
		res.Positions = append(res.Positions, c.add(e))
	}
	return res, nil
}

func (c *logClient) Decide(_ context.Context, req *controlplanev1alpha1.DecideRequest) (*controlplanev1alpha1.DecideResponse, error) {
	outcome := eventsv1alpha1.DecisionMade_OUTCOME_ALLOW
	if c.deny[req.GetAction()] {
		outcome = eventsv1alpha1.DecisionMade_OUTCOME_DENY
	}
	e, err := events.New(&eventsv1alpha1.DecisionMade{Outcome: outcome, Action: req.GetAction(), Plan: req.GetPlan()},
		events.Attributes{
			ID: fmt.Sprintf("decision-%d", len(c.log)+1), Source: "/controlplane", Subject: req.GetPlan(), Tenant: "kernel", Cause: req.GetCause(),
		})
	if err != nil {
		return nil, err
	}
	return &controlplanev1alpha1.DecideResponse{Position: c.add(e), Outcome: outcome}, nil
}

func (c *logClient) Query(_ context.Context, req *controlplanev1alpha1.QueryRequest) (*controlplanev1alpha1.QueryResponse, error) {
	res := &controlplanev1alpha1.QueryResponse{}
	for _, entry := range c.log {
		if entry.GetPosition() > req.GetAfter() && (req.GetLimit() == 0 || len(res.Events) < int(req.GetLimit())) {
			res.Events = append(res.Events, entry)
		}
	}
	return res, nil
}

// reviewRun is a plan of the first workflow whose kernel handles a log.
type reviewRun struct {
	t       *testing.T
	c       *logClient
	k       *kernel
	handled int
	events  int
}

func newReviewKernel(t *testing.T, c *logClient, step configv1alpha1.Project_ArchiveStep) *kernel {
	t.Helper()
	wf, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	k, err := newKernel(Config{
		Client: c, Workflow: wf, TrunkBranch: "main", KernelVersion: "v1", Project: Project{ArchiveStep: step},
		Base: &runnerv1alpha1.Invocation{
			Component: &harnessv1alpha1.Component{Name: "scripted", Version: "1"},
			Input:     &harnessv1alpha1.Input{Repo: "case", Tree: "t1"},
		},
		HeadCommit: func(_ context.Context, pc PlanCommit) (string, string, error) {
			return "head-" + pc.Tree, shared.HeadCommitText(pc.Tree, pc.Parent, "1700000000 +0000", pc.Title, pc.Plan, pc.Track, pc.SignedOffBy), nil
		},
		Resolve: func(context.Context, *runnerv1alpha1.Invocation) (bool, string, error) {
			t.Error("the kernel asked whether an action happened")
			return false, "", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// reviewPlan returns the run of the plan a1 in the state, with the tree t1.
func reviewPlan(t *testing.T, step configv1alpha1.Project_ArchiveStep, state string) *reviewRun {
	t.Helper()
	c := &logClient{deny: map[string]bool{}}
	run := &reviewRun{t: t, c: c, k: newReviewKernel(t, c, step)}
	follow(t, run.k, &eventsv1alpha1.PlanAdded{Plan: "a1", Track: "a"}, "add-a1")
	r := run.plan()
	r.started, r.state, r.head = true, state, "t1"
	r.tree, r.commit = "t0", "c0"
	return run
}

func (run *reviewRun) plan() *planRun { return run.k.plans["a1"] }

// drain handles every event of the log that the kernel has not handled.
func (run *reviewRun) drain() {
	run.t.Helper()
	for ; run.handled < len(run.c.log); run.handled++ {
		entry := run.c.log[run.handled]
		run.k.index(entry)
		if err := run.k.handle(run.t.Context(), entry); err != nil {
			run.t.Fatal(err)
		}
	}
}

// add appends an event of someone other than the kernel to the log.
func (run *reviewRun) add(data proto.Message, source, subject string) {
	run.t.Helper()
	run.events++
	e, err := events.New(data, events.Attributes{ID: fmt.Sprintf("outside-%d", run.events), Source: source, Subject: subject, Tenant: "kernel"})
	if err != nil {
		run.t.Fatal(err)
	}
	run.c.add(e)
}

// finish ends the invocation with the output and the outcome, after the events
// that its report holds.
func (run *reviewRun) finish(invocation, out, tree string, outcome eventsv1alpha1.InvocationFinished_Outcome, rejections ...*eventsv1alpha1.ApprovalRecorded) {
	run.t.Helper()
	run.add(&eventsv1alpha1.InvocationResult{Invocation: invocation, Output: out, Tree: tree, EvidenceCheck: &eventsv1alpha1.InvocationResult_EvidenceCheck{}}, "/runner", invocation)
	for _, a := range rejections {
		run.add(a, "/runner", "a1")
	}
	run.add(&eventsv1alpha1.InvocationFinished{Invocation: invocation, Outcome: outcome}, "/runner", invocation)
	run.drain()
}

func (run *reviewRun) succeed(invocation, out string) {
	run.t.Helper()
	run.finish(invocation, out, "", eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED)
}

// requested returns the documents of the invocations that the log requests.
func (run *reviewRun) requested() []*runnerv1alpha1.Invocation {
	run.t.Helper()
	var out []*runnerv1alpha1.Invocation
	for _, entry := range run.c.log {
		if entry.GetEvent().GetType() != events.TypeInvocationRequested {
			continue
		}
		var req eventsv1alpha1.InvocationRequested
		if err := unpack(entry.GetEvent(), &req); err != nil {
			run.t.Fatal(err)
		}
		doc, err := events.Document(&req)
		if err != nil {
			run.t.Fatal(err)
		}
		out = append(out, doc)
	}
	return out
}

func (run *reviewRun) last() *runnerv1alpha1.Invocation {
	run.t.Helper()
	docs := run.requested()
	if len(docs) == 0 {
		run.t.Fatal("the kernel requested no invocation")
	}
	return docs[len(docs)-1]
}

// cancelled returns the invocations that the log cancels.
func (run *reviewRun) cancelled() []string {
	var out []string
	for _, entry := range run.c.log {
		var c eventsv1alpha1.CancelRequested
		if entry.GetEvent().GetType() == events.TypeCancelRequested && unpack(entry.GetEvent(), &c) == nil && c.GetInvocation() != "" {
			out = append(out, c.GetInvocation())
		}
	}
	return out
}

// firedTo returns the states that the log's transitions go to.
func (run *reviewRun) firedTo() []string {
	var out []string
	for _, entry := range run.c.log {
		var tf eventsv1alpha1.TransitionFired
		if entry.GetEvent().GetType() == events.TypeTransitionFired && unpack(entry.GetEvent(), &tf) == nil {
			out = append(out, tf.GetToState())
		}
	}
	return out
}

// entersAwaiting enters awaiting-approval, by a person's override of the
// conformance audit.
func entersAwaiting(t *testing.T, step configv1alpha1.Project_ArchiveStep) *reviewRun {
	t.Helper()
	run := reviewPlan(t, step, "conformance-audit-escalated")
	if step == configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE {
		run = reviewPlan(t, step, "archived-outside-checks-escalated")
		run.add(&eventsv1alpha1.CheckIngested{Check: "ci", Commit: "head-t1", Result: eventsv1alpha1.CheckIngested_RESULT_PASSED}, "/person", "a1")
	} else {
		run.add(&eventsv1alpha1.OverrideRecorded{
			Person: "p", Decision: "d1", Gate: "conformance", Plan: "a1", Tree: "t1", Reason: "because",
		}, "/person", "a1")
	}
	run.drain()
	if got := run.plan().state; got != "awaiting-approval" {
		t.Fatalf("the plan is in %s, want awaiting-approval", got)
	}
	return run
}

// Verifies: RVW-001
func TestTheReviewsAreReadWhileThePlanAwaitsApproval(t *testing.T) {
	t.Parallel()
	run := entersAwaiting(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING)
	read := run.last()
	action := read.GetForgeAction()
	want, _ := run.k.cfg.Workflow.Task("read-reviews")
	if read.GetOutputMessage() != "form31.forge.v1alpha1.Reviews" || read.GetInput().GetTask() != want ||
		read.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_EXTERNAL_ACTION ||
		action.GetKind() != harnessv1alpha1.ForgeAction_KIND_REVIEWS || action.GetHeadCommit().GetName() != "head-t1" ||
		action.GetTrunk() != "main" || read.GetRejections().GetPlan() != "a1" {
		t.Fatalf("the read is %v", read)
	}
	run.drain()
	run.succeed(read.GetInvocation(), `{"headCommit":"head-t1"}`)
	second := run.last()
	if second.GetInvocation() == read.GetInvocation() || second.GetRejections().GetPlan() != "a1" {
		t.Fatalf("after a read with no review the kernel requested %v, want another read", second)
	}
	run.finish(second.GetInvocation(), "", "", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED)
	if third := run.last(); third.GetInvocation() == second.GetInvocation() || third.GetRejections() == nil {
		t.Fatalf("after a failed read the kernel requested %v, want another read", third)
	}
	if got := run.firedTo(); len(got) != 1 {
		t.Errorf("the transitions go to %q, want only the entry into awaiting-approval", got)
	}
}

// Verifies: RVW-001
func TestAnApprovalOrLeavingTheStateCancelsTheRead(t *testing.T) {
	t.Parallel()
	t.Run("approval", func(t *testing.T) {
		t.Parallel()
		run := entersAwaiting(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING)
		run.drain()
		read := run.last().GetInvocation()
		run.c.deny["mergeApproval"], run.c.deny["resume"] = true, true
		run.add(&eventsv1alpha1.ApprovalRecorded{Person: "p", Tree: "t1", Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED}, "/person", "a1")
		before := len(run.requested())
		run.drain()
		if got := run.cancelled(); len(got) != 1 || got[0] != read {
			t.Errorf("the kernel cancelled %q, want %s", got, read)
		}
		run.finish(read, "", "", eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED)
		if got := len(run.requested()); got != before {
			t.Errorf("the kernel requested %d invocations after an approval, want none", got-before)
		}
	})
	t.Run("leaving", func(t *testing.T) {
		t.Parallel()
		run := entersAwaiting(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING)
		run.drain()
		read := run.last().GetInvocation()
		run.add(&eventsv1alpha1.CancelRequested{Plan: "a1", RequestedBy: "p"}, "/person", "a1")
		run.drain()
		if got := run.cancelled(); len(got) != 1 || got[0] != read {
			t.Errorf("the kernel cancelled %q, want %s", got, read)
		}
	})
}

// Verifies: RVW-001
func TestAReadInDoubtIsRequestedAgainAfterARestart(t *testing.T) {
	t.Parallel()
	run := entersAwaiting(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING)
	run.drain()
	read := run.last().GetInvocation()
	run.add(&eventsv1alpha1.LeaseGranted{Lease: read}, "/controlplane", read)
	run.add(&eventsv1alpha1.LeaseExpired{Lease: read}, "/controlplane", read)

	again := &reviewRun{t: t, c: run.c, k: newReviewKernel(t, run.c, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING), events: 100}
	follow(t, again.k, &eventsv1alpha1.PlanAdded{Plan: "a1", Track: "a"}, "add-a1")
	r := again.plan()
	r.started, r.state, r.head = true, "conformance-audit-escalated", "t1"
	r.tree, r.commit = "t0", "c0"
	if err := again.k.start(t.Context(), run.c.log); err != nil {
		t.Fatal(err)
	}
	if got := again.last(); got.GetInvocation() == read || got.GetRejections().GetPlan() != "a1" {
		t.Errorf("after a restart the kernel requested %v, want the read again", got)
	}
}

// rejection is the rejection of t1 that the read records.
func rejection(read, person, review, comment string, lines ...*eventsv1alpha1.ApprovalRecorded_LineComment) *eventsv1alpha1.ApprovalRecorded {
	return &eventsv1alpha1.ApprovalRecorded{
		Person: person, Tree: "t1", Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED,
		Comment: comment, Review: review, Invocation: read, LineComments: lines,
	}
}

// Verifies: RVW-007
func TestARejectionSendsThePlanBackWithItsComments(t *testing.T) {
	t.Parallel()
	for step, back := range map[configv1alpha1.Project_ArchiveStep]string{
		configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING: "implementing",
		configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE:  "archived-implementing",
	} {
		t.Run(back, func(t *testing.T) {
			t.Parallel()
			run := sentBack(t, step, back)
			checkHolds(t, run.last().GetInput().GetTask(),
				"octo@example.com", "Split this", "a.go", "line 12", "the long line", "Too long", "kim@example.com", "And rename")
			if got := run.firedTo(); len(got) != 2 {
				t.Errorf("the transitions go to %q, want one move back", got)
			}
			if got := run.cancelled(); len(got) != 0 {
				t.Errorf("the kernel cancelled %q, the read that reported", got)
			}
			checkHolds(t, replayedSection(t, run, step), "And rename", "Too long")
		})
	}
}

// sentBack sends the plan back to the state back by two rejections that one
// read reports.
func sentBack(t *testing.T, step configv1alpha1.Project_ArchiveStep, back string) *reviewRun {
	t.Helper()
	run := entersAwaiting(t, step)
	run.drain()
	read := run.last().GetInvocation()
	run.c.deny["mergeApproval"] = true
	line := &eventsv1alpha1.ApprovalRecorded_LineComment{Id: "c1", Path: "a.go", Line: 12, Lines: "the long line", Body: "Too long", Author: "octo"}
	run.finish(read, `{"headCommit":"head-t1"}`, "", eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED,
		rejection(read, "octo@example.com", "r1", "Split this", line),
		rejection(read, "kim@example.com", "r2", "And rename"))
	if got := run.plan().state; got != back {
		t.Fatalf("the plan is in %s, want %s", got, back)
	}
	return run
}

// replayedSection returns the rejections section of a kernel that follows the
// log of run again.
func replayedSection(t *testing.T, run *reviewRun, step configv1alpha1.Project_ArchiveStep) string {
	t.Helper()
	k := newReviewKernel(t, run.c, step)
	follow(t, k, &eventsv1alpha1.PlanAdded{Plan: "a1", Track: "a"}, "add-a1")
	for _, entry := range run.c.log {
		k.index(entry)
		if err := k.follow(entry.GetEvent()); err != nil {
			t.Fatal(err)
		}
	}
	return k.plans["a1"].rejectionsSection()
}

// checkHolds fails the test for each of wants that text does not hold.
func checkHolds(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("the text does not hold %q:\n%s", want, text)
		}
	}
}

// merged takes the plan through its merge, to the read of the comments.
func merged(t *testing.T) (*reviewRun, string) {
	t.Helper()
	run := reviewPlan(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING, "merging")
	r := run.plan()
	req, err := r.request(t.Context(), "merging", run.k.states["merging"].GetInvoke(), "cause")
	if err != nil {
		t.Fatal(err)
	}
	run.c.add(req)
	run.drain()
	run.succeed(run.last().GetInvocation(), `{"commit":"m1"}`)
	if got := r.state; got != "reading-comments" {
		t.Fatalf("the plan is in %s, want reading-comments", got)
	}
	run.drain()
	return run, run.last().GetInvocation()
}

const twoComments = `{"headCommit":"head-t1","reviews":[` +
	`{"id":"r2","login":"ana","state":"STATE_COMMENTED","body":"Maybe document it","url":"http://forge.test/r2",` +
	`"comments":[{"id":"c2","path":"b.go","line":3,"lines":"x := 1","body":"A better name?","author":"ana"}]},` +
	`{"id":"r3","login":"bo","state":"STATE_DISMISSED","body":"dismissed body"},` +
	`{"id":"r1","login":"octo","state":"STATE_CHANGES_REQUESTED","body":"recorded body"}]}`

// proposingRun merges the plan and takes it to proposing-follow-ups.
func proposingRun(t *testing.T) (*reviewRun, string) {
	t.Helper()
	run, read := merged(t)
	run.plan().followRejection("recorded", rejection("read", "octo@example.com", "r1", "recorded body"))
	run.succeed(read, twoComments)
	if got := run.plan().state; got != "proposing-follow-ups" {
		t.Fatalf("the plan is in %s, want proposing-follow-ups", got)
	}
	run.drain()
	return run, run.last().GetInvocation()
}

// Verifies: RVW-009, RVW-010
func TestTheCommentsToTriageGoToThePlanner(t *testing.T) {
	t.Parallel()
	run, _ := proposingRun(t)
	doc := run.last()
	task := doc.GetInput().GetTask()
	for _, want := range []string{"r2", "Maybe document it", "ana", "c2", "b.go", "line 3", "x := 1", "A better name?"} {
		if !strings.Contains(task, want) {
			t.Errorf("the task does not hold %q:\n%s", want, task)
		}
	}
	for _, no := range []string{"dismissed body", "recorded body"} {
		if strings.Contains(task, no) {
			t.Errorf("the task holds %q", no)
		}
	}
	if doc.GetModelRole() != "planner" || doc.GetOutputMessage() != "form31.workflow.v1alpha1.FollowUpProposals" || doc.GetRejections() != nil {
		t.Errorf("the run is %v", doc)
	}

	none, read := merged(t)
	none.succeed(read, `{"reviews":[{"id":"r4","login":"ana","state":"STATE_APPROVED"},{"id":"r5","login":"bo","state":"STATE_DISMISSED","body":"x"}]}`)
	if got := none.plan().state; got != "merged" {
		t.Errorf("with no comment to triage the plan is in %s, want merged", got)
	}
}

// Verifies: RVW-010, RVW-014, RVW-016
func TestTheProposalsArePostedOnce(t *testing.T) {
	t.Parallel()
	for name, out := range map[string]string{
		"missing": `{"proposals":[{"comment":"r2","kind":"KIND_NOTHING","reason":"x"}]}`,
		"twice":   `{"proposals":[{"comment":"r2","kind":"KIND_NOTHING"},{"comment":"r2","kind":"KIND_NOTHING"},{"comment":"c2","kind":"KIND_NOTHING"}]}`,
		"unknown": `{"proposals":[{"comment":"r2","kind":"KIND_NOTHING"},{"comment":"c2","kind":"KIND_NOTHING"},{"comment":"zz","kind":"KIND_NOTHING"}]}`,
		"no kind": `{"proposals":[{"comment":"r2"},{"comment":"c2","kind":"KIND_NOTHING"}]}`,
		"no reason": `{"proposals":[{"comment":"r2","kind":"KIND_NOTHING"},` +
			`{"comment":"c2","kind":"KIND_ISSUE","title":"Rename x","text":"x says nothing","reason":"readability"}]}`,
		"an issue with no title": `{"proposals":[{"comment":"r2","kind":"KIND_NOTHING","reason":"documented"},` +
			`{"comment":"c2","kind":"KIND_ISSUE","text":"x says nothing","reason":"readability"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkProposalsFail(t, out)
		})
	}

	run, invocation := proposingRun(t)
	run.finish(invocation, `{"proposals":[{"comment":"r2","kind":"KIND_NOTHING","reason":"already documented"},`+
		`{"comment":"c2","kind":"KIND_ISSUE","title":"Rename x","text":"x says nothing","reason":"readability"}]}`,
		"t9", eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED)
	r := run.plan()
	if r.state != "posting-follow-ups" || r.head != "t1" {
		t.Fatalf("the plan is in %s with the tree %s, want posting-follow-ups with t1", r.state, r.head)
	}
	run.drain()
	comment := run.last()
	action := comment.GetForgeAction()
	if action.GetKind() != harnessv1alpha1.ForgeAction_KIND_COMMENT || action.GetHeadCommit().GetName() != "head-t1" {
		t.Fatalf("the action is %v", action)
	}
	first, _, _ := strings.Cut(action.GetBody(), "\n")
	if !strings.Contains(first, "a1") {
		t.Errorf("the first line %q does not name the plan", first)
	}
	checkHolds(t, action.GetBody(), "r2", "ana", "> Maybe document it", "Nothing", "already documented",
		"c2", "> A better name?", "issue", "Rename x", "x says nothing", "readability", "http://forge.test/r2")
	checkPostedAfterDoubt(t, run, comment)
}

// checkProposalsFail fails the test unless a proposing run with the output out
// fires failed.
func checkProposalsFail(t *testing.T, out string) {
	t.Helper()
	run, invocation := proposingRun(t)
	run.succeed(invocation, out)
	if got := run.plan().state; got != "proposing-follow-ups" {
		t.Errorf("the plan is in %s, want the retry of proposing-follow-ups", got)
	}
	var last eventsv1alpha1.TransitionFired
	for _, entry := range run.c.log {
		if entry.GetEvent().GetType() == events.TypeTransitionFired {
			if err := unpack(entry.GetEvent(), &last); err != nil {
				t.Fatal(err)
			}
		}
	}
	if last.GetTrigger() != "failed" {
		t.Errorf("the kernel fired %s, want failed", last.GetTrigger())
	}
}

// checkPostedAfterDoubt fails the test unless the comment action in doubt runs
// again with the same body, and the plan merges after it.
func checkPostedAfterDoubt(t *testing.T, run *reviewRun, comment *runnerv1alpha1.Invocation) {
	t.Helper()
	run.add(&eventsv1alpha1.LeaseGranted{Lease: comment.GetInvocation()}, "/controlplane", comment.GetInvocation())
	run.add(&eventsv1alpha1.LeaseExpired{Lease: comment.GetInvocation()}, "/controlplane", comment.GetInvocation())
	run.drain()
	if again := run.last(); again.GetInvocation() == comment.GetInvocation() || again.GetForgeAction().GetBody() != comment.GetForgeAction().GetBody() {
		t.Errorf("after a comment in doubt the kernel requested %v", again)
	}
	run.drain()
	run.succeed(run.last().GetInvocation(), `{"id":"9"}`)
	if got := run.plan().state; got != "merged" {
		t.Errorf("the plan is in %s, want merged", got)
	}
}

// Verifies: RVW-001, RVW-007
func TestARejectionThatAReadReportsLateDoesNotCount(t *testing.T) {
	t.Parallel()
	t.Run("after an approval", func(t *testing.T) {
		t.Parallel()
		run := entersAwaiting(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING)
		run.drain()
		read := run.last().GetInvocation()
		run.add(&eventsv1alpha1.ApprovalRecorded{Person: "p", Tree: "t1", Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED}, "/person", "a1")
		run.drain()
		run.finish(read, `{"headCommit":"head-t1"}`, "", eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED,
			rejection(read, "p", "r1", "Split this"))
		r := run.plan()
		if got := r.approvers("t1"); len(got) != 1 || got[0] != "p" {
			t.Errorf("after a late rejection the approvers of t1 are %q, want p (decision 0572)", got)
		}
		if len(r.review.rejections) != 0 || r.review.sentBack != "" {
			t.Errorf("the late rejection was recorded: %v, sent back %q", r.review.rejections, r.review.sentBack)
		}
	})
	t.Run("after its cancel", func(t *testing.T) {
		t.Parallel()
		run := entersAwaiting(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING)
		run.drain()
		read := run.last().GetInvocation()
		run.add(&eventsv1alpha1.CancelRequested{Plan: "a1", RequestedBy: "p"}, "/person", "a1")
		run.drain()
		run.finish(read, `{"headCommit":"head-t1"}`, "", eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED,
			rejection(read, "octo@example.com", "r1", "Split this"))
		if r := run.plan(); len(r.review.rejections) != 0 || r.review.sentBack != "" {
			t.Errorf("the rejection of a cancelled read was recorded: %v, sent back %q", r.review.rejections, r.review.sentBack)
		}
	})
}

// Verifies: RVW-001
func TestAReadNoRunnerClaimedIsNotRequestedAgainAfterARestart(t *testing.T) {
	t.Parallel()
	run := entersAwaiting(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING)
	run.drain()
	read := run.last().GetInvocation()

	again := &reviewRun{t: t, c: run.c, k: newReviewKernel(t, run.c, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING), events: 100}
	follow(t, again.k, &eventsv1alpha1.PlanAdded{Plan: "a1", Track: "a"}, "add-a1")
	r := again.plan()
	r.started, r.state, r.head = true, "conformance-audit-escalated", "t1"
	r.tree, r.commit = "t0", "c0"
	if err := again.k.start(t.Context(), run.c.log); err != nil {
		t.Fatal(err)
	}
	if got := again.last(); got.GetInvocation() != read {
		t.Errorf("after a restart the kernel requested %v, want only the read %s that no runner claimed", got, read)
	}
}

// Verifies: RVW-007
func TestTheRejectionsAreNotToldAgainAfterAnImplementingRunSucceeds(t *testing.T) {
	t.Parallel()
	run := sentBack(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING, "implementing")
	run.drain()
	run.finish(run.last().GetInvocation(), `{"summary":"Split it"}`, "t2", eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED)
	if section := run.plan().rejectionsSection(); section != "" {
		t.Errorf("after the implementing run succeeded the next task still holds:\n%s", section)
	}
}

// Verifies: RVW-007
func TestTheLinesOfALineCommentStayInsideTheirFence(t *testing.T) {
	t.Parallel()
	text := lineCommentText(&eventsv1alpha1.ApprovalRecorded_LineComment{Path: "doc.md", Line: 4, StartLine: 2, Lines: "```go\nx := 1\n```\n"})
	if !strings.Contains(text, "````\n```go\nx := 1\n```\n````") || !strings.Contains(text, "lines 2 to 4") {
		t.Errorf("the line comment's text is\n%s", text)
	}
}

// Verifies: RVW-015
func TestTheFollowUpCommentMentionsNobody(t *testing.T) {
	t.Parallel()
	run, invocation := proposingRun(t)
	run.finish(invocation, `{"proposals":[{"comment":"r2","kind":"KIND_NOTHING","reason":"@ana said so"},`+
		`{"comment":"c2","kind":"KIND_ISSUE","title":"Ask @form31/core","text":"cc @octo-cat, (@bob) and x@y.dev; keep `+"`@ana`"+`","reason":"@ana"}]}`,
		"t9", eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED)
	run.drain()
	body := run.last().GetForgeAction().GetBody()
	checkHolds(t, body, "`@ana` said so", "Ask `@form31/core`", "cc `@octo-cat`, (`@bob`) and x@y.dev; keep `@ana`", "Why: `@ana`")
	for _, bare := range []string{" @ana", " @octo-cat", "(@bob", " @form31"} {
		if strings.Contains(body, bare) {
			t.Errorf("the body mentions %q:\n%s", bare, body)
		}
	}
}

// Verifies: RVW-015
func TestAMentionInsideACodeSpanStaysAsItIs(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"`see @x`":          "`see @x`",
		"a `b` @c `d @e`":   "a `b` `@c` `d @e`",
		"``a ` @b`` @c":     "``a ` @b`` `@c`",
		"x ` @a":            "x \\` `@a`",
		"@a`c`":             "`@a` `c`",
		"`a` `` @b":         "`a` \\`\\` `@b`",
		"`b`@c":             "`b` `@c`",
		"@a, (@b) x@y.dev":  "`@a`, (`@b`) x@y.dev",
		"ask @form31/core.": "ask `@form31/core`.",
	} {
		if got := quietMentions(in); got != want {
			t.Errorf("quietMentions(%q) = %q, want %q", in, got, want)
		}
	}
}
