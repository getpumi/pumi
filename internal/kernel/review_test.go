// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"slices"
	"strings"
	"testing"

	"getpumi.dev/pumi/api/events"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
)

// documentOfState returns the invocation document of the next invocation of
// state.
func documentOfState(t *testing.T, k *kernel, r *planRun, state string) *runnerv1alpha1.Invocation {
	t.Helper()
	req, err := r.request(t.Context(), state, k.states[state].GetInvoke(), "cause")
	if err != nil {
		t.Fatal(err)
	}
	var data eventsv1alpha1.InvocationRequested
	if err := unpack(req, &data); err != nil {
		t.Fatal(err)
	}
	doc, err := events.Document(&data)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// TestTheDoorsNarrativesWinOverTheSpecChecks: once the door check has given
// the narratives, a later spec check, which runs on the change as planning
// left it, does not replace them, so that an agent's edit of a Purpose does
// not change the final authority (decision 0333).
//
// Verifies: PRQ-001
func TestTheDoorsNarrativesWinOverTheSpecChecks(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	result(t, k, r, "door", `{"narrativesValid":{"value":true},"changeNarrative":"From the door.","capabilityNarratives":{"a":"Door a."}}`)
	result(t, k, r, "spec", `{"specValid":{"value":true},"changeNarrative":"Edited while planning.","capabilityNarratives":{"a":"Edited a."}}`)
	got := taskOfState(t, k, r, "plan-review")
	if !strings.Contains(got, "> From the door.\n") || !strings.Contains(got, "> Door a.\n") || strings.Contains(got, "Edited") {
		t.Errorf("the plan review's task =\n%s\nwant only the door's narratives", got)
	}
}

// TestPlanReviewGetsThePlanningOutputWithItsChanges: the state that asks for
// the planning output, which in the first workflow is plan review, gets the
// plan, the declared paths and each listed change by its id; an unspecified
// part reads as the background (decisions 0326 and 0332).
//
// Verifies: PRQ-004, PRQ-005
func TestPlanReviewGetsThePlanningOutputWithItsChanges(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	var asking []string
	for name, inv := range agentStates(t, k.cfg.Workflow) {
		if inv.GetPlanningOutput() {
			asking = append(asking, name)
		}
	}
	if want := []string{"plan-review"}; !slices.Equal(asking, want) {
		t.Fatalf("the states that ask for the planning output are %v, want %v", asking, want)
	}
	before := "\n## The planning output\n\n- none yet: the plan has no planning output\n"
	if got := taskOfState(t, k, r, "plan-review"); !strings.Contains(got, before) {
		t.Errorf("the plan review's task before planning =\n%s\nwant it to hold\n%s", got, before)
	}
	planned(t, k, r, `{"plan":"Build it.","declaredPaths":["internal/a/**"],"changes":[`+
		`{"id":"c1","part":"PART_DEFINITION_OF_DONE","change":"Also cover\nB.","reason":"B is needed.","decision":"0277"},`+
		`{"id":"c2","change":"Use the log.","reason":"It is there."}]}`)
	want := strings.Join([]string{
		"",
		"## The planning output",
		"",
		"The plan:",
		"",
		"> Build it.",
		"",
		"The declared paths:",
		"",
		"- `internal/a/**`",
		"",
		"The plan's changes to its rough definition of done and to its background, each to be answered by its id:",
		"",
		"- `c1`: definition of done: Also cover B.; reason: B is needed.; to the recorded decision 0277",
		"- `c2`: background: Use the log.; reason: It is there.; not to a recorded decision",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "plan-review"); !strings.Contains(got, want) {
		t.Errorf("the plan review's task after planning =\n%s\nwant it to hold\n%s", got, want)
	}
	for _, state := range []string{"planning", "implementing", "conformance-audit"} {
		if got := taskOfState(t, k, r, state); strings.Contains(got, "## The planning output") {
			t.Errorf("the task of %s holds the planning output:\n%s", state, got)
		}
	}
}

// TestPlanningAfterAFailedSpecCheckGetsTheFindings: when the spec check of
// the change as planning left it fails, the next planning task lists the
// check's findings, or says it gave none, also when spec.valid is for
// another tree, for which the gate denies; after a spec check valid for its
// tree it lists none (decisions 0300, 0318 and 0331).
//
// Verifies: PRQ-002
func TestPlanningAfterAFailedSpecCheckGetsTheFindings(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	if got := taskOfState(t, k, r, "planning"); strings.Contains(got, "## The spec gate's findings") {
		t.Errorf("the first planning task holds findings:\n%s", got)
	}
	result(t, k, r, "spec", `{"specValid":{"value":false},"findings":["plan-requirements/spec.md: requirement\n  has no scenario"," "]}`)
	want := strings.Join([]string{
		"",
		"## The spec gate's findings",
		"",
		"The spec gate failed the change as the last planning left it. Fix each finding in the change, then report the plan again:",
		"",
		"- plan-requirements/spec.md: requirement",
		"",
		"        has no scenario",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "planning"); !strings.HasSuffix(got, want) {
		t.Errorf("the planning task after a failed spec check =\n%s\nwant it to end with\n%s", got, want)
	}
	if got := taskOfState(t, k, r, "plan-review"); strings.Contains(got, "## The spec gate's findings") {
		t.Errorf("the plan review's task holds the findings:\n%s", got)
	}
	result(t, k, r, "spec", `{"specValid":{"value":false}}`)
	if got := taskOfState(t, k, r, "planning"); !strings.Contains(got, "\n- none given\n") {
		t.Errorf("the planning task after a failed spec check with no findings =\n%s\nwant it to say none were given", got)
	}
	result(t, k, r, "spec", `{"specValid":{"tree":"tree-9","value":true}}`)
	if got := taskOfState(t, k, r, "planning"); !strings.Contains(got, "\n- none given\n") {
		t.Errorf("the planning task after a spec check valid for another tree =\n%s\nwant the findings section", got)
	}
	result(t, k, r, "spec", `{"specValid":{"tree":"`+inputTree+`","value":true}}`)
	if got := taskOfState(t, k, r, "planning"); strings.Contains(got, "## The spec gate's findings") {
		t.Errorf("the planning task after a valid spec check holds findings:\n%s", got)
	}
}

// TestAgentRunsAfterPlanReviewMayNotWriteTheRequirements: once the plan has
// fired a planReview transition, also one fired before a restart, which the
// kernel finds by its states and trigger, every agent run of the plan names
// the change's spec deltas as fixed paths, and a check never does (decision
// 0328).
//
// Verifies: PRQ-003
func TestAgentRunsAfterPlanReviewMayNotWriteTheRequirements(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	if got := documentOfState(t, k, r, "implementing").GetFixedPaths(); len(got) != 0 {
		t.Errorf("the fixed paths before plan review = %q, want none", got)
	}
	follow(t, k, &eventsv1alpha1.TransitionFired{Plan: "p1", FromState: "plan-review", ToState: "planning", Trigger: "result"}, "retry")
	if got := documentOfState(t, k, r, "implementing").GetFixedPaths(); len(got) != 0 {
		t.Errorf("the fixed paths after a retry of plan review = %q, want none", got)
	}
	follow(t, k, &eventsv1alpha1.TransitionFired{Plan: "p1", FromState: "plan-review", ToState: "implementing", Trigger: "result"}, "passed")
	want := []string{"openspec/changes/p1/specs/**"}
	for _, state := range []string{"implementing", "planning", "conformance-audit"} {
		if got := documentOfState(t, k, r, state).GetFixedPaths(); !slices.Equal(got, want) {
			t.Errorf("the fixed paths of %s after plan review = %q, want %q", state, got, want)
		}
	}
	for _, state := range []string{"archiving", "spec", "checking"} {
		if got := documentOfState(t, k, r, state).GetFixedPaths(); len(got) != 0 {
			t.Errorf("the fixed paths of the check %s = %q, want none", state, got)
		}
	}
}

// TestAnOverrideOfPlanReviewAlsoFixesTheRequirements: a person's override
// of the plan review gate fires a planReview transition too, after which the
// requirements are fixed (decision 0328).
//
// Verifies: PRQ-003
func TestAnOverrideOfPlanReviewAlsoFixesTheRequirements(t *testing.T) {
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	follow(t, k, &eventsv1alpha1.TransitionFired{Plan: "p1", FromState: "plan-review-escalated", ToState: "implementing", Trigger: "dev.getpumi.override.recorded"}, "override")
	if got, want := documentOfState(t, k, r, "implementing").GetFixedPaths(), []string{"openspec/changes/p1/specs/**"}; !slices.Equal(got, want) {
		t.Errorf("the fixed paths after an override of plan review = %q, want %q", got, want)
	}
}
