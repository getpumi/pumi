// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// tasksWait is the state of the first workflow where a plan waits for its tasks
// for a person (decision 0470).
const tasksWait = "tasks-for-a-person"

// planWithTasks is a planning output with two tasks for a person.
const planWithTasks = `{"plan":"Build it.","declaredPaths":["internal/**"],"tasksForAPerson":[` +
	`{"task":"5.1","text":"Copy the new states into .form31/workflows/full."},` +
	`{"task":"5.2","text":"Pin the public set 0.10.0 in .form31/form31.lock.txtpb."}]}`

// implemented lets the plan plan with the planning output plan, implement, and
// fires the transition of the implementing result, and returns what the kernel
// appended for it.
func implemented(d *disputed, plan string) []*cloudeventsv1.CloudEvent {
	d.t.Helper()
	d.request("planning")
	d.finish(&eventsv1alpha1.InvocationResult{Output: plan, Tree: "tree-plan"})
	d.request("implementing")
	return d.fire(d.finish(&eventsv1alpha1.InvocationResult{Output: `{"summary":"s"}`, Tree: "tree-impl"}))
}

// firedTo returns the state that the transition.fired among evs entered, and
// the question of the escalation.raised among them.
func firedTo(t *testing.T, evs []*cloudeventsv1.CloudEvent) (to, question string) {
	t.Helper()
	for _, e := range evs {
		switch e.GetType() {
		case events.TypeTransitionFired:
			var tf eventsv1alpha1.TransitionFired
			if err := unpack(e, &tf); err != nil {
				t.Fatal(err)
			}
			to = tf.GetToState()
		case events.TypeEscalationRaised:
			var raised eventsv1alpha1.EscalationRaised
			if err := unpack(e, &raised); err != nil {
				t.Fatal(err)
			}
			question = raised.GetQuestion()
		}
	}
	return to, question
}

// resolve follows a person's answer, with tree and its changes, to the plan's
// open escalation, and fires its transition, and returns what it appended.
func resolve(d *disputed, tree string, changes []*harnessv1alpha1.PersonChange) []*cloudeventsv1.CloudEvent {
	d.t.Helper()
	e, err := events.New(&eventsv1alpha1.EscalationResolved{
		Escalation: "escalation", Person: "michael", Answer: "Done.", Tree: tree, TreeChanges: changes,
	}, events.Attributes{ID: "answer-" + tree, Source: "/person", Subject: d.r.plan, Tenant: "kernel"})
	if err != nil {
		d.t.Fatal(err)
	}
	d.follow(e)
	return d.fire(e)
}

// Verifies: PRS-002
func TestAPlanWithTasksForAPersonWaitsForThemAfterImplementing(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	to, question := firedTo(t, implemented(d, planWithTasks))
	if to != tasksWait {
		t.Fatalf("after implementing the plan went to %q, want %q", to, tasksWait)
	}
	for _, want := range []string{
		"5.1: Copy the new states into .form31/workflows/full; 5.2: Pin the public set 0.10.0 in .form31/form31.lock.txtpb.",
		"f31 branch " + d.r.plan + " <branch>",
		"f31 answer --tree <commit> " + d.r.plan + " <answer>",
	} {
		if !strings.Contains(question, want) {
			t.Errorf("the question does not say %q:\n%s", want, question)
		}
	}
}

// Verifies: PRS-002
func TestAPlanWithNoTasksForAPersonDoesNotWait(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	if to, _ := firedTo(t, implemented(d, `{"plan":"Build it.","declaredPaths":["internal/**"]}`)); to == tasksWait || to == "" {
		t.Errorf("after implementing the plan went to %q, want the next state after implementing", to)
	}
}

// Verifies: PRS-003, PRS-004
func TestThePersonsTreeIsTheTreeTheChecksStartFrom(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	implemented(d, planWithTasks)
	changes := []*harnessv1alpha1.PersonChange{{Path: ".form31/form31.lock.txtpb", Object: "blob-lock"}}
	to, _ := firedTo(t, resolve(d, "tree-person", changes))
	if to == tasksWait || to == "" {
		t.Fatalf("after the answer the plan went to %q, want on to the checks", to)
	}
	doc := documentOfState(t, d.k, d.r, "checking")
	if got := doc.GetInput().GetTree(); got != "tree-person" {
		t.Errorf("the checks start from %q, want the person's tree tree-person", got)
	}
	if got := doc.GetInput().GetProjectChecks().GetPersonChanges(); len(got) != 1 || !proto.Equal(got[0], changes[0]) {
		t.Errorf("the checks are given the person's changes %v, want %v", got, changes)
	}
	// A later implementing round does not wait again, and keeps the person's
	// changes for the checks.
	d.request("implementing")
	if to, _ := firedTo(t, d.fire(d.finish(&eventsv1alpha1.InvocationResult{Output: `{"summary":"s"}`, Tree: "tree-fix"}))); to == tasksWait {
		t.Errorf("a later implementing round waited for the person again")
	}
	if got := documentOfState(t, d.k, d.r, "checking").GetInput().GetProjectChecks().GetPersonChanges(); len(got) != 1 {
		t.Errorf("after a later round the checks are given the person's changes %v, want them kept", got)
	}
}

// Verifies: PRS-003
func TestATreeInAnAnswerToAnotherEscalationIsNotThePlans(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	d.request("implementing")
	d.finish(&eventsv1alpha1.InvocationResult{Output: `{"summary":"s"}`, Tree: "tree-impl"})
	resolve(d, "tree-person", []*harnessv1alpha1.PersonChange{{Path: "a", Object: "b"}})
	doc := documentOfState(t, d.k, d.r, "checking")
	if got := doc.GetInput().GetTree(); got != "tree-impl" {
		t.Errorf("the checks start from %q, want the implementer's tree-impl", got)
	}
	if got := doc.GetInput().GetProjectChecks().GetPersonChanges(); len(got) != 0 {
		t.Errorf("the checks are given the changes %v, want none", got)
	}
}

// Verifies: PRS-003
func TestAfterARestartThePersonsTreeIsStillThePlans(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	implemented(d, planWithTasks)
	changes := []*harnessv1alpha1.PersonChange{{Path: ".form31/form31.lock.txtpb", Object: "blob-lock"}}
	resolve(d, "tree-person", changes)
	again := newDispute(t, nil)
	for _, e := range d.log {
		again.follow(e)
	}
	doc := documentOfState(t, again.k, again.r, "checking")
	if got := doc.GetInput().GetTree(); got != "tree-person" {
		t.Errorf("after a restart the checks start from %q, want tree-person", got)
	}
	if got := doc.GetInput().GetProjectChecks().GetPersonChanges(); len(got) != 1 {
		t.Errorf("after a restart the checks are given %v, want the person's changes", got)
	}
	// Nor does the plan wait again after a restart.
	if !again.r.skipsPersonWait(tasksWait) {
		t.Errorf("after a restart the kernel would wait for the tasks for a person again")
	}
}

// Verifies: PRS-002
func TestTheWaitIsNotSkippedWhileThePlanIsInIt(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	if to, _ := firedTo(t, implemented(d, planWithTasks)); to != tasksWait {
		t.Fatalf("after implementing the plan went to %q, want %q", to, tasksWait)
	}
	// An answer whose resume is denied goes back to the wait, which the
	// kernel must not skip while the plan is in it.
	if d.r.skipsPersonWait(tasksWait) {
		t.Error("the kernel skips the wait for the tasks for a person while the plan waits there")
	}
}

// noTasks is a planning output with no tasks for a person.
const noTasks = `{"plan":"Build it.","declaredPaths":["internal/**"]}`

// Verifies: PRS-002
func TestAPlanWhoseLastPlanningOutputListsNoTasksDoesNotWait(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	d.request("planning")
	d.finish(&eventsv1alpha1.InvocationResult{Output: planWithTasks, Tree: "tree-plan"})
	if to, _ := firedTo(t, implemented(d, noTasks)); to == tasksWait || to == "" {
		t.Errorf("after implementing the plan went to %q, want the next state: only the last planning output counts", to)
	}
}

// Verifies: PRS-002
func TestADeniedResumeKeepsThePlanInTheWait(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	implemented(d, planWithTasks)
	e, err := events.New(&eventsv1alpha1.EscalationResolved{Escalation: "escalation", Person: "michael", Answer: "Done.", Tree: "tree-person"},
		events.Attributes{ID: "answer", Source: "/person", Subject: d.r.plan, Tenant: "kernel"})
	if err != nil {
		t.Fatal(err)
	}
	d.follow(e)
	if to, question := firedTo(t, d.fire(e, "resume")); to != tasksWait || !strings.Contains(question, "5.1:") {
		t.Errorf("after a denied resume the plan went to %q asking %q, want %q with the tasks again", to, question, tasksWait)
	}
}

// Verifies: PRS-002
func TestARestartBetweenTheDecisionAndTheTransitionStillSkipsTheWait(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	want, _ := firedTo(t, implemented(d, noTasks))
	// The log as a kernel that stopped after its decisions, before the
	// transition, left it.
	var log []*cloudeventsv1.CloudEvent
	for _, e := range d.log {
		if e.GetType() == events.TypeTransitionFired {
			break
		}
		log = append(log, e)
	}
	again := newDispute(t, nil)
	for _, e := range log {
		again.follow(e)
	}
	again.r.state = "implementing"
	var finished *cloudeventsv1.CloudEvent
	for _, e := range log {
		if e.GetType() == events.TypeInvocationFinished {
			finished = e
		}
	}
	if err := again.k.fireFor(t.Context(), finished); err != nil {
		t.Fatal(err)
	}
	if len(again.c.made) != 0 {
		t.Errorf("after a restart the kernel made %d decisions again, want it to use the logged ones", len(again.c.made))
	}
	if got, _ := firedTo(t, again.c.appended); got != want {
		t.Errorf("after a restart the plan went to %q, want %q as before", got, want)
	}
}

// Verifies: PRS-003, PRS-004
func TestASecondAnswerAddsToTheFirstAnswersChanges(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	implemented(d, planWithTasks)
	answer := func(id, tree string, changes ...*harnessv1alpha1.PersonChange) *cloudeventsv1.CloudEvent {
		e, err := events.New(&eventsv1alpha1.EscalationResolved{Escalation: "escalation", Person: "michael", Answer: "Done.", Tree: tree, TreeChanges: changes},
			events.Attributes{ID: id, Source: "/person", Subject: d.r.plan, Tenant: "kernel"})
		if err != nil {
			t.Fatal(err)
		}
		d.follow(e)
		return e
	}
	d.fire(answer("answer-1", "tree-person-1",
		&harnessv1alpha1.PersonChange{Path: ".form31/a", Object: "a1"}, &harnessv1alpha1.PersonChange{Path: ".form31/b", Object: "b1"}), "resume")
	resolveTo, _ := firedTo(t, d.fire(answer("answer-2", "tree-person-2", &harnessv1alpha1.PersonChange{Path: ".form31/b", Object: "b2"})))
	if resolveTo == tasksWait || resolveTo == "" {
		t.Fatalf("after the second answer the plan went to %q", resolveTo)
	}
	var got []string
	for _, c := range documentOfState(t, d.k, d.r, "checking").GetInput().GetProjectChecks().GetPersonChanges() {
		got = append(got, c.GetPath()+"="+c.GetObject())
	}
	slices.Sort(got)
	if want := []string{".form31/a=a1", ".form31/b=b2"}; !slices.Equal(got, want) {
		t.Errorf("the checks are given %q, want %q: the first answer's changes with the second's over them", got, want)
	}
}

// Verifies: PRS-002
func TestTheQuestionOfAPlanWithNoTreeNamesItsBaseTree(t *testing.T) {
	t.Parallel()
	d := newDispute(t, nil)
	d.r.tree = "tree-base"
	d.request("planning")
	d.finish(&eventsv1alpha1.InvocationResult{Output: planWithTasks})
	d.request("implementing")
	to, question := firedTo(t, d.fire(d.finish(&eventsv1alpha1.InvocationResult{Output: `{"summary":"s"}`})))
	if to != tasksWait {
		t.Fatalf("after implementing the plan went to %q", to)
	}
	if d.r.tree == "" || !strings.Contains(question, "Write the plan's tree "+d.r.tree+" on") {
		t.Errorf("the question does not name the plan's base tree %q:\n%s", d.r.tree, question)
	}
}
