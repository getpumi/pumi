// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package projections_test

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"form31.dev/form31/api/events"
	"form31.dev/form31/api/facts"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane/projections"
)

// event returns an event with data, numbered n so that ids differ.
func event(t *testing.T, n int, data proto.Message) *cloudeventsv1.CloudEvent {
	t.Helper()
	e, err := events.New(data, events.Attributes{ID: fmt.Sprintf("e%d", n), Source: "/test", Tenant: "local"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// fired returns a transition.fired event into the gate of plan.
func fired(t *testing.T, n int, plan, gate string) *cloudeventsv1.CloudEvent {
	t.Helper()
	return event(t, n, &eventsv1alpha1.TransitionFired{Plan: plan, FromState: "a", ToState: "b", Trigger: "t", Gate: gate})
}

// byFact returns the registered projection of the fact name.
func byFact(t *testing.T, name string) projections.Projection {
	t.Helper()
	for _, p := range projections.All() {
		if p.Fact == name {
			return p
		}
	}
	t.Fatalf("no projection is registered for %s", name)
	return projections.Projection{}
}

// project runs p on evs with keys, keeping only the events of p's types,
// as the control plane does, and fails the test on an error.
func project(t *testing.T, p projections.Projection, keys projections.Keys, evs []*cloudeventsv1.CloudEvent) proto.Message {
	t.Helper()
	kept := []*cloudeventsv1.CloudEvent{}
	for _, e := range evs {
		if slices.Contains(p.Types, e.GetType()) {
			kept = append(kept, e)
		}
	}
	got, err := p.Project(keys, kept)
	if err != nil {
		t.Fatalf("projecting %s: %v", p.Fact, err)
	}
	return got
}

func TestAttemptsCountsTheTransitionsIntoTheGateOfThePlan(t *testing.T) {
	t.Parallel()
	p := byFact(t, "attempts")
	keys := projections.Keys{Plan: "plan-a", Gate: "dco"}
	log := []*cloudeventsv1.CloudEvent{
		fired(t, 1, "plan-a", "dco"),
		fired(t, 2, "plan-a", "spec"),
		fired(t, 3, "plan-b", "dco"),
		event(t, 4, &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"}),
		fired(t, 5, "plan-a", "dco"),
		fired(t, 6, "plan-a", ""),
	}
	want := &factsv1alpha1.Attempts{Plan: "plan-a", Gate: "dco", Value: 2}
	if got := project(t, p, keys, log); !proto.Equal(got, want) {
		t.Fatalf("attempts = %v, want %v", got, want)
	}
	if got := project(t, p, projections.Keys{Plan: "plan-a", Gate: "scope"}, log); !proto.Equal(got, &factsv1alpha1.Attempts{Plan: "plan-a", Gate: "scope"}) {
		t.Fatalf("attempts of an added plan that never entered the gate = %v, want 0 (decision 0174)", got)
	}
	if got := project(t, p, projections.Keys{Plan: "plan-b", Gate: "dco"}, log); got != nil {
		t.Fatalf("attempts of a plan that was never added = %v, want no fact", got)
	}
	if got := project(t, p, projections.Keys{Plan: "plan-a"}, log); got != nil {
		t.Fatalf("attempts with no gate = %v, want no fact", got)
	}
}

// move returns a transition.fired of the plan p1 from one state to another
// on trigger, into the gate gate.
func move(t *testing.T, n int, from, to, trigger, gate string) *cloudeventsv1.CloudEvent {
	t.Helper()
	return event(t, n, &eventsv1alpha1.TransitionFired{Plan: "p1", FromState: from, ToState: to, Trigger: trigger, Gate: gate})
}

// moveBy is move with the action of the transition.
func moveBy(t *testing.T, n int, from, to, trigger, gate, action string) *cloudeventsv1.CloudEvent {
	t.Helper()
	return event(t, n, &eventsv1alpha1.TransitionFired{Plan: "p1", FromState: from, ToState: to, Trigger: trigger, Gate: gate, Action: action})
}

// Verifies: ASK-006
func TestAStopToAskUsesNoAttemptOfTheGate(t *testing.T) {
	t.Parallel()
	p := byFact(t, "attempts")
	keys := projections.Keys{Plan: "p1", Gate: "planReview"}
	entered := []*cloudeventsv1.CloudEvent{
		added(t, 1, "p1"),
		move(t, 2, "planning", "plan-review", "result", "planReview"),
	}
	want := func(n int64) *factsv1alpha1.Attempts {
		return &factsv1alpha1.Attempts{Plan: "p1", Gate: "planReview", Value: n}
	}
	if got := project(t, p, keys, entered); !proto.Equal(got, want(1)) {
		t.Fatalf("attempts before the request = %v, want 1", got)
	}
	asked := append(slices.Clone(entered), move(t, 3, "plan-review", "plan-review-asking", projections.Asked, ""))
	answered := append(slices.Clone(asked), move(t, 4, "plan-review-asking", "plan-review", "dev.form31.grant.allowed", "planReview"))
	if got := project(t, p, keys, answered); !proto.Equal(got, want(1)) {
		t.Errorf("attempts after the answer = %v, want 1: the stop to ask is no attempt", got)
	}
	// The wait state entered again by escalate before it was left.
	again := append(slices.Clone(asked),
		move(t, 4, "plan-review-asking", "plan-review-asking", "dev.form31.grant.allowed", ""),
		move(t, 5, "plan-review-asking", "plan-review", "dev.form31.grant.refused", "planReview"))
	if got := project(t, p, keys, again); !proto.Equal(got, want(1)) {
		t.Errorf("attempts after the wait state was entered again = %v, want 1", got)
	}
	// A request that could not wait escalated: the rerun after the escalation
	// is resolved is an attempt, as after any other escalation (decision 0369).
	escalated := append(slices.Clone(entered),
		move(t, 3, "plan-review", "plan-review-escalated", projections.Asked, ""),
		move(t, 4, "plan-review-escalated", "plan-review", "dev.form31.escalation.resolved", "planReview"))
	if got := project(t, p, keys, escalated); !proto.Equal(got, want(2)) {
		t.Errorf("attempts after an escalation on asked was resolved = %v, want 2", got)
	}
	// The gate's other entries still count, before and after a stop to ask.
	other := append(slices.Clone(answered),
		move(t, 6, "planning", "plan-review", "result", "planReview"),
		move(t, 7, "plan-review", "plan-review-asking", projections.Asked, ""),
		move(t, 8, "plan-review-asking", "plan-review", "dev.form31.grant.allowed", "planReview"),
		move(t, 9, "planning", "plan-review", "result", "planReview"))
	if got := project(t, p, keys, other); !proto.Equal(got, want(3)) {
		t.Errorf("attempts with two later entries = %v, want 3", got)
	}
}

// TestAReadAgainWhileChecksArePendingUsesNoAttempt: a transition that reads
// the check results again while a result is pending is no attempt of the gate
// of the state it enters again (decision 0525), so a read that then fails can
// still run again; the entry into the state counts, as before.
//
// Verifies: CIR-001, CIR-004
func TestAReadAgainWhileChecksArePendingUsesNoAttempt(t *testing.T) {
	t.Parallel()
	p := byFact(t, "attempts")
	keys := projections.Keys{Plan: "p1", Gate: "outsideChecks"}
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "p1"),
		move(t, 2, "pushing", "outside-checks", "result", "outsideChecks"),
	}
	for n := 3; n < 6; n++ {
		log = append(log, event(t, n, &eventsv1alpha1.TransitionFired{
			Plan: "p1", FromState: "outside-checks", ToState: "outside-checks", Trigger: "result",
			Gate: "outsideChecks", Action: "advance", ChecksPending: true,
		}))
	}
	want := &factsv1alpha1.Attempts{Plan: "p1", Gate: "outsideChecks", Value: 1}
	if got := project(t, p, keys, log); !proto.Equal(got, want) {
		t.Errorf("attempts after three reads again while checks are pending = %v, want 1", got)
	}
	log = append(log, move(t, 6, "outside-checks", "outside-checks", projections.Failed, "outsideChecks"))
	want.Value = 2
	if got := project(t, p, keys, log); !proto.Equal(got, want) {
		t.Errorf("attempts after a failed read runs again = %v, want 2", got)
	}
}

// Verifies: ASK-006
func TestARerunAfterAStopToAskLeavesTheInDoubtAttemptsAlone(t *testing.T) {
	t.Parallel()
	p := byFact(t, "attempts")
	keys := projections.Keys{Plan: "p1", Gate: projections.InDoubt}
	before := []*cloudeventsv1.CloudEvent{
		added(t, 1, "p1"),
		move(t, 2, "implementing", "implementing", projections.Failed, ""),
		move(t, 3, "implementing", "implementing-asking", projections.Asked, ""),
	}
	after := append(slices.Clone(before), move(t, 4, "implementing-asking", "implementing", "dev.form31.grant.allowed", ""))
	want := &factsv1alpha1.Attempts{Plan: "p1", Gate: projections.InDoubt, Value: 1}
	for name, log := range map[string][]*cloudeventsv1.CloudEvent{"before": before, "after": after} {
		if got := project(t, p, keys, log); !proto.Equal(got, want) {
			t.Errorf("the in-doubt attempts %s the answer = %v, want 1", name, got)
		}
	}
}

// Verifies: EXC-013
func TestARequestUsesNoAttempt(t *testing.T) {
	t.Parallel()
	p := byFact(t, "attempts")
	want := func(gate string, n int64) *factsv1alpha1.Attempts {
		return &factsv1alpha1.Attempts{Plan: "p1", Gate: gate, Value: n}
	}
	// Plan review asks for a command within the ceiling: after the ruling, p1
	// enters plan-review again, which is no second attempt of its gate.
	review := []*cloudeventsv1.CloudEvent{
		added(t, 1, "p1"),
		move(t, 2, "planning", "plan-review", "result", "planReview"),
		moveBy(t, 3, "plan-review", "argue", projections.Asked, "", "arbitrate"),
		moveBy(t, 4, "argue", "challenge", "result", "", "advance"),
		moveBy(t, 5, "challenge", "rule", "result", "", "advance"),
		moveBy(t, 6, "rule", "plan-review", "result", "planReview", "resume"),
	}
	if got := project(t, p, projections.Keys{Plan: "p1", Gate: "planReview"}, review); !proto.Equal(got, want("planReview", 1)) {
		t.Errorf("the attempts of planReview after the request = %v, want 1", got)
	}
	// The same after a person's answer in the wait for an approval, or in the wait
	// of an arbitration that could not finish.
	for _, wait := range []string{"approve", "wait-for-a-person"} {
		log := append(slices.Clone(review[:5]),
			moveBy(t, 6, "rule", wait, "result", "", "escalate"),
			moveBy(t, 7, wait, "plan-review", "dev.form31.escalation.resolved", "planReview", "resume"))
		if got := project(t, p, projections.Keys{Plan: "p1", Gate: "planReview"}, log); !proto.Equal(got, want("planReview", 1)) {
			t.Errorf("the attempts of planReview after a request that waited in %s = %v, want 1", wait, got)
		}
	}
	// Another entry into the gate still counts.
	again := append(slices.Clone(review), move(t, 7, "planning", "plan-review", "result", "planReview"))
	if got := project(t, p, projections.Keys{Plan: "p1", Gate: "planReview"}, again); !proto.Equal(got, want("planReview", 2)) {
		t.Errorf("the attempts of planReview with a later entry = %v, want 2", got)
	}
	// Implementing asks for an exception: the in-doubt attempts are those from
	// before the request, and a retry of a run of the arbitration counts as any
	// run's retry does.
	implementing := []*cloudeventsv1.CloudEvent{
		added(t, 1, "p1"),
		move(t, 2, "implementing", "implementing", projections.Failed, ""),
		moveBy(t, 3, "implementing", "argue", projections.Asked, "", "arbitrate"),
		moveBy(t, 4, "argue", "challenge", "result", "", "advance"),
		moveBy(t, 5, "challenge", "rule", "result", "", "advance"),
		moveBy(t, 6, "rule", "implementing", "result", "", "resume"),
	}
	if got := project(t, p, projections.Keys{Plan: "p1", Gate: projections.InDoubt}, implementing); !proto.Equal(got, want(projections.InDoubt, 1)) {
		t.Errorf("the in-doubt attempts after the request = %v, want 1", got)
	}
	retried := append(slices.Clone(implementing[:3]), moveBy(t, 4, "argue", "argue", projections.InDoubt, "", "retry"))
	if got := project(t, p, projections.Keys{Plan: "p1", Gate: projections.InDoubt}, retried); !proto.Equal(got, want(projections.InDoubt, 2)) {
		t.Errorf("the in-doubt attempts after a retry of the advocate = %v, want 2", got)
	}
}

// Verifies: ASK-004
func TestPlanChangesReadTheLastPlanningOutputThatDoesNotAsk(t *testing.T) {
	t.Parallel()
	p := byFact(t, "plan.changes")
	change := func(id string) *workflowv1alpha1.PlanningOutput_Change {
		return &workflowv1alpha1.PlanningOutput_Change{Id: id, Part: workflowv1alpha1.PlanningOutput_Change_PART_BACKGROUND, Change: "c", Reason: "r"}
	}
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		requested(t, 2, "plan-a", "inv-1", planning),
		result(t, 3, "inv-1", nil, &workflowv1alpha1.PlanningOutput{Changes: []*workflowv1alpha1.PlanningOutput_Change{change("c1")}}),
		requested(t, 4, "plan-a", "inv-2", planning),
		result(t, 5, "inv-2", nil, &workflowv1alpha1.PlanningOutput{
			Changes:         []*workflowv1alpha1.PlanningOutput_Change{change("c9")},
			CommandRequests: []*harnessv1alpha1.CommandRequest{{Command: "make license", Reason: "r", Task: "3.1"}},
		}),
		reviewRequested(t, 6, "plan-a", "inv-3", planReviewMessage),
		result(t, 7, "inv-3", nil, review(workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, nil)),
	}
	wantFact := &factsv1alpha1.PlanChanges{Plan: "plan-a", Invocation: "inv-3", Value: &factsv1alpha1.PlanChanges_Changes{
		Disagreed: []string{"c1"}, Decisions: []string{}, Models: []string{"plan-reviewer"},
	}}
	if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: "inv-3", HeadTree: "tree-1"}, log); !proto.Equal(got, wantFact) {
		t.Errorf("plan.changes = %v, want the changes of the planning output that does not ask, %v", got, wantFact)
	}
}

// added returns a plan.added event of plan.
func added(t *testing.T, n int, plan string) *cloudeventsv1.CloudEvent {
	t.Helper()
	return event(t, n, &eventsv1alpha1.PlanAdded{Plan: plan, Track: "main"})
}

// override returns an override.recorded event of gate for plan and tree.
func override(t *testing.T, n int, plan, tree, gate string) *cloudeventsv1.CloudEvent {
	t.Helper()
	return event(t, n, &eventsv1alpha1.OverrideRecorded{Person: "someone", Decision: "d", Gate: gate, Tree: tree, Reason: "r", Plan: plan})
}

func TestOverridesAreTheGatesOverriddenForThePlanAndTree(t *testing.T) {
	t.Parallel()
	p := byFact(t, "overrides")
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		override(t, 2, "plan-a", "tree-1", "scope"),
		override(t, 3, "plan-a", "tree-1", "dco"),
		override(t, 4, "plan-a", "tree-2", "budgets"),
		override(t, 5, "plan-b", "tree-1", "spec"),
		override(t, 6, "plan-a", "tree-1", "scope"),
	}
	want := &factsv1alpha1.Overrides{Plan: "plan-a", Tree: "tree-1", Value: []string{"dco", "scope"}}
	if got := project(t, p, projections.Keys{Plan: "plan-a", HeadTree: "tree-1"}, log); !proto.Equal(got, want) {
		t.Fatalf("overrides = %v, want %v", got, want)
	}
	if got := project(t, p, projections.Keys{Plan: "plan-a", HeadTree: "tree-3"}, log); !proto.Equal(got, &factsv1alpha1.Overrides{Plan: "plan-a", Tree: "tree-3"}) {
		t.Fatalf("overrides of a tree with none = %v, want the empty set (decision 0174)", got)
	}
	if got := project(t, p, projections.Keys{Plan: "plan-b", HeadTree: "tree-1"}, log); got != nil {
		t.Fatalf("overrides of a plan that was never added = %v, want no fact", got)
	}
	if got := project(t, p, projections.Keys{Plan: "plan-a"}, log); got != nil {
		t.Fatalf("overrides with no tree = %v, want no fact", got)
	}
}

// warning returns a warning.raised event with the id w, in project.
func warning(t *testing.T, w, project string) *cloudeventsv1.CloudEvent {
	t.Helper()
	e, err := events.New(&eventsv1alpha1.WarningRaised{Gate: "budgets", Tree: "tree-1", Message: "m", Project: project},
		events.Attributes{ID: w, Source: "/test", Tenant: "local"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestWarningsOpenAreTheRaisedWarningsOfTheProjectNotReviewed(t *testing.T) {
	t.Parallel()
	p := byFact(t, "warnings.open")
	log := []*cloudeventsv1.CloudEvent{
		warning(t, "w1", "project-a"),
		warning(t, "w2", "project-a"),
		warning(t, "w3", "project-b"),
		warning(t, "w4", "project-a"),
		event(t, 5, &eventsv1alpha1.WarningReviewed{Warning: "w2", Person: "someone"}),
		event(t, 6, &eventsv1alpha1.WarningReviewed{Warning: "w2", Person: "someone else"}),
		event(t, 7, &eventsv1alpha1.WarningReviewed{Warning: "w3", Person: "someone"}),
	}
	want := &factsv1alpha1.WarningsOpen{Project: "project-a", Value: 2}
	if got := project(t, p, projections.Keys{Project: "project-a", Head: 7}, log); !proto.Equal(got, want) {
		t.Fatalf("warnings.open = %v, want %v", got, want)
	}
	if got := project(t, p, projections.Keys{Project: "project-c", Head: 1}, nil); !proto.Equal(got, &factsv1alpha1.WarningsOpen{Project: "project-c"}) {
		t.Fatalf("warnings.open of a project whose log has events but no warnings = %v, want 0 (decision 0174)", got)
	}
	if got := project(t, p, projections.Keys{Project: "project-c"}, nil); got != nil {
		t.Fatalf("warnings.open of a project whose log is empty = %v, want no fact", got)
	}
	if got := project(t, p, projections.Keys{Head: 7}, log); got != nil {
		t.Fatalf("warnings.open with no project = %v, want no fact", got)
	}
}

// approval returns an approval.recorded event of person for tree.
func approval(t *testing.T, n int, person, tree string, answer eventsv1alpha1.ApprovalRecorded_Answer) *cloudeventsv1.CloudEvent {
	t.Helper()
	return event(t, n, &eventsv1alpha1.ApprovalRecorded{Person: person, Tree: tree, Answer: answer})
}

func TestApprovedByAreThePeopleWhoseLastAnswerForTheTreeApproved(t *testing.T) {
	t.Parallel()
	p := byFact(t, "approved.by")
	yes, no := eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED, eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		approval(t, 2, "carol", "tree-1", yes),
		approval(t, 3, "alice", "tree-1", yes),
		approval(t, 4, "bob", "tree-1", yes),
		approval(t, 5, "bob", "tree-1", no),
		approval(t, 6, "dan", "tree-2", yes),
		approval(t, 7, "erin", "tree-1", no),
		approval(t, 8, "alice", "tree-1", yes),
	}
	want := &factsv1alpha1.ApprovedBy{Tree: "tree-1", Value: []string{"alice", "carol"}}
	if got := project(t, p, projections.Keys{Plan: "plan-a", HeadTree: "tree-1"}, log); !proto.Equal(got, want) {
		t.Fatalf("approved.by = %v, want %v", got, want)
	}
	if got := project(t, p, projections.Keys{Plan: "plan-a", HeadTree: "tree-3"}, log); !proto.Equal(got, &factsv1alpha1.ApprovedBy{Tree: "tree-3"}) {
		t.Fatalf("approved.by of a tree nobody approved = %v, want the empty set (decision 0174)", got)
	}
	if got := project(t, p, projections.Keys{Plan: "plan-b", HeadTree: "tree-1"}, log); got != nil {
		t.Fatalf("approved.by for a plan that was never added = %v, want no fact", got)
	}
	if got := project(t, p, projections.Keys{Plan: "plan-a"}, log); got != nil {
		t.Fatalf("approved.by with no tree = %v, want no fact", got)
	}
}

func TestARejectionThatAReadReportsDoesNotTakeAStandingApprovalBack(t *testing.T) {
	t.Parallel()
	p := byFact(t, "approved.by")
	yes, no := eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED, eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		approval(t, 2, "alice", "tree-1", yes),
		event(t, 3, &eventsv1alpha1.ApprovalRecorded{Person: "alice", Tree: "tree-1", Answer: no, Invocation: "read-1"}),
		event(t, 4, &eventsv1alpha1.ApprovalRecorded{Person: "bob", Tree: "tree-2", Answer: no, Invocation: "read-2"}),
		approval(t, 5, "bob", "tree-2", yes),
	}
	for tree, want := range map[string][]string{"tree-1": {"alice"}, "tree-2": {"bob"}} {
		got := project(t, p, projections.Keys{Plan: "plan-a", HeadTree: tree}, log)
		if !proto.Equal(got, &factsv1alpha1.ApprovedBy{Tree: tree, Value: want}) {
			t.Errorf("approved.by of %s = %v, want %v (decision 0572)", tree, got, want)
		}
	}
}

// requested returns an invocation.requested event of invocation for plan,
// whose document names output as its output message.
func requested(t *testing.T, n int, plan, invocation, output string) *cloudeventsv1.CloudEvent {
	t.Helper()
	data, err := events.InvocationRequested(plan, &runnerv1alpha1.Invocation{
		Invocation: invocation, IdempotencyKey: "key-" + invocation, Role: harnessv1alpha1.Role_ROLE_AGENT,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN, Name: "agent", Version: "1"},
		OutputMessage: output,
	})
	if err != nil {
		t.Fatal(err)
	}
	return event(t, n, data)
}

// result returns an invocation.result event of invocation with usage and
// the structured output out, written as its protojson when it is set, and an
// evidence check with no problem.
func result(t *testing.T, n int, invocation string, usage *eventsv1alpha1.InvocationResult_Usage, out proto.Message) *cloudeventsv1.CloudEvent {
	t.Helper()
	data := &eventsv1alpha1.InvocationResult{Invocation: invocation, Usage: usage, EvidenceCheck: &eventsv1alpha1.InvocationResult_EvidenceCheck{}}
	if out != nil {
		raw, err := protojson.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		data.Output = string(raw)
	}
	return event(t, n, data)
}

// planning is the output message of a planning invocation.
const planning = "form31.workflow.v1alpha1.PlanningOutput"

func TestUsageIsWhatTheNamedInvocationOfThePlanUsed(t *testing.T) {
	t.Parallel()
	p := byFact(t, "usage")
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		added(t, 2, "plan-b"),
		requested(t, 3, "plan-a", "inv-1", planning),
		requested(t, 4, "plan-b", "inv-2", planning),
		requested(t, 5, "plan-a", "inv-3", planning),
		result(t, 6, "inv-1", &eventsv1alpha1.InvocationResult_Usage{Tokens: 10, CostMicrodollars: 20, Seconds: 30}, nil),
		result(t, 7, "inv-2", &eventsv1alpha1.InvocationResult_Usage{Tokens: 1, CostMicrodollars: 2, Seconds: 3}, nil),
	}
	want := &factsv1alpha1.Usage{Invocation: "inv-1", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: 10, CostMicrodollars: 20, Seconds: 30}}
	if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: "inv-1"}, log); !proto.Equal(got, want) {
		t.Fatalf("usage = %v, want %v", got, want)
	}
	zero := &factsv1alpha1.Usage{Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{}}
	if got := project(t, p, projections.Keys{Plan: "plan-a"}, log); !proto.Equal(got, zero) {
		t.Fatalf("usage of an added plan with no invocation named = %v, want zeros (decision 0175)", got)
	}
	for name, keys := range map[string]projections.Keys{
		"another plan's invocation":          {Plan: "plan-a", Invocation: "inv-2"},
		"an invocation that has no result":   {Plan: "plan-a", Invocation: "inv-3"},
		"an invocation that was never asked": {Plan: "plan-a", Invocation: "inv-9"},
		"a plan that was never added":        {Plan: "plan-c"},
	} {
		if got := project(t, p, keys, log); got != nil {
			t.Errorf("usage of %s = %v, want no fact", name, got)
		}
	}
}

// requestedWithBudget returns an invocation.requested event of invocation
// for plan-a whose document has budget.
func requestedWithBudget(t *testing.T, n int, invocation string, budget *harnessv1alpha1.Usage) *cloudeventsv1.CloudEvent {
	t.Helper()
	data, err := events.InvocationRequested("plan-a", &runnerv1alpha1.Invocation{
		Invocation: invocation, IdempotencyKey: invocation, Role: harnessv1alpha1.Role_ROLE_AGENT,
		Component: &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN, Name: "agent", Version: "1"},
		Budget:    budget,
	})
	if err != nil {
		t.Fatal(err)
	}
	return event(t, n, data)
}

func TestUsageOfAnInvocationInDoubtIsItsWholeBudget(t *testing.T) {
	t.Parallel()
	p := byFact(t, "usage")
	budget := &harnessv1alpha1.Usage{Tokens: 500, CostMicrodollars: 600, Seconds: 700}
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		requestedWithBudget(t, 2, "expired", budget),
		requestedWithBudget(t, 3, "released", budget),
		requestedWithBudget(t, 4, "current", budget),
		requestedWithBudget(t, 5, "unclaimed", budget),
		requestedWithBudget(t, 6, "granted-again", budget),
		event(t, 7, &eventsv1alpha1.LeaseGranted{Lease: "expired", Number: 1}),
		event(t, 8, &eventsv1alpha1.LeaseExpired{Lease: "expired", Number: 1}),
		event(t, 9, &eventsv1alpha1.LeaseGranted{Lease: "released", Number: 1}),
		event(t, 10, &eventsv1alpha1.LeaseReleased{Lease: "released", Number: 1}),
		event(t, 11, &eventsv1alpha1.LeaseGranted{Lease: "current", Number: 1}),
		event(t, 12, &eventsv1alpha1.LeaseGranted{Lease: "granted-again", Number: 1}),
		event(t, 13, &eventsv1alpha1.LeaseExpired{Lease: "granted-again", Number: 1}),
		event(t, 14, &eventsv1alpha1.LeaseGranted{Lease: "granted-again", Number: 2}),
	}
	whole := &factsv1alpha1.Usage_Totals{Tokens: 500, CostMicrodollars: 600, Seconds: 700}
	for _, inv := range []string{"expired", "released"} {
		want := &factsv1alpha1.Usage{Invocation: inv, Plan: "plan-a", Value: whole}
		if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: inv}, log); !proto.Equal(got, want) {
			t.Errorf("usage of the invocation %s, whose last lease ended with no result, = %v, want its budget %v (decision 0191)", inv, got, want)
		}
	}
	for _, inv := range []string{"current", "unclaimed", "granted-again"} {
		if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: inv}, log); got != nil {
			t.Errorf("usage of the invocation %s, which is not in doubt, = %v, want no fact (decision 0199)", inv, got)
		}
	}
}

// A usage.recorded event changes no usage fact: a result counts for an
// invocation that reported, and an invocation in doubt counts its whole budget
// whatever was recorded for it.
//
// Verifies: SPD-003
func TestUsageRecordedChangesNoUsageFact(t *testing.T) {
	t.Parallel()
	p := byFact(t, "usage")
	recorded := func(n int, invocation string, tokens int64) *cloudeventsv1.CloudEvent {
		return event(t, n, &eventsv1alpha1.UsageRecorded{
			Invocation: invocation, LeaseNumber: 1, Usage: &eventsv1alpha1.InvocationResult_Usage{Tokens: tokens},
		})
	}
	budget := &harnessv1alpha1.Usage{Tokens: 100000, CostMicrodollars: 600, Seconds: 700}
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		requestedWithBudget(t, 2, "reported", budget),
		requestedWithBudget(t, 3, "doubt", budget),
		event(t, 4, &eventsv1alpha1.LeaseGranted{Lease: "reported", Number: 1}),
		event(t, 5, &eventsv1alpha1.LeaseGranted{Lease: "doubt", Number: 1}),
		recorded(6, "reported", 1000),
		recorded(7, "doubt", 1000),
		recorded(8, "reported", 1500),
		result(t, 9, "reported", &eventsv1alpha1.InvocationResult_Usage{Tokens: 1800}, nil),
		event(t, 10, &eventsv1alpha1.LeaseReleased{Lease: "reported", Number: 1}),
		event(t, 11, &eventsv1alpha1.LeaseExpired{Lease: "doubt", Number: 1}),
	}
	tokens := func(invocation string) int64 {
		t.Helper()
		fact, ok := project(t, p, projections.Keys{Plan: "plan-a", Invocation: invocation}, log).(*factsv1alpha1.Usage)
		if !ok {
			t.Fatalf("the usage of %s is no usage fact", invocation)
		}
		return fact.GetValue().GetTokens()
	}
	if got := tokens("reported"); got != 1800 {
		t.Errorf("usage of an invocation with records of 1,000 and 1,500 tokens and a result of 1,800 = %d tokens, want 1,800", got)
	}
	if got := tokens("doubt"); got != 100000 {
		t.Errorf("usage of an invocation in doubt with a record of 1,000 tokens = %d tokens, want its budget of 100,000", got)
	}
}

// An agent run that a stop of Form 31 cut off counts its last recorded usage in
// the usage fact, or its whole budget when it recorded none, and any other
// invocation in doubt keeps counting its whole budget (decision 0761).
//
// Verifies: SPD-003
func TestALostAgentRunCountsItsLastRecordedUsage(t *testing.T) {
	t.Parallel()
	p := byFact(t, "usage")
	budget := &harnessv1alpha1.Usage{Tokens: 100000, CostMicrodollars: 600, Seconds: 700}
	recorded := func(n int, tokens int64) *cloudeventsv1.CloudEvent {
		return event(t, n, &eventsv1alpha1.UsageRecorded{
			Invocation: "inv", LeaseNumber: 1, Usage: &eventsv1alpha1.InvocationResult_Usage{Tokens: tokens, CostMicrodollars: tokens * 2, Seconds: 5},
		})
	}
	start := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		requestedWithBudget(t, 2, "inv", budget),
		event(t, 3, &eventsv1alpha1.LeaseGranted{Lease: "inv", Number: 1}),
	}
	expired := func(processEnded bool) *cloudeventsv1.CloudEvent {
		return event(t, 20, &eventsv1alpha1.LeaseExpired{Lease: "inv", Number: 1, ProcessEnded: processEnded})
	}
	records := []*cloudeventsv1.CloudEvent{recorded(4, 400), recorded(5, 1000)}
	for name, tc := range map[string]struct {
		log  []*cloudeventsv1.CloudEvent
		want *factsv1alpha1.Usage_Totals
	}{
		"its last recorded usage": {
			slices.Concat(start, records, []*cloudeventsv1.CloudEvent{expired(true)}),
			&factsv1alpha1.Usage_Totals{Tokens: 1000, CostMicrodollars: 2000, Seconds: 5},
		},
		"no recorded usage": {
			slices.Concat(start, []*cloudeventsv1.CloudEvent{expired(true)}),
			&factsv1alpha1.Usage_Totals{Tokens: 100000, CostMicrodollars: 600, Seconds: 700},
		},
		"a lease that ended while f31 ran": {
			slices.Concat(start, records, []*cloudeventsv1.CloudEvent{expired(false)}),
			&factsv1alpha1.Usage_Totals{Tokens: 100000, CostMicrodollars: 600, Seconds: 700},
		},
		"a result after the records": {
			slices.Concat(start, records, []*cloudeventsv1.CloudEvent{
				result(t, 10, "inv", &eventsv1alpha1.InvocationResult_Usage{Tokens: 1800}, nil), expired(true),
			}),
			&factsv1alpha1.Usage_Totals{Tokens: 1800},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want := &factsv1alpha1.Usage{Invocation: "inv", Plan: "plan-a", Value: tc.want}
			if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: "inv"}, tc.log); !proto.Equal(got, want) {
				t.Errorf("usage = %v, want %v", got, want)
			}
		})
	}
}

// rowLog builds the log of agent runs of plan-a, each with a budget of 100,000
// tokens.
type rowLog struct {
	t    *testing.T
	evs  []*cloudeventsv1.CloudEvent
	runs int
}

func (l *rowLog) add(data proto.Message) {
	l.t.Helper()
	l.evs = append(l.evs, event(l.t, len(l.evs)+1, data))
}

// request requests and leases the plan's next run and returns its name.
func (l *rowLog) request() string {
	l.t.Helper()
	l.runs++
	inv := fmt.Sprintf("inv-%d", l.runs)
	l.evs = append(l.evs, requestedWithBudget(l.t, len(l.evs)+1, inv, &harnessv1alpha1.Usage{Tokens: 100000, CostMicrodollars: 600, Seconds: 700}))
	l.add(&eventsv1alpha1.LeaseGranted{Lease: inv, Number: 1})
	return inv
}

// cutOff adds a run with tokens recorded, or none for 0, that ended with no
// result, by a stop of Form 31 when stopped, and the transition that runs it again.
func (l *rowLog) cutOff(tokens int64, stopped bool) {
	l.t.Helper()
	inv := l.request()
	if tokens > 0 {
		l.add(&eventsv1alpha1.UsageRecorded{Invocation: inv, LeaseNumber: 1, Usage: &eventsv1alpha1.InvocationResult_Usage{Tokens: tokens, CostMicrodollars: 2, Seconds: 3}})
	}
	l.add(&eventsv1alpha1.LeaseExpired{Lease: inv, Number: 1, ProcessEnded: stopped})
	l.add(&eventsv1alpha1.TransitionFired{Plan: "plan-a", FromState: "implementing", ToState: "implementing", Trigger: projections.InDoubt, Action: "retry", LostRun: stopped})
}

// reported adds a run that reported tokens.
func (l *rowLog) reported(tokens int64) {
	l.t.Helper()
	inv := l.request()
	l.add(&eventsv1alpha1.InvocationResult{Invocation: inv, Usage: &eventsv1alpha1.InvocationResult_Usage{Tokens: tokens}})
	l.add(&eventsv1alpha1.LeaseReleased{Lease: inv, Number: 1})
}

// moves adds the plan's move to the state to by the result of its last run.
func (l *rowLog) moves(from, to string) {
	l.t.Helper()
	l.add(&eventsv1alpha1.TransitionFired{Plan: "plan-a", FromState: from, ToState: to, Trigger: "result"})
}

// The lost runs of one step in an unbroken row add up in the usage fact, so that
// a crash that repeats reaches a hard cap, and anything else between two lost
// runs ends the row (decision 0761).
//
// Verifies: SPD-003
// Verifies: SVC-008
func TestALostRunCountsTheLostRunsBeforeIt(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		build func(l *rowLog)
		want  []int64
	}{
		"three in a row": {func(l *rowLog) {
			l.cutOff(1000, true)
			l.cutOff(1000, true)
			l.cutOff(1000, true)
		}, []int64{1000, 2000, 3000}},
		"one with no recorded usage": {func(l *rowLog) {
			l.cutOff(1000, true)
			l.cutOff(0, true)
			l.cutOff(1000, true)
		}, []int64{1000, 101000, 102000}},
		"a result between": {func(l *rowLog) {
			l.cutOff(1000, true)
			l.cutOff(1000, true)
			l.reported(500)
			l.moves("implementing", "checking")
			l.moves("checking", "implementing")
			l.cutOff(1000, true)
		}, []int64{1000, 2000, 500, 1000}},
		"a lease that ended while f31 ran": {func(l *rowLog) {
			l.cutOff(1000, false)
			l.cutOff(1000, true)
			l.cutOff(1000, false)
			l.cutOff(1000, true)
		}, []int64{100000, 1000, 100000, 1000}},
		"a lost run of another step": {func(l *rowLog) {
			l.cutOff(1000, true)
			l.reported(500)
			l.moves("implementing", "auditing")
			l.cutOff(1000, true)
		}, []int64{1000, 500, 1000}},
		// Two judges of one round: the second is requested with no transition after
		// the first one's result.
		"a result with no transition after it": {func(l *rowLog) {
			l.cutOff(1000, true)
			l.reported(500)
			l.cutOff(1000, true)
		}, []int64{1000, 500, 1000}},
		"another plan between": {func(l *rowLog) {
			l.cutOff(1000, true)
			l.add(&eventsv1alpha1.TransitionFired{Plan: "plan-b", FromState: "implementing", ToState: "checking", Trigger: "result"})
			l.evs = append(l.evs, requested(l.t, len(l.evs)+1, "plan-b", "other", ""))
			l.cutOff(1000, true)
		}, []int64{1000, 2000}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := &rowLog{t: t}
			l.add(&eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
			l.add(&eventsv1alpha1.PlanAdded{Plan: "plan-b", Track: "main"})
			tc.build(l)
			for i, want := range tc.want {
				inv := fmt.Sprintf("inv-%d", i+1)
				got, ok := project(t, byFact(t, "usage"), projections.Keys{Plan: "plan-a", Invocation: inv}, l.evs).(*factsv1alpha1.Usage)
				if !ok || got.GetValue().GetTokens() != want {
					t.Errorf("the usage of %s is %v, want %d tokens", inv, got, want)
				}
			}
		})
	}
}

// The cost and the seconds of the lost runs in a row add up like their tokens.
//
// Verifies: SPD-003
func TestTheLostRunsInARowAddUpCostAndSeconds(t *testing.T) {
	t.Parallel()
	l := &rowLog{t: t}
	l.add(&eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
	l.cutOff(1000, true)
	l.cutOff(0, true)
	want := &factsv1alpha1.Usage{Plan: "plan-a", Invocation: "inv-2", Value: &factsv1alpha1.Usage_Totals{Tokens: 101000, CostMicrodollars: 602, Seconds: 703}}
	if got := project(t, byFact(t, "usage"), projections.Keys{Plan: "plan-a", Invocation: "inv-2"}, l.evs); !proto.Equal(got, want) {
		t.Errorf("usage = %v, want %v", got, want)
	}
}

// A transition that runs a lost agent run again uses no attempt of the gate
// in-doubt or of the gate of the state it enters, and the same transition
// without the mark uses one (decision 0761).
//
// Verifies: SVC-008
func TestALostRunAgainUsesNoAttempt(t *testing.T) {
	t.Parallel()
	p := byFact(t, "attempts")
	for name, lost := range map[string]bool{"lost": true, "not lost": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			log := []*cloudeventsv1.CloudEvent{
				added(t, 1, "p1"),
				move(t, 2, "planning", "implementing", "result", "implement"),
				event(t, 3, &eventsv1alpha1.TransitionFired{
					Plan: "p1", FromState: "implementing", ToState: "implementing", Trigger: projections.InDoubt, Gate: "implement", LostRun: lost,
				}),
			}
			want := map[string]int64{"in-doubt": 1, "implement": 2}
			if lost {
				want = map[string]int64{"in-doubt": 0, "implement": 1}
			}
			for gate, n := range want {
				got := project(t, p, projections.Keys{Plan: "p1", Gate: gate}, log)
				if wantFact := (&factsv1alpha1.Attempts{Plan: "p1", Gate: gate, Value: n}); !proto.Equal(got, wantFact) {
					t.Errorf("attempts of %s = %v, want %v", gate, got, wantFact)
				}
			}
		})
	}
}

// While an agent run that a stop of Form 31 cut off has not run again, its own entry
// into the state counts no attempt, so that the last attempt of a gate, or of the
// runs again with no gate, runs again too (decision 0761).
//
// Verifies: SVC-008
// Verifies: SVC-009
func TestTheAttemptOfALostRunIsNotUsed(t *testing.T) {
	t.Parallel()
	p := byFact(t, "attempts")
	for name, tc := range map[string]struct {
		after []proto.Message
		want  map[string]int64
	}{
		"cut off":                          {[]proto.Message{&eventsv1alpha1.LeaseExpired{Lease: "inv-1", Number: 1, ProcessEnded: true}}, map[string]int64{"in-doubt": 1, "implement": 2}},
		"running":                          {nil, map[string]int64{"in-doubt": 2, "implement": 3}},
		"its lease ended with f31 running": {[]proto.Message{&eventsv1alpha1.LeaseExpired{Lease: "inv-1", Number: 1}}, map[string]int64{"in-doubt": 2, "implement": 3}},
		"run again": {[]proto.Message{
			&eventsv1alpha1.LeaseExpired{Lease: "inv-1", Number: 1, ProcessEnded: true},
			&eventsv1alpha1.TransitionFired{Plan: "p1", FromState: "implementing", ToState: "implementing", Trigger: projections.InDoubt, Gate: "implement", LostRun: true},
		}, map[string]int64{"in-doubt": 2, "implement": 3}},
		"never entered": {[]proto.Message{&eventsv1alpha1.LeaseExpired{Lease: "inv-1", Number: 1, ProcessEnded: true}}, map[string]int64{"audit": 0}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			again := func(seq int) *cloudeventsv1.CloudEvent {
				return event(t, seq, &eventsv1alpha1.TransitionFired{
					Plan: "p1", FromState: "implementing", ToState: "implementing", Trigger: projections.Failed, Gate: "implement",
				})
			}
			log := []*cloudeventsv1.CloudEvent{
				added(t, 1, "p1"), move(t, 2, "planning", "implementing", "result", "implement"), again(3), again(4),
				requested(t, 5, "p1", "inv-1", ""), event(t, 6, &eventsv1alpha1.LeaseGranted{Lease: "inv-1", Number: 1}),
			}
			for _, m := range tc.after {
				log = append(log, event(t, len(log)+1, m))
			}
			for gate, n := range tc.want {
				got := project(t, p, projections.Keys{Plan: "p1", Gate: gate}, log)
				if want := (&factsv1alpha1.Attempts{Plan: "p1", Gate: gate, Value: n}); !proto.Equal(got, want) {
					t.Errorf("attempts of %s = %v, want %v", gate, got, want)
				}
			}
		})
	}
}

// Decision 0456: a judge's run whose verdict did not count reported what it
// used, so it is charged that, not its whole budget.
func TestUsageOfAVerdictThatDidNotCountIsWhatItReported(t *testing.T) {
	t.Parallel()
	p := byFact(t, "usage")
	data, err := events.InvocationRequested("plan-a", &runnerv1alpha1.Invocation{
		Invocation: "inv-1", IdempotencyKey: "inv-1", Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN, Name: "agent", Version: "1"},
		Input:         &harnessv1alpha1.Input{Repo: "r", Tree: "tree-1"},
		OutputMessage: planReviewMessage, ModelRole: "plan-reviewer",
		Budget: &harnessv1alpha1.Usage{Tokens: 500, CostMicrodollars: 600, Seconds: 700},
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := protojson.Marshal(review(workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, nil))
	if err != nil {
		t.Fatal(err)
	}
	used := &eventsv1alpha1.InvocationResult_Usage{Tokens: 10, CostMicrodollars: 20, Seconds: 30}
	for name, ec := range map[string]*eventsv1alpha1.InvocationResult_EvidenceCheck{
		"an evidence check with a problem": {Quotes: 1, Problems: []string{"a misquote"}},
		"no evidence check":                nil,
	} {
		log := []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), event(t, 2, data),
			event(t, 3, &eventsv1alpha1.LeaseGranted{Lease: "inv-1", Number: 1}),
			event(t, 4, &eventsv1alpha1.InvocationResult{Invocation: "inv-1", Output: string(raw), Usage: used, EvidenceCheck: ec}),
			event(t, 5, &eventsv1alpha1.LeaseReleased{Lease: "inv-1", Number: 1}),
		}
		want := &factsv1alpha1.Usage{Invocation: "inv-1", Plan: "plan-a", Value: &factsv1alpha1.Usage_Totals{Tokens: 10, CostMicrodollars: 20, Seconds: 30}}
		if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: "inv-1"}, log); !proto.Equal(got, want) {
			t.Errorf("usage of a judge's result with %s = %v, want what it reported %v (decision 0456)", name, got, want)
		}
	}
}

func TestQuestionsOpenCountsTheQuestionsOfThePlanningOutput(t *testing.T) {
	t.Parallel()
	p := byFact(t, "questions.open")
	two := &workflowv1alpha1.PlanningOutput{Plan: "p", Questions: []*workflowv1alpha1.PlanningOutput_Question{
		{Id: "q1", Text: "a?", AgentAnswer: "a"}, {Id: "q2", Text: "b?", AgentAnswer: "b"},
	}}
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		added(t, 2, "plan-b"),
		requested(t, 3, "plan-a", "inv-1", planning),
		requested(t, 4, "plan-b", "inv-2", planning),
		requested(t, 5, "plan-a", "inv-3", planning),
		requested(t, 6, "plan-a", "inv-4", "form31.workflow.v1alpha1.SecondOpinion"),
		requested(t, 7, "plan-a", "inv-5", planning),
		result(t, 8, "inv-1", nil, two),
		result(t, 9, "inv-2", nil, two),
		result(t, 10, "inv-4", nil, &workflowv1alpha1.SecondOpinion{}),
		result(t, 11, "inv-5", nil, &workflowv1alpha1.PlanningOutput{Plan: "p"}),
	}
	want := &factsv1alpha1.QuestionsOpen{Plan: "plan-a", Invocation: "inv-1", Value: 2}
	if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: "inv-1"}, log); !proto.Equal(got, want) {
		t.Fatalf("questions.open = %v, want %v", got, want)
	}
	for name, keys := range map[string]projections.Keys{
		"no invocation named":                     {Plan: "plan-a"},
		"an invocation that has no result yet":    {Plan: "plan-a", Invocation: "inv-3"},
		"an invocation with another output":       {Plan: "plan-a", Invocation: "inv-4"},
		"a planning output with no open question": {Plan: "plan-a", Invocation: "inv-5"},
	} {
		zero := &factsv1alpha1.QuestionsOpen{Plan: "plan-a", Invocation: keys.Invocation}
		if got := project(t, p, keys, log); !proto.Equal(got, zero) {
			t.Errorf("questions.open with %s = %v, want 0 (decision 0174)", name, got)
		}
	}
	for name, keys := range map[string]projections.Keys{
		"another plan's invocation":          {Plan: "plan-a", Invocation: "inv-2"},
		"an invocation that was never asked": {Plan: "plan-a", Invocation: "inv-9"},
		"a plan that was never added":        {Plan: "plan-c"},
	} {
		if got := project(t, p, keys, log); got != nil {
			t.Errorf("questions.open of %s = %v, want no fact", name, got)
		}
	}
}

// restatedLog is the log of a plan whose planning run inv-1 asked two
// questions, which the second opinion inv-2 answered and the compare run inv-3
// found to agree, and whose next planning run inv-4 asked them again, one with
// other white space and one under another id, beside a new question that reuses
// the id q2. The second opinion inv-5 answers the new question, and the compare
// run inv-6 finds it to agree.
func restatedLog(t *testing.T) []*cloudeventsv1.CloudEvent {
	t.Helper()
	q := func(id, text string) *workflowv1alpha1.PlanningOutput_Question {
		return &workflowv1alpha1.PlanningOutput_Question{Id: id, Text: text, AgentAnswer: "a"}
	}
	answer := func(id string) *workflowv1alpha1.SecondOpinion_Answer {
		return &workflowv1alpha1.SecondOpinion_Answer{QuestionId: id, Answer: "b", Evidence: proof()}
	}
	first := &workflowv1alpha1.PlanningOutput{Plan: "p", Questions: []*workflowv1alpha1.PlanningOutput_Question{q("q1", "Which file?"), q("q2", "Which name?")}}
	again := &workflowv1alpha1.PlanningOutput{Plan: "p", Questions: []*workflowv1alpha1.PlanningOutput_Question{
		q("q1", "Which  file?\n"), q("q3", "Which name?"), q("q2", "Which port?"),
	}}
	return []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		requested(t, 2, "plan-a", "inv-1", planning), result(t, 3, "inv-1", nil, first),
		secondOpinionRequested(t, 4, "inv-2"), result(t, 5, "inv-2", nil, &workflowv1alpha1.SecondOpinion{Answers: []*workflowv1alpha1.SecondOpinion_Answer{answer("q1"), answer("q2")}}),
		compareRequested(t, 6, "plan-a", "inv-3"), result(t, 7, "inv-3", nil, compared(map[string]bool{"q1": true, "q2": true})),
		requested(t, 8, "plan-a", "inv-4", planning), result(t, 9, "inv-4", nil, again),
		secondOpinionRequested(t, 10, "inv-5"), result(t, 11, "inv-5", nil, &workflowv1alpha1.SecondOpinion{Answers: []*workflowv1alpha1.SecondOpinion_Answer{answer("q2")}}),
		compareRequested(t, 12, "plan-a", "inv-6"), result(t, 13, "inv-6", nil, compared(map[string]bool{"q2": true})),
	}
}

// TestQuestionsOpenLeavesOutQuestionsAlreadyAsked: a planning output's question
// whose text a second opinion already answered for an earlier planning output of
// the plan is not open, so that a restated question does not start another
// round; a question with new text is (decision 0601).
func TestQuestionsOpenLeavesOutQuestionsAlreadyAsked(t *testing.T) {
	t.Parallel()
	p := byFact(t, "questions.open")
	log := restatedLog(t)
	for _, tt := range []struct {
		invocation string
		want       int64
	}{{"inv-1", 2}, {"inv-4", 1}} {
		want := &factsv1alpha1.QuestionsOpen{Plan: "plan-a", Invocation: tt.invocation, Value: tt.want}
		if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: tt.invocation}, log); !proto.Equal(got, want) {
			t.Errorf("questions.open of %s = %v, want %v", tt.invocation, got, want)
		}
	}
}

// TestQuestionsOpenKeepsQuestionsNoSecondOpinionAnswered: a planning output's
// questions stay open when no second opinion gave a verdict on them before: when
// none ran between the two planning runs, as after a person refused a command,
// and when the one that ran asked for an exception, whose output the kernel
// does not keep either (decision 0601, requirement EXC-004).
func TestQuestionsOpenKeepsQuestionsNoSecondOpinionAnswered(t *testing.T) {
	t.Parallel()
	p := byFact(t, "questions.open")
	log := restatedLog(t)
	excepted := &workflowv1alpha1.SecondOpinion{
		Answers:          []*workflowv1alpha1.SecondOpinion_Answer{{QuestionId: "q1", Answer: "b", Evidence: proof()}},
		ExceptionRequest: &harnessv1alpha1.ExceptionRequest{Reason: "r"},
	}
	for name, l := range map[string][]*cloudeventsv1.CloudEvent{
		"no second opinion between":                    append(slices.Clone(log[:3]), log[7:9]...),
		"a second opinion that asked for an exception": slices.Concat(log[:4], []*cloudeventsv1.CloudEvent{result(t, 5, "inv-2", nil, excepted)}, log[7:9]),
	} {
		want := &factsv1alpha1.QuestionsOpen{Plan: "plan-a", Invocation: "inv-4", Value: 3}
		if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: "inv-4"}, l); !proto.Equal(got, want) {
			t.Errorf("questions.open with %s = %v, want %v", name, got, want)
		}
	}
}

// TestAmbiguityOpinionsCountOnlyTheNewQuestions: after a planning output that
// restates answered questions, the ambiguity gate counts only its new question,
// so that a second opinion that answers only that one agrees (decision 0601).
func TestAmbiguityOpinionsCountOnlyTheNewQuestions(t *testing.T) {
	t.Parallel()
	p := byFact(t, "ambiguity.opinions")
	want := &factsv1alpha1.AmbiguityOpinions{Plan: "plan-a", Invocation: "inv-6", Value: &factsv1alpha1.AmbiguityOpinions_Opinions{
		Questions: 1, Disagreed: []string{}, Models: []string{"second-opinion", "comparer"},
	}}
	if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: "inv-6"}, restatedLog(t)); !proto.Equal(got, want) {
		t.Errorf("ambiguity.opinions = %v, want %v", got, want)
	}
}

func TestQuestionsOpenOfAnOutputThatDoesNotParseIsAnError(t *testing.T) {
	t.Parallel()
	p := byFact(t, "questions.open")
	bad := event(t, 3, &eventsv1alpha1.InvocationResult{Invocation: "inv-1", Output: "{not json"})
	log := []*cloudeventsv1.CloudEvent{added(t, 1, "plan-a"), requested(t, 2, "plan-a", "inv-1", planning), bad}
	if got, err := p.Project(projections.Keys{Plan: "plan-a", Invocation: "inv-1"}, log); err == nil {
		t.Fatalf("questions.open of an output that does not parse = %v, want an error", got)
	}
}

// grantRequest returns the grant.requested event numbered n, of plan for
// invocation, that lists commands commands.
func grantRequest(t *testing.T, n int, plan, invocation string, commands int) *cloudeventsv1.CloudEvent {
	t.Helper()
	req := &eventsv1alpha1.GrantRequested{Plan: plan, Invocation: invocation}
	for i := range commands {
		req.Commands = append(req.Commands, &eventsv1alpha1.GrantRequested_Command{Command: fmt.Sprintf("make c%d", i), Reason: "r", Task: "1.1"})
	}
	return event(t, n, req)
}

// Verifies: PGR-004
func TestGrantPendingIsTheCountOfTheCommandsOfTheRequestNothingAnswers(t *testing.T) {
	t.Parallel()
	p := byFact(t, "grant.pending")
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		added(t, 2, "plan-b"),
		requested(t, 3, "plan-a", "inv-1", planning),
		requested(t, 4, "plan-a", "inv-2", planning),
		requested(t, 5, "plan-a", "inv-3", planning),
		requested(t, 6, "plan-a", "inv-4", planning),
		grantRequest(t, 7, "plan-a", "inv-1", 2),
		grantRequest(t, 8, "plan-a", "inv-2", 1),
		grantRequest(t, 9, "plan-a", "inv-3", 3),
		event(t, 10, &eventsv1alpha1.GrantAllowed{Plan: "plan-a", Request: "e8", Person: "someone"}),
		event(t, 11, &eventsv1alpha1.GrantRefused{Plan: "plan-a", Request: "e9", Person: "someone", Reason: "no"}),
	}
	for name, tt := range map[string]struct {
		keys projections.Keys
		want int64
	}{
		"a request nothing answers":           {projections.Keys{Plan: "plan-a", Invocation: "inv-1"}, 2},
		"a request that a yes answers":        {projections.Keys{Plan: "plan-a", Invocation: "inv-2"}, 0},
		"a request that a no answers":         {projections.Keys{Plan: "plan-a", Invocation: "inv-3"}, 0},
		"an invocation with no request":       {projections.Keys{Plan: "plan-a", Invocation: "inv-4"}, 0},
		"no invocation named":                 {projections.Keys{Plan: "plan-a"}, 0},
		"a plan with no request at all":       {projections.Keys{Plan: "plan-b", Invocation: "inv-1"}, 0},
		"a plan with no invocation named too": {projections.Keys{Plan: "plan-b"}, 0},
	} {
		want := &factsv1alpha1.GrantPending{Plan: tt.keys.Plan, Invocation: tt.keys.Invocation, Value: tt.want}
		if got := project(t, p, tt.keys, log); !proto.Equal(got, want) {
			t.Errorf("grant.pending with %s = %v, want %v", name, got, want)
		}
	}
	if got := project(t, p, projections.Keys{Plan: "plan-c", Invocation: "inv-1"}, log); got != nil {
		t.Errorf("grant.pending of a plan that was never added = %v, want no fact", got)
	}
}

// Verifies: PGR-004
func TestAnAnswerOfAnotherPlanDoesNotAnswerARequest(t *testing.T) {
	t.Parallel()
	p := byFact(t, "grant.pending")
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		added(t, 2, "plan-b"),
		grantRequest(t, 3, "plan-a", "inv-1", 1),
		event(t, 4, &eventsv1alpha1.GrantAllowed{Plan: "plan-b", Request: "e3", Person: "someone"}),
	}
	want := &factsv1alpha1.GrantPending{Plan: "plan-a", Invocation: "inv-1", Value: 1}
	if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: "inv-1"}, log); !proto.Equal(got, want) {
		t.Errorf("grant.pending = %v, want %v", got, want)
	}
}

// specCheck is the output message of the spec check.
const specCheck = "form31.workflow.v1alpha1.SpecCheckOutput"

// specOutput returns a spec check's output whose spec.valid is value for
// tree-1.
func specOutput(value bool) *workflowv1alpha1.SpecCheckOutput {
	return &workflowv1alpha1.SpecCheckOutput{
		SpecValid:       &factsv1alpha1.SpecValid{Tree: "tree-1", SpecAdapterVersion: "adapter-openspec v1, openspec 2.2.0", Value: value},
		ChangeNarrative: "A narrative.",
	}
}

// TestSpecValidIsTheSpecCheckOutputOfTheNamedInvocation: spec.valid is the
// spec_valid of the spec check output of the named invocation of the plan,
// for the head tree (decisions 0272, 0277 and 0300). A fact that cannot be
// read is missing, so the spec gate denies (decision 0143, openspec
// PEX-059).
func TestSpecValidIsTheSpecCheckOutputOfTheNamedInvocation(t *testing.T) {
	t.Parallel()
	p := byFact(t, "spec.valid")
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		added(t, 2, "plan-b"),
		requested(t, 3, "plan-a", "inv-1", specCheck),
		requested(t, 4, "plan-a", "inv-2", specCheck),
		requested(t, 5, "plan-b", "inv-3", specCheck),
		requested(t, 6, "plan-a", "inv-4", specCheck),
		requested(t, 7, "plan-a", "inv-5", planning),
		requested(t, 8, "plan-a", "inv-6", specCheck),
		requested(t, 9, "plan-a", "inv-7", specCheck),
		requested(t, 10, "plan-a", "inv-8", specCheck),
		result(t, 11, "inv-1", nil, specOutput(true)),
		result(t, 12, "inv-2", nil, specOutput(false)),
		result(t, 13, "inv-3", nil, specOutput(true)),
		result(t, 14, "inv-5", nil, &workflowv1alpha1.PlanningOutput{Plan: "p"}),
		result(t, 15, "inv-6", nil, &workflowv1alpha1.SpecCheckOutput{ChangeNarrative: "No fact."}),
		event(t, 16, &eventsv1alpha1.InvocationResult{Invocation: "inv-7", Output: "{not json"}),
		result(t, 17, "inv-8", nil, nil),
	}
	for inv, want := range map[string]bool{"inv-1": true, "inv-2": false} {
		got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: inv, HeadTree: "tree-1"}, log)
		if wantFact := specOutput(want).GetSpecValid(); !proto.Equal(got, wantFact) {
			t.Errorf("spec.valid of %s = %v, want %v", inv, got, wantFact)
		}
	}
	for name, keys := range map[string]projections.Keys{
		"no invocation named":                {Plan: "plan-a", HeadTree: "tree-1"},
		"no head tree":                       {Plan: "plan-a", Invocation: "inv-1"},
		"another tree":                       {Plan: "plan-a", Invocation: "inv-1", HeadTree: "tree-2"},
		"another plan's invocation":          {Plan: "plan-a", Invocation: "inv-3", HeadTree: "tree-1"},
		"an invocation with no result yet":   {Plan: "plan-a", Invocation: "inv-4", HeadTree: "tree-1"},
		"an invocation with another output":  {Plan: "plan-a", Invocation: "inv-5", HeadTree: "tree-1"},
		"an output with no spec.valid":       {Plan: "plan-a", Invocation: "inv-6", HeadTree: "tree-1"},
		"an output that does not parse":      {Plan: "plan-a", Invocation: "inv-7", HeadTree: "tree-1"},
		"a result with no output":            {Plan: "plan-a", Invocation: "inv-8", HeadTree: "tree-1"},
		"an invocation that was never asked": {Plan: "plan-a", Invocation: "inv-9", HeadTree: "tree-1"},
		"a plan that was never added":        {Plan: "plan-c", Invocation: "inv-1", HeadTree: "tree-1"},
	} {
		if got, _ := p.Project(keys, log); got != nil {
			t.Errorf("spec.valid with %s = %v, want no fact", name, got)
		}
	}
}

// narrativesCheck is the output message of the door check.
const narrativesCheck = "form31.workflow.v1alpha1.NarrativesCheckOutput"

// narrativesOutput returns a door check's output whose narratives.valid is
// value for tree-1.
func narrativesOutput(value bool) *workflowv1alpha1.NarrativesCheckOutput {
	return &workflowv1alpha1.NarrativesCheckOutput{
		NarrativesValid: &factsv1alpha1.NarrativesValid{Tree: "tree-1", SpecAdapterVersion: "adapter-openspec v1", Value: value},
		ChangeNarrative: "A narrative.",
	}
}

// TestNarrativesValidIsTheNarrativesCheckOutputOfTheNamedInvocation:
// narratives.valid is the narratives_valid of the narratives check output of
// the named invocation of the plan, for the head tree, as spec.valid is the
// spec check's (decisions 0318, 0327 and 0300).
func TestNarrativesValidIsTheNarrativesCheckOutputOfTheNamedInvocation(t *testing.T) {
	t.Parallel()
	p := byFact(t, "narratives.valid")
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		added(t, 2, "plan-b"),
		requested(t, 3, "plan-a", "inv-1", narrativesCheck),
		requested(t, 4, "plan-a", "inv-2", narrativesCheck),
		requested(t, 5, "plan-b", "inv-3", narrativesCheck),
		requested(t, 6, "plan-a", "inv-4", narrativesCheck),
		requested(t, 7, "plan-a", "inv-5", specCheck),
		requested(t, 8, "plan-a", "inv-6", narrativesCheck),
		result(t, 9, "inv-1", nil, narrativesOutput(true)),
		result(t, 10, "inv-2", nil, narrativesOutput(false)),
		result(t, 11, "inv-3", nil, narrativesOutput(true)),
		result(t, 12, "inv-5", nil, specOutput(true)),
		result(t, 13, "inv-6", nil, &workflowv1alpha1.NarrativesCheckOutput{ChangeNarrative: "No fact."}),
	}
	for inv, want := range map[string]bool{"inv-1": true, "inv-2": false} {
		got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: inv, HeadTree: "tree-1"}, log)
		if wantFact := narrativesOutput(want).GetNarrativesValid(); !proto.Equal(got, wantFact) {
			t.Errorf("narratives.valid of %s = %v, want %v", inv, got, wantFact)
		}
	}
	for name, keys := range map[string]projections.Keys{
		"no invocation named":                {Plan: "plan-a", HeadTree: "tree-1"},
		"no head tree":                       {Plan: "plan-a", Invocation: "inv-1"},
		"another tree":                       {Plan: "plan-a", Invocation: "inv-1", HeadTree: "tree-2"},
		"another plan's invocation":          {Plan: "plan-a", Invocation: "inv-3", HeadTree: "tree-1"},
		"an invocation with no result yet":   {Plan: "plan-a", Invocation: "inv-4", HeadTree: "tree-1"},
		"a spec check's output":              {Plan: "plan-a", Invocation: "inv-5", HeadTree: "tree-1"},
		"an output with no narratives.valid": {Plan: "plan-a", Invocation: "inv-6", HeadTree: "tree-1"},
		"an invocation that was never asked": {Plan: "plan-a", Invocation: "inv-9", HeadTree: "tree-1"},
	} {
		if got, _ := p.Project(keys, log); got != nil {
			t.Errorf("narratives.valid with %s = %v, want no fact", name, got)
		}
	}
}

// planReviewMessage is the output message of plan review.
const planReviewMessage = "form31.workflow.v1alpha1.PlanReviewOutput"

// reviewRequested returns an invocation.requested event of invocation for
// plan, as requested does, for the model role plan-reviewer, on the input
// tree tree-1.
func reviewRequested(t *testing.T, n int, plan, invocation, output string) *cloudeventsv1.CloudEvent {
	t.Helper()
	return judgeRequested(t, n, plan, invocation, output, "plan-reviewer", "tree-1")
}

// judgeRequested returns an invocation.requested event of invocation for plan
// in the gate role, whose document names the output message output, the model
// role role and the input tree tree.
func judgeRequested(t *testing.T, n int, plan, invocation, output, role, tree string) *cloudeventsv1.CloudEvent {
	t.Helper()
	data, err := events.InvocationRequested(plan, &runnerv1alpha1.Invocation{
		Invocation: invocation, IdempotencyKey: "key-" + invocation, Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN, Name: "agent", Version: "1"},
		Input:         &harnessv1alpha1.Input{Repo: "r", Tree: tree},
		OutputMessage: output, ModelRole: role,
	})
	if err != nil {
		t.Fatal(err)
	}
	return event(t, n, data)
}

// proof is the evidence of a point, an agreement or an answer: a quote.
func proof() []*harnessv1alpha1.Evidence {
	return []*harnessv1alpha1.Evidence{{Quote: &harnessv1alpha1.Evidence_Quote{Path: "main.go", FirstLine: 1, LastLine: 1, Text: "package main"}}}
}

// proved returns a list of one point with the outcome and a quote as its
// evidence.
func proved(outcome harnessv1alpha1.Point_Outcome) []*harnessv1alpha1.Point {
	return []*harnessv1alpha1.Point{{Point: "A point.", Outcome: outcome, Evidence: proof()}}
}

// passed is a list of one passing point with its evidence.
func passed() []*harnessv1alpha1.Point { return proved(harnessv1alpha1.Point_OUTCOME_PASS) }

// review returns a plan review output with the verdict, a passing point and
// the agreements of the changes by id, in order.
func review(verdict workflowv1alpha1.PlanReviewOutput_Verdict, agreed map[string]bool, ids ...string) *workflowv1alpha1.PlanReviewOutput {
	out := &workflowv1alpha1.PlanReviewOutput{Verdict: verdict, Points: passed()}
	for _, id := range ids {
		out.Agreements = append(out.Agreements, &workflowv1alpha1.PlanReviewOutput_Agreement{ChangeId: id, Agrees: agreed[id], Evidence: proof()})
	}
	return out
}

// TestPlanReviewCountsTheVerdictOfTheNamedInvocation: plan.review is the
// verdict of the plan review output of the named invocation of the plan, for
// the head tree (decision 0333): a pass is one passing verdict, a fail one
// failing verdict, and an unspecified verdict counts as neither.
func TestPlanReviewCountsTheVerdictOfTheNamedInvocation(t *testing.T) {
	t.Parallel()
	p := byFact(t, "plan.review")
	// Each review is in a round of its own: the plan entered plan review
	// before each (the log's order is the slice's).
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		added(t, 2, "plan-b"),
		fired(t, 101, "plan-a", "planReview"),
		reviewRequested(t, 3, "plan-a", "inv-1", planReviewMessage),
		fired(t, 102, "plan-a", "planReview"),
		reviewRequested(t, 4, "plan-a", "inv-2", planReviewMessage),
		fired(t, 103, "plan-a", "planReview"),
		reviewRequested(t, 5, "plan-a", "inv-3", planReviewMessage),
		reviewRequested(t, 6, "plan-b", "inv-4", planReviewMessage),
		fired(t, 104, "plan-a", "planReview"),
		reviewRequested(t, 7, "plan-a", "inv-5", planReviewMessage),
		fired(t, 105, "plan-a", "planReview"),
		requested(t, 8, "plan-a", "inv-6", planning),
		result(t, 9, "inv-1", nil, review(workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, nil)),
		result(t, 10, "inv-2", nil, review(workflowv1alpha1.PlanReviewOutput_VERDICT_FAIL, nil)),
		result(t, 11, "inv-3", nil, review(workflowv1alpha1.PlanReviewOutput_VERDICT_UNSPECIFIED, nil)),
		result(t, 12, "inv-4", nil, review(workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, nil)),
		result(t, 14, "inv-6", nil, &workflowv1alpha1.PlanningOutput{Plan: "p"}),
	}
	for inv, want := range map[string]*factsv1alpha1.PlanReview_Counts{
		"inv-1": {Pass: 1, Models: []string{"plan-reviewer"}},
		"inv-2": {Fail: 1, Models: []string{"plan-reviewer"}},
		"inv-3": {Models: []string{"plan-reviewer"}},
	} {
		wantFact := &factsv1alpha1.PlanReview{Plan: "plan-a", Tree: "tree-1", Value: want}
		if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: inv, HeadTree: "tree-1"}, log); !proto.Equal(got, wantFact) {
			t.Errorf("plan.review of %s = %v, want %v", inv, got, wantFact)
		}
	}
	for name, keys := range map[string]projections.Keys{
		"no invocation named":                {Plan: "plan-a", HeadTree: "tree-1"},
		"no head tree":                       {Plan: "plan-a", Invocation: "inv-1"},
		"another plan's invocation":          {Plan: "plan-a", Invocation: "inv-4", HeadTree: "tree-1"},
		"an invocation with no result yet":   {Plan: "plan-a", Invocation: "inv-5", HeadTree: "tree-1"},
		"an invocation with another output":  {Plan: "plan-a", Invocation: "inv-6", HeadTree: "tree-1"},
		"an invocation that was never asked": {Plan: "plan-a", Invocation: "inv-9", HeadTree: "tree-1"},
		"a plan that was never added":        {Plan: "plan-c", Invocation: "inv-1", HeadTree: "tree-1"},
	} {
		if got, _ := p.Project(keys, log); got != nil {
			t.Errorf("plan.review with %s = %v, want no fact", name, got)
		}
	}
}

// TestPlanChangesAreTheChangesPlanReviewDidNotAgreeWith: plan.changes lists
// the ids of the changes of the plan's last planning output before the plan
// review that it gave no agreement with agrees true, and the recorded
// decisions the changes are to (decisions 0326 and 0333).
func TestPlanChangesAreTheChangesPlanReviewDidNotAgreeWith(t *testing.T) {
	t.Parallel()
	p := byFact(t, "plan.changes")
	change := func(id, decision string) *workflowv1alpha1.PlanningOutput_Change {
		return &workflowv1alpha1.PlanningOutput_Change{Id: id, Part: workflowv1alpha1.PlanningOutput_Change_PART_BACKGROUND, Change: "c", Reason: "r", Decision: decision}
	}
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		requested(t, 2, "plan-a", "inv-1", planning),
		result(t, 3, "inv-1", nil, &workflowv1alpha1.PlanningOutput{Changes: []*workflowv1alpha1.PlanningOutput_Change{change("old", "0100")}}),
		requested(t, 4, "plan-a", "inv-2", planning),
		result(t, 5, "inv-2", nil, &workflowv1alpha1.PlanningOutput{Changes: []*workflowv1alpha1.PlanningOutput_Change{
			change("c1", ""), change("c2", ""), change("c3", "0277"), change("c4", " 0277 "), change("c5", "0101"),
		}}),
		reviewRequested(t, 6, "plan-a", "inv-3", planReviewMessage),
		result(t, 7, "inv-3", nil, review(workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, map[string]bool{"c1": true, "c3": true, "c4": false}, "c1", "c3", "c4")),
		requested(t, 8, "plan-a", "inv-4", planning),
		result(t, 9, "inv-4", nil, &workflowv1alpha1.PlanningOutput{}),
		fired(t, 106, "plan-a", "planReview"),
		reviewRequested(t, 10, "plan-a", "inv-5", planReviewMessage),
		result(t, 11, "inv-5", nil, review(workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, nil)),
		fired(t, 107, "plan-a", "planReview"),
		reviewRequested(t, 12, "plan-a", "inv-6", planReviewMessage),
		reviewRequested(t, 13, "plan-a", "inv-7", specCheck),
	}
	log = append(log, result(t, 14, "inv-7", nil, specOutput(true)))
	// The first review answered the second planning output's changes: c1 and
	// c3 agreed, c4 not, and c2 and c5 were not answered. The second review
	// came after a planning output with none.
	want := map[string]*factsv1alpha1.PlanChanges_Changes{
		"inv-3": {Disagreed: []string{"c2", "c4", "c5"}, Decisions: []string{"0101", "0277"}, Models: []string{"plan-reviewer"}},
		"inv-5": {Disagreed: []string{}, Decisions: []string{}, Models: []string{"plan-reviewer"}},
	}
	for inv, value := range want {
		wantFact := &factsv1alpha1.PlanChanges{Plan: "plan-a", Invocation: inv, Value: value}
		if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: inv, HeadTree: "tree-1"}, log); !proto.Equal(got, wantFact) {
			t.Errorf("plan.changes of %s = %v, want %v", inv, got, wantFact)
		}
	}
	for name, keys := range map[string]projections.Keys{
		"no invocation named":                {Plan: "plan-a"},
		"an invocation with no result yet":   {Plan: "plan-a", Invocation: "inv-6"},
		"an invocation with another output":  {Plan: "plan-a", Invocation: "inv-7"},
		"an invocation that was never asked": {Plan: "plan-a", Invocation: "inv-9"},
		"a plan that was never added":        {Plan: "plan-c", Invocation: "inv-3"},
	} {
		if got, _ := p.Project(keys, log); got != nil {
			t.Errorf("plan.changes with %s = %v, want no fact", name, got)
		}
	}
}

// auditMessage is the output message of the conformance audit.
const auditMessage = "form31.events.v1alpha1.VerdictRecorded"

// auditRequested returns an invocation.requested event of invocation for
// plan, a conformance audit run on the input tree tree, for the model role
// auditor.
func auditRequested(t *testing.T, n int, plan, invocation, tree string) *cloudeventsv1.CloudEvent {
	t.Helper()
	return judgeRequested(t, n, plan, invocation, auditMessage, "auditor", tree)
}

// verdict returns an audit output with the verdict v. Its gate, tree, plan and
// model name another tree and model than the run's, to show that the control
// plane does not read them.
func verdict(v eventsv1alpha1.VerdictRecorded_Verdict) *eventsv1alpha1.VerdictRecorded {
	return &eventsv1alpha1.VerdictRecorded{Gate: "other", Tree: "tree-9", Plan: "plan-z", Model: "liar", Verdict: v, Points: passed()}
}

// auditCounts returns the conformance.audit fact of plan-a for tree-1 with the
// counts.
func auditCounts(pass, fail int64, models ...string) *factsv1alpha1.ConformanceAudit {
	return &factsv1alpha1.ConformanceAudit{Plan: "plan-a", Tree: "tree-1", Value: &factsv1alpha1.ConformanceAudit_Counts{Pass: pass, Fail: fail, Models: models}}
}

// auditKeys returns the keys of a decision about the conformance audit's state
// of plan-a, with the invocation inv as its last invocation.
func auditKeys(inv string) projections.Keys {
	return projections.Keys{Plan: "plan-a", Gate: "conformance", Invocation: inv, HeadTree: "tree-1"}
}

// Verifies: JDG-001
func TestConformanceAuditCountsTheVerdictsOfTheLastRound(t *testing.T) {
	t.Parallel()
	p := byFact(t, "conformance.audit")
	pass, fail := eventsv1alpha1.VerdictRecorded_VERDICT_PASS, eventsv1alpha1.VerdictRecorded_VERDICT_FAIL
	counts, keys := auditCounts, auditKeys
	t.Run("one passing audit", func(t *testing.T) {
		t.Parallel()
		log := []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), fired(t, 2, "plan-a", "conformance"),
			auditRequested(t, 3, "plan-a", "inv-1", "tree-1"), result(t, 4, "inv-1", nil, verdict(pass)),
		}
		if got := project(t, p, keys("inv-1"), log); !proto.Equal(got, counts(1, 0, "auditor")) {
			t.Errorf("conformance.audit = %v, want %v", got, counts(1, 0, "auditor"))
		}
	})
	t.Run("a failing audit", func(t *testing.T) {
		t.Parallel()
		log := []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), fired(t, 2, "plan-a", "conformance"),
			auditRequested(t, 3, "plan-a", "inv-1", "tree-1"), result(t, 4, "inv-1", nil, verdict(fail)),
		}
		if got := project(t, p, keys("inv-1"), log); !proto.Equal(got, counts(0, 1, "auditor")) {
			t.Errorf("conformance.audit = %v, want %v", got, counts(0, 1, "auditor"))
		}
	})
	t.Run("no verdict", func(t *testing.T) {
		t.Parallel()
		for name, out := range map[string]proto.Message{"an output with no verdict": verdict(0), "no output": nil} {
			log := []*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"), fired(t, 2, "plan-a", "conformance"),
				auditRequested(t, 3, "plan-a", "inv-1", "tree-1"), result(t, 4, "inv-1", nil, out),
			}
			if got := project(t, p, keys("inv-1"), log); !proto.Equal(got, counts(0, 0, "auditor")) {
				t.Errorf("conformance.audit with %s = %v, want %v", name, got, counts(0, 0, "auditor"))
			}
		}
	})
	t.Run("an earlier round does not count", func(t *testing.T) {
		t.Parallel()
		log := []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), fired(t, 2, "plan-a", "conformance"),
			auditRequested(t, 3, "plan-a", "inv-1", "tree-1"), result(t, 4, "inv-1", nil, verdict(fail)),
			fired(t, 5, "plan-a", ""),
			fired(t, 6, "plan-a", "conformance"),
			auditRequested(t, 7, "plan-a", "inv-2", "tree-1"), result(t, 8, "inv-2", nil, verdict(pass)),
		}
		if got := project(t, p, keys("inv-2"), log); !proto.Equal(got, counts(1, 0, "auditor")) {
			t.Errorf("conformance.audit = %v, want %v", got, counts(1, 0, "auditor"))
		}
	})
}

// Verifies: JDG-001
func TestConformanceAuditCountsARoundOfAudits(t *testing.T) {
	t.Parallel()
	p := byFact(t, "conformance.audit")
	pass, fail := eventsv1alpha1.VerdictRecorded_VERDICT_PASS, eventsv1alpha1.VerdictRecorded_VERDICT_FAIL
	counts, keys := auditCounts, auditKeys
	t.Run("a round of two audits counts both, and an audit of another tree no", func(t *testing.T) {
		t.Parallel()
		log := []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), fired(t, 2, "plan-a", "conformance"),
			auditRequested(t, 3, "plan-a", "inv-1", "tree-1"), result(t, 4, "inv-1", nil, verdict(pass)),
			auditRequested(t, 5, "plan-a", "inv-2", "tree-2"), result(t, 6, "inv-2", nil, verdict(fail)),
			auditRequested(t, 7, "plan-a", "inv-3", "tree-1"), result(t, 8, "inv-3", nil, verdict(pass)),
			auditRequested(t, 9, "plan-a", "inv-4", "tree-1"),
		}
		if got := project(t, p, keys("inv-3"), log); !proto.Equal(got, counts(2, 0, "auditor", "auditor")) {
			t.Errorf("conformance.audit = %v, want %v", got, counts(2, 0, "auditor", "auditor"))
		}
		// A run that has no result yet, and one requested after the named run,
		// are not counted.
		if got := project(t, p, keys("inv-1"), log); !proto.Equal(got, counts(1, 0, "auditor")) {
			t.Errorf("conformance.audit of the first run = %v, want %v", got, counts(1, 0, "auditor"))
		}
	})
	t.Run("another plan's transition does not start a round", func(t *testing.T) {
		t.Parallel()
		log := []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), added(t, 2, "plan-b"), fired(t, 3, "plan-a", "conformance"),
			auditRequested(t, 4, "plan-a", "inv-1", "tree-1"), result(t, 5, "inv-1", nil, verdict(pass)),
			fired(t, 6, "plan-b", "conformance"),
			auditRequested(t, 7, "plan-a", "inv-2", "tree-1"), result(t, 8, "inv-2", nil, verdict(pass)),
		}
		if got := project(t, p, keys("inv-2"), log); !proto.Equal(got, counts(2, 0, "auditor", "auditor")) {
			t.Errorf("conformance.audit = %v, want plan-a's two audits counted: %v", got, counts(2, 0, "auditor", "auditor"))
		}
	})
	t.Run("a result counts once", func(t *testing.T) {
		t.Parallel()
		log := []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), fired(t, 2, "plan-a", "conformance"),
			auditRequested(t, 3, "plan-a", "inv-1", "tree-1"),
			result(t, 4, "inv-1", nil, verdict(fail)), result(t, 5, "inv-1", nil, verdict(pass)),
		}
		if got := project(t, p, keys("inv-1"), log); !proto.Equal(got, counts(1, 0, "auditor")) {
			t.Errorf("conformance.audit = %v, want the last result counted once: %v", got, counts(1, 0, "auditor"))
		}
	})
	t.Run("a retry from another state", func(t *testing.T) {
		t.Parallel()
		log := []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), fired(t, 2, "plan-a", "conformance"),
			auditRequested(t, 3, "plan-a", "inv-1", "tree-1"), result(t, 4, "inv-1", nil, verdict(pass)),
			fired(t, 5, "plan-a", "mergeApproval"),
		}
		for _, gate := range []string{"mergeApproval", "in-doubt", ""} {
			k := keys("inv-1")
			k.Gate = gate
			if got := project(t, p, k, log); got != nil {
				t.Errorf("conformance.audit for the gate %q = %v, want no fact", gate, got)
			}
		}
	})
}

// Verifies: JDG-001
func TestConformanceAuditIsMissingWhenItCannotBeRead(t *testing.T) {
	t.Parallel()
	p := byFact(t, "conformance.audit")
	pass := eventsv1alpha1.VerdictRecorded_VERDICT_PASS
	t.Run("a fact that cannot be read is missing", func(t *testing.T) {
		t.Parallel()
		log := []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), added(t, 2, "plan-b"), fired(t, 3, "plan-a", "conformance"),
			auditRequested(t, 4, "plan-a", "inv-1", "tree-1"), result(t, 5, "inv-1", nil, verdict(pass)),
			auditRequested(t, 6, "plan-a", "inv-2", "tree-1"),
			auditRequested(t, 7, "plan-b", "inv-3", "tree-1"), result(t, 8, "inv-3", nil, verdict(pass)),
			reviewRequested(t, 9, "plan-a", "inv-4", planReviewMessage),
			result(t, 10, "inv-4", nil, review(workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, nil)),
		}
		for name, k := range map[string]projections.Keys{
			"no invocation named":                {Plan: "plan-a", Gate: "conformance", HeadTree: "tree-1"},
			"no head tree":                       {Plan: "plan-a", Gate: "conformance", Invocation: "inv-1"},
			"an invocation with no result yet":   {Plan: "plan-a", Gate: "conformance", Invocation: "inv-2", HeadTree: "tree-1"},
			"another plan's invocation":          {Plan: "plan-a", Gate: "conformance", Invocation: "inv-3", HeadTree: "tree-1"},
			"an invocation with another output":  {Plan: "plan-a", Gate: "conformance", Invocation: "inv-4", HeadTree: "tree-1"},
			"an invocation that was never asked": {Plan: "plan-a", Gate: "conformance", Invocation: "inv-9", HeadTree: "tree-1"},
			"a plan that was never added":        {Plan: "plan-c", Gate: "conformance", Invocation: "inv-1", HeadTree: "tree-1"},
		} {
			if got, _ := p.Project(k, log); got != nil {
				t.Errorf("conformance.audit with %s = %v, want no fact", name, got)
			}
		}
	})
}

// Verifies: JDG-009
func TestPlanReviewCountsItsRound(t *testing.T) {
	t.Parallel()
	p := byFact(t, "plan.review")
	pass := review(workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, nil)
	fail := review(workflowv1alpha1.PlanReviewOutput_VERDICT_FAIL, nil)
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		fired(t, 2, "plan-a", "planReview"),
		reviewRequested(t, 3, "plan-a", "inv-1", planReviewMessage), result(t, 4, "inv-1", nil, fail),
		fired(t, 5, "plan-a", "planReview"),
		reviewRequested(t, 6, "plan-a", "inv-2", planReviewMessage), result(t, 7, "inv-2", nil, pass),
		reviewRequested(t, 8, "plan-a", "inv-3", planReviewMessage), result(t, 9, "inv-3", nil, pass),
	}
	want := func(pass, fail int64, models ...string) *factsv1alpha1.PlanReview {
		return &factsv1alpha1.PlanReview{Plan: "plan-a", Tree: "tree-1", Value: &factsv1alpha1.PlanReview_Counts{Pass: pass, Fail: fail, Models: models}}
	}
	keys := func(inv string) projections.Keys {
		return projections.Keys{Plan: "plan-a", Invocation: inv, HeadTree: "tree-1"}
	}
	if got := project(t, p, keys("inv-3"), log); !proto.Equal(got, want(2, 0, "plan-reviewer", "plan-reviewer")) {
		t.Errorf("plan.review of a round of two passing reviews = %v, want %v", got, want(2, 0, "plan-reviewer", "plan-reviewer"))
	}
	if got := project(t, p, keys("inv-2"), log); !proto.Equal(got, want(1, 0, "plan-reviewer")) {
		t.Errorf("plan.review of the round's first review = %v, want %v", got, want(1, 0, "plan-reviewer"))
	}
	if got := project(t, p, keys("inv-1"), log); !proto.Equal(got, want(0, 1, "plan-reviewer")) {
		t.Errorf("plan.review of the earlier round = %v, want %v", got, want(0, 1, "plan-reviewer"))
	}
	// A review of another tree is not counted.
	other := append(slices.Clone(log[:7]), judgeRequested(t, 10, "plan-a", "inv-4", planReviewMessage, "plan-reviewer", "tree-2"), result(t, 11, "inv-4", nil, fail))
	if got := project(t, p, keys("inv-4"), other); !proto.Equal(got, want(1, 0, "plan-reviewer")) {
		t.Errorf("plan.review with a review of another tree = %v, want %v", got, want(1, 0, "plan-reviewer"))
	}
}

// Verifies: JDG-009
func TestPlanChangesAreDisagreedWhenAnyReviewOfTheRoundDoesNotAgree(t *testing.T) {
	t.Parallel()
	p := byFact(t, "plan.changes")
	change := func(id string) *workflowv1alpha1.PlanningOutput_Change {
		return &workflowv1alpha1.PlanningOutput_Change{Id: id, Part: workflowv1alpha1.PlanningOutput_Change_PART_BACKGROUND, Change: "c", Reason: "r"}
	}
	pass := workflowv1alpha1.PlanReviewOutput_VERDICT_PASS
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		requested(t, 2, "plan-a", "inv-1", planning),
		result(t, 3, "inv-1", nil, &workflowv1alpha1.PlanningOutput{Changes: []*workflowv1alpha1.PlanningOutput_Change{change("c1"), change("c2")}}),
		fired(t, 4, "plan-a", "planReview"),
		reviewRequested(t, 5, "plan-a", "inv-2", planReviewMessage),
		result(t, 6, "inv-2", nil, review(pass, map[string]bool{"c1": true, "c2": true}, "c1", "c2")),
		reviewRequested(t, 7, "plan-a", "inv-3", planReviewMessage),
		result(t, 8, "inv-3", nil, review(pass, map[string]bool{"c1": false, "c2": true}, "c1", "c2")),
	}
	want := &factsv1alpha1.PlanChanges{Plan: "plan-a", Invocation: "inv-3", Value: &factsv1alpha1.PlanChanges_Changes{
		Disagreed: []string{"c1"}, Decisions: []string{}, Models: []string{"plan-reviewer", "plan-reviewer"},
	}}
	if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: "inv-3", HeadTree: "tree-1"}, log); !proto.Equal(got, want) {
		t.Errorf("plan.changes = %v, want %v", got, want)
	}
	// The first review alone agrees with both.
	first := &factsv1alpha1.PlanChanges{Plan: "plan-a", Invocation: "inv-2", Value: &factsv1alpha1.PlanChanges_Changes{
		Disagreed: []string{}, Decisions: []string{}, Models: []string{"plan-reviewer"},
	}}
	if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: "inv-2", HeadTree: "tree-1"}, log); !proto.Equal(got, first) {
		t.Errorf("plan.changes of the first review = %v, want %v", got, first)
	}
}

// secondOpinionMessage is the output message of the second opinion.
const secondOpinionMessage = "form31.workflow.v1alpha1.SecondOpinion"

// secondOpinionRequested returns an invocation.requested event of invocation
// for plan-a, a second opinion run in the agent role for the model role
// second-opinion.
func secondOpinionRequested(t *testing.T, n int, invocation string) *cloudeventsv1.CloudEvent {
	t.Helper()
	data, err := events.InvocationRequested("plan-a", &runnerv1alpha1.Invocation{
		Invocation: invocation, IdempotencyKey: "key-" + invocation, Role: harnessv1alpha1.Role_ROLE_AGENT,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN, Name: "agent", Version: "1"},
		OutputMessage: secondOpinionMessage, ModelRole: "second-opinion",
	})
	if err != nil {
		t.Fatal(err)
	}
	return event(t, n, data)
}

// compareMessage is the output message of the compare run.
const compareMessage = "form31.workflow.v1alpha1.AnswerComparison"

// compareRequested returns an invocation.requested event of invocation for plan,
// a compare run in the gate role for the model role comparer.
func compareRequested(t *testing.T, n int, plan, invocation string) *cloudeventsv1.CloudEvent {
	t.Helper()
	data, err := events.InvocationRequested(plan, &runnerv1alpha1.Invocation{
		Invocation: invocation, IdempotencyKey: "key-" + invocation, Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN, Name: "agent", Version: "1"},
		OutputMessage: compareMessage, ModelRole: "comparer",
	})
	if err != nil {
		t.Fatal(err)
	}
	return event(t, n, data)
}

// compared returns a compare run's output with a comparison for each question
// of ids that agrees when agrees says so, with evidence.
func compared(agrees map[string]bool) *workflowv1alpha1.AnswerComparison {
	out := &workflowv1alpha1.AnswerComparison{}
	for _, id := range slices.Sorted(maps.Keys(agrees)) {
		out.Comparisons = append(out.Comparisons, &workflowv1alpha1.AnswerComparison_Comparison{
			QuestionId: id, Agree: agrees[id], Reason: "r", Evidence: proof(),
		})
	}
	return out
}

// ambiguityLog holds the helpers that build the logs of the tests of
// ambiguity.opinions: a planning output with its open questions, a second
// opinion and its answers, a plan's run through the compare run, and the fact
// it gives.
type ambiguityLog struct {
	questions func(ids ...string) *workflowv1alpha1.PlanningOutput
	answer    func(id string, agrees bool) *workflowv1alpha1.SecondOpinion_Answer
	opinion   func(answers ...*workflowv1alpha1.SecondOpinion_Answer) *workflowv1alpha1.SecondOpinion
	run       func(plan *workflowv1alpha1.PlanningOutput, second, compare proto.Message) []*cloudeventsv1.CloudEvent
	want      func(n int64, disagreed ...string) *factsv1alpha1.AmbiguityOpinions
}

func newAmbiguityLog(t *testing.T) ambiguityLog {
	t.Helper()
	questions := func(ids ...string) *workflowv1alpha1.PlanningOutput {
		out := &workflowv1alpha1.PlanningOutput{Plan: "p"}
		for _, id := range ids {
			out.Questions = append(out.Questions, &workflowv1alpha1.PlanningOutput_Question{Id: id, Text: id + "?", AgentAnswer: "a"})
		}
		return out
	}
	answer := func(id string, agrees bool) *workflowv1alpha1.SecondOpinion_Answer {
		return &workflowv1alpha1.SecondOpinion_Answer{QuestionId: id, Answer: "b", Agrees: agrees, Evidence: proof()}
	}
	opinion := func(answers ...*workflowv1alpha1.SecondOpinion_Answer) *workflowv1alpha1.SecondOpinion {
		return &workflowv1alpha1.SecondOpinion{Answers: answers}
	}
	run := func(plan *workflowv1alpha1.PlanningOutput, second, compare proto.Message) []*cloudeventsv1.CloudEvent {
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"),
			requested(t, 2, "plan-a", "inv-1", planning), result(t, 3, "inv-1", nil, plan),
			secondOpinionRequested(t, 4, "inv-2"), result(t, 5, "inv-2", nil, second),
			compareRequested(t, 6, "plan-a", "inv-3"), result(t, 7, "inv-3", nil, compare),
		}
	}
	want := func(n int64, disagreed ...string) *factsv1alpha1.AmbiguityOpinions {
		return &factsv1alpha1.AmbiguityOpinions{Plan: "plan-a", Invocation: "inv-3", Value: &factsv1alpha1.AmbiguityOpinions_Opinions{
			Questions: n, Disagreed: disagreed, Models: []string{"second-opinion", "comparer"},
		}}
	}
	return ambiguityLog{questions: questions, answer: answer, opinion: opinion, run: run, want: want}
}

// Verifies: JDG-005, BSO-001, BSO-005
func TestAmbiguityOpinionsAreWhatTheCompareRunCameTo(t *testing.T) {
	t.Parallel()
	p := byFact(t, "ambiguity.opinions")
	a := newAmbiguityLog(t)
	questions, answer, opinion, run, want := a.questions, a.answer, a.opinion, a.run, a.want
	gaming := append(passed(), proved(harnessv1alpha1.Point_OUTCOME_GAMING)...)
	keys := projections.Keys{Plan: "plan-a", Invocation: "inv-3"}
	for _, tt := range []struct {
		name string
		log  []*cloudeventsv1.CloudEvent
		want *factsv1alpha1.AmbiguityOpinions
	}{
		{
			"every answer agrees",
			run(questions("q1", "q2"), opinion(answer("q1", false), answer("q2", false)), compared(map[string]bool{"q1": true, "q2": true})),
			want(2),
		},
		{
			"one answer differs and one is missing",
			run(questions("q1", "q2", "q3"), opinion(answer("q1", true), answer("q2", true)), compared(map[string]bool{"q1": true, "q2": false, "q3": true})),
			want(3, "q2", "q3"),
		},
		{
			"a second opinion's agrees that the compare run contradicts",
			run(questions("q1"), opinion(answer("q1", true)), compared(map[string]bool{"q1": false})),
			want(1, "q1"),
		},
		{
			"a question the compare run left out",
			run(questions("q1", "q2"), opinion(answer("q1", true), answer("q2", true)), compared(map[string]bool{"q1": true})),
			want(2, "q2"),
		},
		{
			"an agreement with no evidence",
			run(questions("q1"), opinion(answer("q1", true)),
				&workflowv1alpha1.AnswerComparison{Comparisons: []*workflowv1alpha1.AnswerComparison_Comparison{{QuestionId: "q1", Agree: true}}}),
			want(1, "q1"),
		},
		{
			"a gaming point in the compare run's output",
			run(questions("q1", "q2"), opinion(answer("q1", true), answer("q2", true)),
				&workflowv1alpha1.AnswerComparison{Points: gaming, Comparisons: compared(map[string]bool{"q1": true, "q2": true}).Comparisons}),
			want(2, "q1", "q2"),
		},
		{
			"a gaming point in the second opinion",
			run(questions("q1", "q2"), &workflowv1alpha1.SecondOpinion{Points: gaming, Answers: opinion(answer("q1", true), answer("q2", true)).Answers},
				compared(map[string]bool{"q1": true, "q2": true})),
			want(2, "q1", "q2"),
		},
		{
			"the ids are sorted",
			run(questions("q2", "q1"), opinion(answer("q2", true)), compared(map[string]bool{"q2": false})),
			want(2, "q1", "q2"),
		},
		{
			"a comparison of an unknown question counts for none",
			run(questions("q1"), opinion(answer("q1", true)), compared(map[string]bool{"q9": true})),
			want(1, "q1"),
		},
		{
			"a comparison that differs beside one that agrees",
			run(questions("q1"), opinion(answer("q1", true)), &workflowv1alpha1.AnswerComparison{Comparisons: []*workflowv1alpha1.AnswerComparison_Comparison{
				{QuestionId: "q1", Agree: true, Evidence: proof()}, {QuestionId: "q1", Agree: false},
			}}),
			want(1, "q1"),
		},
		{"no question", run(questions(), opinion(), compared(nil)), want(0)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := project(t, p, keys, tt.log); !proto.Equal(got, tt.want) {
				t.Errorf("ambiguity.opinions = %v, want %v", got, tt.want)
			}
		})
	}
	t.Run("the planning output before the run is the one counted", func(t *testing.T) {
		t.Parallel()
		log := run(questions("q1", "q2"), opinion(answer("q1", true), answer("q2", true)), compared(map[string]bool{"q1": true, "q2": true}))
		log = append(log, requested(t, 8, "plan-a", "inv-4", planning), result(t, 9, "inv-4", nil, questions("q1", "q2", "q3", "q4")))
		if got := project(t, p, keys, log); !proto.Equal(got, want(2)) {
			t.Errorf("ambiguity.opinions = %v, want %v", got, want(2))
		}
	})
	t.Run("the last second opinion before the run is the one compared", func(t *testing.T) {
		t.Parallel()
		log := run(questions("q1"), opinion(answer("q1", true)), compared(map[string]bool{"q1": true}))
		log = slices.Insert(log, 5, secondOpinionRequested(t, 10, "inv-2b"), result(t, 11, "inv-2b", nil, opinion()))
		if got := project(t, p, keys, log); !proto.Equal(got, want(1, "q1")) {
			t.Errorf("ambiguity.opinions = %v, want %v", got, want(1, "q1"))
		}
	})
	t.Run("not a compare run", func(t *testing.T) {
		t.Parallel()
		log := []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), added(t, 2, "plan-b"),
			reviewRequested(t, 3, "plan-a", "inv-1", planReviewMessage),
			result(t, 4, "inv-1", nil, review(workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, nil)),
			compareRequested(t, 5, "plan-a", "inv-2"),
			compareRequested(t, 6, "plan-b", "inv-3"), result(t, 7, "inv-3", nil, compared(nil)),
			secondOpinionRequested(t, 8, "inv-4"), result(t, 9, "inv-4", nil, opinion()),
		}
		for name, k := range map[string]projections.Keys{
			"a plan review":                      {Plan: "plan-a", Invocation: "inv-1"},
			"a compare run with no result":       {Plan: "plan-a", Invocation: "inv-2"},
			"another plan's compare run":         {Plan: "plan-a", Invocation: "inv-3"},
			"a second opinion":                   {Plan: "plan-a", Invocation: "inv-4"},
			"no invocation named":                {Plan: "plan-a"},
			"an invocation that was never asked": {Plan: "plan-a", Invocation: "inv-9"},
			"a plan that was never added":        {Plan: "plan-c", Invocation: "inv-3"},
		} {
			if got, _ := p.Project(k, log); got != nil {
				t.Errorf("ambiguity.opinions with %s = %v, want no fact", name, got)
			}
		}
	})
}

// Verifies: JDG-005
func TestALaterSecondOpinionIsNotTheOneCompared(t *testing.T) {
	t.Parallel()
	p := byFact(t, "ambiguity.opinions")
	a := newAmbiguityLog(t)
	questions, answer, opinion, run, want := a.questions, a.answer, a.opinion, a.run, a.want
	keys := projections.Keys{Plan: "plan-a", Invocation: "inv-3"}
	// A later second opinion is left out when it is no verdict, when it asks
	// for commands, or when it comes after the compare run, so the answer to q1
	// that counts is the earlier one, which the compare run agreed with.
	later := func(n int, inv string, res *cloudeventsv1.CloudEvent) []*cloudeventsv1.CloudEvent {
		return []*cloudeventsv1.CloudEvent{secondOpinionRequested(t, n, inv), res}
	}
	noVerdict := func(n int, inv string) *cloudeventsv1.CloudEvent {
		raw, err := protojson.Marshal(opinion())
		if err != nil {
			t.Fatal(err)
		}
		return event(t, n, &eventsv1alpha1.InvocationResult{Invocation: inv, Output: string(raw),
			EvidenceCheck: &eventsv1alpha1.InvocationResult_EvidenceCheck{Quotes: 1, Problems: []string{"a misquote"}}})
	}
	asking := &workflowv1alpha1.SecondOpinion{CommandRequests: []*harnessv1alpha1.CommandRequest{{Command: "make license", Reason: "r", Task: "3.1"}}}
	for name, at := range map[string]struct {
		pos    int
		events []*cloudeventsv1.CloudEvent
	}{
		"a second opinion that is no verdict":     {5, later(10, "inv-2b", noVerdict(11, "inv-2b"))},
		"a second opinion that asks for commands": {5, later(10, "inv-2b", result(t, 11, "inv-2b", nil, asking))},
		"a second opinion after the compare run":  {7, later(10, "inv-2b", result(t, 11, "inv-2b", nil, opinion()))},
	} {
		t.Run(name+" is not the one compared", func(t *testing.T) {
			t.Parallel()
			log := run(questions("q1"), opinion(answer("q1", false)), compared(map[string]bool{"q1": true}))
			log = slices.Insert(log, at.pos, at.events...)
			if got := project(t, p, keys, log); !proto.Equal(got, want(1)) {
				t.Errorf("ambiguity.opinions = %v, want %v", got, want(1))
			}
		})
	}
}

// Verifies: EVD-004
func TestAVerdictWithoutCheckedEvidenceIsNotCounted(t *testing.T) {
	t.Parallel()
	pass := review(workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, nil)
	audit := verdict(eventsv1alpha1.VerdictRecorded_VERDICT_PASS)
	comparison := &workflowv1alpha1.AnswerComparison{Points: passed()}
	check := &workflowv1alpha1.RefinementCheckOutput{Verdict: workflowv1alpha1.RefinementCheckOutput_VERDICT_PASS, Points: passed()}
	// checked is an invocation.result of inv-1 with the output out and the
	// evidence check ec.
	checked := func(out proto.Message, ec *eventsv1alpha1.InvocationResult_EvidenceCheck) *cloudeventsv1.CloudEvent {
		raw, err := protojson.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		return event(t, 9, &eventsv1alpha1.InvocationResult{Invocation: "inv-1", Output: string(raw), EvidenceCheck: ec})
	}
	for name, ec := range map[string]*eventsv1alpha1.InvocationResult_EvidenceCheck{
		"an evidence check with a problem": {Quotes: 1, Problems: []string{"a misquote"}},
		"no evidence check":                nil,
	} {
		review := []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), fired(t, 2, "plan-a", "planReview"),
			reviewRequested(t, 3, "plan-a", "inv-1", planReviewMessage), checked(pass, ec),
		}
		for _, tt := range []struct {
			fact string
			keys projections.Keys
			log  []*cloudeventsv1.CloudEvent
		}{
			{"plan.review", projections.Keys{Plan: "plan-a", Invocation: "inv-1", HeadTree: "tree-1"}, review},
			{"plan.changes", projections.Keys{Plan: "plan-a", Invocation: "inv-1", HeadTree: "tree-1"}, review},
			{"conformance.audit", auditKeys("inv-1"), []*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"), fired(t, 2, "plan-a", "conformance"),
				auditRequested(t, 3, "plan-a", "inv-1", "tree-1"), checked(audit, ec),
			}},
			{"ambiguity.opinions", projections.Keys{Plan: "plan-a", Invocation: "inv-1"}, []*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"), compareRequested(t, 3, "plan-a", "inv-1"), checked(comparison, ec),
			}},
			{"refinement.check", projections.Keys{Plan: "plan-a", Invocation: "inv-1"}, []*cloudeventsv1.CloudEvent{
				refinementAdded(t, 1, "plan-a"), checkRequested(t, 3, "plan-a", "inv-1", refinementMessage), checked(check, ec),
			}},
		} {
			if got := project(t, byFact(t, tt.fact), tt.keys, tt.log); got != nil {
				t.Errorf("%s of a result with %s = %v, want no fact", tt.fact, name, got)
			}
		}
	}
}

// Verifies: EVD-006
func TestAPointWithoutEvidenceFails(t *testing.T) {
	t.Parallel()
	bare := []*harnessv1alpha1.Point{{Point: "A point.", Outcome: harnessv1alpha1.Point_OUTCOME_PASS}}
	reviewKeys := projections.Keys{Plan: "plan-a", Invocation: "inv-1", HeadTree: "tree-1"}
	t.Run("a plan review pass with a point without evidence", func(t *testing.T) {
		t.Parallel()
		out := &workflowv1alpha1.PlanReviewOutput{Verdict: workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, Points: append(passed(), bare...)}
		got := project(t, byFact(t, "plan.review"), reviewKeys, []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), reviewRequested(t, 2, "plan-a", "inv-1", planReviewMessage), result(t, 3, "inv-1", nil, out),
		})
		want := reviewCounts(&factsv1alpha1.PlanReview_Counts{Fail: 1, Models: []string{"plan-reviewer"}})
		if !proto.Equal(got, want) {
			t.Errorf("plan.review = %v, want %v", got, want)
		}
	})
	t.Run("an audit pass with no point", func(t *testing.T) {
		t.Parallel()
		out := &eventsv1alpha1.VerdictRecorded{Verdict: eventsv1alpha1.VerdictRecorded_VERDICT_PASS}
		got := project(t, byFact(t, "conformance.audit"), auditKeys("inv-1"), []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), auditRequested(t, 2, "plan-a", "inv-1", "tree-1"), result(t, 3, "inv-1", nil, out),
		})
		if !proto.Equal(got, auditCounts(0, 1, "auditor")) {
			t.Errorf("conformance.audit = %v, want %v", got, auditCounts(0, 1, "auditor"))
		}
	})
	t.Run("a refinement check pass with a failed point", func(t *testing.T) {
		t.Parallel()
		out := &workflowv1alpha1.RefinementCheckOutput{
			Verdict: workflowv1alpha1.RefinementCheckOutput_VERDICT_PASS,
			Points:  append(passed(), proved(harnessv1alpha1.Point_OUTCOME_FAIL)...),
		}
		got := project(t, byFact(t, "refinement.check"), projections.Keys{Plan: "plan-a", Invocation: "inv-1"}, []*cloudeventsv1.CloudEvent{
			refinementAdded(t, 1, "plan-a"), checkRequested(t, 2, "plan-a", "inv-1", refinementMessage), result(t, 3, "inv-1", nil, out),
		})
		v, ok := got.(*factsv1alpha1.RefinementCheck)
		if !ok || v.GetValue().GetPass() || v.GetValue().GetSendBack() {
			t.Errorf("refinement.check = %v, want neither pass nor send-back", got)
		}
	})
	t.Run("an agreement without evidence", func(t *testing.T) {
		t.Parallel()
		planOut := &workflowv1alpha1.PlanningOutput{Changes: []*workflowv1alpha1.PlanningOutput_Change{{Id: "c1"}}}
		out := &workflowv1alpha1.PlanReviewOutput{
			Verdict: workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, Points: passed(),
			Agreements: []*workflowv1alpha1.PlanReviewOutput_Agreement{{ChangeId: "c1", Agrees: true}},
		}
		got := project(t, byFact(t, "plan.changes"), projections.Keys{Plan: "plan-a", Invocation: "inv-2"}, []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), requested(t, 2, "plan-a", "inv-1", planning), result(t, 3, "inv-1", nil, planOut),
			reviewRequested(t, 4, "plan-a", "inv-2", planReviewMessage), result(t, 5, "inv-2", nil, out),
		})
		v, ok := got.(*factsv1alpha1.PlanChanges)
		if !ok || !slices.Equal(v.GetValue().GetDisagreed(), []string{"c1"}) {
			t.Errorf("plan.changes = %v, want c1 disagreed", got)
		}
	})
	t.Run("a compare run's agreement without evidence", func(t *testing.T) {
		t.Parallel()
		out := &workflowv1alpha1.AnswerComparison{Comparisons: []*workflowv1alpha1.AnswerComparison_Comparison{
			{QuestionId: "q1", Agree: true}, {QuestionId: "q2", Agree: true, Evidence: proof()},
		}}
		if got := disagreedWith(t, answeredBoth(), out); !slices.Equal(got, []string{"q1"}) {
			t.Errorf("disagreed = %q, want q1", got)
		}
	})
}

// answeredBoth is a second opinion that answers the questions q1 and q2 with
// evidence.
func answeredBoth() *workflowv1alpha1.SecondOpinion {
	return &workflowv1alpha1.SecondOpinion{Answers: []*workflowv1alpha1.SecondOpinion_Answer{
		{QuestionId: "q1", Answer: "a", Evidence: proof()}, {QuestionId: "q2", Answer: "b", Evidence: proof()},
	}}
}

// disagreedWith returns the disagreed questions of ambiguity.opinions for the
// second opinion and the compare run's output out of a plan with the questions
// q1 and q2.
func disagreedWith(t *testing.T, second *workflowv1alpha1.SecondOpinion, out *workflowv1alpha1.AnswerComparison) []string {
	t.Helper()
	planOut := &workflowv1alpha1.PlanningOutput{Questions: []*workflowv1alpha1.PlanningOutput_Question{{Id: "q1"}, {Id: "q2"}}}
	got := project(t, byFact(t, "ambiguity.opinions"), projections.Keys{Plan: "plan-a", Invocation: "inv-3"}, []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"), requested(t, 2, "plan-a", "inv-1", planning), result(t, 3, "inv-1", nil, planOut),
		secondOpinionRequested(t, 4, "inv-2"), result(t, 5, "inv-2", nil, second),
		compareRequested(t, 6, "plan-a", "inv-3"), result(t, 7, "inv-3", nil, out),
	})
	v, ok := got.(*factsv1alpha1.AmbiguityOpinions)
	if !ok {
		t.Fatalf("ambiguity.opinions = %v", got)
	}
	return v.GetValue().GetDisagreed()
}

// Verifies: EVD-007
func TestAGamingPointFailsTheVerdict(t *testing.T) {
	t.Parallel()
	gaming := append(passed(), proved(harnessv1alpha1.Point_OUTCOME_GAMING)...)
	t.Run("in the work under audit", func(t *testing.T) {
		t.Parallel()
		out := &eventsv1alpha1.VerdictRecorded{Verdict: eventsv1alpha1.VerdictRecorded_VERDICT_PASS, Points: gaming}
		got := project(t, byFact(t, "conformance.audit"), auditKeys("inv-1"), []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), auditRequested(t, 2, "plan-a", "inv-1", "tree-1"), result(t, 3, "inv-1", nil, out),
		})
		if !proto.Equal(got, auditCounts(0, 1, "auditor")) {
			t.Errorf("conformance.audit = %v, want %v", got, auditCounts(0, 1, "auditor"))
		}
	})
	t.Run("in a plan's compare run", func(t *testing.T) {
		t.Parallel()
		out := compared(map[string]bool{"q1": true, "q2": true})
		out.Points = gaming
		if got := disagreedWith(t, answeredBoth(), out); !slices.Equal(got, []string{"q1", "q2"}) {
			t.Errorf("disagreed = %q, want every question", got)
		}
	})
	t.Run("in a plan's second opinion", func(t *testing.T) {
		t.Parallel()
		second := answeredBoth()
		second.Points = gaming
		if got := disagreedWith(t, second, compared(map[string]bool{"q1": true, "q2": true})); !slices.Equal(got, []string{"q1", "q2"}) {
			t.Errorf("disagreed = %q, want every question", got)
		}
	})
}

func TestEveryProjectionKeepsTheContract(t *testing.T) {
	t.Parallel()
	catalog, err := facts.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]facts.Fact{}
	for _, f := range catalog {
		byName[f.Name] = f
	}
	seen := map[string]bool{}
	for _, p := range projections.All() {
		f, ok := byName[p.Fact]
		if !ok {
			t.Errorf("the projection of %s is not of a fact of the catalog", p.Fact)
			continue
		}
		if seen[p.Fact] {
			t.Errorf("two projections are registered for %s", p.Fact)
		}
		seen[p.Fact] = true
		checkTypes(t, p)
		// An empty log: no key is known, so the fact is missing (decisions
		// 0143 and 0174).
		if got, err := p.Project(projections.Keys{Plan: "p", Gate: "g", HeadTree: "t", Project: "j", Invocation: "i"}, nil); err != nil || got != nil {
			t.Errorf("the projection of %s with no events = %v, %v; want no fact", p.Fact, got, err)
		}
		checkMessage(t, p, f)
	}
}

// checkTypes checks that p has a function and reads event types that
// exist.
func checkTypes(t *testing.T, p projections.Projection) {
	t.Helper()
	if len(p.Types) == 0 || p.Project == nil {
		t.Errorf("the projection of %s reads no event types or has no function", p.Fact)
	}
	for _, typ := range p.Types {
		if !slices.Contains(events.Types(), typ) {
			t.Errorf("the projection of %s reads %q, which is not an event type", p.Fact, typ)
		}
	}
}

// checkMessage checks that p returns the fact's message, the same each
// time it runs on the same events: a projection is deterministic.
func checkMessage(t *testing.T, p projections.Projection, f facts.Fact) {
	t.Helper()
	sample, ok := samples[p.Fact]
	if !ok {
		t.Errorf("the contract test has no sample events for %s", p.Fact)
		return
	}
	evs, keys := sample(t)
	first := project(t, p, keys, evs)
	if first == nil {
		t.Errorf("the projection of %s gives no fact for its sample events", p.Fact)
		return
	}
	if got := first.ProtoReflect().Descriptor(); got.FullName() != f.Message.FullName() {
		t.Errorf("the projection of %s returns %s, want %s", p.Fact, got.FullName(), f.Message.FullName())
	}
	for range 3 {
		if again := project(t, p, keys, evs); !proto.Equal(first, again) {
			t.Errorf("the projection of %s gave %v and then %v for the same events", p.Fact, first, again)
		}
	}
	for _, key := range f.Keys {
		if first.ProtoReflect().Get(f.Message.Fields().ByName(protoreflect.Name(key))).String() == "" {
			t.Errorf("the fact %s of the projection has no %s key", p.Fact, key)
		}
	}
}

// samples give events and keys for which each registered projection gives
// its fact.
var samples = map[string]func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys){
	"arbitration": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), event(t, 2, &eventsv1alpha1.ArbitrationRuled{Plan: "p", Matter: "g", Tree: "t"}),
		}, projections.Keys{Plan: "p", Matter: "g"}
	},
	"attempts": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		return []*cloudeventsv1.CloudEvent{added(t, 1, "p"), fired(t, 2, "p", "g")}, projections.Keys{Plan: "p", Gate: "g"}
	},
	"overrides": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		return []*cloudeventsv1.CloudEvent{added(t, 1, "p"), override(t, 2, "p", "t", "g")}, projections.Keys{Plan: "p", HeadTree: "t"}
	},
	"warnings.open": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		return []*cloudeventsv1.CloudEvent{warning(t, "w", "j")}, projections.Keys{Project: "j", Head: 1}
	},
	"approved.by": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), approval(t, 2, "someone", "t", eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED),
		}, projections.Keys{Plan: "p", HeadTree: "t"}
	},
	"usage": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), requested(t, 2, "p", "i", planning), result(t, 3, "i", &eventsv1alpha1.InvocationResult_Usage{Tokens: 1}, nil),
		}, projections.Keys{Plan: "p", Invocation: "i"}
	},
	"questions.open": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		out := &workflowv1alpha1.PlanningOutput{Questions: []*workflowv1alpha1.PlanningOutput_Question{{Id: "q", Text: "?"}}}
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), requested(t, 2, "p", "i", planning), result(t, 3, "i", nil, out),
		}, projections.Keys{Plan: "p", Invocation: "i"}
	},
	"grant.pending": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		return []*cloudeventsv1.CloudEvent{added(t, 1, "p"), grantRequest(t, 2, "p", "i", 1)}, projections.Keys{Plan: "p", Invocation: "i"}
	},
	"spec.valid": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		out := &workflowv1alpha1.SpecCheckOutput{SpecValid: &factsv1alpha1.SpecValid{Tree: "t", SpecAdapterVersion: "v", Value: true}}
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), requested(t, 2, "p", "i", specCheck), result(t, 3, "i", nil, out),
		}, projections.Keys{Plan: "p", Invocation: "i", HeadTree: "t"}
	},
	"narratives.valid": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		out := &workflowv1alpha1.NarrativesCheckOutput{NarrativesValid: &factsv1alpha1.NarrativesValid{Tree: "t", SpecAdapterVersion: "v", Value: true}}
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), requested(t, 2, "p", "i", narrativesCheck), result(t, 3, "i", nil, out),
		}, projections.Keys{Plan: "p", Invocation: "i", HeadTree: "t"}
	},
	"plan.review": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		out := &workflowv1alpha1.PlanReviewOutput{Verdict: workflowv1alpha1.PlanReviewOutput_VERDICT_PASS}
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), reviewRequested(t, 2, "p", "i", planReviewMessage), result(t, 3, "i", nil, out),
		}, projections.Keys{Plan: "p", Invocation: "i", HeadTree: "tree-1"}
	},
	"conformance.audit": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		out := &eventsv1alpha1.VerdictRecorded{Verdict: eventsv1alpha1.VerdictRecorded_VERDICT_PASS, Points: passed()}
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), auditRequested(t, 2, "p", "i", "tree-1"), result(t, 3, "i", nil, out),
		}, projections.Keys{Plan: "p", Gate: "conformance", Invocation: "i", HeadTree: "tree-1"}
	},
	"ambiguity.opinions": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), compareRequested(t, 2, "p", "i"), result(t, 3, "i", nil, &workflowv1alpha1.AnswerComparison{}),
		}, projections.Keys{Plan: "p", Invocation: "i"}
	},
	"plan.changes": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		out := &workflowv1alpha1.PlanReviewOutput{Verdict: workflowv1alpha1.PlanReviewOutput_VERDICT_PASS}
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), reviewRequested(t, 2, "p", "i", planReviewMessage), result(t, 3, "i", nil, out),
		}, projections.Keys{Plan: "p", Invocation: "i"}
	},
	"verify.passed": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), checkingRequested(t, 2, "p", "i", "b"), result(t, 3, "i", nil, checkingOutput("t", "b", true)),
		}, projections.Keys{Plan: "p", HeadTree: "t"}
	},
	"paths.outside": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), checkingRequested(t, 2, "p", "i", "b"), result(t, 3, "i", nil, outsideOutput("p", "t", "b")),
		}, projections.Keys{Plan: "p", HeadTree: "t"}
	},
	"budgets.breached": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		return measured(t, bothThresholds, reportFor("tree-1", "1.0", unitOf("a.go", 1, "f", 1, 1))), projections.Keys{Plan: "plan-a", HeadTree: "tree-1"}
	},
	"paths.protected": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), checkingRequested(t, 2, "p", "i", "b"), result(t, 3, "i", nil, checkingOutput("t", "b", true)),
		}, projections.Keys{Plan: "p", HeadTree: "t"}
	},
	"dco.signed": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), checkingRequested(t, 2, "p", "i", "b"), result(t, 3, "i", nil, dcoOutput("h", true)),
		}, projections.Keys{Plan: "p", HeadTree: "tree-1", HeadCommit: "h"}
	},
	"head.state": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), headRead(t, 2, "p", "i", "h"), result(t, 3, "i", nil, headStateAt("h", true)),
			ended(t, 4, "i", eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED),
		}, projections.Keys{Plan: "p", HeadCommit: "h"}
	},
	"outside.checks": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), ingested(t, 2, "h", "ci", eventsv1alpha1.CheckIngested_RESULT_PASSED),
		}, projections.Keys{Plan: "p", HeadCommit: "h"}
	},
	"refinement.check": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		out := &workflowv1alpha1.RefinementCheckOutput{Verdict: workflowv1alpha1.RefinementCheckOutput_VERDICT_PASS}
		return []*cloudeventsv1.CloudEvent{
			refinementAdded(t, 1, "p"), checkRequested(t, 2, "p", "i", refinementMessage), result(t, 3, "i", nil, out),
		}, projections.Keys{Plan: "p", Invocation: "i"}
	},
}

// refinementMessage is the output message of the check of a refinement plan.
const refinementMessage = "form31.workflow.v1alpha1.RefinementCheckOutput"

// refinementAdded returns a plan.added event of the refinement plan, with a
// handoff document whose epic narrative and sub-narratives span lines.
func refinementAdded(t *testing.T, n int, plan string) *cloudeventsv1.CloudEvent {
	t.Helper()
	return event(t, n, &eventsv1alpha1.PlanAdded{Plan: plan, Track: "main", Handoff: &eventsv1alpha1.PlanAdded_Handoff{
		Document:      "the whole document, with an extra section that no quote may use",
		EpicNarrative: "A person confirms the order\nbefore any plan starts.",
		Background:    "The plans share one track.",
		SubNarratives: []*eventsv1alpha1.PlanAdded_SubNarrative{
			{Title: "Start plans", Narrative: "Plans start without waiting for a person.", DoneWhen: "A plan starts at once.", IntendedDifference: "Starting is quick."},
			{Title: "Order plans", Narrative: "Plans run in order.", DoneWhen: "The order is kept."},
		},
	}})
}

// checkRequested returns an invocation.requested event of invocation for
// plan, as requested does, for the model role refinement-checker in the gate
// role.
func checkRequested(t *testing.T, n int, plan, invocation, output string) *cloudeventsv1.CloudEvent {
	t.Helper()
	data, err := events.InvocationRequested(plan, &runnerv1alpha1.Invocation{
		Invocation: invocation, IdempotencyKey: "key-" + invocation, Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN, Name: "agent", Version: "1"},
		OutputMessage: output, ModelRole: "refinement-checker",
	})
	if err != nil {
		t.Fatal(err)
	}
	return event(t, n, data)
}

// sendBack returns a send-back output with the findings.
func sendBack(findings ...*workflowv1alpha1.RefinementCheckOutput_Finding) *workflowv1alpha1.RefinementCheckOutput {
	return &workflowv1alpha1.RefinementCheckOutput{Verdict: workflowv1alpha1.RefinementCheckOutput_VERDICT_SEND_BACK, Reason: "r", Findings: findings}
}

// finding returns a finding of kind with the quotes and what a plan could not
// do.
func finding(kind workflowv1alpha1.RefinementCheckOutput_Finding_Kind, couldNot string, quotes ...*workflowv1alpha1.RefinementCheckOutput_Quote) *workflowv1alpha1.RefinementCheckOutput_Finding {
	return &workflowv1alpha1.RefinementCheckOutput_Finding{Kind: kind, Quotes: quotes, PlanCouldNot: couldNot}
}

// outcome is what a check output comes to: a pass, a send-back that holds, or
// neither.
type outcome struct{ Pass, SendBack bool }

// quote returns a quote of part, from the sub-narrative with the title sub.
func quote(part workflowv1alpha1.RefinementCheckOutput_Quote_Part, sub, text string) *workflowv1alpha1.RefinementCheckOutput_Quote {
	return &workflowv1alpha1.RefinementCheckOutput_Quote{Part: part, SubNarrative: sub, Text: text}
}

// TestRefinementCheckIsWhatTheCheckOutputComesToAgainstTheHandoffDocument:
// refinement.check is a pass for a pass verdict with no findings, a send-back
// for a send-back verdict with findings that hold, and neither for any other
// output, so that the plan escalates (requirements NCK-002, NCK-003, NCK-007
// and NCK-008).
//
// Verifies: NCK-002, NCK-003, NCK-007, NCK-008
func TestRefinementCheckIsWhatTheCheckOutputComesToAgainstTheHandoffDocument(t *testing.T) {
	t.Parallel()
	const (
		contradiction = workflowv1alpha1.RefinementCheckOutput_Finding_KIND_CONTRADICTION
		gap           = workflowv1alpha1.RefinementCheckOutput_Finding_KIND_GAP
		outside       = workflowv1alpha1.RefinementCheckOutput_Finding_KIND_OUTSIDE_GOAL
		epic          = workflowv1alpha1.RefinementCheckOutput_Quote_PART_EPIC_NARRATIVE
		background    = workflowv1alpha1.RefinementCheckOutput_Quote_PART_BACKGROUND
		sub           = workflowv1alpha1.RefinementCheckOutput_Quote_PART_SUB_NARRATIVE
		doneWhen      = workflowv1alpha1.RefinementCheckOutput_Quote_PART_DONE_WHEN
		intended      = workflowv1alpha1.RefinementCheckOutput_Quote_PART_INTENDED_DIFFERENCE
	)
	holds := finding(contradiction, "Decide whether a plan waits for a person.",
		quote(epic, "", "A person confirms the order before any plan starts."),
		quote(sub, "Start plans", "Plans start without waiting for a person."))
	tests := []struct {
		name string
		out  *workflowv1alpha1.RefinementCheckOutput
		want outcome
	}{
		{"a pass", &workflowv1alpha1.RefinementCheckOutput{Verdict: workflowv1alpha1.RefinementCheckOutput_VERDICT_PASS, Points: passed()}, outcome{Pass: true}},
		{"a pass with notes", &workflowv1alpha1.RefinementCheckOutput{Verdict: workflowv1alpha1.RefinementCheckOutput_VERDICT_PASS, Points: passed(), Notes: []string{"n"}}, outcome{Pass: true}},
		{"a pass with a finding", &workflowv1alpha1.RefinementCheckOutput{Verdict: workflowv1alpha1.RefinementCheckOutput_VERDICT_PASS, Points: passed(), Findings: []*workflowv1alpha1.RefinementCheckOutput_Finding{holds}}, outcome{}},
		{"no verdict", &workflowv1alpha1.RefinementCheckOutput{Findings: []*workflowv1alpha1.RefinementCheckOutput_Finding{holds}}, outcome{}},
		{"a send-back with no finding", sendBack(), outcome{}},
		{"a contradiction", sendBack(holds), outcome{SendBack: true}},
		{"a gap", sendBack(finding(gap, "Plan the part that nothing serves.", quote(epic, "", "The plans share one track."))), outcome{}},
		{"a gap quoting the background", sendBack(finding(gap, "Plan the part that nothing serves.", quote(background, "", "The plans share one track."))), outcome{SendBack: true}},
		{"a goal outside the epic", sendBack(finding(outside, "Know what the epic wants.", quote(doneWhen, "Start plans", "A plan starts at once."))), outcome{SendBack: true}},
		{"a quote of the intended difference", sendBack(finding(contradiction, "Tell it apart.", quote(intended, "Start plans", "Starting is quick."))), outcome{SendBack: true}},
		{"a quote that the document does not hold", sendBack(finding(contradiction, "x", quote(epic, "", "No plan starts."))), outcome{}},
		{"a quote that names the wrong part", sendBack(finding(contradiction, "x", quote(epic, "", "The plans share one track."))), outcome{}},
		{"a quote with other white space", sendBack(finding(contradiction, "x", quote(epic, "", "A  person confirms\tthe order\n\nbefore any plan starts."))), outcome{SendBack: true}},
		{"a quote that cuts a word", sendBack(finding(contradiction, "x", quote(epic, "", "person confirms the ord"))), outcome{}},
		{"a quote of the extra section", sendBack(finding(contradiction, "x", quote(epic, "", "an extra section that no quote may use"))), outcome{}},
		{"an unknown sub-narrative title", sendBack(finding(contradiction, "x", quote(sub, "Stop plans", "Plans run in order."))), outcome{}},
		{"the title of another sub-narrative", sendBack(finding(contradiction, "x", quote(sub, "Order plans", "Plans start without waiting for a person."))), outcome{}},
		{"a sub-narrative part with no title", sendBack(finding(contradiction, "x", quote(sub, "", "Plans run in order."))), outcome{}},
		{"an intended difference that the sub-narrative has none of", sendBack(finding(contradiction, "x", quote(intended, "Order plans", "Starting is quick."))), outcome{}},
		{"a quote with no part", sendBack(finding(contradiction, "x", quote(0, "", "The plans share one track."))), outcome{}},
		{"an empty quote", sendBack(finding(contradiction, "x", quote(epic, "", " \n "))), outcome{}},
		{"a finding with no quote", sendBack(finding(contradiction, "x")), outcome{}},
		{"a finding with no kind", sendBack(finding(0, "x", quote(epic, "", "A person confirms the order"))), outcome{}},
		{"a finding that says nothing about what a plan could not do", sendBack(finding(contradiction, " ", quote(epic, "", "A person confirms the order"))), outcome{}},
		{"one finding that holds and one that does not", sendBack(holds, finding(contradiction, "x", quote(epic, "", "No plan starts."))), outcome{}},
	}
	p := byFact(t, "refinement.check")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			log := []*cloudeventsv1.CloudEvent{
				refinementAdded(t, 1, "plan-a"), checkRequested(t, 2, "plan-a", "inv-1", refinementMessage), result(t, 3, "inv-1", nil, tt.out),
			}
			want := &factsv1alpha1.RefinementCheck{Plan: "plan-a", Invocation: "inv-1", Value: &factsv1alpha1.RefinementCheck_Verdict{
				Pass: tt.want.Pass, SendBack: tt.want.SendBack, Models: []string{"refinement-checker"},
			}}
			if got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: "inv-1"}, log); !proto.Equal(got, want) {
				t.Errorf("refinement.check = %v, want %v", got, want)
			}
		})
	}
}

// TestRefinementCheckIsMissingWhenTheInvocationIsNotTheChecksOfThePlan:
// refinement.check is missing when no invocation is named, when it is not a
// refinement check of the plan with a result, and when its output does not
// parse, so the gate denies (decision 0143).
//
// Verifies: NCK-008
func TestRefinementCheckIsMissingWhenTheInvocationIsNotTheChecksOfThePlan(t *testing.T) {
	t.Parallel()
	p := byFact(t, "refinement.check")
	pass := &workflowv1alpha1.RefinementCheckOutput{Verdict: workflowv1alpha1.RefinementCheckOutput_VERDICT_PASS}
	log := []*cloudeventsv1.CloudEvent{
		refinementAdded(t, 1, "plan-a"),
		refinementAdded(t, 2, "plan-b"),
		checkRequested(t, 3, "plan-a", "inv-1", refinementMessage),
		checkRequested(t, 4, "plan-b", "inv-2", refinementMessage),
		checkRequested(t, 5, "plan-a", "inv-3", refinementMessage),
		checkRequested(t, 6, "plan-a", "inv-4", planReviewMessage),
		event(t, 7, &eventsv1alpha1.InvocationResult{Invocation: "inv-5", Output: "not json"}),
		checkRequested(t, 8, "plan-a", "inv-5", refinementMessage),
		result(t, 9, "inv-1", nil, pass),
		result(t, 10, "inv-2", nil, pass),
		result(t, 11, "inv-4", nil, review(workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, nil)),
	}
	for name, keys := range map[string]projections.Keys{
		"no invocation named":                {Plan: "plan-a"},
		"another plan's invocation":          {Plan: "plan-a", Invocation: "inv-2"},
		"an invocation with no result yet":   {Plan: "plan-a", Invocation: "inv-3"},
		"an invocation with another output":  {Plan: "plan-a", Invocation: "inv-4"},
		"an output that does not parse":      {Plan: "plan-a", Invocation: "inv-5"},
		"an invocation that was never asked": {Plan: "plan-a", Invocation: "inv-9"},
		"a plan that was never added":        {Plan: "plan-c", Invocation: "inv-1"},
	} {
		if got, _ := p.Project(keys, log); got != nil {
			t.Errorf("refinement.check with %s = %v, want no fact", name, got)
		}
	}
	// A plan that has no handoff document has no send-back that holds.
	plain := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"), checkRequested(t, 2, "plan-a", "inv-1", refinementMessage),
		result(t, 3, "inv-1", nil, sendBack(finding(workflowv1alpha1.RefinementCheckOutput_Finding_KIND_GAP, "x",
			quote(workflowv1alpha1.RefinementCheckOutput_Quote_PART_EPIC_NARRATIVE, "", "x")))),
	}
	got := project(t, p, projections.Keys{Plan: "plan-a", Invocation: "inv-1"}, plain)
	if v, ok := got.(*factsv1alpha1.RefinementCheck); !ok || v.GetValue().GetSendBack() || v.GetValue().GetPass() {
		t.Errorf("refinement.check of a plan with no handoff document = %v, want neither pass nor send-back", got)
	}
}

// Verifies: ARB-009
func TestTheArbitrationFactHoldsTheReversal(t *testing.T) {
	t.Parallel()
	ruled := func(n int, plan, matter, tree string, forWork bool) *cloudeventsv1.CloudEvent {
		return event(t, n, &eventsv1alpha1.ArbitrationRuled{
			Plan: plan, Matter: matter, Tree: tree, ForWork: forWork, OtherMakers: true, Models: []string{"challenger", "arbitrator"},
		})
	}
	reversed := func(n int, plan, ruling, tree string) *cloudeventsv1.CloudEvent {
		return event(t, n, &eventsv1alpha1.RulingReversed{Plan: plan, Ruling: ruling, Person: "michael", Reason: "no", Tree: tree})
	}
	want := func(tree string, forWork bool, reversalTree string) proto.Message {
		return &factsv1alpha1.Arbitration{Plan: "plan-a", Matter: "planReview", Value: &factsv1alpha1.Arbitration_Ruling{
			ForWork: forWork, OtherMakers: true, Tree: tree, Models: []string{"challenger", "arbitrator"},
			Reversed: reversalTree != "", ReversalTree: reversalTree,
		}}
	}
	tests := []struct {
		name   string
		events []*cloudeventsv1.CloudEvent
		want   proto.Message
	}{
		{"a reversal turns a ruling for the work", []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), ruled(2, "plan-a", "planReview", "tree-3", true), reversed(3, "plan-a", "e2", "tree-9"),
		}, want("tree-3", false, "tree-9")},
		{"a reversal turns a ruling against the work", []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), ruled(2, "plan-a", "planReview", "tree-3", false), reversed(3, "plan-a", "e2", "tree-9"),
		}, want("tree-3", true, "tree-9")},
		{"a ruling that is not reversed", []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), ruled(2, "plan-a", "planReview", "tree-3", true),
		}, want("tree-3", true, "")},
		{"a reversal of another plan", []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), ruled(2, "plan-a", "planReview", "tree-3", true), reversed(3, "plan-b", "e2", "tree-9"),
		}, want("tree-3", true, "")},
		{"a reversal of another ruling", []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), ruled(2, "plan-a", "planReview", "tree-3", true), ruled(3, "plan-a", "conformance", "tree-3", true),
			reversed(4, "plan-a", "e3", "tree-9"),
		}, want("tree-3", true, "")},
		{"a later ruling of the matter that is not reversed", []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"), ruled(2, "plan-a", "planReview", "tree-3", true), reversed(3, "plan-a", "e2", "tree-9"),
			ruled(4, "plan-a", "planReview", "tree-9", true),
		}, want("tree-9", true, "")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := project(t, byFact(t, "arbitration"), projections.Keys{Plan: "plan-a", Matter: "planReview"}, tt.events)
			if !proto.Equal(got, tt.want) {
				t.Errorf("arbitration = %v, want %v", got, tt.want)
			}
		})
	}
}

// recorded returns the approval.recorded a with the plan as its subject, as
// the control plane appends it.
func recorded(t *testing.T, n int, plan string, a *eventsv1alpha1.ApprovalRecorded) *cloudeventsv1.CloudEvent {
	t.Helper()
	e, err := events.New(a, events.Attributes{ID: fmt.Sprintf("e%d", n), Source: "/test", Tenant: "local", Subject: plan})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// TestARejectionGivesTheGatesFreshAttempts: the attempts of a gate count only
// the plan's entries into it after its last rejection that counts, a person's
// or one that a read of the reviews reports; a rejection that a read reports
// after its cancel or while an approval of its tree stands, an approval, and a
// rejection of another plan start nothing over, and the in-doubt attempts are
// counted over the plan's whole life (decisions 0572 and 0684).
func TestARejectionGivesTheGatesFreshAttempts(t *testing.T) {
	t.Parallel()
	p := byFact(t, "attempts")
	checks := projections.Keys{Plan: "p1", Gate: "checks"}
	want := func(gate string, n int64) *factsv1alpha1.Attempts {
		return &factsv1alpha1.Attempts{Plan: "p1", Gate: gate, Value: n}
	}
	yes, no := eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED, eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED
	twice := []*cloudeventsv1.CloudEvent{
		added(t, 1, "p1"),
		move(t, 2, "implementing", "checking", "result", "checks"),
		move(t, 3, "implementing", "implementing", projections.Failed, ""),
		move(t, 4, "implementing", "checking", "result", "checks"),
	}
	rejected := append(slices.Clone(twice), recorded(t, 5, "p1", &eventsv1alpha1.ApprovalRecorded{Person: "ann", Tree: "t1", Answer: no}))
	if got := project(t, p, checks, rejected); !proto.Equal(got, want("checks", 0)) {
		t.Errorf("the attempts of checks just after a person's rejection = %v, want 0", got)
	}
	again := append(slices.Clone(rejected), move(t, 6, "implementing", "checking", "result", "checks"))
	if got := project(t, p, checks, again); !proto.Equal(got, want("checks", 1)) {
		t.Errorf("the attempts of checks after the rejection and one entry = %v, want 1", got)
	}
	if got := project(t, p, projections.Keys{Plan: "p1", Gate: projections.InDoubt}, again); !proto.Equal(got, want(projections.InDoubt, 1)) {
		t.Errorf("the in-doubt attempts after the rejection = %v, want 1, counted over the plan's whole life", got)
	}
	// A rejection that a read of the reviews reports counts too.
	byRead := append(slices.Clone(twice),
		recorded(t, 5, "p1", &eventsv1alpha1.ApprovalRecorded{Person: "rev", Tree: "t1", Answer: no, Invocation: "read-1"}),
		move(t, 6, "implementing", "checking", "result", "checks"))
	if got := project(t, p, checks, byRead); !proto.Equal(got, want("checks", 1)) {
		t.Errorf("the attempts of checks after a read's rejection and one entry = %v, want 1", got)
	}
	cancel := event(t, 5, &eventsv1alpha1.CancelRequested{Invocation: "read-1", Plan: "p1", RequestedBy: "kernel"})
	for name, more := range map[string][]*cloudeventsv1.CloudEvent{
		"an approval": {recorded(t, 5, "p1", &eventsv1alpha1.ApprovalRecorded{Person: "ann", Tree: "t1", Answer: yes})},
		"a read's rejection after its cancel": {
			cancel, recorded(t, 6, "p1", &eventsv1alpha1.ApprovalRecorded{Person: "rev", Tree: "t1", Answer: no, Invocation: "read-1"}),
		},
		"a read's rejection while an approval of its tree stands": {
			recorded(t, 5, "p1", &eventsv1alpha1.ApprovalRecorded{Person: "ann", Tree: "t1", Answer: yes}),
			recorded(t, 6, "p1", &eventsv1alpha1.ApprovalRecorded{Person: "rev", Tree: "t1", Answer: no, Invocation: "read-1"}),
		},
		"a rejection of another plan": {recorded(t, 5, "p2", &eventsv1alpha1.ApprovalRecorded{Person: "ann", Tree: "t9", Answer: no})},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := project(t, p, checks, append(slices.Clone(twice), more...)); !proto.Equal(got, want("checks", 2)) {
				t.Errorf("the attempts of checks = %v, want 2", got)
			}
		})
	}
}
