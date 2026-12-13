// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
)

// The tests of pumi report read a log that a fake control plane holds, or a
// log that Env.ReadLog returns. This file holds their helpers and the tests of
// the command; report_fold_test.go, report_json_test.go and report_text_test.go
// hold the tests of what the report counts, of its JSON and of its text.

// reportDay is the day of the times of the logs of these tests.
var reportDay = time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)

// clock returns the time h:m of reportDay.
func clock(h, m int) time.Time {
	return reportDay.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
}

// reportRun runs pumi report with args on log, which opens a session, and
// returns its output and its error.
func reportRun(t *testing.T, log *fakeLog, args ...string) (string, error) {
	t.Helper()
	var out, stderr bytes.Buffer
	err := Main(t.Context(), append([]string{"report"}, args...), Env{
		Stdout: &out, Stderr: &stderr,
		Connect: func(context.Context, string) (*Session, error) {
			return &Session{Client: log, Person: "person@example.com", Close: func() error { return nil }}, nil
		},
	})
	return out.String(), err
}

// mustReport runs pumi report on log and fails the test on an error.
func mustReport(t *testing.T, log *fakeLog, args ...string) string {
	t.Helper()
	out, err := reportRun(t, log, args...)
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

// field returns the value of the line "key: value" of sec's first line that
// has that key at indent spaces, or "" when there is none.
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
	addRunOf(t, f, plan, inv, false, tokens, microdollars)
}

// addRunOf adds the request of the invocation inv of plan, its start when
// started and, when tokens is not negative, its result with that usage.
func addRunOf(t *testing.T, f *fakeLog, plan, inv string, started bool, tokens, microdollars int64) {
	t.Helper()
	f.add(events.New(requested(t, plan, inv, "tree", "commit"), f.next()))
	if started {
		f.add(events.New(&eventsv1alpha1.InvocationStarted{Invocation: inv, Runner: "r"}, f.next()))
	}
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
// 10:00 and had its last transition at 12:30; the plan b of t has no times,
// and waits for approval since a transition with no time; the plan c of the
// track u waited twice, and has shadow decisions. The plan a also has an
// enforced decision of a permission, which is no gate.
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
	// The scope gate denies in one attempt and allows in the next: the plan
	// enters a state of the gate between them.
	enforced(f, "a", "scope", deny)
	transition(f, clock(12, 30), &eventsv1alpha1.TransitionFired{Plan: "a", FromState: "checks", ToState: "scope", Trigger: "failed", Gate: "scope"})
	enforced(f, "a", "scope", allow)
	enforced(f, "a", "permissions", allow)
	f.add(events.New(&eventsv1alpha1.WarningRaised{Gate: "scope", Plan: "a"}, f.next()))
	f.add(events.New(&eventsv1alpha1.OverrideRecorded{Gate: "scope", Plan: "a", Person: "p", Reason: "r"}, f.next()))
	f.add(events.New(&eventsv1alpha1.RulingReversed{Plan: "b", Person: "p", Reason: "r"}, f.next()))
	f.add(events.New(&eventsv1alpha1.TransitionFired{
		Plan: "b", ToState: "approval", WaitCause: eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL,
	}, f.next()))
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
	out = mustReport(t, f, "--plan", "a", "--track", "t")
	if !strings.Contains(out, "Plan a") || strings.Contains(out, "Plan b") {
		t.Errorf("pumi report --plan a --track t shows the wrong plans:\n%s", out)
	}
}

// TestReportRefusesAPlanOutsideTheTracksNamed: a plan and a track that does not
// hold it, or a plan or track that the log lacks, is an error and not an empty
// report.
//
// Verifies: RPT-001
func TestReportRefusesAPlanOutsideTheTracksNamed(t *testing.T) {
	t.Parallel()
	f := richLog(t)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--plan", "a", "--track", "u"}, `"a"`},
		{[]string{"--plan", "a", "--plan", "c", "--track", "t"}, `"c"`},
		{[]string{"--plan", "nope"}, `no plan "nope"`},
		{[]string{"--track", "nope"}, `no track "nope"`},
	} {
		out, err := reportRun(t, f, c.args...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("pumi report %v returned %v, want an error that holds %s\n%s", c.args, err, c.want, out)
		}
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
