// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"slices"
	"strings"
	"testing"
	"time"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	"form31.dev/form31/internal/shared"
)

// The tests of what the report counts from the events of a log.

// TestReportPrintsTheRunMetricsPerPlanAndTrack: f31 report prints for each plan
// under its track and for each track its tokens, cost, wall time, attempts per
// gate, gate outcomes, warnings, overrides and reversals.
//
// Verifies: RPT-001
func TestReportPrintsTheRunMetricsPerPlanAndTrack(t *testing.T) {
	t.Parallel()
	out := mustReport(t, richLog(t))

	track := section(t, out, "Track t")
	a := section(t, out, "Plan a")
	for key, want := range map[string]string{
		"tokens": "1,500", "cost": "$0.15", "wall time": "2h30m", "attempts": "checks 2; scope 1",
		// The permission that plan a was allowed is not a gate.
		"gate outcomes": "scope allow 1 deny 1", "warnings": "1", "overrides": "1", "reversals": "0",
	} {
		if got := field(a, 4, key); got != want {
			t.Errorf("the plan a has %s: %q, want %q\n%s", key, got, want, out)
		}
	}
	if got := field(track, 2, "tokens"); got != "4,000" {
		t.Errorf("the track t has tokens: %q, want 4,000\n%s", got, out)
	}
	if got := field(track, 2, "reversals"); got != "1" {
		t.Errorf("the track t has reversals: %q, want 1", got)
	}
	if got := field(track, 2, "attempts"); got != "checks 2; scope 1" {
		t.Errorf("the track t has attempts: %q, want checks 2; scope 1", got)
	}
	if got := field(track, 2, "gate outcomes"); got != "scope allow 1 deny 1" {
		t.Errorf("the track t has gate outcomes: %q, want scope allow 1 deny 1", got)
	}
	// The plans are under their tracks.
	if plans := section(t, out, "Track u"); !strings.Contains(strings.Join(plans, "\n"), "Plan c") || strings.Contains(strings.Join(plans, "\n"), "Plan a") {
		t.Errorf("the track u does not hold exactly its plan c:\n%s", out)
	}
	// A plan whose events have no time has its wall time not known, though it
	// has a transition.
	b := section(t, out, "Plan b")
	if got := field(b, 4, "wall time"); got != "not known" {
		t.Errorf("the plan b has wall time: %q, want not known", got)
	}
	if got := field(b, 4, "tokens"); got != "2,500" {
		t.Errorf("the plan b has tokens: %q, want 2,500, its other metrics", got)
	}
	// Its wait has no time either, and an open one has no length.
	if got := fieldsOf(b, "stop"); len(got) != 1 || got[0] != "approval, time not known, open, length not known" {
		t.Errorf("the plan b lists the stops %q, want its approval with no time and no length", got)
	}
	if got := field(b, 4, "stops by cause"); got != "approval 1 totalling 0s" {
		t.Errorf("the plan b has stops by cause: %q", got)
	}
}

// TestReportCountsOnlyTheGatesAsGateOutcomes: an enforced decision of an action
// that is no gate, such as a permission or a retry, is not a gate outcome.
//
// Verifies: RPT-001
func TestReportCountsOnlyTheGatesAsGateOutcomes(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	enforced(f, "p", "approve", allow)
	enforced(f, "p", "permissions", deny)
	enforced(f, "p", "retry", allow)
	enforced(f, "p", "mergeApproval", allow)
	enforced(f, "p", "planReview", deny)
	out := mustReport(t, f)
	for _, header := range []string{"Plan p", "Track t", "Report"} {
		sec := section(t, out, header)
		indent := map[string]int{"Plan p": 4, "Track t": 2, "Report": 2}[header]
		if got := field(sec, indent, "gate outcomes"); got != "mergeApproval allow 1 deny 0; planReview allow 0 deny 1" {
			t.Errorf("%s has gate outcomes: %q, want only those of the gates", header, got)
		}
	}
}

// TestReportCountsAttemptsAsTheAttemptsFactDoes: a stop to ask answered by a
// person, the wait state entered again, and the return by resume after an
// arbitration use no attempt of the gate, as the attempts fact counts them.
//
// Verifies: RPT-001
func TestReportCountsAttemptsAsTheAttemptsFactDoes(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "d", "t", clock(10, 0))
	at := clock(10, 5)
	move := func(from, to, trigger, action, gate string) {
		transition(f, at, &eventsv1alpha1.TransitionFired{Plan: "d", FromState: from, ToState: to, Trigger: trigger, Action: action, Gate: gate})
	}
	// The first entry counts.
	move("planning", "plan-review", "result", "", "planReview")
	// A stop to ask, the wait state entered again and the rerun after the
	// person's answer count none.
	move("plan-review", "plan-review-asking", "asked", "", "")
	move("plan-review-asking", "plan-review-asking", events.TypeGrantAllowed, "", "")
	move("plan-review-asking", "plan-review", events.TypeGrantAllowed, "", "planReview")
	// An arbitration and the return by resume count none.
	move("plan-review", "arbitrating", "asked", "arbitrate", "")
	move("arbitrating", "plan-review", "decided", "resume", "planReview")
	// The second entry counts.
	move("planning", "plan-review", "result", "", "planReview")
	rep := jsonOf(t, f)
	if got := rep.Tracks[0].Plans[0].Attempts["planReview"]; got != 2 {
		t.Errorf("the report counts %d attempts of planReview, want 2 as the attempts fact does", got)
	}
}

// TestReportWallTimeOfTracksAndTheReport: the wall time of a track and of the
// report runs from the first plan added to the last transition of the plans
// whose times are known, whatever the order of the plans.
//
// Verifies: RPT-001
func TestReportWallTimeOfTracksAndTheReport(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	timed := func(plan, track string, added, last time.Time) {
		addPlan(f, plan, track, added)
		transition(f, last, &eventsv1alpha1.TransitionFired{Plan: plan, ToState: "s"})
	}
	timed("x", "t", clock(10, 0), clock(11, 0))
	// Added before x, and finished before it.
	timed("y", "t", clock(9, 0), clock(9, 30))
	// Added after x and finished after it.
	timed("w", "t", clock(9, 45), clock(12, 0))
	addPlan(f, "n", "t", time.Time{})
	addPlan(f, "m", "u", time.Time{})
	timed("v", "v", clock(14, 0), clock(15, 0))
	out := mustReport(t, f)

	for _, c := range []struct {
		header string
		indent int
		want   string
	}{
		{"Track t", 2, "3h"},
		{"Track u", 2, "not known"},
		{"Track v", 2, "1h"},
		{"Report", 2, "6h"},
	} {
		if got := field(section(t, out, c.header), c.indent, "wall time"); got != c.want {
			t.Errorf("%s has wall time %q, want %q\n%s", c.header, got, c.want, out)
		}
	}
	if got := field(section(t, out, "Plan x"), 4, "wall time"); got != "1h" {
		t.Errorf("the plan x has wall time %q, want 1h", got)
	}
}

// TestReportListsEachStopWithItsCauseAndLength: the report lists each wait with
// its cause, start, end and length, an open wait with its length up to the log's
// last event, and per plan and track the number and total length of the waits
// of each cause.
//
// Verifies: RPT-002
func TestReportListsEachStopWithItsCauseAndLength(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(9, 0))
	addPlan(f, "q", "t", clock(9, 0))
	addPlan(f, "r", "v", time.Time{})
	transition(f, clock(10, 0), &eventsv1alpha1.TransitionFired{Plan: "p", ToState: "escalated", WaitCause: eventsv1alpha1.WaitCause_WAIT_CAUSE_ATTEMPTS})
	transition(f, clock(10, 30), &eventsv1alpha1.TransitionFired{Plan: "p", FromState: "escalated", ToState: "planning"})
	transition(f, clock(11, 0), &eventsv1alpha1.TransitionFired{Plan: "p", ToState: "awaiting-approval", WaitCause: eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL})
	for _, at := range []time.Time{clock(9, 30), clock(9, 50)} {
		transition(f, at, &eventsv1alpha1.TransitionFired{Plan: "q", ToState: "capped", WaitCause: eventsv1alpha1.WaitCause_WAIT_CAUSE_CAP})
		transition(f, at.Add(5*time.Minute), &eventsv1alpha1.TransitionFired{Plan: "q", FromState: "capped", ToState: "planning"})
	}
	// A wait that the log gives no time for, that another transition ends.
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "r", ToState: "failed", WaitCause: eventsv1alpha1.WaitCause_WAIT_CAUSE_FAILED}, f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{Plan: "r", FromState: "failed", ToState: "planning"}, f.next()))
	// The last event of the log is at 11:20, and no report type.
	f.addAt(clock(11, 20))(events.New(&eventsv1alpha1.EscalationRaised{Plan: "q", Question: "why"}, f.next()))
	out := mustReport(t, f)

	p := section(t, out, "Plan p")
	stops := fieldsOf(p, "stop")
	want := []string{
		"attempts used up, 2026-12-11T10:00:00Z to 2026-12-11T10:30:00Z, 30m",
		"approval, from 2026-12-11T11:00:00Z, open, 20m so far",
	}
	if strings.Join(stops, "\n") != strings.Join(want, "\n") {
		t.Errorf("the plan p lists the stops %q, want %q", stops, want)
	}
	if got := field(p, 4, "stops by cause"); got != "approval 1 totalling 20m; attempts used up 1 totalling 30m" {
		t.Errorf("the plan p has stops by cause: %q", got)
	}
	if got := field(section(t, out, "Plan q"), 4, "stops by cause"); got != "cap reached 2 totalling 10m" {
		t.Errorf("the plan q has stops by cause: %q, want cap reached 2 totalling 10m", got)
	}
	if got := field(section(t, out, "Track t"), 2, "stops by cause"); got != "approval 1 totalling 20m; attempts used up 1 totalling 30m; cap reached 2 totalling 10m" {
		t.Errorf("the track t has stops by cause: %q", got)
	}
	if got := fieldsOf(section(t, out, "Plan r"), "stop"); len(got) != 1 || got[0] != "failed run, time not known, length not known" {
		t.Errorf("the plan r lists the stops %q, want its failed run with no time and no length", got)
	}
}

// TestReportEndsAnOpenStopAtTheLastEventOfTheLog: an open wait is as long as the
// time from its start to the last event of the log, whatever the type of that
// event, so that a report of the session and a report of a copy of the log say
// the same.
//
// Verifies: RPT-002
func TestReportEndsAnOpenStopAtTheLastEventOfTheLog(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(9, 0))
	transition(f, clock(10, 0), &eventsv1alpha1.TransitionFired{Plan: "p", ToState: "awaiting-approval", WaitCause: eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL})
	// The last event is no report type: an escalation of another plan, 40
	// minutes later.
	f.addAt(clock(10, 40))(events.New(&eventsv1alpha1.EscalationRaised{Plan: "other", Question: "why"}, f.next()))
	out := mustReport(t, f)
	if got := fieldsOf(section(t, out, "Plan p"), "stop"); len(got) != 1 || !strings.HasSuffix(got[0], "open, 40m so far") {
		t.Errorf("the plan p lists the stops %q, want an open one of 40m so far", got)
	}
}

// TestReportComparesTheEnforcedAndTheShadowDecisions: the report pairs each
// shadow decision with the enforced decision it was caused by, counts the
// agreements, disagreements and not evaluated per gate, and lists the
// disagreements and the not evaluated.
//
// Verifies: RPT-003
func TestReportComparesTheEnforcedAndTheShadowDecisions(t *testing.T) {
	t.Parallel()
	out := mustReport(t, richLog(t))
	c := section(t, out, "Plan c")
	got := field(c, 4, "comparison")
	for _, want := range []string{"scope agree 0 disagree 1 not evaluated 0", "spec agree 1 disagree 0 not evaluated 0", "budgets agree 0 disagree 0 not evaluated 1"} {
		if !strings.Contains(got, want) {
			t.Errorf("the plan c has comparison %q, want it to hold %q", got, want)
		}
	}
	if d := fieldsOf(c, "disagreement"); len(d) != 1 || !strings.Contains(d[0], "of plan c") ||
		!strings.Contains(d[0], "scope") || !strings.Contains(d[0], "allow under the profile in use") || !strings.Contains(d[0], "deny under the shadow profile") {
		t.Errorf("the plan c lists the disagreements %q, want the one of scope", d)
	}
	if n := fieldsOf(c, "not evaluated"); len(n) != 1 || !strings.Contains(n[0], "of plan c") || !strings.Contains(n[0], "budgets") || !strings.Contains(n[0], "budgets.breached") {
		t.Errorf("the plan c lists the not evaluated %q, want the one of budgets with its missing fact", n)
	}
	if strings.Contains(out, "no shadow decisions") {
		t.Errorf("the report of a log with shadow decisions says it has none:\n%s", out)
	}
	if got := field(section(t, out, "Track u"), 2, "comparison"); !strings.Contains(got, "spec agree 1 disagree 0 not evaluated 0") {
		t.Errorf("the track u has comparison %q, want the counts of its plans", got)
	}

	// A log with no shadow decision says so and shows no comparison.
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	enforced(f, "p", "scope", allow)
	out = mustReport(t, f)
	if !strings.Contains(out, "the log has no shadow decisions") || strings.Contains(out, "comparison") {
		t.Errorf("the report of a log with no shadow decisions is wrong:\n%s", out)
	}
}

// TestReportTotalsAreTheSumsOfTheRecordedUsage: the tokens and cost of each plan,
// track and the whole report are the sums of the usage of the invocation.result
// events; an invocation that started and has no result and no usage.recorded is
// listed as cut off with no reported spend, and the totals that cover it say
// that they leave it out.
//
// Verifies: RPT-006
func TestReportTotalsAreTheSumsOfTheRecordedUsage(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	addPlan(f, "q", "u", clock(10, 0))
	// A run that started and has its result is not cut off.
	addRunOf(t, f, "p", "p/1", true, 12000, 600000)
	addInvocation(t, f, "p", "p/2", 345, 78900)
	addRunOf(t, f, "p", "p/3", true, -1, 0)
	// An invocation that was requested and never started is not cut off.
	addInvocation(t, f, "p", "p/4", -1, 0)
	addInvocation(t, f, "q", "q/1", 7, 70)
	out := mustReport(t, f)

	for _, c := range []struct {
		header string
		indent int
		tokens string
		cost   string
	}{
		{"Plan p", 4, "12,345", "$0.68"},
		{"Track t", 2, "12,345", "$0.68"},
		{"Report", 2, "12,352", "$0.68"},
	} {
		sec := section(t, out, c.header)
		if got := field(sec, c.indent, "tokens"); got != c.tokens {
			t.Errorf("%s has tokens: %q, want %s", c.header, got, c.tokens)
		}
		if got := field(sec, c.indent, "cost"); got != c.cost {
			t.Errorf("%s has cost: %q, want %s", c.header, got, c.cost)
		}
		if got := field(sec, c.indent, "leaves out"); got != "the spend of 1 run with no reported spend" {
			t.Errorf("%s has leaves out: %q, want the spend of 1 run with no reported spend", c.header, got)
		}
	}
	if got := fieldsOf(section(t, out, "Plan p"), "cut off"); len(got) != 1 || got[0] != "p/3, no reported spend" {
		t.Errorf("the plan p lists the cut off runs %q, want p/3 with no reported spend", got)
	}
	if got := field(section(t, out, "Plan q"), 4, "leaves out"); got != "" {
		t.Errorf("the plan q, which has no run cut off, has leaves out: %q", got)
	}

	rep := jsonOf(t, f)
	p := rep.Tracks[0].Plans[0]
	if p.Tokens != 12345 || p.CostMicrodollars != 678900 || p.CutOffRuns != 1 || p.UnreportedRuns != 1 || len(p.CutOff) != 1 || p.CutOff[0] != "p/3" {
		t.Errorf("the JSON of the plan p is %+v", p)
	}
	if rep.Total.Tokens != 12352 || rep.Total.CostMicrodollars != 678970 || rep.Total.CutOffRuns != 1 || rep.Total.UnreportedRuns != 1 {
		t.Errorf("the JSON total is %+v", rep.Total)
	}
}

// addLease adds the lease.granted of the first lease of the invocation inv.
func addLease(t *testing.T, f *fakeLog, inv string) {
	t.Helper()
	f.add(events.New(&eventsv1alpha1.LeaseGranted{Lease: inv, Holder: "r", Number: 1}, f.next()))
}

// endLease adds the end of the first lease of the invocation inv:
// lease.expired, or lease.released when released.
func endLease(t *testing.T, f *fakeLog, inv string, released bool) {
	t.Helper()
	if released {
		f.add(events.New(&eventsv1alpha1.LeaseReleased{Lease: inv, Number: 1}, f.next()))
		return
	}
	f.add(events.New(&eventsv1alpha1.LeaseExpired{Lease: inv, Number: 1}, f.next()))
}

// addRecorded adds a usage.recorded of the invocation inv.
func addRecorded(t *testing.T, f *fakeLog, inv string, tokens, microdollars, secs int64) {
	t.Helper()
	f.add(events.New(&eventsv1alpha1.UsageRecorded{
		Invocation: inv, LeaseNumber: 1,
		Usage: &eventsv1alpha1.InvocationResult_Usage{Tokens: tokens, CostMicrodollars: microdollars, Seconds: secs},
	}, f.next()))
}

// TestTheReportShowsTheSpendSoFarOfARunningInvocation: an invocation that
// started, has a usage.recorded, no result and a lease that has not ended is
// listed as running with that spend, which the totals of its plan, track and the
// report include, in the text and in the JSON.
//
// Verifies: RPT-006, RPT-001
func TestTheReportShowsTheSpendSoFarOfARunningInvocation(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	addRunOf(t, f, "p", "p/1", true, 500, 2000)
	addRunOf(t, f, "p", "p/2", true, -1, 0)
	addLease(t, f, "p/2")
	addRecorded(t, f, "p/2", 1000, 3000, 4)
	out := mustReport(t, f)
	// The tokens are the result's and the running run's.
	checkTotals(t, out, "1,500", "")
	// The text does not print the seconds of the spend, which are those of the
	// last change of the tokens or cost, not the run's length so far, and says
	// what "running" means.
	if got := fieldsOf(section(t, out, "Plan p"), "running"); len(got) != 1 || got[0] != "p/2 (the log has no end of its lease yet), spend so far 1,000 tokens, $0.00" {
		t.Errorf("the plan p lists the running runs %q, want p/2 with its spend so far", got)
	}
	if got := fieldsOf(section(t, out, "Plan p"), "cut off"); len(got) != 0 {
		t.Errorf("the plan p lists the cut off runs %q, want none", got)
	}

	p := jsonOf(t, f).Tracks[0].Plans[0]
	want := []docSpend{{Invocation: "p/2", Running: true, Reported: true, Tokens: 1000, CostMicrodollars: 3000, Seconds: 4}}
	if p.Tokens != 1500 || p.CostMicrodollars != 5000 || len(p.Running) != 1 || p.Running[0] != "p/2" ||
		len(p.CutOff) != 0 || p.CutOffRuns != 0 || p.UnreportedRuns != 0 || !slices.Equal(p.SpendSoFar, want) {
		t.Errorf("the JSON of the plan p is %+v, want 1,500 tokens, p/2 running with %+v", p, want)
	}
}

// TestAGrantAfterAnEarlierLeaseThatEndedIsRunning: an invocation whose first
// lease expired and that was granted a second lease, which has not ended, is
// listed as running, not cut off, with its last recorded spend.
//
// Verifies: RPT-006
func TestAGrantAfterAnEarlierLeaseThatEndedIsRunning(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	addRunOf(t, f, "p", "p/1", true, -1, 0)
	addLease(t, f, "p/1")
	addRecorded(t, f, "p/1", 1000, 3000, 4)
	endLease(t, f, "p/1", false)
	addLease(t, f, "p/1")
	p := jsonOf(t, f).Tracks[0].Plans[0]
	want := []docSpend{{Invocation: "p/1", Running: true, Reported: true, Tokens: 1000, CostMicrodollars: 3000, Seconds: 4}}
	if len(p.Running) != 1 || len(p.CutOff) != 0 || p.CutOffRuns != 0 || !slices.Equal(p.SpendSoFar, want) {
		t.Errorf("the JSON of the plan p is %+v, want p/1 running with %+v", p, want)
	}
}

// TestTheReportCountsTheLastRecordedSpendOfARunCutOff: an invocation with
// usage.recorded events of 1,000 and then 1,500 tokens, no result and a lease
// that expired is cut off with 1,500 tokens, which the totals include, and no
// spend is left out.
//
// Verifies: RPT-006
func TestTheReportCountsTheLastRecordedSpendOfARunCutOff(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	addRunOf(t, f, "p", "p/1", true, -1, 0)
	addLease(t, f, "p/1")
	addRecorded(t, f, "p/1", 1000, 3000, 4)
	addRecorded(t, f, "p/1", 1500, 4500, 8)
	endLease(t, f, "p/1", false)
	out := mustReport(t, f)
	// The tokens are the last recorded 1,500.
	checkTotals(t, out, "1,500", "")
	if got := fieldsOf(section(t, out, "Plan p"), "cut off"); len(got) != 1 || got[0] != "p/1, last recorded spend 1,500 tokens, $0.00" {
		t.Errorf("the plan p lists the cut off runs %q, want p/1 with its last recorded spend", got)
	}
	p := jsonOf(t, f).Tracks[0].Plans[0]
	want := []docSpend{{Invocation: "p/1", Reported: true, Tokens: 1500, CostMicrodollars: 4500, Seconds: 8}}
	if p.Tokens != 1500 || p.CostMicrodollars != 4500 || p.CutOffRuns != 1 || p.UnreportedRuns != 0 || len(p.Running) != 0 ||
		!slices.Equal(p.SpendSoFar, want) {
		t.Errorf("the JSON of the plan p is %+v, want 1,500 tokens and the spend so far %+v", p, want)
	}
}

// TestTheReportCountsNoAttemptForALostRun: a plan whose implementing run a stop
// of Form 31 cut off, with 1,000 tokens recorded, and that ran again with a result
// of 500 tokens, shows the attempts of a plan with one run, the tokens of both
// and the lost run as cut off with its recorded 1,000 tokens (decision 0761).
//
// Verifies: SVC-008
// Verifies: SPD-003
func TestTheReportCountsNoAttemptForALostRun(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	transition(f, clock(10, 1), &eventsv1alpha1.TransitionFired{Plan: "p", FromState: "planning", ToState: "implementing", Trigger: "result", Gate: "implement"})
	addRunOf(t, f, "p", "p/1", true, -1, 0)
	addLease(t, f, "p/1")
	addRecorded(t, f, "p/1", 1000, 3000, 4)
	f.add(events.New(&eventsv1alpha1.LeaseExpired{Lease: "p/1", Number: 1, ProcessEnded: true}, f.next()))
	transition(f, clock(10, 5), &eventsv1alpha1.TransitionFired{
		Plan: "p", FromState: "implementing", ToState: "implementing", Trigger: "in-doubt", Gate: "implement", LostRun: true,
	})
	addRunOf(t, f, "p", "p/2", true, 500, 1500)
	out := mustReport(t, f)
	plan := section(t, out, "Plan p")
	if got := field(plan, 4, "attempts"); got != "implement 1" {
		t.Errorf("the plan p has attempts %q, want implement 1: the run again uses none\n%s", got, out)
	}
	if got := field(plan, 4, "tokens"); got != "1,500" {
		t.Errorf("the plan p has tokens %q, want the 1,000 recorded and the result's 500\n%s", got, out)
	}
	if got := fieldsOf(plan, "cut off"); len(got) != 1 || got[0] != "p/1, last recorded spend 1,000 tokens, $0.00" {
		t.Errorf("the plan p lists the cut off runs %q, want p/1 with its recorded 1,000 tokens", got)
	}
}

// TestTheResultCountsAfterRecords: once an invocation reports, the usage of its
// result counts and the records before it do not.
//
// Verifies: SPD-003
func TestTheResultCountsAfterRecords(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	addRunOf(t, f, "p", "p/1", true, -1, 0)
	addLease(t, f, "p/1")
	addRecorded(t, f, "p/1", 1000, 3000, 4)
	addRecorded(t, f, "p/1", 1500, 4500, 8)
	f.add(events.New(&eventsv1alpha1.InvocationResult{
		Invocation: "p/1", Usage: &eventsv1alpha1.InvocationResult_Usage{Tokens: 1800, CostMicrodollars: 5400},
	}, f.next()))
	endLease(t, f, "p/1", true)
	out := mustReport(t, f)
	if got := field(section(t, out, "Plan p"), 4, "tokens"); got != "1,800" {
		t.Errorf("the plan p has tokens: %q, want the result's 1,800\n%s", got, out)
	}
	p := jsonOf(t, f).Tracks[0].Plans[0]
	if p.Tokens != 1800 || p.CostMicrodollars != 5400 || len(p.Running) != 0 || len(p.CutOff) != 0 || len(p.SpendSoFar) != 0 {
		t.Errorf("the JSON of the plan p is %+v, want 1,800 tokens and no run with no result", p)
	}
}

// checkTotals fails the test unless the plan p, its track t and the whole
// report of out show the tokens tokens and the line leavesOut, which is empty
// for none.
func checkTotals(t *testing.T, out, tokens, leavesOut string) {
	t.Helper()
	for _, c := range []struct {
		header string
		indent int
	}{{"Plan p", 4}, {"Track t", 2}, {"Report", 2}} {
		sec := section(t, out, c.header)
		if got := field(sec, c.indent, "tokens"); got != tokens {
			t.Errorf("%s has tokens: %q, want %s", c.header, got, tokens)
		}
		if got := field(sec, c.indent, "leaves out"); got != leavesOut {
			t.Errorf("%s has leaves out: %q, want %q", c.header, got, leavesOut)
		}
	}
}

// TestTheTextAndTheJSONShowTheSameRunsAndSpend: a log with a running invocation,
// a run cut off with a recorded spend and one with none shows the same totals,
// the same runs running and cut off, and the same spend of each, in the text
// and in the JSON.
//
// Verifies: RPT-006, RPT-004
func TestTheTextAndTheJSONShowTheSameRunsAndSpend(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	addRunOf(t, f, "p", "p/1", true, -1, 0)
	addLease(t, f, "p/1")
	addRecorded(t, f, "p/1", 1000, 3000, 4)
	addRunOf(t, f, "p", "p/2", true, -1, 0)
	addLease(t, f, "p/2")
	addRecorded(t, f, "p/2", 2500, 7500, 9)
	endLease(t, f, "p/2", false)
	addRunOf(t, f, "p", "p/3", true, -1, 0)
	addLease(t, f, "p/3")
	endLease(t, f, "p/3", false)
	addRunOf(t, f, "p", "p/4", true, -1, 0)
	addLease(t, f, "p/4")
	out := mustReport(t, f)
	rep := jsonOf(t, f)
	p := rep.Tracks[0].Plans[0]

	if p.Tokens != 3500 || p.CostMicrodollars != 10500 || p.CutOffRuns != 2 || p.UnreportedRuns != 2 {
		t.Errorf("the JSON of the plan p is %+v, want 3,500 tokens, 2 runs cut off and 2 with no reported spend", p)
	}
	if rep.Total.Tokens != p.Tokens || rep.Tracks[0].Total.UnreportedRuns != 2 {
		t.Errorf("the JSON totals are %+v and %+v, want the plan's", rep.Total, rep.Tracks[0].Total)
	}
	checkTotals(t, out, "3,500", "the spend of 2 runs with no reported spend")
	plan := section(t, out, "Plan p")
	if got := fieldsOf(plan, "running"); len(got) != 2 || got[0] != "p/1 (the log has no end of its lease yet), spend so far 1,000 tokens, $0.00" ||
		got[1] != "p/4 (the log has no end of its lease yet), no reported spend yet" {
		t.Errorf("the text lists the running runs %q", got)
	}
	if got := fieldsOf(plan, "cut off"); len(got) != 2 || got[0] != "p/2, last recorded spend 2,500 tokens, $0.01" || got[1] != "p/3, no reported spend" {
		t.Errorf("the text lists the cut off runs %q", got)
	}
	if len(p.Running) != 2 || p.Running[0] != "p/1" || p.Running[1] != "p/4" || len(p.CutOff) != 2 || p.CutOff[0] != "p/2" || p.CutOff[1] != "p/3" {
		t.Errorf("the JSON lists running %q and cut off %q, want p/1, p/4 and p/2, p/3", p.Running, p.CutOff)
	}
	wantSpend := []docSpend{
		{Invocation: "p/1", Running: true, Reported: true, Tokens: 1000, CostMicrodollars: 3000, Seconds: 4},
		{Invocation: "p/2", Reported: true, Tokens: 2500, CostMicrodollars: 7500, Seconds: 9},
		{Invocation: "p/3"},
		{Invocation: "p/4", Running: true},
	}
	if !slices.Equal(p.SpendSoFar, wantSpend) {
		t.Errorf("the JSON has the spend so far %+v, want %+v", p.SpendSoFar, wantSpend)
	}
}

// enterGate adds a transition.fired of the plan p into the state of gate, that a
// wait on the checks makes again with checks_pending.
func enterGate(f *fakeLog, gate string, pending bool) {
	f.add(events.New(&eventsv1alpha1.TransitionFired{
		Plan: "p", FromState: gate, ToState: gate, Trigger: "advance", Gate: gate, ChecksPending: pending,
	}, f.next()))
}

// TestReportCountsAWaitOnCIOnce: an attempt of a gate whose decisions repeat
// while a check is pending counts once in the gate outcomes and in the
// comparison, in the text and in the JSON.
//
// Verifies: RPT-007, RPT-001, RPT-003
func TestReportCountsAWaitOnCIOnce(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	enterGate(f, "outsideChecks", false)
	for range 30 {
		shadow(f, enforced(f, "p", "outsideChecks", deny), "p", "outsideChecks", allow)
		enterGate(f, "outsideChecks", true)
	}
	shadow(f, enforced(f, "p", "outsideChecks", allow), "p", "outsideChecks", allow)

	rep := jsonOf(t, f)
	p := rep.Tracks[0].Plans[0]
	if g := p.Gates["outsideChecks"]; g.Allow != 1 || g.Deny != 0 {
		t.Errorf("the JSON counts outsideChecks %+v, want 1 allow and 0 deny", g)
	}
	if c := p.Comparison["outsideChecks"]; c.Agree != 0 || c.Disagree != 1 || c.NotEvaluated != 0 {
		t.Errorf("the JSON compares outsideChecks %+v, want 0 agreements, 1 disagreement and 0 not evaluated", c)
	}
	if len(p.Disagreements) != 1 || p.Disagreements[0].Enforced != "deny" || p.Disagreements[0].Shadow != "allow" || len(p.NotEvaluated) != 0 {
		t.Errorf("the JSON lists the disagreements %+v and not evaluated %+v, want one, deny and allow", p.Disagreements, p.NotEvaluated)
	}
	out := mustReport(t, f)
	sec := section(t, out, "Plan p")
	if got := field(sec, 4, "gate outcomes"); got != "outsideChecks allow 1 deny 0" {
		t.Errorf("the text has gate outcomes %q, want outsideChecks allow 1 deny 0", got)
	}
	if got := field(sec, 4, "comparison"); !strings.Contains(got, "outsideChecks agree 0 disagree 1 not evaluated 0") {
		t.Errorf("the text has comparison %q, want 0 agreements, 1 disagreement and 0 not evaluated", got)
	}
	if d := fieldsOf(sec, "disagreement"); len(d) != 1 || !strings.Contains(d[0], "deny under the profile in use") || !strings.Contains(d[0], "allow under the shadow profile") {
		t.Errorf("the text lists the disagreements %q, want one", d)
	}
}

// TestReportSettlesAnAttemptAsDisagreeingThenNotEvaluatedThenAgreeing: an
// attempt is a disagreement when any shadow decision differed, else not
// evaluated when any was, else an agreement, listed with the pair that settled
// it.
//
// Verifies: RPT-007, RPT-003
func TestReportSettlesAnAttemptAsDisagreeingThenNotEvaluatedThenAgreeing(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	enterGate(f, "budgets", false)
	shadow(f, enforced(f, "p", "budgets", allow), "p", "budgets", allow)
	shadow(f, enforced(f, "p", "budgets", allow), "p", "budgets", notEv, "budgets.breached")
	enterGate(f, "scope", false)
	shadow(f, enforced(f, "p", "scope", allow), "p", "scope", notEv, "scope.paths")
	shadow(f, enforced(f, "p", "scope", allow), "p", "scope", deny)
	shadow(f, enforced(f, "p", "scope", allow), "p", "scope", allow)
	enterGate(f, "spec", false)
	shadow(f, enforced(f, "p", "spec", allow), "p", "spec", allow)
	shadow(f, enforced(f, "p", "spec", allow), "p", "spec", allow)

	p := jsonOf(t, f).Tracks[0].Plans[0]
	want := map[string]docComparison{
		"budgets": {NotEvaluated: 1}, "scope": {Disagree: 1}, "spec": {Agree: 1},
	}
	for gate, c := range want {
		if got := p.Comparison[gate]; got != c {
			t.Errorf("the JSON compares %s %+v, want %+v", gate, got, c)
		}
	}
	if len(p.NotEvaluated) != 1 || p.NotEvaluated[0].Gate != "budgets" || len(p.NotEvaluated[0].MissingFacts) != 1 || p.NotEvaluated[0].MissingFacts[0] != "budgets.breached" {
		t.Errorf("the JSON lists the not evaluated %+v, want budgets once with budgets.breached", p.NotEvaluated)
	}
	if len(p.Disagreements) != 1 || p.Disagreements[0].Gate != "scope" || p.Disagreements[0].Enforced != "allow" || p.Disagreements[0].Shadow != "deny" {
		t.Errorf("the JSON lists the disagreements %+v, want scope once, allow and deny", p.Disagreements)
	}
}

// TestReportCountsOneOutcomePerAttemptAndOneComparisonPerNonGateDecision: a gate
// with one decision in each of two attempts counts each, an attempt still open
// after three denies counts one deny, and each decision of an action that is no
// gate is compared alone.
//
// Verifies: RPT-007, RPT-001
func TestReportCountsOneOutcomePerAttemptAndOneComparisonPerNonGateDecision(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	enterGate(f, "scope", false)
	shadow(f, enforced(f, "p", "scope", deny), "p", "scope", allow)
	enterGate(f, "scope", false)
	shadow(f, enforced(f, "p", "scope", allow), "p", "scope", allow)
	// A log that ends in an attempt of outsideChecks after three denies.
	enterGate(f, "outsideChecks", false)
	for range 3 {
		enforced(f, "p", "outsideChecks", deny)
		enterGate(f, "outsideChecks", true)
	}
	// Two decisions of an action that is no gate, with no transition between.
	shadow(f, enforced(f, "p", "retry", allow), "p", "retry", deny)
	shadow(f, enforced(f, "p", "retry", allow), "p", "retry", deny)

	p := jsonOf(t, f).Tracks[0].Plans[0]
	if g := p.Gates["scope"]; g.Allow != 1 || g.Deny != 1 {
		t.Errorf("the JSON counts scope %+v, want 1 allow and 1 deny", g)
	}
	if c := p.Comparison["scope"]; c.Agree != 1 || c.Disagree != 1 || c.NotEvaluated != 0 {
		t.Errorf("the JSON compares scope %+v, want 1 agreement and 1 disagreement", c)
	}
	if g := p.Gates["outsideChecks"]; g.Allow != 0 || g.Deny != 1 {
		t.Errorf("the JSON counts outsideChecks %+v, want 0 allow and 1 deny", g)
	}
	if c := p.Comparison["retry"]; c.Disagree != 2 {
		t.Errorf("the JSON compares retry %+v, want 2 disagreements", c)
	}
	if _, ok := p.Gates["retry"]; ok {
		t.Errorf("the JSON counts retry, which is no gate, as a gate outcome: %+v", p.Gates)
	}
}

// TestReportListsTheFirstPairThatSettledAnAttempt: of several pairs that differ,
// and of several that are not evaluated, the report lists the first of the
// attempt.
//
// Verifies: RPT-007, RPT-003
func TestReportListsTheFirstPairThatSettledAnAttempt(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	enterGate(f, "scope", false)
	shadow(f, enforced(f, "p", "scope", allow), "p", "scope", deny)
	shadow(f, enforced(f, "p", "scope", deny), "p", "scope", allow)
	enterGate(f, "budgets", false)
	shadow(f, enforced(f, "p", "budgets", allow), "p", "budgets", notEv, "first.fact")
	shadow(f, enforced(f, "p", "budgets", allow), "p", "budgets", notEv, "second.fact")

	p := jsonOf(t, f).Tracks[0].Plans[0]
	if len(p.Disagreements) != 1 || p.Disagreements[0].Enforced != "allow" || p.Disagreements[0].Shadow != "deny" {
		t.Errorf("the JSON lists the disagreements %+v, want the first pair, allow and deny", p.Disagreements)
	}
	if len(p.NotEvaluated) != 1 || len(p.NotEvaluated[0].MissingFacts) != 1 || p.NotEvaluated[0].MissingFacts[0] != "first.fact" {
		t.Errorf("the JSON lists the not evaluated %+v, want the first pair, with first.fact", p.NotEvaluated)
	}
}

// TestReportListsThePairsOfTheAttemptsInTheOrderOfTheLog: two attempts that are
// in progress together are listed by the position of the pair that settled each,
// not by the position of the attempt's first decision.
//
// Verifies: RPT-007, RPT-003
func TestReportListsThePairsOfTheAttemptsInTheOrderOfTheLog(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	enterGate(f, "budgets", false)
	enterGate(f, "scope", false)
	enterGate(f, "spec", false)
	// budgets has the first decision, scope the second and spec the third, and
	// their pairs that settle come in the order spec, scope, budgets.
	shadow(f, enforced(f, "p", "budgets", allow), "p", "budgets", allow)
	shadow(f, enforced(f, "p", "scope", allow), "p", "scope", allow)
	shadow(f, enforced(f, "p", "spec", allow), "p", "spec", deny)
	shadow(f, enforced(f, "p", "scope", allow), "p", "scope", deny)
	shadow(f, enforced(f, "p", "budgets", allow), "p", "budgets", deny)

	p := jsonOf(t, f).Tracks[0].Plans[0]
	var got []string
	for _, d := range p.Disagreements {
		got = append(got, d.Gate)
	}
	if want := "spec scope budgets"; strings.Join(got, " ") != want {
		t.Errorf("the JSON lists the disagreements of %v, want %s, the order of the log", got, want)
	}

	g := &fakeLog{t: t}
	addPlan(g, "p", "t", clock(10, 0))
	enterGate(g, "budgets", false)
	enterGate(g, "scope", false)
	shadow(g, enforced(g, "p", "budgets", allow), "p", "budgets", allow)
	shadow(g, enforced(g, "p", "scope", allow), "p", "scope", notEv, "scope.paths")
	shadow(g, enforced(g, "p", "budgets", allow), "p", "budgets", notEv, "budgets.breached")
	got = nil
	for _, d := range jsonOf(t, g).Tracks[0].Plans[0].NotEvaluated {
		got = append(got, d.Gate)
	}
	if want := "scope budgets"; strings.Join(got, " ") != want {
		t.Errorf("the JSON lists the not evaluated of %v, want %s, the order of the log", got, want)
	}
}

// TestReportKeepsTheShadowDecisionsOfAnUnknownPlansDecisionInOneAttempt: the
// shadow decisions of an enforced decision of a plan that the log does not know
// join one attempt of the plan of the shadow decisions.
//
// Verifies: RPT-007, RPT-003
func TestReportKeepsTheShadowDecisionsOfAnUnknownPlansDecisionInOneAttempt(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	cause := enforced(f, "ghost", "scope", allow)
	shadow(f, cause, "p", "scope", deny)
	shadow(f, cause, "p", "scope", allow)

	p := jsonOf(t, f).Tracks[0].Plans[0]
	if c := p.Comparison["scope"]; c.Agree != 0 || c.Disagree != 1 || c.NotEvaluated != 0 {
		t.Errorf("the JSON compares scope %+v, want 1 disagreement alone", c)
	}
	if len(p.Disagreements) != 1 {
		t.Errorf("the JSON lists the disagreements %+v, want one", p.Disagreements)
	}
}

// TestReportCountsADenyThenAnAllowWithNoCountedTransitionAsOneAllow: a gate that
// is denied and then allowed from its escalated state, with no counted
// transition between, is one attempt counted with its last decision.
//
// Verifies: RPT-007, RPT-001
func TestReportCountsADenyThenAnAllowWithNoCountedTransitionAsOneAllow(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	enterGate(f, "scope", false)
	shadow(f, enforced(f, "p", "scope", deny), "p", "scope", allow)
	// The plan stops to ask, which uses no attempt.
	f.add(events.New(&eventsv1alpha1.TransitionFired{
		Plan: "p", FromState: "scope", ToState: "escalated", Trigger: shared.Asked,
	}, f.next()))
	shadow(f, enforced(f, "p", "scope", allow), "p", "scope", allow)

	p := jsonOf(t, f).Tracks[0].Plans[0]
	if g := p.Gates["scope"]; g.Allow != 1 || g.Deny != 0 {
		t.Errorf("the JSON counts scope %+v, want 1 allow and 0 deny", g)
	}
	if c := p.Comparison["scope"]; c.Agree != 0 || c.Disagree != 1 || c.NotEvaluated != 0 {
		t.Errorf("the JSON compares scope %+v, want 1 disagreement", c)
	}
}

// answer adds an approval.recorded of the plan about the tree t1 by ann,
// rejected or approved, recorded by the read when read is not empty.
func answer(f *fakeLog, plan string, rejected bool, read string) {
	a := eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED
	if rejected {
		a = eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED
	}
	attrs := f.next()
	attrs.Subject = plan
	f.add(events.New(&eventsv1alpha1.ApprovalRecorded{Person: "ann", Tree: "t1", Answer: a, Invocation: read}, attrs))
}

// TestReportStartsTheAttemptsOverAfterARejection: a rejection gives the plan's
// gates fresh attempts in the report, by the rule of the attempts fact, while
// each attempt before it keeps its own gate outcome, and another plan's
// attempts are left alone (decision 0684).
//
// Verifies: RPT-001, RPT-007
func TestReportStartsTheAttemptsOverAfterARejection(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	addPlan(f, "q", "t", clock(10, 0))
	transition(f, clock(10, 1), &eventsv1alpha1.TransitionFired{Plan: "q", FromState: "a", ToState: "b", Trigger: "result", Gate: "checks"})
	enterGate(f, "checks", false)
	enforced(f, "p", "checks", deny)
	enterGate(f, "checks", false)
	enforced(f, "p", "checks", deny)
	answer(f, "p", true, "")
	enterGate(f, "checks", false)
	enforced(f, "p", "checks", allow)
	out := mustReport(t, f)
	plan := section(t, out, "Plan p")
	if got := field(plan, 4, "attempts"); got != "checks 1" {
		t.Errorf("the plan p has attempts %q after a rejection and one entry, want checks 1\n%s", got, out)
	}
	if got := field(plan, 4, "gate outcomes"); got != "checks allow 1 deny 2" {
		t.Errorf("the plan p has gate outcomes %q, want checks allow 1 deny 2, one for each attempt\n%s", got, out)
	}
	if got := field(section(t, out, "Plan q"), 4, "attempts"); got != "checks 1" {
		t.Errorf("the plan q has attempts %q, want checks 1: the rejection of p leaves it alone\n%s", got, out)
	}
}

// TestReportKeepsTheAttemptsAfterARejectionThatDoesNotCount: a rejection that a
// read reports after its cancel, whether the cancel names the plan or only the
// read, or while an approval of its tree stands, starts nothing over (decision
// 0572).
//
// Verifies: RPT-001
func TestReportKeepsTheAttemptsAfterARejectionThatDoesNotCount(t *testing.T) {
	t.Parallel()
	for name, before := range map[string]func(t *testing.T, f *fakeLog){
		"a cancel that names the plan": func(_ *testing.T, f *fakeLog) {
			f.add(events.New(&eventsv1alpha1.CancelRequested{Invocation: "read-1", Plan: "p", RequestedBy: "kernel"}, f.next()))
		},
		"a cancel that names only the read": func(t *testing.T, f *fakeLog) {
			addInvocation(t, f, "p", "read-1", -1, 0)
			f.add(events.New(&eventsv1alpha1.CancelRequested{Invocation: "read-1", RequestedBy: "kernel"}, f.next()))
		},
		"an approval of its tree": func(_ *testing.T, f *fakeLog) { answer(f, "p", false, "") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := &fakeLog{t: t}
			addPlan(f, "p", "t", clock(10, 0))
			enterGate(f, "checks", false)
			before(t, f)
			answer(f, "p", true, "read-1")
			enterGate(f, "checks", false)
			if got := field(section(t, mustReport(t, f), "Plan p"), 4, "attempts"); got != "checks 2" {
				t.Errorf("the plan p has attempts %q after the read's rejection, want checks 2", got)
			}
		})
	}
}
