// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
)

// The text of the report.

// groupDigits writes n with a comma between each three digits, after its sign.
func groupDigits(n int64) string {
	s := fmt.Sprint(n)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return sign + s
}

// dollars writes micro microdollars as dollars and cents, after its sign when it
// is not rounded to nothing.
func dollars(micro int64) string {
	sign := ""
	if micro < 0 {
		sign, micro = "-", -micro
	}
	cents := (micro + 5000) / 10000
	if cents == 0 {
		sign = ""
	}
	return fmt.Sprintf("%s$%d.%02d", sign, cents/100, cents%100)
}

// lengthWords writes a length in seconds, such as 2h30m.
func lengthWords(s int64) string {
	h, m, sec := s/3600, s%3600/60, s%60
	var b strings.Builder
	if h > 0 {
		fmt.Fprintf(&b, "%dh", h)
	}
	if m > 0 || (h > 0 && sec > 0) {
		fmt.Fprintf(&b, "%dm", m)
	}
	if sec > 0 || b.Len() == 0 {
		fmt.Fprintf(&b, "%ds", sec)
	}
	return b.String()
}

// runsUnreported writes how many runs have no reported spend, such as "1 run
// with no reported spend".
func runsUnreported(n int) string {
	if n == 1 {
		return "1 run with no reported spend"
	}
	return fmt.Sprintf("%d runs with no reported spend", n)
}

// writeReport writes the report as text.
func writeReport(w io.Writer, rep *jsonReport) error {
	var b strings.Builder
	b.WriteString("Report\n")
	writeMetrics(&b, "  ", &rep.Total, rep.HasShadow)
	if !rep.HasShadow {
		b.WriteString("  shadow: the log has no shadow decisions\n")
	}
	for _, t := range rep.Tracks {
		fmt.Fprintf(&b, "\nTrack %s\n", t.Track)
		writeMetrics(&b, "  ", &t.Total, rep.HasShadow)
		for _, p := range t.Plans {
			fmt.Fprintf(&b, "  Plan %s\n", p.Plan)
			writeMetrics(&b, "    ", &p.reportMetrics, rep.HasShadow)
			writePlanLists(&b, "    ", &p)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// writeMetrics writes the metrics m, each as a line at indent.
func writeMetrics(b *strings.Builder, indent string, m *reportMetrics, shadow bool) {
	line := func(key, value string) { fmt.Fprintf(b, "%s%s: %s\n", indent, key, value) }
	line("tokens", groupDigits(m.Tokens))
	line("cost", dollars(m.CostMicrodollars))
	if m.UnreportedRuns > 0 {
		line("leaves out", "the spend of "+runsUnreported(m.UnreportedRuns))
	}
	wall := "not known"
	if m.WallSeconds != nil {
		wall = lengthWords(*m.WallSeconds)
	}
	line("wall time", wall)
	line("attempts", joinSorted(m.Attempts, func(g string, n int) string { return fmt.Sprintf("%s %d", g, n) }))
	line("gate outcomes", joinSorted(m.Gates, func(g string, o gateOutcomes) string {
		return fmt.Sprintf("%s allow %d deny %d", g, o.Allow, o.Deny)
	}))
	line("warnings", fmt.Sprint(m.Warnings))
	line("overrides", fmt.Sprint(m.Overrides))
	line("reversals", fmt.Sprint(m.Reversals))
	line("stops by cause", joinCauses(m.Stops))
	if shadow {
		line("comparison", joinSorted(m.Comparison, func(g string, k comparisonCounts) string {
			return fmt.Sprintf("%s agree %d disagree %d not evaluated %d", g, k.Agree, k.Disagree, k.NotEvaluated)
		}))
	}
}

// joinSorted writes the entries of m, sorted by key, each as word writes it,
// joined by "; ", or "none" for an empty m.
func joinSorted[V any](m map[string]V, word func(key string, v V) string) string {
	if len(m) == 0 {
		return "none"
	}
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(m)) {
		parts = append(parts, word(k, m[k]))
	}
	return strings.Join(parts, "; ")
}

// joinCauses writes the stops by cause, in the order of the causes.
func joinCauses(m map[string]stopTotal) string {
	if len(m) == 0 {
		return "none"
	}
	rank := func(cause string) int {
		for c := range eventsv1alpha1.WaitCause_name {
			if causeWords(eventsv1alpha1.WaitCause(c)) == cause {
				return int(c)
			}
		}
		return 1 << 20
	}
	causes := slices.SortedFunc(maps.Keys(m), func(a, b string) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a, b))
	})
	var parts []string
	for _, c := range causes {
		parts = append(parts, fmt.Sprintf("%s %d totalling %s", c, m[c].Count, lengthWords(m[c].Seconds)))
	}
	return strings.Join(parts, "; ")
}

// spendLine writes the line of an invocation that started and has no result:
// "running" or "cut off", its spend so far or its last recorded spend, or that
// it has no reported spend (requirement RPT-006, decision 0685). "Running"
// means only that the log has no end of the run's lease yet: a lease is
// renewed by heartbeats, which are not events, so a run whose f31 run was
// killed shows as running until the next f31 run expires its lease. The line
// says so. It does not print the seconds of the spend as the run's length: they
// are those of the last change of its tokens or cost, not its length so far.
func spendLine(s jsonSpend) string {
	switch {
	case s.Running && s.Reported:
		return fmt.Sprintf("running: %s (the log has no end of its lease yet), spend so far %s tokens, %s", s.Invocation, groupDigits(s.Tokens), dollars(s.CostMicrodollars))
	case s.Running:
		return fmt.Sprintf("running: %s (the log has no end of its lease yet), no reported spend yet", s.Invocation)
	case s.Reported:
		return fmt.Sprintf("cut off: %s, last recorded spend %s tokens, %s", s.Invocation, groupDigits(s.Tokens), dollars(s.CostMicrodollars))
	}
	return fmt.Sprintf("cut off: %s, no reported spend", s.Invocation)
}

// writeStop writes the line of the stop s of a plan.
func writeStop(b *strings.Builder, indent string, s jsonStop) {
	length := "length not known"
	if s.Seconds != nil {
		length = lengthWords(*s.Seconds)
		if s.Open {
			length += " so far"
		}
	}
	switch {
	case s.Open && s.Start != "":
		fmt.Fprintf(b, "%sstop: %s, from %s, open, %s\n", indent, s.Cause, s.Start, length)
	case s.Open:
		fmt.Fprintf(b, "%sstop: %s, time not known, open, %s\n", indent, s.Cause, length)
	case s.Start != "" && s.End != "":
		fmt.Fprintf(b, "%sstop: %s, %s to %s, %s\n", indent, s.Cause, s.Start, s.End, length)
	default:
		fmt.Fprintf(b, "%sstop: %s, time not known, %s\n", indent, s.Cause, length)
	}
}

// writePlanLists writes a plan's stops, its runs with no result, and its decisions
// whose shadow decision disagreed or was not evaluated.
func writePlanLists(b *strings.Builder, indent string, p *jsonPlan) {
	for _, s := range p.StopList {
		writeStop(b, indent, s)
	}
	// The runs with no result, running first, each in the order it started.
	for _, running := range []bool{true, false} {
		for _, s := range p.SpendSoFar {
			if s.Running == running {
				fmt.Fprintf(b, "%s%s\n", indent, spendLine(s))
			}
		}
	}
	for _, d := range p.Disagreements {
		fmt.Fprintf(b, "%sdisagreement: %s of plan %s, %s under the profile in use, %s under the shadow profile\n",
			indent, d.Gate, d.Plan, d.Enforced, d.Shadow)
	}
	for _, d := range p.NotEvaluated {
		facts := "none named"
		if len(d.MissingFacts) > 0 {
			facts = strings.Join(d.MissingFacts, ", ")
		}
		fmt.Fprintf(b, "%snot evaluated: %s of plan %s, %s under the profile in use, missing facts: %s\n",
			indent, d.Gate, d.Plan, d.Enforced, facts)
	}
}
