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
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
)

// availableView is a fakeView that records the plans whose reviews are
// available.
type availableView struct {
	fakeView
	plans *[]string
}

func (v availableView) ReviewsAvailable(_ context.Context, req *controlplanev1alpha1.ReviewsAvailableRequest) (*controlplanev1alpha1.ReviewsAvailableResponse, error) {
	*v.plans = append(*v.plans, req.GetPlan())
	return &controlplanev1alpha1.ReviewsAvailableResponse{}, nil
}

// reviewLog is a log with the plan a1 in awaiting-approval's state of the
// mergeApproval gate, with the tree tree-5, and the plan b1 in planning.
func reviewLog(t *testing.T) *fakeLog {
	t.Helper()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "a1", Track: "t"}, f.next()))
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "b1", Track: "t"}, f.next()))
	f.add(events.New(requested(t, "a1", "a1/1", "tree-5", ""), f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "a1", FromState: "planning", ToState: "waiting-for-you", Trigger: "result"}, f.next()))
	return f
}

// run runs f31 with args on f and returns the plans whose reviews it said are
// available, and its error.
func runReviews(t *testing.T, f *fakeLog, args ...string) ([]string, error) {
	t.Helper()
	var out, stderr bytes.Buffer
	var plans []string
	err := Main(t.Context(), args, Env{
		Stdout: &out, Stderr: &stderr,
		Connect: func(context.Context, string) (*Session, error) {
			return &Session{
				Client: f, View: availableView{fakeView{workflow: approvalWorkflow}, &plans},
				Person: "person@example.com", Close: func() error { return nil },
			}, nil
		},
	})
	return plans, err
}

// Verifies: RVW-006
func TestRejectRecordsThePersonsRejectionOfThePlansTree(t *testing.T) {
	t.Parallel()
	f := reviewLog(t)
	if _, err := runReviews(t, f, "reject", "a1", "Name the error"); err != nil {
		t.Fatal(err)
	}
	if len(f.appends) != 1 || len(f.appends[0].GetEvents()) != 1 {
		t.Fatalf("the appends are %v, want one rejection", f.appends)
	}
	e := f.appends[0].GetEvents()[0]
	var a eventsv1alpha1.ApprovalRecorded
	if e.GetType() != events.TypeApprovalRecorded || e.GetProtoData().UnmarshalTo(&a) != nil {
		t.Fatalf("the event is %v", e)
	}
	if e.GetAttributes()["subject"].GetCeString() != "a1" || a.GetPerson() != "person@example.com" || a.GetTree() != "tree-5" ||
		a.GetAnswer() != eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED || a.GetComment() != "Name the error" {
		t.Errorf("the rejection is %v of %v", &a, e)
	}
}

// Verifies: RVW-006
func TestRejectRefuses(t *testing.T) {
	t.Parallel()
	for name, args := range map[string][]string{
		"an empty comment":        {"reject", "a1", " "},
		"a plan the log has not":  {"reject", "zz", "no"},
		"a plan not at approval":  {"reject", "b1", "no"},
		"read-reviews of no plan": {"read-reviews", "zz"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := reviewLog(t)
			plans, err := runReviews(t, f, args...)
			if err == nil {
				t.Error("f31 took the command")
			}
			if len(f.appends) != 0 || len(plans) != 0 {
				t.Errorf("f31 appended %v and said %q available", f.appends, plans)
			}
		})
	}
}

// Verifies: RVW-002
func TestReadReviewsTellsTheControlPlaneAndAppendsNothing(t *testing.T) {
	t.Parallel()
	f := reviewLog(t)
	plans, err := runReviews(t, f, "read-reviews", "a1")
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || plans[0] != "a1" || len(f.appends) != 0 {
		t.Errorf("f31 said %q available and appended %v", plans, f.appends)
	}
}

// Verifies: RVW-006
func TestRejectInTheEscalatedApprovalStateNamesForm31Answer(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "a1", Track: "t"}, f.next()))
	f.add(events.New(requested(t, "a1", "a1/1", "tree-5", ""), f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "a1", FromState: "planning", ToState: "waiting-escalated", Trigger: "result"}, f.next()))
	wf := &workflowv1alpha1.Workflow{Initial: "planning", States: []*workflowv1alpha1.State{
		{Name: "planning"},
		{Name: "waiting-for-you", Gate: "mergeApproval", Transitions: []*workflowv1alpha1.Transition{{Target: "waiting-escalated", Action: "escalate"}}},
		{Name: "waiting-escalated"},
	}}
	var out bytes.Buffer
	err := Main(t.Context(), []string{"reject", "a1", "no"}, Env{
		Stdout: &out, Stderr: &out,
		Connect: func(context.Context, string) (*Session, error) {
			return &Session{Client: f, View: fakeView{workflow: wf}, Person: "person@example.com", Close: func() error { return nil }}, nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "f31 answer") || len(f.appends) != 0 {
		t.Errorf("f31 reject in the escalated state = %v, appended %v; want a refusal that names f31 answer", err, f.appends)
	}
}
