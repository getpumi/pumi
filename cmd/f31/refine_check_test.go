// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
)

// epicNarrative is a quote of the epic narrative of completeEpic, by its unit,
// which the runner resolves (judging-evidence EVD-010).
const epicNarrative = `{"unit":"Epic 15/Epic narrative/1"}`

// epicPoints is the list of points of a refinement check's output: one passing
// point with a quote of the epic narrative.
const epicPoints = `"points":[{"point":"Each piece belongs.","outcome":"OUTCOME_PASS","evidence":[` +
	`{"handoffQuote":` + epicNarrative + `}]}]`

// The outputs of the refinement check that the tests below have the test
// adapter report, as protojson. The quotes name units of completeEpic, and the
// runner writes their text and parts (refinement-check NCK-007).
const (
	// checkAccepts passes the epic with a note for planning.
	checkAccepts = `{"verdict":"VERDICT_PASS","reason":"Each piece belongs to the story.","notes":["The term story is not defined."],` + epicPoints + `}`
	// checkSendsBack sends the epic back with a contradiction that quotes
	// the epic narrative and a sub-narrative.
	checkSendsBack = `{"verdict":"VERDICT_SEND_BACK","reason":"Two parts cannot both hold.","findings":[{"kind":"KIND_CONTRADICTION",` +
		`"quotes":[` + epicNarrative + `,{"unit":"Epic 15/Sub-narratives/Handing over/1"}],` +
		`"planCouldNot":"A plan could not serve both parts."}],"notes":["The background is short."],` + epicPoints + `}`
	// checkQuotesAUnitThatIsNotThere sends the epic back with a quote of a
	// unit that the document does not have.
	checkQuotesAUnitThatIsNotThere = `{"verdict":"VERDICT_SEND_BACK","findings":[{"kind":"KIND_GAP",` +
		`"quotes":[{"unit":"Epic 15/Epic narrative/9"}],"planCouldNot":"No plan serves this part."}],` + epicPoints + `}`
	// checkQuotesNoOnePart sends the epic back with a quote of the
	// sub-narratives' heading, whose text is in no one part.
	checkQuotesNoOnePart = `{"verdict":"VERDICT_SEND_BACK","findings":[{"kind":"KIND_GAP",` +
		`"quotes":[{"unit":"Epic 15/Sub-narratives"}],"planCouldNot":"No plan serves this part."}],` + epicPoints + `}`
	// checkGivesNoVerdict reports neither a pass nor a send-back.
	checkGivesNoVerdict = `{"reason":"I could not decide.",` + epicPoints + `}`
	// checkAcceptsWithAFinding passes the epic but holds a finding.
	checkAcceptsWithAFinding = `{"verdict":"VERDICT_PASS","findings":[{"kind":"KIND_GAP",` +
		`"quotes":[` + epicNarrative + `],"planCouldNot":"No plan serves this part."}],` + epicPoints + `}`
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

// checkStatus checks that f31 status writes each of want.
func (c *commandClone) checkStatus(want ...string) {
	c.t.Helper()
	out := c.must("status", "--config", c.config)
	for _, w := range want {
		if !strings.Contains(out, w) {
			c.t.Errorf("f31 status wrote\n%s\nwant it to hold %q", out, w)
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
		`Quote (the epic narrative): "A groomed epic reaches Form 31 as a story."`,
		`Quote (the narrative of the sub-narrative "Handing over"): "A person gives the epic to Form 31."`,
		"A plan could not: A plan could not serve both parts.",
		"Notes for planning:\n- The background is short.",
	)
}

// Verifies: NCK-007, NCK-008
func TestARefinementCheckThatDoesNotHoldEscalates(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, output string }{
		{"a unit that the document does not have", checkQuotesAUnitThatIsNotThere},
		{"a unit that is in no one part", checkQuotesNoOnePart},
		{"no verdict", checkGivesNoVerdict},
		{"a pass with a finding", checkAcceptsWithAFinding},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, r := checkClone(t, tc.output)
			row := c.waitState(r, "refine-epic", "check-escalated")
			if row.escalation == "" {
				t.Errorf("f31 status shows refine-epic in check-escalated with no open escalation")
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
