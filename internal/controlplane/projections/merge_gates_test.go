// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package projections_test

import (
	"testing"

	"google.golang.org/protobuf/proto"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane/projections"
)

// dcoOutput returns a checking output of the DCO check whose dco.signed is
// value for the head commit commit.
func dcoOutput(commit string, value bool) *workflowv1alpha1.CheckingOutput {
	return &workflowv1alpha1.CheckingOutput{DcoSigned: &factsv1alpha1.DcoSigned{HeadCommit: commit, Value: value}}
}

// Verifies: MRG-005
func TestDcoSignedIsTheLastCheckingOutputOfTheHeadTreeForTheHeadCommit(t *testing.T) {
	t.Parallel()
	p := byFact(t, "dco.signed")
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		added(t, 2, "plan-b"),
		checkingRequested(t, 3, "plan-a", "inv-1", "base"),
		checkingRequested(t, 4, "plan-a", "inv-2", "base"),
		checkingRequested(t, 5, "plan-a", "inv-3", "base"),
		checkingRequested(t, 6, "plan-b", "inv-4", "base"),
		checkingRequested(t, 7, "plan-a", "inv-5", "base"),
		result(t, 8, "inv-1", nil, dcoOutput("h1", false)),
		result(t, 9, "inv-2", nil, dcoOutput("h1", true)),
		result(t, 10, "inv-3", nil, dcoOutput("h2", false)),
		result(t, 11, "inv-4", nil, dcoOutput("h1", false)),
		// A later run of the checks of the same tree, which gives no dco_signed,
		// does not hide the DCO check's.
		result(t, 12, "inv-5", nil, checkingOutput("tree-1", "base", true)),
		// A check that names no head commit gives no fact, also to keys that
		// name none.
		checkingRequested(t, 13, "plan-a", "inv-6", "base"),
		result(t, 14, "inv-6", nil, dcoOutput("", true)),
	}
	for commit, value := range map[string]bool{"h1": true, "h2": false} {
		want := &factsv1alpha1.DcoSigned{HeadCommit: commit, Value: value}
		if got := project(t, p, projections.Keys{Plan: "plan-a", HeadTree: "tree-1", HeadCommit: commit}, log); !proto.Equal(got, want) {
			t.Errorf("dco.signed for %s = %v, want %v", commit, got, want)
		}
	}
	for name, keys := range map[string]projections.Keys{
		"another commit":            {Plan: "plan-a", HeadTree: "tree-1", HeadCommit: "h3"},
		"another tree":              {Plan: "plan-a", HeadTree: "tree-2", HeadCommit: "h1"},
		"another plan":              {Plan: "plan-c", HeadTree: "tree-1", HeadCommit: "h1"},
		"no head commit in the key": {Plan: "plan-a", HeadTree: "tree-1"},
		"no head tree in the key":   {Plan: "plan-a", HeadCommit: "h1"},
	} {
		if got, _ := p.Project(keys, log); got != nil {
			t.Errorf("dco.signed with %s = %v, want no fact", name, got)
		}
	}
}

// ingested returns a check.ingested event of the check for the commit.
func ingested(t *testing.T, n int, commit, check string, result eventsv1alpha1.CheckIngested_Result) *cloudeventsv1.CloudEvent {
	t.Helper()
	return event(t, n, &eventsv1alpha1.CheckIngested{Commit: commit, Check: check, Result: result})
}

// Verifies: MRG-007
func TestOutsideChecksAreTheChecksWhoseLastResultForTheCommitPassed(t *testing.T) {
	t.Parallel()
	p := byFact(t, "outside.checks")
	passed, failed, pending := eventsv1alpha1.CheckIngested_RESULT_PASSED, eventsv1alpha1.CheckIngested_RESULT_FAILED, eventsv1alpha1.CheckIngested_RESULT_PENDING
	log := []*cloudeventsv1.CloudEvent{
		added(t, 1, "plan-a"),
		ingested(t, 2, "c1", "lint", passed),
		ingested(t, 3, "c1", "ci", passed),
		ingested(t, 4, "c1", "ci", failed),
		ingested(t, 5, "c1", "test", pending),
		ingested(t, 6, "c1", "test", passed),
		ingested(t, 7, "c1", "lint", passed),
		ingested(t, 8, "c0", "slow", passed),
		ingested(t, 9, "c1", "other", failed),
		ingested(t, 10, "c1", "later", passed),
		ingested(t, 11, "c1", "later", pending),
	}
	want := &factsv1alpha1.OutsideChecks{HeadCommit: "c1", Value: []string{"lint", "test"}}
	if got := project(t, p, projections.Keys{Plan: "plan-a", HeadCommit: "c1"}, log); !proto.Equal(got, want) {
		t.Errorf("outside.checks for c1 = %v, want %v: passed then failed, and passed then pending, are left out, once each", got, want)
	}
	// Another commit's results are not read.
	if got, want := project(t, p, projections.Keys{Plan: "plan-a", HeadCommit: "c0"}, log), (&factsv1alpha1.OutsideChecks{HeadCommit: "c0", Value: []string{"slow"}}); !proto.Equal(got, want) {
		t.Errorf("outside.checks for c0 = %v, want %v", got, want)
	}
	// A plan that exists with no result for the commit has the empty set.
	if got, want := project(t, p, projections.Keys{Plan: "plan-a", HeadCommit: "c9"}, log), (&factsv1alpha1.OutsideChecks{HeadCommit: "c9"}); !proto.Equal(got, want) {
		t.Errorf("outside.checks for a commit with no result = %v, want the empty set (decision 0174)", got)
	}
	if got := project(t, p, projections.Keys{Plan: "plan-a"}, log); got != nil {
		t.Errorf("outside.checks with no head commit = %v, want no fact", got)
	}
	if got := project(t, p, projections.Keys{Plan: "plan-b", HeadCommit: "c1"}, log); got != nil {
		t.Errorf("outside.checks of a plan that was never added = %v, want no fact", got)
	}
}
