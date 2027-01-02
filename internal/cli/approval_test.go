// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	"form31.dev/form31/api/gen/form31/controlplane/v1alpha1/controlplanev1alpha1connect"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
)

// fakeView is a view whose GetWorkflow returns its workflow, or err when it
// is set. It has no other method.
type fakeView struct {
	controlplanev1alpha1connect.ViewServiceClient
	workflow, refinement *workflowv1alpha1.Workflow
	err                  error
}

func (f fakeView) GetWorkflow(context.Context, *controlplanev1alpha1.GetWorkflowRequest) (*controlplanev1alpha1.GetWorkflowResponse, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &controlplanev1alpha1.GetWorkflowResponse{Workflow: f.workflow, RefinementWorkflow: f.refinement}, nil
}

// approvalWorkflow is a workflow whose state of the mergeApproval gate is
// not named awaiting-approval, so that a test shows that f31 status finds
// it by its gate.
var approvalWorkflow = &workflowv1alpha1.Workflow{
	Initial: "planning",
	States: []*workflowv1alpha1.State{
		{Name: "planning"},
		{Name: "waiting-for-you", Gate: "mergeApproval"},
		{Name: "awaiting-approval"},
	},
}

// planning returns the invocation.requested of the planning invocation inv
// of plan, on the tree tree-0.
func planning(t *testing.T, plan, inv string) *eventsv1alpha1.InvocationRequested {
	t.Helper()
	req, err := events.InvocationRequested(plan, &runnerv1alpha1.Invocation{
		Invocation: inv, IdempotencyKey: inv, Role: harnessv1alpha1.Role_ROLE_AGENT,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN},
		Input:         &harnessv1alpha1.Input{Tree: "tree-0", BaseTree: "tree-0"},
		OutputMessage: "form31.workflow.v1alpha1.PlanningOutput",
	})
	if err != nil {
		t.Fatal(err)
	}
	return req
}

// statusRun runs f31 status on log with the workflow wf, and returns its
// output.
func statusRun(t *testing.T, log *fakeLog, wf *workflowv1alpha1.Workflow) string {
	t.Helper()
	var out, stderr bytes.Buffer
	err := Main(t.Context(), []string{"status"}, Env{
		Stdout: &out, Stderr: &stderr,
		Connect: func(context.Context, string) (*Session, error) {
			return &Session{Client: log, View: fakeView{workflow: wf}, Person: "person@example.com", Close: func() error { return nil }}, nil
		},
	})
	if err != nil {
		t.Fatalf("f31 status: %v; %s", err, stderr.String())
	}
	return out.String()
}

// TestStatusShowsTheChangesWithTheApprovalRequest: for a plan in the state
// of the mergeApproval gate, f31 status shows its approval request: the
// tree to approve, which is the input tree of its last invocation, and the
// changes of its last planning output, or none; a plan in another state
// shows none (decisions 0321 and 0326).
//
// Verifies: PRQ-006
func TestStatusShowsTheChangesWithTheApprovalRequest(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "p", Track: "t"}, f.next()))
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "q", Track: "t"}, f.next()))
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "r", Track: "t"}, f.next()))
	f.add(events.New(planning(t, "p", "p/1"), f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "p/1", Output: `{"plan":"Old."}`}, f.next()))
	f.add(events.New(planning(t, "p", "p/2"), f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "p/2", Output: `{"plan":"p","changes":[` +
		`{"id":"c1","part":"PART_DEFINITION_OF_DONE","change":"Also cover\nB.","reason":"B is needed.","decision":"0277"},` +
		`{"id":"c2","change":"Use the log.","reason":"It is there."}]}`}, f.next()))
	f.add(events.New(requested(t, "p", "p/3", "tree-5", ""), f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "p", FromState: "planning", ToState: "waiting-for-you", Trigger: "result"}, f.next()))
	f.add(events.New(planning(t, "q", "q/1"), f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "q/1", Output: `{"plan":"q"}`}, f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "q", FromState: "planning", ToState: "waiting-for-you", Trigger: "result"}, f.next()))
	f.add(events.New(planning(t, "r", "r/1"), f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "r/1", Output: `{"plan":"r","changes":[{"id":"c9","change":"Other."}]}`}, f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "r", FromState: "planning", ToState: "awaiting-approval", Trigger: "result"}, f.next()))
	out := statusRun(t, f, approvalWorkflow)
	want := strings.Join([]string{
		"",
		"Approval request: p",
		"Tree to approve: tree-5",
		"Changes to the definition of done and the background:",
		"- definition of done: Also cover B.",
		"  Reason: B is needed.",
		"  Decision: 0277",
		"- background: Use the log.",
		"  Reason: It is there.",
		"  Decision: none",
		"",
		"Approval request: q",
		"Tree to approve: tree-0",
		"Changes to the definition of done and the background:",
		"- none",
		"",
	}, "\n")
	if !strings.Contains(out, want) {
		t.Errorf("f31 status wrote\n%s\nwant it to hold\n%s", out, want)
	}
	if strings.Contains(out, "Approval request: r") || strings.Contains(out, "Other.") {
		t.Errorf("f31 status wrote an approval request for a plan in a state of no mergeApproval gate:\n%s", out)
	}
}

// TestTheApprovalRequestListsTheChangesALaterPlanningLeftOut: the approval
// request lists each change that an earlier planning output of the plan made
// and a later one left out or worded otherwise, over all its outputs, and a
// plan whose last output makes each such change again lists none (decision
// 0457).
func TestTheApprovalRequestListsTheChangesALaterPlanningLeftOut(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "p", Track: "t"}, f.next()))
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "q", Track: "t"}, f.next()))
	f.add(events.New(planning(t, "p", "p/1"), f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "p/1", Output: `{"plan":"p","changes":[` +
		`{"id":"c1","part":"PART_BACKGROUND","change":"Quote the\nhandoff.","reason":"Judges read it."},` +
		`{"id":"c2","change":"Use the log.","reason":"It is there."}]}`}, f.next()))
	f.add(events.New(planning(t, "p", "p/2"), f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "p/2", Output: `{"plan":"p","changes":[` +
		`{"id":"c2","change":"Use the log.","reason":"It is there."}]}`}, f.next()))
	f.add(events.New(planning(t, "p", "p/3"), f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "p/3", Output: `{"plan":"p","changes":[` +
		`{"id":"c3","change":"Read the tree.","reason":"It holds the files."}]}`}, f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "p", FromState: "planning", ToState: "waiting-for-you", Trigger: "result"}, f.next()))
	f.add(events.New(planning(t, "q", "q/1"), f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "q/1", Output: `{"plan":"q","changes":[{"id":"c9","change":"Other."}]}`}, f.next()))
	f.add(events.New(planning(t, "q", "q/2"), f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "q/2", Output: `{"plan":"q","changes":[{"id":"c8","change":"Else."}]}`}, f.next()))
	f.add(events.New(planning(t, "q", "q/3"), f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "q/3", Output: `{"plan":"q","changes":[{"id":"c9","change":"Other."},{"id":"c8","change":"Else."}]}`}, f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "q", FromState: "planning", ToState: "waiting-for-you", Trigger: "result"}, f.next()))
	out := statusRun(t, f, approvalWorkflow)
	want := strings.Join([]string{
		"",
		"Approval request: p",
		"Tree to approve: tree-0",
		"Changes to the definition of done and the background:",
		"- background: Read the tree.",
		"  Reason: It holds the files.",
		"  Decision: none",
		"Changes an earlier planning output made and the last one left out or worded otherwise, which the plan no longer makes:",
		"- background: Quote the handoff.",
		"  Reason: Judges read it.",
		"  Decision: none",
		"- background: Use the log.",
		"  Reason: It is there.",
		"  Decision: none",
		"",
	}, "\n")
	if !strings.Contains(out, want) {
		t.Errorf("f31 status wrote\n%s\nwant it to hold\n%s", out, want)
	}
	if strings.Count(out, "left out or worded otherwise") != 1 {
		t.Errorf("f31 status wrote withdrawn changes for a plan with none:\n%s", out)
	}
}
