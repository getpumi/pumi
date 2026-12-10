// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"strings"
	"testing"

	"getpumi.dev/pumi/api/events"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
)

// epicPoints is the list of points of a refinement check's output: one passing
// point with a quote of the epic narrative of completeEpic, which the runner
// checks (judging-evidence EVD-002).
const epicPoints = `"points":[{"point":"Each piece belongs.","outcome":"OUTCOME_PASS","evidence":[` +
	`{"handoffQuote":{"part":"PART_EPIC_NARRATIVE","text":"A groomed epic reaches Pumi as a story."}}]}]`

// The outputs of the refinement check that the tests below have the test
// adapter report, as protojson. The quotes are parts of completeEpic.
const (
	// checkAccepts passes the epic with a note for planning.
	checkAccepts = `{"verdict":"VERDICT_PASS","reason":"Each piece belongs to the story.","notes":["The term story is not defined."],` + epicPoints + `}`
	// checkSendsBack sends the epic back with a contradiction that quotes
	// the epic narrative and a sub-narrative.
	checkSendsBack = `{"verdict":"VERDICT_SEND_BACK","reason":"Two parts cannot both hold.","findings":[{"kind":"KIND_CONTRADICTION",` +
		`"quotes":[{"part":"PART_EPIC_NARRATIVE","text":"A groomed epic reaches Pumi as a story."},` +
		`{"part":"PART_SUB_NARRATIVE","subNarrative":"Handing over","text":"A person gives the epic to Pumi."}],` +
		`"planCouldNot":"A plan could not serve both parts."}],"notes":["The background is short."],` + epicPoints + `}`
	// checkQuotesOtherWhiteSpace sends the epic back with a quote of the
	// epic narrative whose white space differs from the document's.
	checkQuotesOtherWhiteSpace = `{"verdict":"VERDICT_SEND_BACK","findings":[{"kind":"KIND_GAP",` +
		`"quotes":[{"part":"PART_EPIC_NARRATIVE","text":"A groomed  epic\nreaches Pumi as a story."}],` +
		`"planCouldNot":"No plan serves this part."}],` + epicPoints + `}`
	// checkQuotesWhatTheDocumentDoesNotHold sends the epic back with a quote
	// that the document does not hold.
	checkQuotesWhatTheDocumentDoesNotHold = `{"verdict":"VERDICT_SEND_BACK","findings":[{"kind":"KIND_GAP",` +
		`"quotes":[{"part":"PART_EPIC_NARRATIVE","text":"Pumi builds the plans at once."}],"planCouldNot":"No plan serves this part."}],` + epicPoints + `}`
	// checkQuotesTheWrongPart sends the epic back with a quote of the
	// background that names the epic narrative.
	checkQuotesTheWrongPart = `{"verdict":"VERDICT_SEND_BACK","findings":[{"kind":"KIND_GAP",` +
		`"quotes":[{"part":"PART_EPIC_NARRATIVE","text":"Grooming happens outside Pumi."}],"planCouldNot":"No plan serves this part."}],` + epicPoints + `}`
	// checkGivesNoVerdict reports neither a pass nor a send-back.
	checkGivesNoVerdict = `{"reason":"I could not decide.",` + epicPoints + `}`
	// checkAcceptsWithAFinding passes the epic but holds a finding.
	checkAcceptsWithAFinding = `{"verdict":"VERDICT_PASS","findings":[{"kind":"KIND_GAP",` +
		`"quotes":[{"part":"PART_EPIC_NARRATIVE","text":"A groomed epic reaches Pumi as a story."}],"planCouldNot":"No plan serves this part."}],` + epicPoints + `}`
)

// checkClone returns a running clone whose test adapter reports output as
// the result of every invocation, with the epic completeEpic handed over
// as the track epic.
func checkClone(t *testing.T, output string) (*commandClone, *running) {
	t.Helper()
	setenv(t, testAdapterOutput, output)
	c := newCommandClone(t, "tracks", adapterReportsOutput)
	r := c.start()
	c.must("refine", "--track", "epic", writeEpic(t, "epic.md", completeEpic))
	return c, r
}

// plansAdded returns the plans that the clone's log adds.
func (c *commandClone) plansAdded() []string {
	c.t.Helper()
	var plans []string
	for _, e := range ofType(c.log(), events.TypePlanAdded) {
		plans = append(plans, dataOf(c.t, e, &eventsv1alpha1.PlanAdded{}).GetPlan())
	}
	return plans
}

// checkStatus checks that pumi status writes each of want.
func (c *commandClone) checkStatus(want ...string) {
	c.t.Helper()
	out := c.must("status", "--config", c.config)
	for _, w := range want {
		if !strings.Contains(out, w) {
			c.t.Errorf("pumi status wrote\n%s\nwant it to hold %q", out, w)
		}
	}
}

// Verifies: HND-004, NCK-003
func TestARefinementCheckThatPassesWithANote(t *testing.T) {
	t.Parallel()
	c, r := checkClone(t, checkAccepts)
	c.waitState(r, "refine-epic", "refining")
	c.checkStatus("Refinement check: refine-epic (invocation refine-epic/1)", "Verdict: pass",
		"Notes for planning:\n- The term story is not defined.")
	c.must("cancel", "refine-epic")
	c.waitState(r, "refine-epic", "sent-back")
}

// Verifies: NCK-005, NCK-007
func TestARefinementCheckThatSendsTheEpicBack(t *testing.T) {
	t.Parallel()
	c, r := checkClone(t, checkSendsBack)
	c.waitState(r, "refine-epic", "sent-back")
	if plans := c.plansAdded(); len(plans) != 1 || plans[0] != "refine-epic" {
		t.Errorf("the log adds the plans %v, want only refine-epic", plans)
	}
	c.checkStatus(
		"Verdict: send back",
		"Reason: Two parts cannot both hold.",
		"- contradiction",
		`Quote (the epic narrative): "A groomed epic reaches Pumi as a story."`,
		`Quote (the narrative of the sub-narrative "Handing over"): "A person gives the epic to Pumi."`,
		"A plan could not: A plan could not serve both parts.",
		"Notes for planning:\n- The background is short.",
	)
}

// Verifies: NCK-007
func TestARefinementCheckQuoteWithOtherWhiteSpace(t *testing.T) {
	t.Parallel()
	c, r := checkClone(t, checkQuotesOtherWhiteSpace)
	c.waitState(r, "refine-epic", "sent-back")
}

// Verifies: NCK-007, NCK-008
func TestARefinementCheckThatDoesNotHoldEscalates(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, output string }{
		{"a quote that the document does not hold", checkQuotesWhatTheDocumentDoesNotHold},
		{"a quote that names the wrong part", checkQuotesTheWrongPart},
		{"no verdict", checkGivesNoVerdict},
		{"a pass with a finding", checkAcceptsWithAFinding},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, r := checkClone(t, tc.output)
			row := c.waitState(r, "refine-epic", "check-escalated")
			if row.escalation == "" {
				t.Errorf("pumi status shows refine-epic in check-escalated with no open escalation")
			}
		})
	}
}

// Verifies: NCK-008
func TestAnAnswerRunsTheRefinementCheckAgain(t *testing.T) {
	t.Parallel()
	c, r := checkClone(t, checkGivesNoVerdict)
	c.waitState(r, "refine-epic", "check-escalated")
	c.must("answer", "refine-epic", "Check", "again.")
	c.waitRequested(r, "refine-epic/2")
	c.waitState(r, "refine-epic", "check-escalated")
}
