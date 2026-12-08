// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"context"
	"testing"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	"getpumi.dev/pumi/internal/kernel/firstworkflow"
	"getpumi.dev/pumi/internal/shared"
)

// TestTheDocumentOfTheMergeNamesTheHeadCommitAndTheTrunk: the document of the
// first workflow's merging state is an external action whose forge action is
// the merge of the plan's head commit of the input tree into the trunk, and a
// state that is no external action has none.
//
// Verifies: FRG-003
func TestTheDocumentOfTheMergeNamesTheHeadCommitAndTheTrunk(t *testing.T) {
	k, r := headCommitKernel(t, &headCommitWriter{}, "Ann <ann@example.com>", "c0")
	k.cfg.TrunkBranch = "main"
	doc := documentOfState(t, k, r, "merging")
	if doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_EXTERNAL_ACTION {
		t.Fatalf("merging requests a %v, want an external action", doc.GetComponent().GetKind())
	}
	action := doc.GetForgeAction()
	if action.GetKind() != harnessv1alpha1.ForgeAction_KIND_MERGE || action.GetTrunk() != "main" {
		t.Errorf("the forge action is %v, want the merge into main", action)
	}
	if head := action.GetHeadCommit(); head.GetName() != "head-"+inputTree || head.GetText() == "" {
		t.Errorf("the forge action has the head commit %v, want the plan's head commit of %s", head, inputTree)
	}
	if action.GetBranch() != "" || action.GetTitle() != "" || action.GetBody() != "" {
		t.Errorf("the merge has the branch, title or body of a push: %v", action)
	}
	if got := documentOfState(t, k, r, "implementing").GetForgeAction(); got != nil {
		t.Errorf("implementing has the forge action %v, want none", got)
	}
}

// pushKernel returns a kernel of the first workflow with the trunk main, whose
// head commits have the text that pumi writes, and the plan a1, added and
// started, with the client c.
func pushKernel(t *testing.T, c *scriptClient) (*kernel, *planRun) {
	t.Helper()
	wf, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	k, err := newKernel(Config{
		Client: c, Workflow: wf, TrunkBranch: "main",
		Base: &runnerv1alpha1.Invocation{
			Component: &harnessv1alpha1.Component{Name: "scripted", Version: "1"},
			Input:     &harnessv1alpha1.Input{Repo: "case", Tree: inputTree},
		},
		HeadCommit: func(_ context.Context, c PlanCommit) (string, string, error) {
			return "head-" + c.Tree, shared.HeadCommitText(c.Tree, c.Parent, "1700000000 +0000", c.Plan, c.Track, c.SignedOffBy), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	follow(t, k, &eventsv1alpha1.PlanAdded{Plan: "a1", Track: "a"}, "add-a1")
	r := k.plans["a1"]
	r.started = true
	r.tree, r.commit = inputTree, "c0"
	return k, r
}

// pushOf returns the forge action of the next push of the plan from state,
// which must be a state that starts a push.
func pushOf(t *testing.T, k *kernel, r *planRun, state string) *harnessv1alpha1.ForgeAction {
	t.Helper()
	if k.states[state].GetInvoke() == nil {
		t.Fatalf("the first workflow has no state %s that starts an invocation", state)
	}
	return documentOfState(t, k, r, state).GetForgeAction()
}

// checkPush fails the test unless action pushes the head commit of tree of the
// plan a1 to pumi/a1 with the title Plan a1 and the body.
func checkPush(t *testing.T, action *harnessv1alpha1.ForgeAction, tree, body string) {
	t.Helper()
	if action.GetKind() != harnessv1alpha1.ForgeAction_KIND_PUSH || action.GetTrunk() != "main" {
		t.Errorf("the forge action is %v, want a push with the trunk main", action)
	}
	if head := action.GetHeadCommit(); head.GetName() != "head-"+tree || head.GetText() == "" {
		t.Errorf("the push has the head commit %v, want the plan's head commit of %s", head, tree)
	}
	if got := action.GetBranch(); got != "pumi/a1" {
		t.Errorf("the push has the branch %q, want pumi/a1", got)
	}
	if got := action.GetTitle(); got != "Plan a1" {
		t.Errorf("the push has the title %q, want Plan a1", got)
	}
	if got := action.GetBody(); got != body {
		t.Errorf("the push has the body %q, want %q", got, body)
	}
}

// Verifies: PUL-002, PUL-003
func TestThePushNamesTheBranchTheTitleAndTheBodyWithTheFollowUps(t *testing.T) {
	k, r := pushKernel(t, &scriptClient{})
	succeeded(t, k, r, "implementing",
		`{"summary":"Adds X.","followUps":[{"work":"Rename Y","reason":"another topic"},{"work":"Fix Z","reason":"an unrelated defect"}]}`, "t1")
	for _, state := range []string{"pushing", "archived-pushing"} {
		checkPush(t, pushOf(t, k, r, state), "t1",
			"Adds X.\n\n## Proposed follow-up\n\n- Rename Y: another topic\n- Fix Z: an unrelated defect")
	}
}

// Verifies: PUL-003
func TestAFollowUpOfMoreThanOneLineStaysOneItem(t *testing.T) {
	k, r := pushKernel(t, &scriptClient{})
	succeeded(t, k, r, "implementing",
		`{"summary":"Adds X.\n","followUps":[{"work":"Rename Y\nand Z","reason":"another\n\n## topic"}]}`, "t1")
	checkPush(t, pushOf(t, k, r, "pushing"), "t1", "Adds X.\n\n## Proposed follow-up\n\n- Rename Y and Z: another ## topic")
}

// TestAnEmptySummaryLeavesOnlyTheFollowUps: with no summary, the body starts
// with the section of the follow-ups, with no blank lines before it.
//
// Verifies: PUL-003
func TestAnEmptySummaryLeavesOnlyTheFollowUps(t *testing.T) {
	k, r := pushKernel(t, &scriptClient{})
	succeeded(t, k, r, "implementing", `{"followUps":[{"work":"Rename Y","reason":"another topic"}]}`, "t1")
	checkPush(t, pushOf(t, k, r, "pushing"), "t1", "## Proposed follow-up\n\n- Rename Y: another topic")
}

// TestALaterImplementationOutputReplacesTheBody: a later implementing run,
// after a rework, gives the next push of the same branch its summary and
// follow-ups, and an output that asks for commands or for an exception does
// not.
//
// Verifies: PUL-002, PUL-003
func TestALaterImplementationOutputReplacesTheBody(t *testing.T) {
	k, r := pushKernel(t, &scriptClient{})
	succeeded(t, k, r, "implementing", `{"summary":"Adds X.","followUps":[{"work":"Rename Y","reason":"another topic"}]}`, "t1")
	succeeded(t, k, r, "implementing", `{"summary":"Adds X, with its test."}`, "t2")
	checkPush(t, pushOf(t, k, r, "pushing"), "t2", "Adds X, with its test.")
	for _, out := range []string{
		`{"summary":"half","followUps":[{"work":"w","reason":"r"}],"commandRequests":[{"command":"make license","reason":"r","task":"1.1"}]}`,
		`{"summary":"half","exceptionRequest":{"kind":"KIND_DEFERRAL","rule":"0092","reason":"r","task":"1.1","deferred":"d"}}`,
	} {
		succeeded(t, k, r, "implementing", out, "")
		checkPush(t, pushOf(t, k, r, "pushing"), "t2", "Adds X, with its test.")
	}
}

// TestAPushInDoubtRunsAgainWithoutAsking: a kernel that starts again while the
// push of a plan was requested and never finished does not ask whether it
// happened, and retries the push as a new invocation.
//
// Verifies: PUL-005
func TestAPushInDoubtRunsAgainWithoutAsking(t *testing.T) {
	for _, state := range []string{"pushing", "archived-pushing"} {
		t.Run(state, func(t *testing.T) {
			k, r := pushKernel(t, &scriptClient{})
			if k.states[state].GetInvoke() == nil {
				t.Fatalf("the first workflow has no state %s that starts an invocation", state)
			}
			req := mustRequest(t, r, state, k.states[state].GetInvoke())

			c := &scriptClient{}
			again, r2 := pushKernel(t, c)
			again.cfg.Resolve = func(context.Context, *runnerv1alpha1.Invocation) (bool, error) {
				t.Error("the kernel asked whether the push happened")
				return false, nil
			}
			r2.state = state
			if err := again.follow(req); err != nil {
				t.Fatal(err)
			}
			again.ended[r2.invocation] = true
			if err := r2.recoverInDoubt(t.Context()); err != nil {
				t.Fatal(err)
			}
			checkRetriedPush(t, c, state)
		})
	}
}

// checkRetriedPush fails the test unless the kernel of c fired the in-doubt
// transition of state back to itself and requested the push a1/2.
func checkRetriedPush(t *testing.T, c *scriptClient, state string) {
	t.Helper()
	fired := firedOf(t, c)
	if len(fired) != 1 || fired[0].GetTrigger() != InDoubt || fired[0].GetToState() != state || fired[0].GetAction() != "retry" {
		t.Fatalf("the kernel fired %v, want the retry of %s on in-doubt", fired, state)
	}
	var requested []*cloudeventsv1.CloudEvent
	for _, e := range c.appended {
		if e.GetType() == events.TypeInvocationRequested {
			requested = append(requested, e)
		}
	}
	if len(requested) != 1 {
		t.Fatalf("the kernel requested %d invocations, want one push", len(requested))
	}
	var data eventsv1alpha1.InvocationRequested
	if err := unpack(requested[0], &data); err != nil {
		t.Fatal(err)
	}
	doc, err := events.Document(&data)
	if err != nil {
		t.Fatal(err)
	}
	if doc.GetInvocation() != "a1/2" || doc.GetForgeAction().GetKind() != harnessv1alpha1.ForgeAction_KIND_PUSH {
		t.Errorf("the kernel requested %v, want the push as the new invocation a1/2", doc)
	}
}
