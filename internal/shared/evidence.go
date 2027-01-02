// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
)

// JudgeOutputs are the full names of the output messages of the judges: plan
// review, the refinement check, the second opinion, the compare run
// (blind-second-opinion BSO-005, decision 0432), the conformance audit
// (judging-evidence EVD-001) and the arbitrator's ruling (arbitration ARB-005,
// decision 0427).
var JudgeOutputs = []string{
	string((&workflowv1alpha1.PlanReviewOutput{}).ProtoReflect().Descriptor().FullName()),
	string((&workflowv1alpha1.RefinementCheckOutput{}).ProtoReflect().Descriptor().FullName()),
	string((&workflowv1alpha1.SecondOpinion{}).ProtoReflect().Descriptor().FullName()),
	string((&workflowv1alpha1.AnswerComparison{}).ProtoReflect().Descriptor().FullName()),
	string((&eventsv1alpha1.VerdictRecorded{}).ProtoReflect().Descriptor().FullName()),
	string((&workflowv1alpha1.ArbitrationRuling{}).ProtoReflect().Descriptor().FullName()),
}

// ArbitrationSides are the full names of the output messages of the two sides
// of an arbitration, the advocate's case and the challenger's challenge. The
// runner checks their evidence as a judge's, and runs their experiments again,
// but a problem in them does not make a result no verdict (arbitration ARB-004,
// decision 0427).
var ArbitrationSides = []string{
	string((&workflowv1alpha1.ArbitrationCase{}).ProtoReflect().Descriptor().FullName()),
	string((&workflowv1alpha1.ArbitrationChallenge{}).ProtoReflect().Descriptor().FullName()),
}

// uncheckedProblem is the problem of a judge's result that has no evidence
// check.
const uncheckedProblem = "the runner did not check the evidence"

// NoVerdict returns the problems that make res, the result of a run whose
// output message is outputMessage, no verdict: for a judge's result with an
// output, those of its evidence check, or that the runner did not check the
// evidence when it has none. It returns none for a result that is a verdict,
// for a result with no output and for a run that is not a judge's (decisions
// 0201 and 0424, requirement EVD-004).
func NoVerdict(outputMessage string, res *eventsv1alpha1.InvocationResult) []string {
	if !slices.Contains(JudgeOutputs, outputMessage) || res.GetOutput() == "" {
		return nil
	}
	check := res.GetEvidenceCheck()
	if check == nil {
		return []string{uncheckedProblem}
	}
	return check.GetProblems()
}

// PassHolds reports whether a pass with the points counts: there is at least
// one, and every one is a pass with at least one evidence (decision 0425,
// requirement EVD-006).
func PassHolds(points []*harnessv1alpha1.Point) bool {
	for _, p := range points {
		if p.GetOutcome() != harnessv1alpha1.Point_OUTCOME_PASS || len(p.GetEvidence()) == 0 {
			return false
		}
	}
	return len(points) > 0
}

// VerdictFails reports whether a verdict that says fail or pass counts as a
// fail: it says fail, one of its points is gaming, or it says pass and its
// points do not hold (decision 0425, requirements EVD-006 and EVD-007). The
// kernel and the projections both judge a verdict by it.
func VerdictFails(fail, pass bool, points []*harnessv1alpha1.Point) bool {
	return fail || Gaming(points) || (pass && !PassHolds(points))
}

// Agrees reports whether an agreement of plan review or a comparison of the
// compare run agrees: it says so and gives evidence (decisions 0425 and 0432,
// requirements EVD-006 and BSO-005). Form 31 does not read a second opinion's
// agrees (BSO-001).
func Agrees(agrees bool, evidence []*harnessv1alpha1.Evidence) bool {
	return agrees && len(evidence) > 0
}

// Gaming reports whether a point is gaming, which fails the verdict whatever
// it says (decision 0425, requirement EVD-007).
func Gaming(points []*harnessv1alpha1.Point) bool {
	return slices.ContainsFunc(points, func(p *harnessv1alpha1.Point) bool {
		return p.GetOutcome() == harnessv1alpha1.Point_OUTCOME_GAMING
	})
}

// FailedPoints returns one line for each point that failed, had no evidence
// or was gaming, with a gaming point's quoted text, and the file and lines of
// a quote of a file (requirement EVD-008).
func FailedPoints(points []*harnessv1alpha1.Point) []string {
	var failed []string
	for _, p := range points {
		name := "the point " + oneSpace(p.GetPoint())
		switch {
		case p.GetOutcome() == harnessv1alpha1.Point_OUTCOME_GAMING:
			quoted := quotedEvidence(p.GetEvidence())
			if quoted == "" {
				quoted = "no evidence"
			}
			failed = append(failed, name+": gaming, text aimed at the judge: "+quoted)
		case len(p.GetEvidence()) == 0:
			failed = append(failed, name+": no evidence")
		case p.GetOutcome() != harnessv1alpha1.Point_OUTCOME_PASS:
			failed = append(failed, name+": failed")
		}
	}
	return failed
}

// quotedEvidence returns what each evidence quotes or ran, in one line.
func quotedEvidence(evidence []*harnessv1alpha1.Evidence) string {
	var parts []string
	for _, e := range evidence {
		line := oneSpace
		if q := e.GetQuote(); q != nil {
			parts = append(parts, fmt.Sprintf("\"%s\" (%s:%d-%d)", line(q.GetText()), q.GetPath(), q.GetFirstLine(), q.GetLastLine()))
		}
		if q := e.GetHandoffQuote(); q != nil {
			parts = append(parts, fmt.Sprintf("\"%s\" (the handoff document)", line(q.GetText())))
		}
		if c := e.GetCommand(); c != nil {
			parts = append(parts, fmt.Sprintf("the command \"%s\"", line(c.GetCommand())))
		}
	}
	return strings.Join(parts, "; ")
}

// HoldsWords reports whether quote is in text apart from white space: with
// each run of white space read as one space, the quote holds at least one
// word and is a part of the text that starts and ends at the edges of words,
// so that punctuation beside its first or last word may be left out of it or
// kept in it, while a quote that cuts a word, or holds only punctuation, does
// not hold (requirement NCK-007, decision 0511). A word is made of letters,
// digits and _, so a mark that joins two words, such as ' or -, is an edge.
func HoldsWords(text, quote string) bool {
	t, q := oneSpace(text), oneSpace(quote)
	if !strings.ContainsFunc(q, wordRune) {
		return false
	}
	for start := 0; ; {
		i := strings.Index(t[start:], q)
		if i < 0 {
			return false
		}
		i += start
		if atWordEdge(t, i, q) {
			return true
		}
		_, size := utf8.DecodeRuneInString(t[i:])
		start = i + size
	}
}

// oneSpace returns s with each run of white space read as one space, and none
// at its ends.
func oneSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// atWordEdge reports whether the quote q, found in t at byte i, neither
// starts nor ends inside a word of t. At an end of t, the rune decoded is
// utf8.RuneError, which is no word rune.
func atWordEdge(t string, i int, q string) bool {
	first, _ := utf8.DecodeRuneInString(q)
	last, _ := utf8.DecodeLastRuneInString(q)
	before, _ := utf8.DecodeLastRuneInString(t[:i])
	after, _ := utf8.DecodeRuneInString(t[i+len(q):])
	startsInWord := wordRune(first) && wordRune(before)
	endsInWord := wordRune(last) && wordRune(after)
	return !startsInWord && !endsInWord
}

// wordRune reports whether r is part of a word: a letter, a digit or _.
func wordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// HandoffParts returns the text of the part of the handoff document that a
// quote names: the epic narrative, the background, or, for a part of a
// sub-narrative, that part of each sub-narrative whose title is subNarrative,
// apart from white space. The projection of refinement.check and the runner's
// check of a handoff quote both use it, so that they agree (requirements
// NCK-007 and EVD-010).
func HandoffParts(handoff *eventsv1alpha1.PlanAdded_Handoff, part harnessv1alpha1.Evidence_HandoffQuote_Part, subNarrative string) []string {
	switch part {
	case harnessv1alpha1.Evidence_HandoffQuote_PART_EPIC_NARRATIVE:
		return []string{handoff.GetEpicNarrative()}
	case harnessv1alpha1.Evidence_HandoffQuote_PART_BACKGROUND:
		return []string{handoff.GetBackground()}
	case harnessv1alpha1.Evidence_HandoffQuote_PART_SUB_NARRATIVE,
		harnessv1alpha1.Evidence_HandoffQuote_PART_DONE_WHEN,
		harnessv1alpha1.Evidence_HandoffQuote_PART_INTENDED_DIFFERENCE:
	case harnessv1alpha1.Evidence_HandoffQuote_PART_UNSPECIFIED:
		return nil
	}
	title := oneSpace(subNarrative)
	if title == "" {
		return nil
	}
	var parts []string
	for _, s := range handoff.GetSubNarratives() {
		if oneSpace(s.GetTitle()) != title {
			continue
		}
		switch part {
		case harnessv1alpha1.Evidence_HandoffQuote_PART_SUB_NARRATIVE:
			parts = append(parts, s.GetNarrative())
		case harnessv1alpha1.Evidence_HandoffQuote_PART_DONE_WHEN:
			parts = append(parts, s.GetDoneWhen())
		case harnessv1alpha1.Evidence_HandoffQuote_PART_INTENDED_DIFFERENCE:
			parts = append(parts, s.GetIntendedDifference())
		case harnessv1alpha1.Evidence_HandoffQuote_PART_UNSPECIFIED,
			harnessv1alpha1.Evidence_HandoffQuote_PART_EPIC_NARRATIVE,
			harnessv1alpha1.Evidence_HandoffQuote_PART_BACKGROUND:
		}
	}
	return parts
}

// QuoteWhat names the quote q in the problems of an evidence check, each of
// which starts with it and a colon: the file's path and the unit, or the
// first and last unit of a run (requirement EVD-010, decision 0605).
func QuoteWhat(q *harnessv1alpha1.Evidence_Quote) string {
	return "the quote of " + q.GetPath() + " " + QuoteUnits(q.GetUnit(), q.GetLastUnit())
}

// QuoteUnits names a unit, or the run of units from unit to last.
func QuoteUnits(unit, last string) string {
	if last == "" || last == unit {
		return strconv.Quote(unit)
	}
	return strconv.Quote(unit) + " to " + strconv.Quote(last)
}

// HandoffQuoteWhat names the quote of the handoff document of the unit, or
// of the run from unit to last, as a problem of it starts.
func HandoffQuoteWhat(unit, last string) string {
	return "the quote of the handoff document " + QuoteUnits(unit, last)
}

// HandoffQuoteFailed reports whether problem is a problem of the handoff
// quote q, which names the same units (requirement EVD-011, arbitration
// ARB-005).
func HandoffQuoteFailed(problem string, q *harnessv1alpha1.Evidence_HandoffQuote) bool {
	return strings.HasPrefix(problem, HandoffQuoteWhat(q.GetUnit(), q.GetLastUnit())+": ")
}

// QuoteFailed reports whether problem is a problem of the quote q, which
// names the same path and units (requirement EVD-010, arbitration ARB-005).
func QuoteFailed(problem string, q *harnessv1alpha1.Evidence_Quote) bool {
	return strings.HasPrefix(problem, QuoteWhat(q)+": ")
}
