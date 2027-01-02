// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"encoding/json"
	"fmt"
	"io"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
)

// refinementCheckName is the full name of the output message of the check of
// a refinement plan.
const refinementCheckName = "form31.workflow.v1alpha1.RefinementCheckOutput"

// checkResult is the result of the last check invocation of a refinement
// plan, as f31 status shows it (requirement NCK-005).
type checkResult struct {
	// invocation is the check's invocation.
	invocation string
	// out is the check's output, or nil when it does not parse; err says why.
	out *checkOutput
	err error
}

// checkOutput is the output of a refinement check,
// form31.workflow.v1alpha1.RefinementCheckOutput, as protojson writes it. The
// CLI reads it with encoding/json, as it reads a planning output's changes,
// because its component allowlist has no third-party module (decision 0064).
type checkOutput struct {
	Verdict  string         `json:"verdict"`
	Reason   string         `json:"reason"`
	Findings []checkFinding `json:"findings"`
	Notes    []string       `json:"notes"`
}

// checkFinding is one finding of a refinement check.
type checkFinding struct {
	Kind         string       `json:"kind"`
	Quotes       []checkQuote `json:"quotes"`
	PlanCouldNot string       `json:"planCouldNot"`
}

// checkQuote is one quote of a finding.
type checkQuote struct {
	Part         string `json:"part"`
	SubNarrative string `json:"subNarrative"`
	Text         string `json:"text"`
}

// readCheckRequest notes that the invocation d of the plan is a refinement
// check when its document says so. A new check invocation replaces the
// result of the one before it, so that f31 status shows only the last.
func (p *plan) readCheckRequest(d *eventsv1alpha1.InvocationRequested, output string) {
	if output != refinementCheckName {
		return
	}
	if p.checks == nil {
		p.checks = map[string]bool{}
	}
	p.checks[d.GetInvocation()] = true
	p.check = nil
}

// readCheckResult keeps the output of the result d of one of the plan's
// refinement checks, which replaces the result of an earlier one. An output
// that does not parse is kept as an error, which f31 status shows.
func (p *plan) readCheckResult(d *eventsv1alpha1.InvocationResult) {
	if !p.checks[d.GetInvocation()] {
		return
	}
	res := &checkResult{invocation: d.GetInvocation()}
	out := &checkOutput{}
	if err := json.Unmarshal([]byte(d.GetOutput()), out); err != nil {
		res.err = err
	} else {
		res.out = out
	}
	p.check = res
}

// writeRefinementCheck writes, after an empty line, what the last check of the
// refinement plan p reported (requirement NCK-005): its verdict and reason, for
// each finding its kind, each part it quotes with where the part is from and
// what a plan could not do, and then the notes for planning. A check whose
// output does not parse, or that gave no verdict, shows the verdict none.
func writeRefinementCheck(w io.Writer, p *plan) {
	res := p.check
	_, _ = fmt.Fprintf(w, "\nRefinement check: %s (invocation %s)\n", p.name, res.invocation)
	if res.out == nil {
		_, _ = fmt.Fprintf(w, "Verdict: none\nReason: the output of the check does not parse: %s\nFindings:\n- none\nNotes for planning:\n- none\n", oneLine(res.err.Error()))
		return
	}
	verdict := "none"
	switch res.out.Verdict {
	case "VERDICT_PASS":
		verdict = "pass"
	case "VERDICT_SEND_BACK":
		verdict = "send back"
	}
	_, _ = fmt.Fprintf(w, "Verdict: %s\nReason: %s\nFindings:\n", verdict, orNone(oneLine(res.out.Reason)))
	if len(res.out.Findings) == 0 {
		_, _ = fmt.Fprintln(w, "- none")
	}
	for _, f := range res.out.Findings {
		_, _ = fmt.Fprintf(w, "- %s\n", kindName(f.Kind))
		for _, q := range f.Quotes {
			_, _ = fmt.Fprintf(w, "  Quote (%s): %q\n", partName(q), oneLine(q.Text))
		}
		_, _ = fmt.Fprintf(w, "  A plan could not: %s\n", orNone(oneLine(f.PlanCouldNot)))
	}
	_, _ = fmt.Fprintln(w, "Notes for planning:")
	if len(res.out.Notes) == 0 {
		_, _ = fmt.Fprintln(w, "- none")
	}
	for _, n := range res.out.Notes {
		_, _ = fmt.Fprintf(w, "- %s\n", oneLine(n))
	}
}

// orNone returns text, or none when it is empty.
func orNone(text string) string {
	if text == "" {
		return "none"
	}
	return text
}

// kindName returns the words for the kind of a finding.
func kindName(k string) string {
	switch k {
	case "KIND_CONTRADICTION":
		return "contradiction"
	case "KIND_GAP":
		return "gap"
	case "KIND_OUTSIDE_GOAL":
		return "goal outside the epic"
	}
	return "no kind"
}

// partName returns where the quote q is from: the epic narrative, the
// background, or a part of a sub-narrative with its title.
func partName(q checkQuote) string {
	title := oneLine(q.SubNarrative)
	switch q.Part {
	case "PART_EPIC_NARRATIVE":
		return "the epic narrative"
	case "PART_BACKGROUND":
		return "the background"
	case "PART_SUB_NARRATIVE":
		return fmt.Sprintf("the narrative of the sub-narrative %q", title)
	case "PART_DONE_WHEN":
		return fmt.Sprintf("the rough definition of done of the sub-narrative %q", title)
	case "PART_INTENDED_DIFFERENCE":
		return fmt.Sprintf("the intended difference of the sub-narrative %q", title)
	}
	return "no part"
}
