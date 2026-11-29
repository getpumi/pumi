// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package projections_test

import (
	"fmt"
	"slices"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"getpumi.dev/pumi/api/events"
	"getpumi.dev/pumi/api/facts"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	factsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/facts/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/controlplane/projections"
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
// the structured output out, written as its protojson when it is set.
func result(t *testing.T, n int, invocation string, usage *eventsv1alpha1.InvocationResult_Usage, out proto.Message) *cloudeventsv1.CloudEvent {
	t.Helper()
	data := &eventsv1alpha1.InvocationResult{Invocation: invocation, Usage: usage}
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
const planning = "pumi.workflow.v1alpha1.PlanningOutput"

func TestUsageIsWhatTheNamedInvocationOfThePlanUsed(t *testing.T) {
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

func TestQuestionsOpenCountsTheQuestionsOfThePlanningOutput(t *testing.T) {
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
		requested(t, 6, "plan-a", "inv-4", "pumi.workflow.v1alpha1.SecondOpinion"),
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

func TestQuestionsOpenOfAnOutputThatDoesNotParseIsAnError(t *testing.T) {
	p := byFact(t, "questions.open")
	bad := event(t, 3, &eventsv1alpha1.InvocationResult{Invocation: "inv-1", Output: "{not json"})
	log := []*cloudeventsv1.CloudEvent{added(t, 1, "plan-a"), requested(t, 2, "plan-a", "inv-1", planning), bad}
	if got, err := p.Project(projections.Keys{Plan: "plan-a", Invocation: "inv-1"}, log); err == nil {
		t.Fatalf("questions.open of an output that does not parse = %v, want an error", got)
	}
}

// specCheck is the output message of the spec check.
const specCheck = "pumi.workflow.v1alpha1.SpecCheckOutput"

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
const narrativesCheck = "pumi.workflow.v1alpha1.NarrativesCheckOutput"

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
const planReviewMessage = "pumi.workflow.v1alpha1.PlanReviewOutput"

// requestedAs returns an invocation.requested event of invocation for plan,
// as requested does, for the model role role.
func requestedAs(t *testing.T, n int, plan, invocation, output, role string) *cloudeventsv1.CloudEvent {
	t.Helper()
	data, err := events.InvocationRequested(plan, &runnerv1alpha1.Invocation{
		Invocation: invocation, IdempotencyKey: "key-" + invocation, Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN, Name: "agent", Version: "1"},
		OutputMessage: output, ModelRole: role,
	})
	if err != nil {
		t.Fatal(err)
	}
	return event(t, n, data)
}

// review returns a plan review output with the verdict and the agreements of
// the changes by id, in order.
func review(verdict workflowv1alpha1.PlanReviewOutput_Verdict, agreed map[string]bool, ids ...string) *workflowv1alpha1.PlanReviewOutput {
	out := &workflowv1alpha1.PlanReviewOutput{Verdict: verdict}
	for _, id := range ids {
		out.Agreements = append(out.Agreements, &workflowv1alpha1.PlanReviewOutput_Agreement{ChangeId: id, Agrees: agreed[id]})
	}
	return out
}

// TestPlanReviewCountsTheVerdictOfTheNamedInvocation: plan.review is the
// verdict of the plan review output of the named invocation of the plan, for
// the head tree (decision 0333): a pass is one passing verdict, a fail one
// failing verdict, and an unspecified verdict counts as neither.
func TestPlanReviewCountsTheVerdictOfTheNamedInvocation(t *testing.T) {
	p := byFact(t, "plan.review")
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		added(t, 2, "plan-b"),
		requestedAs(t, 3, "plan-a", "inv-1", planReviewMessage, "plan-reviewer"),
		requestedAs(t, 4, "plan-a", "inv-2", planReviewMessage, "plan-reviewer"),
		requestedAs(t, 5, "plan-a", "inv-3", planReviewMessage, "plan-reviewer"),
		requestedAs(t, 6, "plan-b", "inv-4", planReviewMessage, "plan-reviewer"),
		requestedAs(t, 7, "plan-a", "inv-5", planReviewMessage, "plan-reviewer"),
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
		requestedAs(t, 6, "plan-a", "inv-3", planReviewMessage, "plan-reviewer"),
		result(t, 7, "inv-3", nil, review(workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, map[string]bool{"c1": true, "c3": true, "c4": false}, "c1", "c3", "c4")),
		requested(t, 8, "plan-a", "inv-4", planning),
		result(t, 9, "inv-4", nil, &workflowv1alpha1.PlanningOutput{}),
		requestedAs(t, 10, "plan-a", "inv-5", planReviewMessage, "plan-reviewer"),
		result(t, 11, "inv-5", nil, review(workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, nil)),
		requestedAs(t, 12, "plan-a", "inv-6", planReviewMessage, "plan-reviewer"),
		requestedAs(t, 13, "plan-a", "inv-7", specCheck, "plan-reviewer"),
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

func TestEveryProjectionKeepsTheContract(t *testing.T) {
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
			added(t, 1, "p"), requestedAs(t, 2, "p", "i", planReviewMessage, "plan-reviewer"), result(t, 3, "i", nil, out),
		}, projections.Keys{Plan: "p", Invocation: "i", HeadTree: "t"}
	},
	"plan.changes": func(t *testing.T) ([]*cloudeventsv1.CloudEvent, projections.Keys) {
		out := &workflowv1alpha1.PlanReviewOutput{Verdict: workflowv1alpha1.PlanReviewOutput_VERDICT_PASS}
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "p"), requestedAs(t, 2, "p", "i", planReviewMessage, "plan-reviewer"), result(t, 3, "i", nil, out),
		}, projections.Keys{Plan: "p", Invocation: "i"}
	},
}
