// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package projections_test

import (
	"slices"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane/projections"
)

// implementing is the output message of an implementing invocation.
const implementing = "form31.workflow.v1alpha1.ImplementationOutput"

// specCheckMessage is the output message of a check program, which is not
// work.
const specCheckMessage = "form31.workflow.v1alpha1.SpecCheckOutput"

// madeBy returns an invocation.result event of invocation whose result
// recorded the maker, with the structured output out, written as its protojson
// when it is set.
func madeBy(t *testing.T, n int, invocation, maker string, out proto.Message) *cloudeventsv1.CloudEvent {
	t.Helper()
	data := &eventsv1alpha1.InvocationResult{Invocation: invocation, Maker: maker, EvidenceCheck: &eventsv1alpha1.InvocationResult_EvidenceCheck{}}
	if out != nil {
		raw, err := protojson.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		data.Output = string(raw)
	}
	return event(t, n, data)
}

// reviewCounts returns the plan.review fact of plan-a for tree-1 with the
// counts.
func reviewCounts(c *factsv1alpha1.PlanReview_Counts) *factsv1alpha1.PlanReview {
	return &factsv1alpha1.PlanReview{Plan: "plan-a", Tree: "tree-1", Value: c}
}

// Verifies: MKR-002, MKR-003
func TestPlanReviewNamesTheMakersOfTheReviewsAndOfThePlanningRuns(t *testing.T) {
	t.Parallel()
	p := byFact(t, "plan.review")
	pass := review(workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, nil)
	fail := review(workflowv1alpha1.PlanReviewOutput_VERDICT_FAIL, nil)
	plan := &workflowv1alpha1.PlanningOutput{Plan: "p"}
	keys := func(inv string) projections.Keys {
		return projections.Keys{Plan: "plan-a", Invocation: inv, HeadTree: "tree-1"}
	}
	roles := []string{"plan-reviewer"}
	for _, tt := range []struct {
		name string
		log  []*cloudeventsv1.CloudEvent
		inv  string
		want *factsv1alpha1.PlanReview_Counts
	}{
		{
			"a planner and a reviewer of two makers",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", planning), madeBy(t, 3, "inv-1", "Anthropic", plan),
				fired(t, 4, "plan-a", "planReview"),
				reviewRequested(t, 5, "plan-a", "inv-2", planReviewMessage), madeBy(t, 6, "inv-2", "OpenAI", pass),
			},
			"inv-2",
			&factsv1alpha1.PlanReview_Counts{
				Pass: 1, Models: roles, OtherMakerPass: 1, PassMakers: 1, OtherMakerPassMakers: 1,
				Makers: []string{"OpenAI"}, WorkMakers: []string{"Anthropic"},
			},
		},
		{
			"after a fallback to another adapter the planning run is of the reviewer's maker",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", planning), madeBy(t, 3, "inv-1", "OpenAI", plan),
				fired(t, 4, "plan-a", "planReview"),
				reviewRequested(t, 5, "plan-a", "inv-2", planReviewMessage), madeBy(t, 6, "inv-2", "OpenAI", pass),
			},
			"inv-2",
			&factsv1alpha1.PlanReview_Counts{
				Pass: 1, Models: roles, PassMakers: 1, Makers: []string{"OpenAI"}, WorkMakers: []string{"OpenAI"},
			},
		},
		{
			"planning runs of two makers",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", planning), madeBy(t, 3, "inv-1", "Anthropic", plan),
				requested(t, 4, "plan-a", "inv-2", planning), madeBy(t, 5, "inv-2", "OpenAI", plan),
				fired(t, 6, "plan-a", "planReview"),
				reviewRequested(t, 7, "plan-a", "inv-3", planReviewMessage), madeBy(t, 8, "inv-3", "OpenAI", pass),
			},
			"inv-3",
			&factsv1alpha1.PlanReview_Counts{
				Pass: 1, Models: roles, PassMakers: 1, Makers: []string{"OpenAI"}, WorkMakers: []string{"Anthropic", "OpenAI"},
			},
		},
		{
			"a maker that was not recorded",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", planning), madeBy(t, 3, "inv-1", "Anthropic", plan),
				fired(t, 4, "plan-a", "planReview"),
				reviewRequested(t, 5, "plan-a", "inv-2", planReviewMessage), madeBy(t, 6, "inv-2", "", pass),
			},
			"inv-2",
			&factsv1alpha1.PlanReview_Counts{Pass: 1, Models: roles, WorkMakers: []string{"Anthropic"}},
		},
		{
			"a planning run that recorded no maker",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", planning), madeBy(t, 3, "inv-1", "", plan),
				fired(t, 4, "plan-a", "planReview"),
				reviewRequested(t, 5, "plan-a", "inv-2", planReviewMessage), madeBy(t, 6, "inv-2", "OpenAI", pass),
			},
			"inv-2",
			&factsv1alpha1.PlanReview_Counts{Pass: 1, Models: roles, PassMakers: 1, Makers: []string{"OpenAI"}},
		},
		{
			"no planning run",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"), fired(t, 2, "plan-a", "planReview"),
				reviewRequested(t, 3, "plan-a", "inv-1", planReviewMessage), madeBy(t, 4, "inv-1", "OpenAI", pass),
			},
			"inv-1",
			&factsv1alpha1.PlanReview_Counts{Pass: 1, Models: roles, PassMakers: 1, Makers: []string{"OpenAI"}},
		},
		{
			// The run with a result makes the work known, so only the run with
			// no result could make the review not from another maker.
			"a planning run with no result yet is not work",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", planning), madeBy(t, 3, "inv-1", "Anthropic", plan),
				requested(t, 4, "plan-a", "inv-2", planning),
				fired(t, 5, "plan-a", "planReview"),
				reviewRequested(t, 6, "plan-a", "inv-3", planReviewMessage), madeBy(t, 7, "inv-3", "OpenAI", pass),
			},
			"inv-3",
			&factsv1alpha1.PlanReview_Counts{
				Pass: 1, Models: roles, OtherMakerPass: 1, PassMakers: 1, OtherMakerPassMakers: 1,
				Makers: []string{"OpenAI"}, WorkMakers: []string{"Anthropic"},
			},
		},
		{
			"a planning run with two results counts by its last",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", planning), madeBy(t, 3, "inv-1", "OpenAI", plan), madeBy(t, 4, "inv-1", "Anthropic", plan),
				fired(t, 5, "plan-a", "planReview"),
				reviewRequested(t, 6, "plan-a", "inv-2", planReviewMessage), madeBy(t, 7, "inv-2", "OpenAI", pass),
			},
			"inv-2",
			&factsv1alpha1.PlanReview_Counts{
				Pass: 1, Models: roles, OtherMakerPass: 1, PassMakers: 1, OtherMakerPassMakers: 1,
				Makers: []string{"OpenAI"}, WorkMakers: []string{"Anthropic"},
			},
		},
		{
			"a planning run of another plan is not work",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"), added(t, 2, "plan-b"),
				requested(t, 3, "plan-a", "inv-1", planning), madeBy(t, 4, "inv-1", "Anthropic", plan),
				requested(t, 5, "plan-b", "inv-2", planning), madeBy(t, 6, "inv-2", "OpenAI", plan),
				fired(t, 7, "plan-a", "planReview"),
				reviewRequested(t, 8, "plan-a", "inv-3", planReviewMessage), madeBy(t, 9, "inv-3", "OpenAI", pass),
			},
			"inv-3",
			&factsv1alpha1.PlanReview_Counts{
				Pass: 1, Models: roles, OtherMakerPass: 1, PassMakers: 1, OtherMakerPassMakers: 1,
				Makers: []string{"OpenAI"}, WorkMakers: []string{"Anthropic"},
			},
		},
		{
			"a planning run in an earlier round still counts as work, and a check does not",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", planning), madeBy(t, 3, "inv-1", "Anthropic", plan),
				fired(t, 4, "plan-a", "spec"),
				requested(t, 5, "plan-a", "inv-2", specCheckMessage), madeBy(t, 6, "inv-2", "OpenAI", nil),
				fired(t, 7, "plan-a", "planReview"),
				reviewRequested(t, 8, "plan-a", "inv-3", planReviewMessage), madeBy(t, 9, "inv-3", "OpenAI", pass),
			},
			"inv-3",
			&factsv1alpha1.PlanReview_Counts{
				Pass: 1, Models: roles, OtherMakerPass: 1, PassMakers: 1, OtherMakerPassMakers: 1,
				Makers: []string{"OpenAI"}, WorkMakers: []string{"Anthropic"},
			},
		},
		{
			"a planning run requested after the review is not work",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", planning), madeBy(t, 3, "inv-1", "Anthropic", plan),
				fired(t, 4, "plan-a", "planReview"),
				reviewRequested(t, 5, "plan-a", "inv-2", planReviewMessage), madeBy(t, 6, "inv-2", "OpenAI", pass),
				requested(t, 7, "plan-a", "inv-3", planning), madeBy(t, 8, "inv-3", "OpenAI", plan),
			},
			"inv-2",
			&factsv1alpha1.PlanReview_Counts{
				Pass: 1, Models: roles, OtherMakerPass: 1, PassMakers: 1, OtherMakerPassMakers: 1,
				Makers: []string{"OpenAI"}, WorkMakers: []string{"Anthropic"},
			},
		},
		{
			"two reviews, one from another maker",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", planning), madeBy(t, 3, "inv-1", "Anthropic", plan),
				fired(t, 4, "plan-a", "planReview"),
				reviewRequested(t, 5, "plan-a", "inv-2", planReviewMessage), madeBy(t, 6, "inv-2", "Anthropic", pass),
				reviewRequested(t, 7, "plan-a", "inv-3", planReviewMessage), madeBy(t, 8, "inv-3", "OpenAI", pass),
			},
			"inv-3",
			&factsv1alpha1.PlanReview_Counts{
				Pass: 2, Models: []string{"plan-reviewer", "plan-reviewer"}, OtherMakerPass: 1, PassMakers: 2, OtherMakerPassMakers: 1,
				Makers: []string{"Anthropic", "OpenAI"}, WorkMakers: []string{"Anthropic"},
			},
		},
		{
			"a failing review from another maker counts as neither passing nor from another maker",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", planning), madeBy(t, 3, "inv-1", "Anthropic", plan),
				fired(t, 4, "plan-a", "planReview"),
				reviewRequested(t, 5, "plan-a", "inv-2", planReviewMessage), madeBy(t, 6, "inv-2", "OpenAI", fail),
			},
			"inv-2",
			&factsv1alpha1.PlanReview_Counts{Fail: 1, Models: roles, Makers: []string{"OpenAI"}, WorkMakers: []string{"Anthropic"}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := project(t, p, keys(tt.inv), tt.log); !proto.Equal(got, reviewCounts(tt.want)) {
				t.Errorf("plan.review = %v, want %v", got, reviewCounts(tt.want))
			}
		})
	}
}

// Verifies: MKR-002, MKR-003
func TestConformanceAuditNamesTheMakersOfTheAuditsAndOfTheImplementingRuns(t *testing.T) {
	t.Parallel()
	p := byFact(t, "conformance.audit")
	pass := verdict(eventsv1alpha1.VerdictRecorded_VERDICT_PASS)
	impl := &workflowv1alpha1.ImplementationOutput{Summary: "s"}
	want := func(c *factsv1alpha1.ConformanceAudit_Counts) *factsv1alpha1.ConformanceAudit {
		c.Models = make([]string, c.Pass+c.Fail)
		for i := range c.Models {
			c.Models[i] = "auditor"
		}
		return &factsv1alpha1.ConformanceAudit{Plan: "plan-a", Tree: "tree-1", Value: c}
	}
	for _, tt := range []struct {
		name string
		log  []*cloudeventsv1.CloudEvent
		inv  string
		want *factsv1alpha1.ConformanceAudit_Counts
	}{
		{
			"two audits from the same other maker",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", implementing), madeBy(t, 3, "inv-1", "Anthropic", impl),
				fired(t, 4, "plan-a", "conformance"),
				auditRequested(t, 5, "plan-a", "inv-2", "tree-1"), madeBy(t, 6, "inv-2", "OpenAI", pass),
				auditRequested(t, 7, "plan-a", "inv-3", "tree-1"), madeBy(t, 8, "inv-3", "OpenAI", pass),
			},
			"inv-3",
			&factsv1alpha1.ConformanceAudit_Counts{
				Pass: 2, OtherMakerPass: 2, PassMakers: 1, OtherMakerPassMakers: 1,
				Makers: []string{"OpenAI"}, WorkMakers: []string{"Anthropic"},
			},
		},
		{
			"implementing runs of two makers",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", implementing), madeBy(t, 3, "inv-1", "Anthropic", impl),
				requested(t, 4, "plan-a", "inv-2", implementing), madeBy(t, 5, "inv-2", "OpenAI", impl),
				fired(t, 6, "plan-a", "conformance"),
				auditRequested(t, 7, "plan-a", "inv-3", "tree-1"), madeBy(t, 8, "inv-3", "OpenAI", pass),
			},
			"inv-3",
			&factsv1alpha1.ConformanceAudit_Counts{
				Pass: 1, PassMakers: 1, Makers: []string{"OpenAI"}, WorkMakers: []string{"Anthropic", "OpenAI"},
			},
		},
		{
			"no implementing run before the audit",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", planning), madeBy(t, 3, "inv-1", "Anthropic", &workflowv1alpha1.PlanningOutput{Plan: "p"}),
				fired(t, 4, "plan-a", "conformance"),
				auditRequested(t, 5, "plan-a", "inv-2", "tree-1"), madeBy(t, 6, "inv-2", "OpenAI", pass),
			},
			"inv-2",
			&factsv1alpha1.ConformanceAudit_Counts{Pass: 1, PassMakers: 1, Makers: []string{"OpenAI"}},
		},
		{
			"an audit that recorded no maker",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", implementing), madeBy(t, 3, "inv-1", "Anthropic", impl),
				fired(t, 4, "plan-a", "conformance"),
				auditRequested(t, 5, "plan-a", "inv-2", "tree-1"), madeBy(t, 6, "inv-2", "", pass),
			},
			"inv-2",
			&factsv1alpha1.ConformanceAudit_Counts{Pass: 1, WorkMakers: []string{"Anthropic"}},
		},
		{
			"an implementing run in an earlier round still counts as work",
			[]*cloudeventsv1.CloudEvent{
				added(t, 1, "plan-a"),
				requested(t, 2, "plan-a", "inv-1", implementing), madeBy(t, 3, "inv-1", "Anthropic", impl),
				fired(t, 4, "plan-a", "conformance"),
				auditRequested(t, 5, "plan-a", "inv-2", "tree-1"), madeBy(t, 6, "inv-2", "OpenAI", verdict(eventsv1alpha1.VerdictRecorded_VERDICT_FAIL)),
				fired(t, 7, "plan-a", "scope"),
				requested(t, 8, "plan-a", "inv-3", specCheckMessage), madeBy(t, 9, "inv-3", "OpenAI", nil),
				fired(t, 10, "plan-a", "conformance"),
				auditRequested(t, 11, "plan-a", "inv-4", "tree-1"), madeBy(t, 12, "inv-4", "OpenAI", pass),
			},
			"inv-4",
			&factsv1alpha1.ConformanceAudit_Counts{
				Pass: 1, OtherMakerPass: 1, PassMakers: 1, OtherMakerPassMakers: 1,
				Makers: []string{"OpenAI"}, WorkMakers: []string{"Anthropic"},
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := project(t, p, auditKeys(tt.inv), tt.log); !proto.Equal(got, want(tt.want)) {
				t.Errorf("conformance.audit = %v, want %v", got, want(tt.want))
			}
		})
	}
}

// Verifies: MKR-002, MKR-004
func TestAmbiguityOpinionsNameTheMakerOfTheSecondOpinion(t *testing.T) {
	t.Parallel()
	p := byFact(t, "ambiguity.opinions")
	plan := &workflowv1alpha1.PlanningOutput{Plan: "p", Questions: []*workflowv1alpha1.PlanningOutput_Question{{Id: "q1", Text: "a?", AgentAnswer: "a"}}}
	opinion := &workflowv1alpha1.SecondOpinion{Answers: []*workflowv1alpha1.SecondOpinion_Answer{{QuestionId: "q1", Answer: "a", Evidence: proof()}}}
	run := func(planner, second string) []*cloudeventsv1.CloudEvent {
		return []*cloudeventsv1.CloudEvent{
			added(t, 1, "plan-a"),
			requested(t, 2, "plan-a", "inv-1", planning), madeBy(t, 3, "inv-1", planner, plan),
			secondOpinionRequested(t, 4, "inv-2"), madeBy(t, 5, "inv-2", second, opinion),
			compareRequested(t, 6, "plan-a", "inv-3"), madeBy(t, 7, "inv-3", "Anthropic", compared(map[string]bool{"q1": true})),
		}
	}
	want := func(from bool, makers, work []string) *factsv1alpha1.AmbiguityOpinions {
		return &factsv1alpha1.AmbiguityOpinions{Plan: "plan-a", Invocation: "inv-3", Value: &factsv1alpha1.AmbiguityOpinions_Opinions{
			Questions: 1, Disagreed: []string{}, Models: []string{"second-opinion", "comparer"}, FromOtherMaker: from, Makers: makers, WorkMakers: work,
		}}
	}
	keys := projections.Keys{Plan: "plan-a", Invocation: "inv-3"}
	for _, tt := range []struct {
		name string
		log  []*cloudeventsv1.CloudEvent
		want *factsv1alpha1.AmbiguityOpinions
	}{
		{"a second opinion from another maker", run("Anthropic", "OpenAI"), want(true, []string{"OpenAI"}, []string{"Anthropic"})},
		{"a second opinion from the same maker", run("Anthropic", "Anthropic"), want(false, []string{"Anthropic"}, []string{"Anthropic"})},
		{"a second opinion that recorded no maker", run("Anthropic", ""), want(false, nil, []string{"Anthropic"})},
		{"a planning run that recorded no maker", run("", "OpenAI"), want(false, []string{"OpenAI"}, nil)},
		{"a planning run after a fallback to the second opinion's maker", run("OpenAI", "OpenAI"), want(false, []string{"OpenAI"}, []string{"OpenAI"})},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := project(t, p, keys, tt.log); !proto.Equal(got, tt.want) {
				t.Errorf("ambiguity.opinions = %v, want %v", got, tt.want)
			}
		})
	}
	t.Run("a planning run requested after the second opinion is not work", func(t *testing.T) {
		t.Parallel()
		// The later planning run asks a question with new text, so that it is not
		// one that the second opinion already answered (decision 0601).
		again := &workflowv1alpha1.PlanningOutput{Plan: "p", Questions: []*workflowv1alpha1.PlanningOutput_Question{{Id: "q1", Text: "b?", AgentAnswer: "b"}}}
		log := slices.Insert(run("Anthropic", "OpenAI"), 5, requested(t, 8, "plan-a", "inv-4", planning), madeBy(t, 9, "inv-4", "OpenAI", again))
		expected := want(true, []string{"OpenAI"}, []string{"Anthropic"})
		if got := project(t, p, keys, log); !proto.Equal(got, expected) {
			t.Errorf("ambiguity.opinions = %v, want %v", got, expected)
		}
	})
}
