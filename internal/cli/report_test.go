// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
)

// The tests of pumi report read a log that a fake control plane holds, or a
// log that Env.ReadLog returns.

// reportDay is the day of the times of the logs of these tests.
var reportDay = time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)

// clock returns the time h:m of reportDay.
func clock(h, m int) time.Time {
	return reportDay.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
}

// reportRun runs pumi report with args on log, and returns its output and its
// error. A run with --log reads the events in logCopy and opens no session.
func reportRun(t *testing.T, log *fakeLog, logCopy []*cloudeventsv1.CloudEvent, args ...string) (string, error) {
	t.Helper()
	var out, stderr bytes.Buffer
	err := Main(t.Context(), append([]string{"report"}, args...), Env{
		Stdout: &out, Stderr: &stderr,
		Connect: func(context.Context, string) (*Session, error) {
			if log == nil {
				t.Error("pumi report opened a session")
				return nil, errors.New("no session")
			}
			return &Session{Client: log, Person: "person@example.com", Close: func() error { return nil }}, nil
		},
		ReadLog: func(string) ([]*cloudeventsv1.CloudEvent, error) { return logCopy, nil },
	})
	return out.String(), err
}

// mustReport runs pumi report on log and fails the test on an error.
func mustReport(t *testing.T, log *fakeLog, args ...string) string {
	t.Helper()
	out, err := reportRun(t, log, nil, args...)
	if err != nil {
		t.Fatalf("pumi report %v: %v\n%s", args, err, out)
	}
	return out
}

// section returns the lines of out from the line that is header to the line
// before the next line that is not indented deeper than it.
func section(t *testing.T, out, header string) []string {
	t.Helper()
	lines := strings.Split(out, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) != header {
			continue
		}
		depth := len(line) - len(strings.TrimLeft(line, " "))
		var got []string
		for _, next := range lines[i+1:] {
			if strings.TrimSpace(next) != "" && len(next)-len(strings.TrimLeft(next, " ")) <= depth {
				break
			}
			got = append(got, next)
		}
		return got
	}
	t.Fatalf("the report has no section %q:\n%s", header, out)
	return nil
}

// field returns the value of the line "key: value" at the indent of sec's
// first line that has that key at indent spaces, or "" when there is none.
func field(sec []string, indent int, key string) string {
	prefix := strings.Repeat(" ", indent) + key + ": "
	for _, line := range sec {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimPrefix(line, prefix)
		}
	}
	return ""
}

// fieldsOf returns the values of every line "key: value" of a plan's section,
// at its indent of 4, in sec.
func fieldsOf(sec []string, key string) []string {
	prefix := "    " + key + ": "
	var got []string
	for _, line := range sec {
		if strings.HasPrefix(line, prefix) {
			got = append(got, strings.TrimPrefix(line, prefix))
		}
	}
	return got
}

// addPlan adds the plan p of the track at the time at, or with no time when at
// is zero.
func addPlan(f *fakeLog, plan, track string, at time.Time) {
	if at.IsZero() {
		f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: plan, Track: track}, f.next()))
		return
	}
	f.addAt(at)(events.New(&eventsv1alpha1.PlanAdded{Plan: plan, Track: track}, f.next()))
}

// addInvocation adds the request of the invocation inv of plan and, when
// tokens is not negative, its result with that usage.
func addInvocation(t *testing.T, f *fakeLog, plan, inv string, tokens, microdollars int64) {
	t.Helper()
	f.add(events.New(requested(t, plan, inv, "tree", "commit"), f.next()))
	if tokens < 0 {
		return
	}
	f.add(events.New(&eventsv1alpha1.InvocationResult{
		Invocation: inv, Usage: &eventsv1alpha1.InvocationResult_Usage{Tokens: tokens, CostMicrodollars: microdollars},
	}, f.next()))
}

// transition adds a transition.fired of plan at the time at.
func transition(f *fakeLog, at time.Time, d *eventsv1alpha1.TransitionFired) {
	f.addAt(at)(events.New(d, f.next()))
}

// enforced adds an enforced decision of the gate of plan and returns its id.
func enforced(f *fakeLog, plan, gate string, outcome eventsv1alpha1.DecisionMade_Outcome) string {
	id := f.next().ID
	f.add(events.New(&eventsv1alpha1.DecisionMade{
		Plan: plan, Action: gate, Outcome: outcome, Mode: eventsv1alpha1.DecisionMade_MODE_ENFORCED,
	}, f.next()))
	return id
}

// shadow adds the shadow decision caused by the enforced decision cause.
func shadow(f *fakeLog, cause, plan, gate string, outcome eventsv1alpha1.DecisionMade_Outcome, missing ...string) {
	attrs := f.next()
	attrs.Cause = cause
	f.add(events.New(&eventsv1alpha1.DecisionMade{
		Plan: plan, Action: gate, Outcome: outcome, Mode: eventsv1alpha1.DecisionMade_MODE_SHADOW, MissingFacts: missing,
	}, attrs))
}

const (
	allow = eventsv1alpha1.DecisionMade_OUTCOME_ALLOW
	deny  = eventsv1alpha1.DecisionMade_OUTCOME_DENY
	notEv = eventsv1alpha1.DecisionMade_OUTCOME_NOT_EVALUATED
)

// richLog returns a log of two tracks. The plan a of the track t was added at
// 10:00 and had its last transition at 12:30; the plan b of t has no times; the
// plan c of the track u waited twice, and has shadow decisions.
func richLog(t *testing.T) *fakeLog {
	t.Helper()
	f := &fakeLog{t: t}
	addPlan(f, "a", "t", clock(10, 0))
	addPlan(f, "b", "t", time.Time{})
	addPlan(f, "c", "u", clock(10, 0))
	addInvocation(t, f, "a", "a/1", 1000, 100000)
	addInvocation(t, f, "a", "a/2", 500, 50000)
	addInvocation(t, f, "b", "b/1", 2500, 250000)
	addInvocation(t, f, "c", "c/1", 100, 10000)
	transition(f, clock(10, 30), &eventsv1alpha1.TransitionFired{Plan: "a", FromState: "x", ToState: "checks", Trigger: "result", Gate: "checks"})
	transition(f, clock(11, 30), &eventsv1alpha1.TransitionFired{Plan: "a", FromState: "checks", ToState: "checks", Trigger: "pending", Gate: "checks", ChecksPending: true})
	transition(f, clock(12, 30), &eventsv1alpha1.TransitionFired{Plan: "a", FromState: "checks", ToState: "checks", Trigger: "failed", Gate: "checks"})
	enforced(f, "a", "scope", deny)
	enforced(f, "a", "scope", allow)
	f.add(events.New(&eventsv1alpha1.WarningRaised{Gate: "scope", Plan: "a"}, f.next()))
	f.add(events.New(&eventsv1alpha1.OverrideRecorded{Gate: "scope", Plan: "a", Person: "p", Reason: "r"}, f.next()))
	f.add(events.New(&eventsv1alpha1.RulingReversed{Plan: "b", Person: "p", Reason: "r"}, f.next()))
	transition(f, clock(10, 30), &eventsv1alpha1.TransitionFired{
		Plan: "c", FromState: "x", ToState: "escalated", Trigger: "failed", WaitCause: eventsv1alpha1.WaitCause_WAIT_CAUSE_ATTEMPTS,
	})
	transition(f, clock(11, 0), &eventsv1alpha1.TransitionFired{
		Plan: "c", FromState: "escalated", ToState: "approval", Trigger: "answered", WaitCause: eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL,
	})
	shadow(f, enforced(f, "c", "scope", allow), "c", "scope", deny)
	shadow(f, enforced(f, "c", "spec", allow), "c", "spec", allow)
	shadow(f, enforced(f, "c", "budgets", allow), "c", "budgets", notEv, "budgets.breached")
	return f
}

// TestReportPrintsTheRunMetricsPerPlanAndTrack: pumi report prints for each plan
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
		"tokens": "1,500", "cost": "$0.15", "wall time": "2h30m", "attempts": "checks 2",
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
	if got := field(track, 2, "attempts"); got != "checks 2" {
		t.Errorf("the track t has attempts: %q, want checks 2", got)
	}
	// The plans are under their tracks.
	if plans := section(t, out, "Track u"); !strings.Contains(strings.Join(plans, "\n"), "Plan c") || strings.Contains(strings.Join(plans, "\n"), "Plan a") {
		t.Errorf("the track u does not hold exactly its plan c:\n%s", out)
	}
	// A plan whose events have no time has its wall time not known.
	if got := field(section(t, out, "Plan b"), 4, "wall time"); got != "not known" {
		t.Errorf("the plan b has wall time: %q, want not known", got)
	}
	if got := field(section(t, out, "Plan b"), 4, "tokens"); got != "2,500" {
		t.Errorf("the plan b has tokens: %q, want 2,500, its other metrics", got)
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

// TestReportLimitsItselfToTheNamedPlansAndTracks: --plan and --track leave out
// the other plans.
//
// Verifies: RPT-001
func TestReportLimitsItselfToTheNamedPlansAndTracks(t *testing.T) {
	t.Parallel()
	f := richLog(t)
	out := mustReport(t, f, "--plan", "a")
	if !strings.Contains(out, "Plan a") || !strings.Contains(out, "Track t") {
		t.Errorf("pumi report --plan a lacks the plan a or its track:\n%s", out)
	}
	for _, notWant := range []string{"Plan b", "Plan c", "Track u"} {
		if strings.Contains(out, notWant) {
			t.Errorf("pumi report --plan a shows %q:\n%s", notWant, out)
		}
	}
	if got := field(section(t, out, "Report"), 2, "tokens"); got != "1,500" {
		t.Errorf("the whole report of --plan a has tokens: %q, want 1,500", got)
	}
	out = mustReport(t, f, "--track", "u")
	if !strings.Contains(out, "Plan c") || strings.Contains(out, "Plan a") || strings.Contains(out, "Track t") {
		t.Errorf("pumi report --track u shows the wrong plans:\n%s", out)
	}
	out = mustReport(t, f, "--plan", "a", "--plan", "c")
	if !strings.Contains(out, "Plan a") || !strings.Contains(out, "Plan c") || strings.Contains(out, "Plan b") {
		t.Errorf("pumi report --plan a --plan c shows the wrong plans:\n%s", out)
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
	transition(f, clock(10, 0), &eventsv1alpha1.TransitionFired{Plan: "p", ToState: "escalated", WaitCause: eventsv1alpha1.WaitCause_WAIT_CAUSE_ATTEMPTS})
	transition(f, clock(10, 30), &eventsv1alpha1.TransitionFired{Plan: "p", FromState: "escalated", ToState: "planning"})
	transition(f, clock(11, 0), &eventsv1alpha1.TransitionFired{Plan: "p", ToState: "awaiting-approval", WaitCause: eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL})
	for _, at := range []time.Time{clock(9, 30), clock(9, 50)} {
		transition(f, at, &eventsv1alpha1.TransitionFired{Plan: "q", ToState: "capped", WaitCause: eventsv1alpha1.WaitCause_WAIT_CAUSE_CAP})
		transition(f, at.Add(5*time.Minute), &eventsv1alpha1.TransitionFired{Plan: "q", FromState: "capped", ToState: "planning"})
	}
	// The last event of the log is at 11:20.
	f.addAt(clock(11, 20))(events.New(&eventsv1alpha1.WarningRaised{Gate: "scope", Plan: "q"}, f.next()))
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
	if d := fieldsOf(c, "disagreement"); len(d) != 1 || !strings.Contains(d[0], "c") ||
		!strings.Contains(d[0], "scope") || !strings.Contains(d[0], "allow under the profile in use") || !strings.Contains(d[0], "deny under the shadow profile") {
		t.Errorf("the plan c lists the disagreements %q, want the one of scope", d)
	}
	if n := fieldsOf(c, "not evaluated"); len(n) != 1 || !strings.Contains(n[0], "budgets") || !strings.Contains(n[0], "budgets.breached") {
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

// jsonOf runs pumi report --json and returns the report it parses.
func jsonOf(t *testing.T, f *fakeLog) jsonReport {
	t.Helper()
	out := mustReport(t, f, "--json")
	var rep jsonReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("pumi report --json does not print one JSON object: %v\n%s", err, out)
	}
	return rep
}

// TestReportJSONHasTheNumbersOfTheText: pumi report --json prints one object
// with the cost in microdollars and the lengths in seconds, and the same tokens,
// cost, attempts, stops and comparison counts as the text.
//
// Verifies: RPT-004
func TestReportJSONHasTheNumbersOfTheText(t *testing.T) {
	t.Parallel()
	f := richLog(t)
	rep := jsonOf(t, f)
	if len(rep.Tracks) != 2 || rep.Tracks[0].Track != "t" || len(rep.Tracks[0].Plans) != 2 {
		t.Fatalf("the JSON has the tracks %+v, want t with two plans and u", rep.Tracks)
	}
	a := rep.Tracks[0].Plans[0]
	if a.Plan != "a" || a.Tokens != 1500 || a.CostMicrodollars != 150000 || a.Attempts["checks"] != 2 ||
		a.Gates["scope"].Allow != 1 || a.Gates["scope"].Deny != 1 || a.Warnings != 1 || a.Overrides != 1 || a.Reversals != 0 {
		t.Errorf("the JSON of the plan a is %+v", a)
	}
	if a.WallSeconds == nil || *a.WallSeconds != 9000 {
		t.Errorf("the JSON of the plan a has wall_seconds %v, want 9000", a.WallSeconds)
	}
	if b := rep.Tracks[0].Plans[1]; b.WallSeconds != nil {
		t.Errorf("the JSON of the plan b has wall_seconds %v, want null", *b.WallSeconds)
	}
	if rep.Tracks[0].Total.Tokens != 4000 || rep.Total.Tokens != 4100 || rep.Total.CostMicrodollars != 410000 {
		t.Errorf("the JSON totals are track t %d tokens, report %d tokens and %d microdollars", rep.Tracks[0].Total.Tokens, rep.Total.Tokens, rep.Total.CostMicrodollars)
	}

	// The text of the same log says the same.
	out := mustReport(t, f)
	text := section(t, out, "Plan a")
	if field(text, 4, "tokens") != "1,500" || field(text, 4, "attempts") != "checks 2" {
		t.Errorf("the text of the plan a differs from the JSON:\n%s", out)
	}
}

// TestReportJSONHasTheStopsAndTheComparisonOfTheText: pumi report --json has the
// stops, in seconds, and the comparison counts of the text of the same log.
//
// Verifies: RPT-004
func TestReportJSONHasTheStopsAndTheComparisonOfTheText(t *testing.T) {
	t.Parallel()
	f := richLog(t)
	rep := jsonOf(t, f)
	c := rep.Tracks[1].Plans[0]
	if s := c.Stops["attempts used up"]; s.Count != 1 || s.Seconds != 1800 {
		t.Errorf("the JSON of the plan c has the stops %+v, want 1 attempts used up of 1800 seconds", c.Stops)
	}
	if len(c.StopList) != 2 || c.StopList[0].Cause != "attempts used up" || c.StopList[0].Seconds == nil || *c.StopList[0].Seconds != 1800 {
		t.Errorf("the JSON of the plan c lists the stops %+v", c.StopList)
	}
	if k := c.Comparison["scope"]; k.Disagree != 1 || c.Comparison["spec"].Agree != 1 || c.Comparison["budgets"].NotEvaluated != 1 {
		t.Errorf("the JSON of the plan c has the comparison %+v", c.Comparison)
	}
	if len(c.Disagreements) != 1 || len(c.NotEvaluated) != 1 || c.NotEvaluated[0].MissingFacts[0] != "budgets.breached" || !rep.HasShadow {
		t.Errorf("the JSON of the plan c lists the disagreements %+v and the not evaluated %+v", c.Disagreements, c.NotEvaluated)
	}

	out := mustReport(t, f)
	if got := field(section(t, out, "Plan c"), 4, "stops by cause"); !strings.Contains(got, "attempts used up 1 totalling 30m") {
		t.Errorf("the text of the plan c has stops by cause %q, want it to hold attempts used up 1 totalling 30m", got)
	}
}

// TestReportTotalsAreTheSumsOfTheRecordedUsage: the tokens and cost of each plan,
// track and the whole report are the sums of the usage of the invocation.result
// events; an invocation that started and has no result is listed as cut off
// with its spend not known, and the totals that cover it say that they leave it
// out.
//
// Verifies: RPT-006
func TestReportTotalsAreTheSumsOfTheRecordedUsage(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	addPlan(f, "q", "u", clock(10, 0))
	addInvocation(t, f, "p", "p/1", 12000, 600000)
	addInvocation(t, f, "p", "p/2", 345, 78900)
	addInvocation(t, f, "p", "p/3", -1, 0)
	f.add(events.New(&eventsv1alpha1.InvocationStarted{Invocation: "p/3", Runner: "r"}, f.next()))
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
		if got := field(sec, c.indent, "leaves out"); got != "the spend of 1 run cut off" {
			t.Errorf("%s has leaves out: %q, want the spend of 1 run cut off", c.header, got)
		}
	}
	if got := fieldsOf(section(t, out, "Plan p"), "cut off"); len(got) != 1 || !strings.Contains(got[0], "p/3") || !strings.Contains(got[0], "spend not known") {
		t.Errorf("the plan p lists the cut off runs %q, want p/3 with its spend not known", got)
	}
	if got := field(section(t, out, "Plan q"), 4, "leaves out"); got != "" {
		t.Errorf("the plan q, which has no run cut off, has leaves out: %q", got)
	}

	rep := jsonOf(t, f)
	p := rep.Tracks[0].Plans[0]
	if p.Tokens != 12345 || p.CostMicrodollars != 678900 || p.CutOffRuns != 1 || len(p.CutOff) != 1 || p.CutOff[0] != "p/3" {
		t.Errorf("the JSON of the plan p is %+v", p)
	}
	if rep.Total.Tokens != 12352 || rep.Total.CostMicrodollars != 678970 || rep.Total.CutOffRuns != 1 {
		t.Errorf("the JSON total is %+v", rep.Total)
	}
}

// TestReportWithALogReadsNoSession: pumi report --log reads the events through
// Env.ReadLog and opens no session.
//
// Verifies: RPT-005
func TestReportWithALogReadsNoSession(t *testing.T) {
	t.Parallel()
	f := richLog(t)
	var evs []*cloudeventsv1.CloudEvent
	for _, e := range f.entries {
		evs = append(evs, e.GetEvent())
	}
	var asked string
	var out bytes.Buffer
	err := Main(t.Context(), []string{"report", "--log", "/copy/log.jsonl"}, Env{
		Stdout: &out, Stderr: &bytes.Buffer{},
		Connect: func(context.Context, string) (*Session, error) {
			t.Error("pumi report --log opened a session")
			return nil, errors.New("no session")
		},
		ReadLog: func(path string) ([]*cloudeventsv1.CloudEvent, error) { asked = path; return evs, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if asked != "/copy/log.jsonl" {
		t.Errorf("pumi report --log read %q, want /copy/log.jsonl", asked)
	}
	if got := field(section(t, out.String(), "Plan a"), 4, "tokens"); got != "1,500" {
		t.Errorf("the report of the copy has tokens %q for the plan a, want 1,500", got)
	}

	// A copy that cannot be read is an error that the command returns.
	err = Main(t.Context(), []string{"report", "--log", "x"}, Env{
		Stdout: &out, Stderr: &bytes.Buffer{},
		ReadLog: func(string) ([]*cloudeventsv1.CloudEvent, error) { return nil, errors.New("line 3: does not chain") },
	})
	if err == nil || !strings.Contains(err.Error(), "line 3") {
		t.Errorf("pumi report --log of a damaged copy returned %v, want an error naming the line", err)
	}
}
