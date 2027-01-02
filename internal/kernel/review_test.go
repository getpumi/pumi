// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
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
	t.Parallel()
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
// Verifies: PRQ-004, PRQ-005, MSG-001
func TestPlanReviewGetsThePlanningOutputWithItsChanges(t *testing.T) {
	t.Parallel()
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
	planned(t, k, r, `{"title":"Adds X","plan":"Build it.","declaredPaths":["internal/a/**"],"changes":[`+
		`{"id":"c1","part":"PART_DEFINITION_OF_DONE","change":"Also cover\nB.","reason":"B is needed.","decision":"0277"},`+
		`{"id":"c2","change":"Use the log.","reason":"It is there."}]}`)
	want := strings.Join([]string{
		"",
		"## The planning output",
		"",
		"The title:",
		"",
		"> Adds X",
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

// TestPlanReviewSeesTheTitleThatForm31Publishes: plan review is given the title
// that the plan's head commit gets, and is told when that is not the one the
// planning output gave.
//
// Verifies: MSG-001, MSG-002
func TestPlanReviewSeesTheTitleThatForm31Publishes(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ title, want string }{
		"a title that starts like a trailer": {
			"kernel: names X",
			"The title:\n\n> Plan p1\n\nForm 31 publishes the title above, because the planning output's title is empty or starts like a trailer. The planning output gave:\n\n> kernel: names X\n\nThe plan:\n",
		},
		"no title": {
			"",
			"The title:\n\n> Plan p1\n\nForm 31 publishes the title above, because the planning output's title is empty or starts like a trailer. The planning output gave:\n\n> none\n\nThe plan:\n",
		},
		"a title on two lines": {"Adds X\n  and Y ", "The title:\n\n> Adds X and Y\n\nThe plan:\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
			planned(t, k, r, `{"title":`+strconv.Quote(tc.title)+`,"plan":"Build it."}`)
			if got := taskOfState(t, k, r, "plan-review"); !strings.Contains(got, tc.want) {
				t.Errorf("the plan review's task =\n%s\nwant it to hold\n%s", got, tc.want)
			}
		})
	}
}

// TestPlanReviewIsToldOfTheChangesALaterPlanningLeftOut:each change of an
// earlier planning output that a later one leaves out or words otherwise is
// listed to plan review as withdrawn, below the changes it answers, until a
// later output makes it again (decision 0457).
func TestPlanReviewIsToldOfTheChangesALaterPlanningLeftOut(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	const heading = "The changes that an earlier planning output made and the last one left out or worded otherwise, which the plan no longer makes:"
	planned(t, k, r, `{"plan":"Build it.","changes":[`+
		`{"id":"c1","part":"PART_BACKGROUND","change":"Quote the handoff.","reason":"Judges read it."},`+
		`{"id":"c2","change":"Use the log.","reason":"It is there."}]}`)
	if got := taskOfState(t, k, r, "plan-review"); strings.Contains(got, heading) {
		t.Errorf("the plan review's task after the first planning lists withdrawn changes:\n%s", got)
	}
	planned(t, k, r, `{"plan":"Build it again.","changes":[{"id":"c2","change":"Use the log, worded otherwise.","reason":"It is there."}]}`)
	want := strings.Join([]string{
		"",
		heading,
		"",
		"- `c1`: background: Quote the handoff.; reason: Judges read it.; not to a recorded decision",
		"- `c2`: background: Use the log.; reason: It is there.; not to a recorded decision",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "plan-review"); !strings.Contains(got, want) {
		t.Errorf("the plan review's task after a planning that left changes out =\n%s\nwant it to hold\n%s", got, want)
	}
	planned(t, k, r, `{"plan":"Build it a third time.","changes":[`+
		`{"id":"c1","part":"PART_BACKGROUND","change":"Quote the handoff.","reason":"Judges read it."}]}`)
	want = strings.Join([]string{
		"",
		heading,
		"",
		"- `c2`: background: Use the log.; reason: It is there.; not to a recorded decision",
		"- `c2`: background: Use the log, worded otherwise.; reason: It is there.; not to a recorded decision",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "plan-review"); !strings.Contains(got, want) {
		t.Errorf("the plan review's task after a planning that made c1 again =\n%s\nwant it to hold\n%s", got, want)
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	follow(t, k, &eventsv1alpha1.TransitionFired{Plan: "p1", FromState: "plan-review-escalated", ToState: "implementing", Trigger: "dev.form31.override.recorded"}, "override")
	if got, want := documentOfState(t, k, r, "implementing").GetFixedPaths(), []string{"openspec/changes/p1/specs/**"}; !slices.Equal(got, want) {
		t.Errorf("the fixed paths after an override of plan review = %q, want %q", got, want)
	}
}

// TestPlanningAfterPlanReviewGetsItsReasons: after plan review fails the plan,
// the next planning task lists the reason of each failing review since the
// last planning output and the reason of each listed change that a review did
// not agree with, a change with no answer included, or says none were given; a
// new planning output starts again with no reasons (decision 0388).
func TestPlanningAfterPlanReviewGetsItsReasons(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	planned(t, k, r, `{"plan":"Build it.","changes":[{"id":"c1","change":"A."},{"id":"c2","change":"B."},{"id":"c3","change":"C."}]}`)
	if got := taskOfState(t, k, r, "planning"); strings.Contains(got, "## Plan review's reasons") {
		t.Errorf("the planning task before any plan review holds its reasons:\n%s", got)
	}
	result(t, k, r, "plan-review", `{"verdict":"VERDICT_PASS","reason":"Good.",`+provedJSON+`,"agreements":[`+
		`{"changeId":"c1","agrees":true,"reason":"Fine.",`+proofJSON+`},{"changeId":"c2","agrees":true,`+proofJSON+`},{"changeId":"c3","agrees":true,`+proofJSON+`}]}`)
	if got := taskOfState(t, k, r, "planning"); strings.Contains(got, "## Plan review's reasons") {
		t.Errorf("the planning task after a passing review that agreed with every change holds reasons:\n%s", got)
	}
	// A passing review that does not agree with a change also gives its
	// reasons, each on one line, or says it gave none.
	planned(t, k, r, `{"plan":"Build it.","changes":[{"id":"c1","change":"A."},{"id":"c2","change":"B."}]}`)
	result(t, k, r, "plan-review", `{"verdict":"VERDICT_PASS","reason":"Good.",`+provedJSON+`,"agreements":[`+
		`{"changeId":"c1","agrees":false,"reason":"Not\nwanted."},{"changeId":"c2","agrees":false}]}`)
	passing := strings.Join([]string{
		"",
		"## Plan review's reasons",
		"",
		"Plan review did not agree with the plan as the last planning reported it. Address each reason in the change, then report the plan again:",
		"",
		"- the change `c1`: Not wanted.",
		"- the change `c2`: no reason given",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "planning"); !strings.HasSuffix(got, passing) {
		t.Errorf("the planning task after a passing review that disagreed =\n%s\nwant it to end with\n%s", got, passing)
	}
	planned(t, k, r, `{"plan":"Build it.","changes":[{"id":"c1","change":"A."},{"id":"c2","change":"B."},{"id":"c3","change":"C."}]}`)
	result(t, k, r, "plan-review", `{"verdict":"VERDICT_FAIL","reason":"Task 2.2 declares no test.","agreements":[`+
		`{"changeId":"c1","agrees":true,"reason":"Fine.",`+proofJSON+`},{"changeId":"c2","agrees":false,"reason":"Not in the narrative."}]}`)
	want := strings.Join([]string{
		"",
		"## Plan review's reasons",
		"",
		"Plan review did not agree with the plan as the last planning reported it. Address each reason in the change, then report the plan again:",
		"",
		"- Task 2.2 declares no test.",
		"- the change `c2`: Not in the narrative.",
		"- the change `c3`: plan review gave no answer",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "planning"); !strings.HasSuffix(got, want) {
		t.Errorf("the planning task after a failed plan review =\n%s\nwant it to end with\n%s", got, want)
	}
	for _, state := range []string{"plan-review", "implementing"} {
		if got := taskOfState(t, k, r, state); strings.Contains(got, "## Plan review's reasons") {
			t.Errorf("the task of %s holds plan review's reasons:\n%s", state, got)
		}
	}
	planned(t, k, r, `{"plan":"Build it again."}`)
	if got := taskOfState(t, k, r, "planning"); strings.Contains(got, "## Plan review's reasons") {
		t.Errorf("the planning task after a new planning output holds the earlier reasons:\n%s", got)
	}
	result(t, k, r, "plan-review", `{"verdict":"VERDICT_FAIL"}`)
	if got := taskOfState(t, k, r, "planning"); !strings.Contains(got, "## Plan review's reasons") || !strings.Contains(got, "\n- none given\n") {
		t.Errorf("the planning task after a failed review with no reason =\n%s\nwant it to say none were given", got)
	}
}
