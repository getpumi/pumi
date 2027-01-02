// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
)

// personWorkflow is a workflow with a wait for the tasks for a person, a wait
// on an implementer's question that can send the plan back to planning, and
// one after the archive step that cannot (decision 0632).
var personWorkflow = &workflowv1alpha1.Workflow{
	Initial: "implementing",
	States: []*workflowv1alpha1.State{
		{Name: "implementing"},
		{Name: "implementing-escalated", Entry: &workflowv1alpha1.State_Wait{Wait: &workflowv1alpha1.Wait{}}, Transitions: []*workflowv1alpha1.Transition{
			{Trigger: &workflowv1alpha1.Trigger{Kind: &workflowv1alpha1.Trigger_Event{Event: events.TypeEscalationResolved}}, Target: "implementing", Action: "resume", Replan: true},
		}},
		{Name: "archived-implementing-escalated", Entry: &workflowv1alpha1.State_Wait{Wait: &workflowv1alpha1.Wait{}}},
		{Name: "tasks-for-a-person", Entry: &workflowv1alpha1.State_Wait{Wait: &workflowv1alpha1.Wait{TasksForAPerson: true}}},
	},
}

// waitingIn is the log of planLog's plan p, whose last tree is tree-1, after
// it entered state and raised an escalation there.
func waitingIn(t *testing.T, state string) *fakeLog {
	t.Helper()
	f := planLog(t, "commit-0")
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "p", FromState: "implementing", ToState: state}, f.next()))
	f.add(events.New(&eventsv1alpha1.EscalationRaised{Plan: "p", Question: "Do the tasks."}, f.next()))
	return f
}

// answerRun runs f31 answer with args on log, with a wiring whose tree
// changes are changes, and returns the trees that it was asked to compare,
// the output and the error.
func answerRun(t *testing.T, log *fakeLog, changes []*harnessv1alpha1.PersonChange, args ...string) ([2]string, string, error) {
	t.Helper()
	var asked [2]string
	var out, stderr bytes.Buffer
	err := Main(t.Context(), append([]string{"answer"}, args...), Env{
		Stdout: &out, Stderr: &stderr,
		Connect: func(context.Context, string) (*Session, error) {
			return &Session{Client: log, View: fakeView{workflow: personWorkflow}, Person: "person@example.com", Close: func() error { return nil }}, nil
		},
		TreeChanges: func(_ context.Context, from, to string) (string, []*harnessv1alpha1.PersonChange, error) {
			asked = [2]string{from, to}
			return "tree-person", changes, nil
		},
	})
	return asked, out.String() + stderr.String(), err
}

// Verifies: EXC-011
func TestAnswerRefusesAPlanThatWaitsForTheApprovalOfAnException(t *testing.T) {
	t.Parallel()
	f := exceptionLog(t, licenseRequest(), "exception-approving")
	_, out, err := approvalRun(t, f, "answer", "p1", "ok")
	if err == nil || !strings.Contains(err.Error(), "f31 grant") {
		t.Fatalf("f31 answer p1 ok = %v, %s, want an error that says to answer with f31 grant", err, out)
	}
	if data, _ := appendedEvents(t, f); len(data) != 0 {
		t.Errorf("the person appended %v, want nothing", data)
	}
}

// Verifies: PRS-003
func TestAnAnswerWithATreeGivesThePlanTheTreeAndItsChanges(t *testing.T) {
	t.Parallel()
	log := waitingIn(t, "tasks-for-a-person")
	changes := []*harnessv1alpha1.PersonChange{{Path: ".form31/form31.txtpb", Object: "blob-1"}}
	asked, out, err := answerRun(t, log, changes, "--tree", "abc123", "p", "Done.")
	if err != nil {
		t.Fatalf("f31 answer: %v; %s", err, out)
	}
	if asked != [2]string{"tree-1", "abc123"} {
		t.Errorf("the wiring compared %q, want the plan's last tree tree-1 with abc123", asked)
	}
	data, _ := appendedEvents(t, log)
	if len(data) != 1 {
		t.Fatalf("appended %d events, want one escalation.resolved", len(data))
	}
	got, ok := data[0].(*eventsv1alpha1.EscalationResolved)
	if !ok || got.GetEscalation() != "event-12" || got.GetPerson() != "person@example.com" || got.GetAnswer() != "Done." ||
		got.GetTree() != "tree-person" || len(got.GetTreeChanges()) != 1 ||
		got.GetTreeChanges()[0].GetPath() != ".form31/form31.txtpb" || got.GetTreeChanges()[0].GetObject() != "blob-1" {
		t.Errorf("appended %v, want the answer to event-12 with the tree tree-person and its one change", data[0])
	}
	if !strings.Contains(out, "tree-person") {
		t.Errorf("the output %q does not name the tree", out)
	}
}

// Verifies: PRS-003
func TestATreeIsRefusedWhenThePlanDoesNotWaitForItsTasksForAPerson(t *testing.T) {
	t.Parallel()
	log := waitingIn(t, "implementing-escalated")
	_, out, err := answerRun(t, log, nil, "--tree", "abc123", "p", "Done.")
	if err == nil || !strings.Contains(err.Error(), "does not wait for its tasks for a person") {
		t.Errorf("f31 answer --tree in implementing-escalated: %v, %s; want a refusal", err, out)
	}
	if len(log.appends) != 0 {
		t.Errorf("appended %d requests, want none", len(log.appends))
	}
}

// Verifies: PRS-003
func TestBranchWritesThePersonsTreeAfterTheChecksPassedIt(t *testing.T) {
	t.Parallel()
	f := waitingIn(t, "tasks-for-a-person")
	a := f.next()
	a.Subject = "p"
	f.add(events.New(&eventsv1alpha1.EscalationResolved{Escalation: "event-12", Person: "x", Answer: "Done.", Tree: "tree-person"}, a))
	f.add(events.New(requested(t, "p", "p/4", "tree-person", "commit-0"), f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "p/4"}, f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationFinished{Invocation: "p/4", Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED}, f.next()))
	b, out, err := branchRun(t, f, "p", "form31/p")
	if err != nil || b == nil || b.Tree != "tree-person" {
		t.Errorf("f31 branch after the person's tree wrote %+v (%s, %v), want the tree tree-person", b, out, err)
	}
}

// Verifies: PRS-003
func TestAnAnswerToAPlanWithNoResultTreeComparesItsBaseTree(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "p", Track: "t"}, f.next()))
	f.add(events.New(requested(t, "p", "p/1", "tree-0", "commit-0"), f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "p/1"}, f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationFinished{Invocation: "p/1", Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED}, f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "p", FromState: "implementing", ToState: "tasks-for-a-person"}, f.next()))
	f.add(events.New(&eventsv1alpha1.EscalationRaised{Plan: "p", Question: "Do the tasks."}, f.next()))
	asked, out, err := answerRun(t, f, nil, "--tree", "abc123", "p", "Done.")
	if err != nil {
		t.Fatalf("f31 answer: %v; %s", err, out)
	}
	if asked != [2]string{"tree-0", "abc123"} {
		t.Errorf("the wiring compared %q, want the plan's base tree tree-0 with abc123", asked)
	}
}

// stoppedInto is the log of planLog's plan p after its implementing run's
// result fired trigger into state and raised an escalation there.
func stoppedInto(t *testing.T, state, trigger string) *fakeLog {
	t.Helper()
	f := planLog(t, "commit-0")
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "p", FromState: "implementing", ToState: state, Trigger: trigger}, f.next()))
	f.add(events.New(&eventsv1alpha1.EscalationRaised{Plan: "p", Question: "May the plan change internal/shared?"}, f.next()))
	return f
}

// resolvedOnly returns the one escalation.resolved that f31 answer appended
// to log.
func resolvedOnly(t *testing.T, log *fakeLog) *eventsv1alpha1.EscalationResolved {
	t.Helper()
	data, _ := appendedEvents(t, log)
	if len(data) != 1 {
		t.Fatalf("appended %d events, want one escalation.resolved", len(data))
	}
	got, ok := data[0].(*eventsv1alpha1.EscalationResolved)
	if !ok {
		t.Fatalf("appended %v, want an escalation.resolved", data[0])
	}
	return got
}

func TestAPlainAnswerToAnImplementersQuestionDoesNotSendThePlanBackToPlanning(t *testing.T) {
	t.Parallel()
	log := stoppedInto(t, "implementing-escalated", "questioned")
	if _, out, err := answerRun(t, log, nil, "p", "No."); err != nil {
		t.Fatalf("f31 answer: %v; %s", err, out)
	}
	if got := resolvedOnly(t, log); got.GetReplan() {
		t.Errorf("appended %v, want the answer without replan", got)
	}
}

func TestAReplanIsAllowedWhileThePlanStillWaitsOnTheQuestionAfterADeniedAnswer(t *testing.T) {
	t.Parallel()
	// The first answer's resume was denied, so the plan escalated again in
	// the same state on that answer: it still waits on the question.
	log := stoppedInto(t, "implementing-escalated", "questioned")
	log.add(events.New(&eventsv1alpha1.EscalationResolved{Escalation: fmt.Sprintf("event-%d", len(log.entries)), Person: "x", Answer: "No."}, log.next()))
	log.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "p", FromState: "implementing-escalated", ToState: "implementing-escalated", Trigger: "dev.form31.escalation.resolved"}, log.next()))
	log.add(events.New(&eventsv1alpha1.EscalationRaised{Plan: "p", Question: "The answer was denied."}, log.next()))
	if _, out, err := answerRun(t, log, nil, "--replan", "p", "Replan it."); err != nil {
		t.Fatalf("f31 answer --replan: %v; %s", err, out)
	}
	if got := resolvedOnly(t, log); !got.GetReplan() {
		t.Errorf("appended %v, want the answer with replan", got)
	}
}

func TestAReplanAnswerToAnImplementersQuestionSendsThePlanBackToPlanning(t *testing.T) {
	t.Parallel()
	log := stoppedInto(t, "implementing-escalated", "questioned")
	_, out, err := answerRun(t, log, nil, "--replan", "p", "Yes;", "add", "internal/shared.")
	if err != nil {
		t.Fatalf("f31 answer --replan: %v; %s", err, out)
	}
	data, _ := appendedEvents(t, log)
	if len(data) != 1 {
		t.Fatalf("appended %d events, want one escalation.resolved", len(data))
	}
	got, ok := data[0].(*eventsv1alpha1.EscalationResolved)
	if !ok || !got.GetReplan() || got.GetAnswer() != "Yes; add internal/shared." {
		t.Errorf("appended %v, want the answer with replan", data[0])
	}
	if !strings.Contains(out, "planning") {
		t.Errorf("the output %q does not say that the plan goes back to planning", out)
	}
}

func TestAReplanIsRefusedForAnEscalationThatIsNotAnImplementersQuestion(t *testing.T) {
	t.Parallel()
	log := stoppedInto(t, "implementing-escalated", "failed")
	_, out, err := answerRun(t, log, nil, "--replan", "p", "Yes.")
	if err == nil || !strings.Contains(err.Error(), "question") {
		t.Errorf("f31 answer --replan after a failed run: %v, %s; want a refusal", err, out)
	}
	if len(log.appends) != 0 {
		t.Errorf("appended %d requests, want none", len(log.appends))
	}
}

func TestAReplanIsRefusedInAStateThatCannotGoBackToPlanning(t *testing.T) {
	t.Parallel()
	log := stoppedInto(t, "archived-implementing-escalated", "questioned")
	_, out, err := answerRun(t, log, nil, "--replan", "p", "Yes.")
	if err == nil || !strings.Contains(err.Error(), "archived-implementing-escalated") {
		t.Errorf("f31 answer --replan in archived-implementing-escalated: %v, %s; want a refusal that names the state", err, out)
	}
	if len(log.appends) != 0 {
		t.Errorf("appended %d requests, want none", len(log.appends))
	}
}

// archivedLog is the log of planLog's plan p after its archive step, the
// invocation p/4, finished with outcome and the result tree tree; archived,
// when not empty, is the tree of an earlier archive step that p/4, a later
// round, compares with (decision 0443). The plan then waits on an
// implementer's question.
func archivedLog(t *testing.T, outcome eventsv1alpha1.InvocationFinished_Outcome, tree, archived string) *fakeLog {
	t.Helper()
	f := planLog(t, "commit-0")
	// requested cannot set ReturnsTree or ArchivedTree, which make p/4 an
	// archive step.
	req, err := events.InvocationRequested("p", &runnerv1alpha1.Invocation{
		Invocation: "p/4", IdempotencyKey: "p/4", Role: harnessv1alpha1.Role_ROLE_GATE,
		Component: &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "openspec"},
		Input:     &harnessv1alpha1.Input{Tree: "tree-1", BaseTree: "tree-0"}, BaseCommit: "commit-0",
		ReturnsTree: true, ArchivedTree: archived,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.add(events.New(req, f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationResult{Invocation: "p/4", Tree: tree}, f.next()))
	f.add(events.New(&eventsv1alpha1.InvocationFinished{Invocation: "p/4", Outcome: outcome}, f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "p", FromState: "implementing", ToState: "implementing-escalated", Trigger: "questioned"}, f.next()))
	f.add(events.New(&eventsv1alpha1.EscalationRaised{Plan: "p", Question: "May the plan change its delta?"}, f.next()))
	return f
}

func TestAReplanIsRefusedOnceAnArchiveStepOfThePlanSucceeded(t *testing.T) {
	t.Parallel()
	succeeded := eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED
	for _, c := range []struct {
		name, tree, archived string
	}{
		{"a round that left a tree", "tree-archived", ""},
		{"a later round that left no tree", "", "tree-archived"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			log := archivedLog(t, succeeded, c.tree, c.archived)
			_, out, err := answerRun(t, log, nil, "--replan", "p", "Yes.")
			if err == nil || !strings.Contains(err.Error(), "archived") || !strings.Contains(err.Error(), "0672") {
				t.Errorf("f31 answer --replan after the archive step: %v, %s; want a refusal that says the change is archived (decision 0672)", err, out)
			}
			if len(log.appends) != 0 {
				t.Errorf("appended %d requests, want none", len(log.appends))
			}
		})
	}
}

func TestAReplanIsAllowedAfterAnArchiveStepThatArchivedNothing(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		outcome eventsv1alpha1.InvocationFinished_Outcome
		tree    string
	}{
		{"a failed round", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, "tree-archived"},
		{"a first round that left no tree", eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			log := archivedLog(t, c.outcome, c.tree, "")
			if _, out, err := answerRun(t, log, nil, "--replan", "p", "Replan it."); err != nil {
				t.Fatalf("f31 answer --replan: %v; %s", err, out)
			}
			if got := resolvedOnly(t, log); !got.GetReplan() {
				t.Errorf("appended %v, want the answer with replan", got)
			}
		})
	}
}

func TestAnAnswerIsRefusedWhenTheWorkflowCannotBeRead(t *testing.T) {
	t.Parallel()
	log := stoppedInto(t, "implementing-escalated", "questioned")
	var out, stderr bytes.Buffer
	err := Main(t.Context(), []string{"answer", "--replan", "p", "Yes."}, Env{
		Stdout: &out, Stderr: &stderr,
		Connect: func(context.Context, string) (*Session, error) {
			return &Session{Client: log, View: fakeView{err: errors.New("the control plane is down")}, Person: "person@example.com", Close: func() error { return nil }}, nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "cannot read the workflow: the control plane is down") {
		t.Errorf("f31 answer with no workflow = %v, want a refusal that says the workflow cannot be read", err)
	}
	if data, _ := appendedEvents(t, log); len(data) != 0 {
		t.Errorf("appended %d events, want none", len(data))
	}
}
