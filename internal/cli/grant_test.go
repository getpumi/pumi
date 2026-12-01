// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"getpumi.dev/pumi/api/events"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
)

// grantWorkflow is a workflow with a granting state, a planning state and a
// final state.
var grantWorkflow = &workflowv1alpha1.Workflow{
	Initial: "planning",
	States: []*workflowv1alpha1.State{
		{Name: "planning"},
		{Name: "granting"},
		{Name: "done", Entry: &workflowv1alpha1.State_Final{Final: &workflowv1alpha1.Final{}}},
	},
}

// grantRequest returns a grant.requested of the plan p1 for the commands, as
// command, reason and task triples.
func grantRequest(commands ...[3]string) *eventsv1alpha1.GrantRequested {
	req := &eventsv1alpha1.GrantRequested{Plan: "p1", Invocation: "p1/1"}
	for _, c := range commands {
		req.Commands = append(req.Commands, &eventsv1alpha1.GrantRequested_Command{Command: c[0], Reason: c[1], Task: c[2]})
	}
	return req
}

// grantLog is the log of the plan p1 with the grant requests, in order.
func grantLog(t *testing.T, requests ...*eventsv1alpha1.GrantRequested) *fakeLog {
	t.Helper()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "p1", Track: "t"}, f.next()))
	for _, req := range requests {
		f.add(events.New(req, f.next()))
	}
	return f
}

// grantRun runs pumi grant with args on log and returns its output and error.
func grantRun(t *testing.T, log *fakeLog, args ...string) (string, error) {
	t.Helper()
	var out, stderr bytes.Buffer
	err := Main(t.Context(), append([]string{"grant"}, args...), Env{
		Stdout: &out, Stderr: &stderr,
		Connect: func(context.Context, string) (*Session, error) {
			return &Session{Client: log, View: fakeView{workflow: grantWorkflow}, Person: "person@example.com", Close: func() error { return nil }}, nil
		},
	})
	return out.String() + stderr.String(), err
}

// appendedEvents returns the data of the events that the person appended, with
// each event's subject.
func appendedEvents(t *testing.T, f *fakeLog) ([]any, []string) {
	t.Helper()
	var data []any
	var subjects []string
	for _, req := range f.appends {
		for _, e := range req.GetEvents() {
			d, err := events.Data(e.GetType())
			if err != nil {
				t.Fatal(err)
			}
			if err := e.GetProtoData().UnmarshalTo(d); err != nil {
				t.Fatal(err)
			}
			data = append(data, d)
			subjects = append(subjects, e.GetAttributes()["subject"].GetCeString())
		}
	}
	return data, subjects
}

// Verifies: PGR-005
func TestAYesAllowsTheOpenRequestOfThePlan(t *testing.T) {
	f := grantLog(t, grantRequest([3]string{"make license", "checks licenses", "3.2"}))
	if out, err := grantRun(t, f, "p1", "yes", "it", "is", "needed"); err != nil {
		t.Fatalf("pumi grant p1 yes: %v\n%s", err, out)
	}
	data, subjects := appendedEvents(t, f)
	want := &eventsv1alpha1.GrantAllowed{Plan: "p1", Request: "event-2", Person: "person@example.com", Reason: "it is needed"}
	if len(data) != 1 || !sameGrant(data[0], want) || subjects[0] != "p1" {
		t.Errorf("the person appended %v with the subjects %v, want %v for p1", data, subjects, want)
	}
}

// sameGrant reports whether got is a grant event with the fields of want.
func sameGrant(got, want any) bool {
	switch w := want.(type) {
	case *eventsv1alpha1.GrantAllowed:
		g, ok := got.(*eventsv1alpha1.GrantAllowed)
		return ok && g.GetPlan() == w.GetPlan() && g.GetRequest() == w.GetRequest() && g.GetPerson() == w.GetPerson() && g.GetReason() == w.GetReason()
	case *eventsv1alpha1.GrantRefused:
		g, ok := got.(*eventsv1alpha1.GrantRefused)
		return ok && g.GetPlan() == w.GetPlan() && g.GetRequest() == w.GetRequest() && g.GetPerson() == w.GetPerson() && g.GetReason() == w.GetReason()
	}
	return false
}

// Verifies: PGR-005
func TestAYesNeedsNoReason(t *testing.T) {
	f := grantLog(t, grantRequest([3]string{"make license", "r", "3.2"}))
	if out, err := grantRun(t, f, "p1", "yes"); err != nil {
		t.Fatalf("pumi grant p1 yes: %v\n%s", err, out)
	}
	if data, _ := appendedEvents(t, f); len(data) != 1 {
		t.Errorf("the person appended %d events, want 1", len(data))
	}
}

// Verifies: PGR-005
func TestANoRefusesTheOpenRequestWithTheReason(t *testing.T) {
	f := grantLog(t, grantRequest([3]string{"make license", "checks licenses", "3.2"}))
	if out, err := grantRun(t, f, "p1", "no", "make", "license", "is", "not", "needed", "for", "a", "schema", "change"); err != nil {
		t.Fatalf("pumi grant p1 no: %v\n%s", err, out)
	}
	data, _ := appendedEvents(t, f)
	want := &eventsv1alpha1.GrantRefused{Plan: "p1", Request: "event-2", Person: "person@example.com", Reason: "make license is not needed for a schema change"}
	if len(data) != 1 || !sameGrant(data[0], want) {
		t.Errorf("the person appended %v, want %v", data, want)
	}
}

// Verifies: PGR-005
func TestANoWithoutAReasonFailsAndAppendsNothing(t *testing.T) {
	f := grantLog(t, grantRequest([3]string{"make license", "r", "3.2"}))
	for _, args := range [][]string{{"p1", "no"}, {"p1", "no", "  "}} {
		_, err := grantRun(t, f, args...)
		if err == nil || !strings.Contains(err.Error(), "reason") {
			t.Errorf("pumi grant %v = %v, want an error that asks for a reason", args, err)
		}
	}
	if data, _ := appendedEvents(t, f); len(data) != 0 {
		t.Errorf("the person appended %v, want nothing", data)
	}
}

// Verifies: PGR-005
func TestAPlanWithNoOpenRequestFailsAndAppendsNothing(t *testing.T) {
	answered := grantLog(t, grantRequest([3]string{"make license", "r", "3.2"}))
	answered.add(events.New(&eventsv1alpha1.GrantAllowed{Plan: "p1", Request: "event-2", Person: "someone"}, answered.next()))
	for name, f := range map[string]*fakeLog{
		"a plan with no request":                grantLog(t),
		"a plan whose last request is answered": answered,
	} {
		for _, answer := range []string{"yes", "no"} {
			_, err := grantRun(t, f, "p1", answer, "because")
			if err == nil || !strings.Contains(err.Error(), "p1 has no open grant request") {
				t.Errorf("%s: pumi grant p1 %s = %v, want an error that says p1 has no open grant request", name, answer, err)
			}
		}
		if data, _ := appendedEvents(t, f); len(data) != 0 {
			t.Errorf("%s: the person appended %v, want nothing", name, data)
		}
	}
	if _, err := grantRun(t, grantLog(t), "p9", "yes"); err == nil || !strings.Contains(err.Error(), "no plan p9") {
		t.Errorf("pumi grant p9 yes = %v, want an error that the log has no plan p9", err)
	}
}

// Verifies: PGR-005
func TestAnAnswerIsYesOrNo(t *testing.T) {
	f := grantLog(t, grantRequest([3]string{"make license", "r", "3.2"}))
	if _, err := grantRun(t, f, "p1", "maybe"); err == nil || !strings.Contains(err.Error(), "yes or no") {
		t.Errorf("pumi grant p1 maybe = %v, want an error that the answer is yes or no", err)
	}
	if _, err := grantRun(t, f, "p1"); err == nil {
		t.Error("pumi grant p1 succeeded with no answer")
	}
}

// Verifies: PGR-005
func TestAnOlderRequestIsNotOpenWhenTheLastIsAnswered(t *testing.T) {
	f := grantLog(t,
		grantRequest([3]string{"make a", "r", "1.1"}),
		grantRequest([3]string{"make b", "r", "1.2"}),
	)
	f.add(events.New(&eventsv1alpha1.GrantRefused{Plan: "p1", Request: "event-3", Person: "someone", Reason: "no"}, f.next()))
	_, err := grantRun(t, f, "p1", "yes")
	if err == nil || !strings.Contains(err.Error(), "p1 has no open grant request") {
		t.Errorf("pumi grant p1 yes = %v, want an error that p1 has no open grant request: only the last request may be answered (decision 0365)", err)
	}
	if data, _ := appendedEvents(t, f); len(data) != 0 {
		t.Errorf("the person appended %v, want nothing", data)
	}
}

// Verifies: PGR-006
func TestStatusShowsTheOpenRequestAndHowToAnswerIt(t *testing.T) {
	f := grantLog(t, grantRequest(
		[3]string{"make license", "checks licenses", "3.2"},
		[3]string{"make pins", "", ""},
	))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "p1", FromState: "planning", ToState: "granting", Trigger: "result"}, f.next()))
	out := statusRun(t, f, grantWorkflow)
	for _, want := range []string{
		"Grant request: p1",
		"- `make license`: reason: checks licenses; task: `3.2`",
		"- `make pins`: no reason given; no task named",
		"`pumi grant p1 yes`",
		"`pumi grant p1 no <reason>`",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("pumi status wrote\n%s\nwant it to hold %q", out, want)
		}
	}
}

// agentRequest returns a grant.requested of the plan plan for the agent run
// invocation of the model role in state, for make license.
func agentRequest(plan, invocation, role, state string) *eventsv1alpha1.GrantRequested {
	return &eventsv1alpha1.GrantRequested{
		Plan: plan, Invocation: invocation, ModelRole: role, State: state,
		Commands: []*eventsv1alpha1.GrantRequested_Command{{Command: "make license", Reason: "the change adds a module", Task: "3.1"}},
	}
}

// Verifies: ASK-011
func TestStatusShowsAnAgentsRequestWithTheRunTheRoleAndTheState(t *testing.T) {
	f := grantLog(t, agentRequest("p1", "p1/7", "implementer", "implementing"))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "p1", FromState: "implementing", ToState: "implementing-asking", Trigger: "asked"}, f.next()))
	out := statusRun(t, f, grantWorkflow)
	for _, want := range []string{
		"Grant request: p1",
		"p1/7", "implementer", "implementing", "stopped to ask",
		"- `make license`: reason: the change adds a module; task: `3.1`",
		"`pumi grant p1 yes`",
		"`pumi grant p1 no <reason>`",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("pumi status wrote\n%s\nwant it to hold %q", out, want)
		}
	}
	if strings.Contains(out, "beyond the project's limit") {
		t.Errorf("pumi status describes an agent's request as the commands of a plan:\n%s", out)
	}
}

// Verifies: ASK-011
func TestStatusShowsTheRequestOfARefinementPlan(t *testing.T) {
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "r1", Track: "t", Handoff: confirmHandoff()}, f.next()))
	f.add(events.New(agentRequest("r1", "r1/1", "refinement-checker", "check"), f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "r1", FromState: "check", ToState: "check-asking", Trigger: "asked"}, f.next()))
	out := statusRunWith(t, f, fakeView{workflow: grantWorkflow, refinement: refinementWorkflow})
	for _, want := range []string{"Grant request: r1", "r1/1", "refinement-checker", "`pumi grant r1 yes`"} {
		if !strings.Contains(out, want) {
			t.Errorf("pumi status wrote\n%s\nwant it to hold %q", out, want)
		}
	}
}

// TestStatusLeavesOutTheRequestOfAFinishedRefinementPlan: a refinement plan
// in a final state of the refinement workflow, which is not a state of the
// first workflow, shows no grant request.
//
// Verifies: ASK-011
func TestStatusLeavesOutTheRequestOfAFinishedRefinementPlan(t *testing.T) {
	refinement := &workflowv1alpha1.Workflow{
		Initial: "check",
		States: []*workflowv1alpha1.State{
			{Name: "check"},
			{Name: "check-asking"},
			{Name: "refined", Entry: &workflowv1alpha1.State_Final{Final: &workflowv1alpha1.Final{}}},
		},
	}
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "r1", Track: "t", Handoff: confirmHandoff()}, f.next()))
	f.add(events.New(agentRequest("r1", "r1/1", "refinement-checker", "check"), f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "r1", FromState: "check", ToState: "check-asking", Trigger: "asked"}, f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "r1", FromState: "check-asking", ToState: "refined", Trigger: "result"}, f.next()))
	out := statusRunWith(t, f, fakeView{workflow: grantWorkflow, refinement: refinement})
	if strings.Contains(out, "Grant request: r1") {
		t.Errorf("pumi status wrote\n%s\nwith the request of r1, which is in a final state", out)
	}
}

// Verifies: ASK-011
func TestAYesAnswersTheRequestOfAnAgentRun(t *testing.T) {
	f := grantLog(t, agentRequest("p1", "p1/7", "implementer", "implementing"))
	if out, err := grantRun(t, f, "p1", "yes"); err != nil {
		t.Fatalf("pumi grant p1 yes: %v\n%s", err, out)
	}
	data, _ := appendedEvents(t, f)
	want := &eventsv1alpha1.GrantAllowed{Plan: "p1", Request: "event-2", Person: "person@example.com"}
	if len(data) != 1 || !sameGrant(data[0], want) {
		t.Errorf("the person appended %v, want %v", data, want)
	}
	_, err := grantRun(t, grantLog(t, agentRequest("p1", "p1/7", "implementer", "implementing")), "p1", "no")
	if err == nil || !strings.Contains(err.Error(), "the agent is told") {
		t.Errorf("pumi grant p1 no = %v, want an error that a no needs a reason because the agent is told it", err)
	}
}

// Verifies: PGR-006
func TestStatusShowsNoRequestOnceItIsAnswered(t *testing.T) {
	f := grantLog(t, grantRequest([3]string{"make license", "r", "3.2"}))
	f.add(events.New(&eventsv1alpha1.GrantRefused{Plan: "p1", Request: "event-2", Person: "someone", Reason: "no"}, f.next()))
	if out := statusRun(t, f, grantWorkflow); strings.Contains(out, "Grant request") || strings.Contains(out, "make license") {
		t.Errorf("pumi status wrote\n%s\nwant no grant request of an answered request", out)
	}
}

// Verifies: PGR-006
func TestStatusShowsNoRequestOfAFinalPlan(t *testing.T) {
	f := grantLog(t, grantRequest([3]string{"make license", "r", "3.2"}))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "p1", FromState: "granting", ToState: "done", Trigger: "cancel"}, f.next()))
	if out := statusRun(t, f, grantWorkflow); strings.Contains(out, "Grant request") {
		t.Errorf("pumi status wrote\n%s\nwant no grant request of a plan in a final state", out)
	}
}
