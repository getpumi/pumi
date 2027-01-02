// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	"form31.dev/form31/api/gen/form31/controlplane/v1alpha1/controlplanev1alpha1connect"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// The tests of f31 branch read a log that a fake control plane holds, and
// record the branch that the wiring would write (decisions 0289 and 0314).

// fakeLog is a control plane whose Query returns its events. It has no
// other method.
type fakeLog struct {
	controlplanev1alpha1connect.ControlPlaneServiceClient
	t       *testing.T
	entries []*controlplanev1alpha1.Entry
	// appends are the requests of the person's appends, which the fake
	// keeps and does not write.
	appends []*controlplanev1alpha1.AppendRequest
}

func (f *fakeLog) Query(_ context.Context, req *controlplanev1alpha1.QueryRequest) (*controlplanev1alpha1.QueryResponse, error) {
	types := map[string]bool{}
	for _, typ := range req.GetFilter().GetTypes() {
		types[typ] = true
	}
	subject := req.GetFilter().GetSubject()
	res := &controlplanev1alpha1.QueryResponse{Head: uint64(len(f.entries))}
	for _, e := range f.entries {
		if e.GetPosition() > req.GetAfter() && (len(types) == 0 || types[e.GetEvent().GetType()]) &&
			(subject == "" || e.GetEvent().GetAttributes()["subject"].GetCeString() == subject) {
			res.Events = append(res.Events, e)
		}
	}
	return res, nil
}

func (f *fakeLog) Append(_ context.Context, req *controlplanev1alpha1.AppendRequest) (*controlplanev1alpha1.AppendResponse, error) {
	f.appends = append(f.appends, req)
	return &controlplanev1alpha1.AppendResponse{}, nil
}

// versionOf returns the version of subject: how many events of the log
// have it as their subject.
func (f *fakeLog) versionOf(subject string) uint64 {
	var n uint64
	for _, e := range f.entries {
		if e.GetEvent().GetAttributes()["subject"].GetCeString() == subject {
			n++
		}
	}
	return n
}

// add appends the event e, which events.New returned with err, to the log.
func (f *fakeLog) add(e *cloudeventsv1.CloudEvent, err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
	f.entries = append(f.entries, &controlplanev1alpha1.Entry{Position: uint64(len(f.entries) + 1), Event: e})
}

// addAt returns a function that adds the event that events.New returns to the
// log, with the time attribute at, as the control plane writes it.
func (f *fakeLog) addAt(at time.Time) func(*cloudeventsv1.CloudEvent, error) {
	return func(e *cloudeventsv1.CloudEvent, err error) {
		f.t.Helper()
		if err == nil {
			events.SetTime(e, at)
		}
		f.add(e, err)
	}
}

// next returns the attributes of the log's next event.
func (f *fakeLog) next() events.Attributes {
	return events.Attributes{ID: fmt.Sprintf("event-%d", len(f.entries)+1), Source: "/test", Tenant: "local"}
}

// requested returns the invocation.requested of the invocation inv of plan,
// with the base tree and commit of the plan.
func requested(t *testing.T, plan, inv, baseTree, baseCommit string) *eventsv1alpha1.InvocationRequested {
	t.Helper()
	req, err := events.InvocationRequested(plan, &runnerv1alpha1.Invocation{
		Invocation: inv, IdempotencyKey: inv, Role: harnessv1alpha1.Role_ROLE_AGENT,
		Component: &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN},
		Input:     &harnessv1alpha1.Input{Tree: baseTree, BaseTree: baseTree}, BaseCommit: baseCommit,
	})
	if err != nil {
		t.Fatal(err)
	}
	return req
}

// noTitle is an output that fakeTitle reads no title from, as the wiring
// reads none from a request.
const noTitle = "asks"

// fakeTitle stands in for the wiring's reader of titles: a planning output is
// its title.
func fakeTitle(doc *runnerv1alpha1.Invocation, res *eventsv1alpha1.InvocationResult) (string, bool, error) {
	if doc.GetOutputMessage() != planningOutputName || res.GetOutput() == noTitle {
		return "", false, nil
	}
	return res.GetOutput(), true, nil
}

// updateName is the output message of a trunk update.
const updateName = "form31.forge.v1alpha1.Update"

// fakeBase stands in for the wiring's reader of an update's base: an update's
// output is its trunk commit.
func fakeBase(doc *runnerv1alpha1.Invocation, res *eventsv1alpha1.InvocationResult) (string, bool, error) {
	if doc.GetOutputMessage() != updateName || res.GetOutput() == "" {
		return "", false, nil
	}
	return res.GetOutput(), true, nil
}

// branchRun runs f31 branch with args on log, and returns the branch that
// the wiring was asked to write, its output and its error.
func branchRun(t *testing.T, log *fakeLog, args ...string) (*Branch, string, error) {
	t.Helper()
	var wrote *Branch
	var out, stderr bytes.Buffer
	err := Main(t.Context(), append([]string{"branch"}, args...), Env{
		Stdout: &out, Stderr: &stderr,
		Connect: func(context.Context, string) (*Session, error) {
			return &Session{Client: log, Person: "person@example.com", Close: func() error { return nil }}, nil
		},
		Branch: func(_ context.Context, b Branch) (string, error) {
			wrote = &b
			return "commit-1", nil
		},
		PlanningTitle: fakeTitle,
		UpdatedBase:   fakeBase,
	})
	return wrote, out.String() + stderr.String(), err
}

// planLog is the log of the plan p of the track t: p/1 succeeded with the
// tree tree-1, p/2 failed with the tree tree-2, and p/3 succeeded with no
// tree, as a check does.
func planLog(t *testing.T, baseCommit string) *fakeLog {
	t.Helper()
	ok, failed := eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "p", Track: "t"}, f.next()))
	for _, inv := range []struct {
		name, tree string
		outcome    eventsv1alpha1.InvocationFinished_Outcome
	}{{"p/1", "tree-1", ok}, {"p/2", "tree-2", failed}, {"p/3", "", ok}} {
		f.add(events.New(requested(t, "p", inv.name, "tree-0", baseCommit), f.next()))
		f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: inv.name, Tree: inv.tree}, f.next()))
		f.add(events.New(&eventsv1alpha1.InvocationFinished{Invocation: inv.name, Outcome: inv.outcome}, f.next()))
	}
	return f
}

// oneRun is the log of the plan q, whose one invocation q/1 succeeded with
// the result tree tree, and whose base commit is baseCommit.
func oneRun(t *testing.T, tree, baseCommit string) *fakeLog {
	t.Helper()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "q", Track: "t"}, f.next()))
	f.add(events.New(requested(t, "q", "q/1", "tree-0", baseCommit), f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "q/1", Tree: tree}, f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationFinished{Invocation: "q/1", Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED}, f.next()))
	return f
}

// TestBranchWritesThePlansLastTree: f31 branch asks the wiring for a
// commit of the newest tree that a succeeded result of the plan carries,
// with the plan's base commit as its parent and a message of the plan's title
// that names the plan and its track, and prints the invocation (decisions 0313
// to 0315 and 0590).
func TestBranchWritesThePlansLastTree(t *testing.T) {
	t.Parallel()
	b, out, err := branchRun(t, planLog(t, "commit-0"), "p", "form31/p")
	if err != nil {
		t.Fatalf("f31 branch p form31/p: %v\n%s", err, out)
	}
	want := Branch{Name: "form31/p", Plan: "p", Track: "t", Tree: "tree-1", Parent: "commit-0", Title: "Plan p"}
	if b == nil || *b != want {
		t.Fatalf("f31 branch asked for %+v, want %+v", b, want)
	}
	for _, s := range []string{"p", "form31/p", "commit-1", "p/1"} {
		if !strings.Contains(out, s) {
			t.Errorf("f31 branch wrote %q, want a line that names %s", out, s)
		}
	}
}

// TestBranchRefuses: f31 branch refuses a plan that the log does not
// hold, a plan with no result tree and a plan with no base commit, each
// with an error that says which, and writes no branch (decisions 0289 and
// 0313).
func TestBranchRefuses(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		log  *fakeLog
		want string
	}{
		"a plan the log does not hold": {log: planLog(t, "commit-0"), want: "the log has no plan q"},
		"a plan with no result tree":   {log: oneRun(t, "", "commit-0"), want: "the plan q has no result tree"},
		"a plan with no base commit":   {log: oneRun(t, "tree-1", ""), want: "the log records no base commit for the plan q"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, out, err := branchRun(t, tc.log, "q", "form31/q")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("f31 branch q form31/q = %v, want an error that says %q\n%s", err, tc.want, out)
			}
			if b != nil {
				t.Errorf("f31 branch asked for %+v, want no branch", b)
			}
		})
	}
}

// TestBranchTakesAPlanAndABranch: f31 branch takes two arguments.
func TestBranchTakesAPlanAndABranch(t *testing.T) {
	t.Parallel()
	if _, out, err := branchRun(t, planLog(t, "commit-0"), "p"); err == nil {
		t.Errorf("f31 branch p succeeded, want an error for the missing branch\n%s", out)
	}
}

// loggedInvocation is an invocation in a log: its input tree, the tree of
// its result, its outcome, whether it is a check rather than an agent run,
// and its plan when that is not r.
type loggedInvocation struct {
	name, input, tree string
	outcome           eventsv1alpha1.InvocationFinished_Outcome
	check             bool
	plan              string
}

// runsLog is the log of the plan r of the track t with the base tree tree-0
// and the base commit commit-0, with the invocations invs.
func runsLog(t *testing.T, invs ...loggedInvocation) *fakeLog {
	t.Helper()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "r", Track: "t"}, f.next()))
	for _, inv := range invs {
		plan := cmp.Or(inv.plan, "r")
		req := requested(t, plan, inv.name, "tree-0", "commit-0")
		doc, err := events.Document(req)
		if err != nil {
			t.Fatal(err)
		}
		doc.Input.Tree = inv.input
		if inv.check {
			doc.Component.Kind = harnessv1alpha1.Component_KIND_CHECK
		}
		if req, err = events.InvocationRequested(plan, doc); err != nil {
			t.Fatal(err)
		}
		f.add(events.New(req, f.next()))
		f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: inv.name, Tree: inv.tree}, f.next()))
		f.add(events.New(&eventsv1alpha1.InvocationFinished{Invocation: inv.name, Outcome: inv.outcome}, f.next()))
	}
	return f
}

// TestBranchWritesTheStoppedTreeThatARetryKept: when a retry that started
// from a stopped invocation's tree succeeds with no tree of its own, form31
// branch writes the stopped tree and names the stopped invocation; when the
// retry has a tree, it writes the retry's (decision 0348).
//
// Verifies: SRW-003
func TestBranchWritesTheStoppedTreeThatARetryKept(t *testing.T) {
	t.Parallel()
	capped, ok := eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED, eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED
	for name, tc := range map[string]struct {
		retryTree, wantTree, wantInvocation string
	}{
		"the retry changes nothing more":     {"", "tree-capped", "r/1"},
		"the retry adds to the stopped work": {"tree-retry", "tree-retry", "r/2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			log := runsLog(t,
				loggedInvocation{name: "r/1", input: "tree-0", tree: "tree-capped", outcome: capped},
				loggedInvocation{name: "r/2", input: "tree-capped", tree: tc.retryTree, outcome: ok})
			b, out, err := branchRun(t, log, "r", "form31/r")
			if err != nil {
				t.Fatalf("f31 branch r form31/r: %v\n%s", err, out)
			}
			want := Branch{Name: "form31/r", Plan: "r", Track: "t", Tree: tc.wantTree, Parent: "commit-0", Title: "Plan r"}
			if b == nil || *b != want {
				t.Errorf("f31 branch asked for %+v, want %+v", b, want)
			}
			if !strings.Contains(out, tc.wantInvocation) {
				t.Errorf("f31 branch wrote %q, want a line that names %s", out, tc.wantInvocation)
			}
		})
	}
}

// TestBranchRefusesAPlanWhoseOnlyTreeStopped: a plan whose only invocation
// that changed the tree reached a cap has no result tree of an invocation
// that succeeded, so f31 branch refuses it (decision 0348).
//
// Verifies: SRW-003
func TestBranchRefusesAPlanWhoseOnlyTreeStopped(t *testing.T) {
	t.Parallel()
	log := runsLog(t, loggedInvocation{name: "r/1", input: "tree-0", tree: "tree-capped", outcome: eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED})
	b, out, err := branchRun(t, log, "r", "form31/r")
	if want := "the plan r has no result tree"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("f31 branch r form31/r = %v, want an error that says %q\n%s", err, want, out)
	}
	if b != nil {
		t.Errorf("f31 branch asked for %+v, want no branch", b)
	}
}

// TestBranchFollowsTheStoppedRecord: the stopped tree that a retry with no
// tree of its own keeps is that of the plan's last agent run that stopped
// with a tree, until one of the plan's invocations succeeds: a stop with no
// tree, a check's stop and another plan's success do not change it
// (decisions 0348 and 0351).
//
// Verifies: SRW-002, SRW-003
func TestBranchFollowsTheStoppedRecord(t *testing.T) {
	t.Parallel()
	capped, failed, ok := eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED
	for name, tc := range map[string]struct {
		invs                     []loggedInvocation
		wantTree, wantInvocation string
	}{
		"a stop with no tree": {[]loggedInvocation{
			{name: "r/1", input: "tree-0", tree: "tree-capped", outcome: capped},
			{name: "r/2", input: "tree-capped", outcome: failed},
			{name: "r/3", input: "tree-capped", outcome: ok},
		}, "tree-capped", "r/1"},
		"another plan's success": {[]loggedInvocation{
			{name: "r/1", input: "tree-0", tree: "tree-capped", outcome: capped},
			{name: "q/1", input: "tree-0", outcome: ok, plan: "q"},
			{name: "r/2", input: "tree-capped", outcome: ok},
		}, "tree-capped", "r/1"},
		"a success ends the stopped record": {[]loggedInvocation{
			{name: "r/1", input: "tree-0", tree: "tree-capped", outcome: capped},
			{name: "r/2", input: "tree-capped", tree: "tree-retry", outcome: ok},
			{name: "r/3", input: "tree-capped", outcome: ok},
		}, "tree-retry", "r/2"},
		"a check's stop": {[]loggedInvocation{
			{name: "r/1", input: "tree-0", tree: "tree-implemented", outcome: ok},
			{name: "r/2", input: "tree-implemented", tree: "tree-archive-failed", outcome: failed, check: true},
			{name: "r/3", input: "tree-archive-failed", outcome: ok, check: true},
		}, "tree-implemented", "r/1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, out, err := branchRun(t, runsLog(t, tc.invs...), "r", "form31/r")
			if err != nil {
				t.Fatalf("f31 branch r form31/r: %v\n%s", err, out)
			}
			want := Branch{Name: "form31/r", Plan: "r", Track: "t", Tree: tc.wantTree, Parent: "commit-0", Title: "Plan r"}
			if b == nil || *b != want {
				t.Errorf("f31 branch asked for %+v, want %+v", b, want)
			}
			if !strings.Contains(out, tc.wantInvocation) {
				t.Errorf("f31 branch wrote %q, want a line that names %s", out, tc.wantInvocation)
			}
		})
	}
}
