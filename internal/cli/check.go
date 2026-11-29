// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"fmt"
	"io"

	"google.golang.org/protobuf/encoding/protojson"

	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
)

// refinementCheckName is the full name of the output message of the check of
// a refinement plan.
const refinementCheckName = "pumi.workflow.v1alpha1.RefinementCheckOutput"

// checkResult is the result of the last check invocation of a refinement
// plan, as pumi status shows it (requirement NCK-005).
type checkResult struct {
	// invocation is the check's invocation.
	invocation string
	// out is the check's output, or nil when it does not parse; err says why.
	out *workflowv1alpha1.RefinementCheckOutput
	err error
}

// readCheckRequest notes that the invocation d of the plan is a refinement
// check when its document says so. A new check invocation replaces the
// result of the one before it, so that pumi status shows only the last.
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
// that does not parse is kept as an error, which pumi status shows.
func (p *plan) readCheckResult(d *eventsv1alpha1.InvocationResult) {
	if !p.checks[d.GetInvocation()] {
		return
	}
	res := &checkResult{invocation: d.GetInvocation()}
	out := &workflowv1alpha1.RefinementCheckOutput{}
	if err := protojson.Unmarshal([]byte(d.GetOutput()), out); err != nil {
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
	switch res.out.GetVerdict() {
	case workflowv1alpha1.RefinementCheckOutput_VERDICT_PASS:
		verdict = "pass"
	case workflowv1alpha1.RefinementCheckOutput_VERDICT_SEND_BACK:
		verdict = "send back"
	case workflowv1alpha1.RefinementCheckOutput_VERDICT_UNSPECIFIED:
	}
	_, _ = fmt.Fprintf(w, "Verdict: %s\nReason: %s\nFindings:\n", verdict, orNone(oneLine(res.out.GetReason())))
	if len(res.out.GetFindings()) == 0 {
		_, _ = fmt.Fprintln(w, "- none")
	}
	for _, f := range res.out.GetFindings() {
		_, _ = fmt.Fprintf(w, "- %s\n", kindName(f.GetKind()))
		for _, q := range f.GetQuotes() {
			_, _ = fmt.Fprintf(w, "  Quote (%s): %q\n", partName(q), oneLine(q.GetText()))
		}
		_, _ = fmt.Fprintf(w, "  A plan could not: %s\n", orNone(oneLine(f.GetPlanCouldNot())))
	}
	_, _ = fmt.Fprintln(w, "Notes for planning:")
	if len(res.out.GetNotes()) == 0 {
		_, _ = fmt.Fprintln(w, "- none")
	}
	for _, n := range res.out.GetNotes() {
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
func kindName(k workflowv1alpha1.RefinementCheckOutput_Finding_Kind) string {
	switch k {
	case workflowv1alpha1.RefinementCheckOutput_Finding_KIND_CONTRADICTION:
		return "contradiction"
	case workflowv1alpha1.RefinementCheckOutput_Finding_KIND_GAP:
		return "gap"
	case workflowv1alpha1.RefinementCheckOutput_Finding_KIND_OUTSIDE_GOAL:
		return "goal outside the epic"
	case workflowv1alpha1.RefinementCheckOutput_Finding_KIND_UNSPECIFIED:
	}
	return "no kind"
}

// partName returns where the quote q is from: the epic narrative, the
// background, or a part of a sub-narrative with its title.
func partName(q *workflowv1alpha1.RefinementCheckOutput_Quote) string {
	title := oneLine(q.GetSubNarrative())
	switch q.GetPart() {
	case workflowv1alpha1.RefinementCheckOutput_Quote_PART_EPIC_NARRATIVE:
		return "the epic narrative"
	case workflowv1alpha1.RefinementCheckOutput_Quote_PART_BACKGROUND:
		return "the background"
	case workflowv1alpha1.RefinementCheckOutput_Quote_PART_SUB_NARRATIVE:
		return fmt.Sprintf("the narrative of the sub-narrative %q", title)
	case workflowv1alpha1.RefinementCheckOutput_Quote_PART_DONE_WHEN:
		return fmt.Sprintf("the rough definition of done of the sub-narrative %q", title)
	case workflowv1alpha1.RefinementCheckOutput_Quote_PART_INTENDED_DIFFERENCE:
		return fmt.Sprintf("the intended difference of the sub-narrative %q", title)
	case workflowv1alpha1.RefinementCheckOutput_Quote_PART_UNSPECIFIED:
	}
	return "no part"
}
