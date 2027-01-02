// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane_test

import (
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	"form31.dev/form31/api/gen/form31/controlplane/v1alpha1/controlplanev1alpha1connect"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane"
)

// requestRead has the kernel request a read of the reviews, with the rejections
// of the plan plan-a when rejects is true.
func (p plane) requestRead(t *testing.T, invocation string, rejects bool) {
	t.Helper()
	doc := &runnerv1alpha1.Invocation{
		Invocation: invocation, IdempotencyKey: invocation, Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:   &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_EXTERNAL_ACTION, Name: "forge", Version: "1"},
		Input:       &harnessv1alpha1.Input{Tree: "t1"},
		ForgeAction: &harnessv1alpha1.ForgeAction{Kind: harnessv1alpha1.ForgeAction_KIND_REVIEWS},
	}
	if rejects {
		doc.Rejections = &runnerv1alpha1.Invocation_Rejections{Plan: "plan-a"}
	}
	data, err := events.InvocationRequested("plan-a", doc)
	if err != nil {
		t.Fatal(err)
	}
	e, err := events.New(data, events.Attributes{ID: "request-" + invocation, Source: "/kernel", Subject: "plan-a", Tenant: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.kernel.Append(t.Context(), &controlplanev1alpha1.AppendRequest{Events: []*cloudeventsv1.CloudEvent{e}}); err != nil {
		t.Fatal(err)
	}
}

func approvalEvent(t *testing.T, id, source, subject string, a *eventsv1alpha1.ApprovalRecorded) *cloudeventsv1.CloudEvent {
	t.Helper()
	e, err := events.New(a, events.Attributes{ID: id, Source: source, Subject: subject, Tenant: "x"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// reportRead claims a read and reports evs for it.
func (p plane) reportRead(t *testing.T, res *runnerv1alpha1.ClaimResponse, evs ...*cloudeventsv1.CloudEvent) error {
	t.Helper()
	_, err := p.runner.Report(t.Context(), &runnerv1alpha1.ReportRequest{
		Invocation: res.GetInvocation().GetInvocation(), LeaseNumber: res.GetLeaseNumber(),
		Result: &eventsv1alpha1.InvocationResult{}, Events: evs,
		Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED,
	})
	return err
}

func goodRejection() *eventsv1alpha1.ApprovalRecorded {
	return &eventsv1alpha1.ApprovalRecorded{
		Person: "octo@example.com", Tree: "t1", Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED,
		Review: "r1", Invocation: "a1/1",
	}
}

// decisions returns the actions decided, with their outcomes.
func (p plane) decisions(t *testing.T) []string {
	t.Helper()
	res, err := p.kernel.Query(t.Context(), &controlplanev1alpha1.QueryRequest{Filter: &controlplanev1alpha1.Filter{Types: []string{events.TypeDecisionMade}}})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, entry := range res.GetEvents() {
		var d eventsv1alpha1.DecisionMade
		if err := entry.GetEvent().GetProtoData().UnmarshalTo(&d); err != nil {
			t.Fatal(err)
		}
		out = append(out, d.GetAction()+" "+d.GetOutcome().String()+" "+d.GetPlan())
	}
	return out
}

// Verifies: RVW-005
func TestARunnersRejectionIsDecidedWithReject(t *testing.T) {
	t.Parallel()
	p := newPlane(t, openLog(t))
	p.requestRead(t, "a1/1", true)
	res := p.claim(t)
	if err := p.reportRead(t, res, approvalEvent(t, "a1/1/rejection/1", "/runner", "plan-a", goodRejection())); err != nil {
		t.Fatal(err)
	}
	if got := p.count(t, events.TypeApprovalRecorded); got != 1 {
		t.Errorf("the log has %d approvals, want the rejection", got)
	}
	if got := p.decisions(t); len(got) != 1 || got[0] != "reject OUTCOME_ALLOW plan-a" {
		t.Errorf("the decisions are %q", got)
	}
}

// Verifies: RVW-005
func TestOtherAnswersInARunnersReportAreRefused(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		rejects bool
		subject string
		change  func(*eventsv1alpha1.ApprovalRecorded)
	}{
		"an approval": {true, "plan-a", func(a *eventsv1alpha1.ApprovalRecorded) {
			a.Answer = eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED
		}},
		"another tree":           {true, "plan-a", func(a *eventsv1alpha1.ApprovalRecorded) { a.Tree = "t2" }},
		"another plan":           {true, "plan-b", func(*eventsv1alpha1.ApprovalRecorded) {}},
		"another invocation":     {true, "plan-a", func(a *eventsv1alpha1.ApprovalRecorded) { a.Invocation = "a1/2" }},
		"no invocation":          {true, "plan-a", func(a *eventsv1alpha1.ApprovalRecorded) { a.Invocation = "" }},
		"a read after the merge": {false, "plan-a", func(*eventsv1alpha1.ApprovalRecorded) {}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPlane(t, openLog(t))
			p.requestRead(t, "a1/1", tc.rejects)
			res := p.claim(t)
			a := proto.CloneOf(goodRejection())
			tc.change(a)
			err := p.reportRead(t, res, approvalEvent(t, "e1", "/runner", tc.subject, a))
			if connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Errorf("Report = %v, want invalid argument", err)
			}
			if n := p.count(t, events.TypeApprovalRecorded) + p.count(t, events.TypeInvocationResult); n != 0 {
				t.Errorf("the log has %d events of the refused report", n)
			}
		})
	}
}

// Verifies: RVW-005
func TestARejectionInAnAgentRunsReportIsRefused(t *testing.T) {
	t.Parallel()
	p := newPlane(t, openLog(t))
	p.request(t, "a1/1", &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN, Name: "harness", Version: "1"})
	res := p.claim(t)
	err := p.reportRead(t, res, approvalEvent(t, "e1", "/runner", "plan-a", goodRejection()))
	if connect.CodeOf(err) != connect.CodePermissionDenied || p.count(t, events.TypeApprovalRecorded) != 0 {
		t.Errorf("Report = %v, want permission denied with nothing appended", err)
	}
}

// Verifies: RVW-005
func TestAPersonsAnswerIsDecidedByItsKind(t *testing.T) {
	t.Parallel()
	p := newPlane(t, openLog(t))
	person := controlplanev1alpha1connect.NewControlPlaneServiceClient(viewDial(t, p.svc, controlplane.CallerPerson))
	for id, answer := range map[string]eventsv1alpha1.ApprovalRecorded_Answer{
		"yes": eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED, "no": eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED,
	} {
		e := approvalEvent(t, id, "/person", "plan-a", &eventsv1alpha1.ApprovalRecorded{Person: "p", Tree: "t1", Answer: answer})
		if _, err := person.Append(t.Context(), &controlplanev1alpha1.AppendRequest{Events: []*cloudeventsv1.CloudEvent{e}}); err != nil {
			t.Fatal(err)
		}
	}
	got := p.decisions(t)
	if len(got) != 2 {
		t.Fatalf("the decisions are %q", got)
	}
	want := map[string]bool{"approve OUTCOME_ALLOW plan-a": true, "reject OUTCOME_ALLOW plan-a": true}
	if !want[got[0]] || !want[got[1]] || got[0] == got[1] {
		t.Errorf("the decisions are %q", got)
	}
}

// Verifies: RVW-005
func TestTheKernelDoesNotReject(t *testing.T) {
	t.Parallel()
	p := newPlane(t, openLog(t))
	e := approvalEvent(t, "k", "/kernel", "plan-a", &eventsv1alpha1.ApprovalRecorded{Person: "p", Tree: "t1", Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED})
	if _, err := p.kernel.Append(t.Context(), &controlplanev1alpha1.AppendRequest{Events: []*cloudeventsv1.CloudEvent{e}}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("Append = %v, want permission denied", err)
	}
}

// Verifies: RVW-002
func TestReviewsAvailableReachesTheNextHeartbeatOfThePlansRead(t *testing.T) {
	t.Parallel()
	p := newPlane(t, openLog(t))
	view := controlplanev1alpha1connect.NewViewServiceClient(viewDial(t, p.svc, controlplane.CallerPerson))
	runnerView := controlplanev1alpha1connect.NewViewServiceClient(viewDial(t, p.svc, controlplane.CallerRunner))
	if _, err := runnerView.ReviewsAvailable(t.Context(), &controlplanev1alpha1.ReviewsAvailableRequest{Plan: "plan-a"}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("a runner's ReviewsAvailable = %v, want permission denied", err)
	}
	p.requestRead(t, "a1/1", false)
	other := p.claim(t)
	p.requestRead(t, "a1/2", true)
	read := p.claim(t)
	head := p.head(t)
	if _, err := view.ReviewsAvailable(t.Context(), &controlplanev1alpha1.ReviewsAvailableRequest{Plan: "plan-a"}); err != nil {
		t.Fatal(err)
	}
	if p.head(t) != head {
		t.Error("ReviewsAvailable appended an event")
	}
	available := func(res *runnerv1alpha1.ClaimResponse) bool {
		t.Helper()
		got, err := p.runner.Heartbeat(t.Context(), &runnerv1alpha1.HeartbeatRequest{
			Invocation: res.GetInvocation().GetInvocation(), LeaseNumber: res.GetLeaseNumber(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return got.GetReviewsAvailable()
	}
	if available(other) {
		t.Error("a read with no rejections was told that the reviews are available")
	}
	if !available(read) {
		t.Error("the plan's read was not told that the reviews are available")
	}
	if available(read) {
		t.Error("the read was told twice")
	}
}
