// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"context"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"getpumi.dev/pumi/api/events"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	"google.golang.org/protobuf/types/known/durationpb"
)

// readFixture returns a fixture whose invocation is a read of the check results
// of the head commit h2, which the fake forge adapter answers with out.
func readFixture(t *testing.T, out string) *fixture {
	t.Helper()
	f := newFixture(t, forgeReadMode)
	setFake(t, fakeAdapterOutput, out)
	f.withForge(t)
	f.externalAction()
	f.doc.OutputMessage = "pumi.forge.v1alpha1.CheckResults"
	f.doc.ForgeAction = &harnessv1alpha1.ForgeAction{
		Kind: harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS, HeadCommit: &harnessv1alpha1.Commit{Name: "h2"}, Trunk: "main",
	}
	return f
}

// passedAndPending is the output of a read that reports ci passed and lint
// pending for the head commit h2.
const passedAndPending = `{"headCommit":"h2","results":[` +
	`{"check":"ci","commit":"h2","result":"RESULT_PASSED"},{"check":"lint","commit":"h2","result":"RESULT_PENDING"}]}`

// TestEachResultReadIsReportedAsACheckIngested: the report of a read that
// succeeds holds one check.ingested for each result, with the check, the head
// commit and the result, whose subject is the invocation.
//
// Verifies: CIR-003
func TestEachResultReadIsReportedAsACheckIngested(t *testing.T) {
	t.Parallel()
	report := readFixture(t, passedAndPending).runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Fatalf("the outcome is %v, want succeeded", report.GetOutcome())
	}
	var got []string
	ids := map[string]bool{}
	for _, e := range report.GetEvents() {
		var c eventsv1alpha1.CheckIngested
		if e.GetType() != events.TypeCheckIngested || e.GetProtoData().UnmarshalTo(&c) != nil {
			t.Fatalf("the report holds the event %v, want only check.ingested", e)
		}
		if e.GetSource() != "/runner" || e.GetAttributes()["subject"].GetCeString() != "plan-1/1" {
			t.Errorf("the event %v has another source than the runner's or another subject than the invocation", e)
		}
		ids[e.GetId()] = true
		got = append(got, c.GetCheck()+" "+c.GetCommit()+" "+c.GetResult().String())
	}
	want := "ci h2 RESULT_PASSED, lint h2 RESULT_PENDING"
	if strings.Join(got, ", ") != want || len(ids) != 2 {
		t.Errorf("the report holds %q with %d ids, want %q with 2", got, len(ids), want)
	}
}

// TestAReadWithAWrongResultFails: the runner fails a read whose output names
// another head commit, or holds a result for another commit, with no check name
// or that is not passed, failed or pending, records none of its results and
// says why in the log.
//
// Verifies: CIR-002
func TestAReadWithAWrongResultFails(t *testing.T) {
	t.Parallel()
	const good = `{"check":"ci","commit":"h2","result":"RESULT_PASSED"}`
	of := func(results ...string) string {
		return `{"headCommit":"h2","results":[` + strings.Join(results, ",") + `]}`
	}
	for name, tc := range map[string]struct{ out, why string }{
		"another head commit":         {`{"headCommit":"h1","results":[]}`, "another commit"},
		"no head commit":              {`{}`, "another commit"},
		"a result for another commit": {of(good, `{"check":"lint","commit":"h1","result":"RESULT_PASSED"}`), "another commit"},
		"no check name":               {of(good, `{"commit":"h2","result":"RESULT_PASSED"}`), "no check name"},
		"an unspecified result":       {of(good, `{"check":"lint","commit":"h2"}`), "not passed, failed or pending"},
		"an unknown result":           {of(good, `{"check":"lint","commit":"h2","result":9}`), "not passed, failed or pending"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			readFixture(t, tc.out).checkFailsWithNothing(t, tc.why)
		})
	}
}

// checkFailsWithNothing runs the fixture's invocation, which must fail with no
// event and no output, and with why in its log.
func (f *fixture) checkFailsWithNothing(t *testing.T, why string) {
	t.Helper()
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED || len(report.GetEvents()) != 0 || report.GetResult().GetOutput() != "" {
		t.Errorf("the report is %v with the events %v and the output %q, want failed with neither",
			report.GetOutcome(), report.GetEvents(), report.GetResult().GetOutput())
	}
	if log := f.service.log(); !strings.Contains(log, why) {
		t.Errorf("the log does not say %q; it is\n%s", why, log)
	}
}

// TestTheRunnerWaitsTheCheckIntervalBeforeARead: the forge adapter starts no
// sooner than the check interval after the claim, the lease is renewed while
// the runner waits, and the read's seconds do not hold the wait.
//
// It takes about four seconds, and does not use the seam of timers.go, because
// its subject is the real duration: that the runner's own timer of the check
// interval, with the time package's, holds the forge adapter back for the
// interval, while the lease is renewed and the read's seconds leave the wait
// out. The interval has to be longer than the fake adapter can start late or run
// under the load of the other tests (decisions 0583 and 0586).
//
// Verifies: CIR-005
func TestTheRunnerWaitsTheCheckIntervalBeforeARead(t *testing.T) {
	t.Parallel()
	// Long enough that the fake adapter, a test binary built with -race,
	// neither starts that late by itself nor runs that long, under the load
	// of the other tests. Without GORACE=atexit_sleep_ms=0 it also waits a
	// second when it exits.
	const interval = 4 * time.Second
	f := readFixture(t, passedAndPending)
	f.cfg.CheckInterval = interval
	var claimed time.Time
	f.service.onClaim = func() { claimed = time.Now() }
	var renewed atomic.Int64
	f.service.cancelWhen = func() bool {
		if time.Since(claimed) < interval {
			renewed.Add(1)
		}
		return false
	}
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Fatalf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if waited := adapterStart(t, f.service.log()).Sub(claimed); waited < interval {
		t.Errorf("the forge adapter started %v after the claim, want no sooner than %v", waited, interval)
	}
	// Half the heartbeats due in the wait, as the runner sends them late
	// under load, and at least one.
	if n, want := renewed.Load(), max(1, int64(interval/heartbeatInterval(testLeaseTimeout))/2); n < want {
		t.Errorf("the runner sent %d heartbeats while it waited, want at least %d, the lease renewed", n, want)
	}
	if seconds := report.GetResult().GetUsage().GetSeconds(); seconds >= int64(interval/time.Second) {
		t.Errorf("the read's usage is %d s, want it not to hold the wait of %v", seconds, interval)
	}
}

// adapterStart returns when the fake forge adapter logged that it started.
func adapterStart(t *testing.T, log string) time.Time {
	t.Helper()
	for line := range strings.Lines(log) {
		if rest, ok := strings.CutPrefix(line, startedAt); ok {
			nanos, err := strconv.ParseInt(strings.TrimSpace(rest), 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			return time.Unix(0, nanos)
		}
	}
	t.Fatalf("the forge adapter did not log when it started; the log is\n%s", log)
	return time.Time{}
}

// TestAReadWithACheckIntervalOfZeroMakesNoTimerOfIt: the runner makes no timer of
// the check interval for a read when the interval is zero, so the forge adapter
// starts with no wait; with an interval it makes one.
//
// Verifies: GRD-009
func TestAReadWithACheckIntervalOfZeroMakesNoTimerOfIt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		interval time.Duration
		waits    int32
	}{{"zero", 0, 0}, {"an hour, fired at once", time.Hour, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := readFixture(t, passedAndPending)
			f.cfg.CheckInterval = tc.interval
			var waits atomic.Int32
			f.cfg.timers.interval = func(d time.Duration) (<-chan time.Time, func()) {
				waits.Add(1)
				return firedAtOnce(d)
			}
			if report := f.runOne(t); report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
				t.Errorf("the outcome is %v, want succeeded; the runner's lines are\n%s", report.GetOutcome(), runnerLines(f.service.log()))
			}
			if got := waits.Load(); got != tc.waits {
				t.Errorf("the runner made %d timers of the check interval, want %d", got, tc.waits)
			}
		})
	}
}

// TestACancelWhileTheRunnerWaitsReportsTheReadCancelled: a cancel while the
// runner waits before a read ends the wait, and the runner reports the read
// cancelled without starting the forge adapter.
//
// Verifies: CIR-005
func TestACancelWhileTheRunnerWaitsReportsTheReadCancelled(t *testing.T) {
	t.Parallel()
	f := readFixture(t, passedAndPending)
	f.cfg.CheckInterval = time.Hour
	f.service.cancelAt = 2
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	if _, err := RunOne(ctx, f.cfg); err != nil {
		t.Fatalf("RunOne: %v", err)
	}
	report := f.service.report(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED || len(report.GetEvents()) != 0 {
		t.Errorf("the report is %v with the events %v, want cancelled with none", report.GetOutcome(), report.GetEvents())
	}
	f.checkNotStarted(t)
}

// TestAStopWhileTheRunnerWaitsEndsTheReadWithoutAReport: a runner that stops
// while it waits before a read does not start the forge adapter and reports
// nothing, so the read is in doubt.
//
// Verifies: CIR-005, CIR-006
func TestAStopWhileTheRunnerWaitsEndsTheReadWithoutAReport(t *testing.T) {
	t.Parallel()
	f := readFixture(t, passedAndPending)
	f.cfg.CheckInterval = time.Hour
	ctx, stop := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer stop()
	if _, err := RunOne(ctx, f.cfg); err == nil {
		t.Error("RunOne = nil, want the error of the stop")
	}
	if len(f.service.reports) != 0 {
		t.Errorf("the runner reported %v, want nothing", f.service.reports)
	}
	f.checkNotStarted(t)
}

// TestOnlyAReadWaitsTheCheckInterval: the runner starts the forge adapter for
// any other external action at once.
//
// Verifies: CIR-005
func TestOnlyAReadWaitsTheCheckInterval(t *testing.T) {
	t.Parallel()
	f := newFixture(t, forgeTokenMode)
	f.withForge(t)
	f.externalAction()
	f.cfg.CheckInterval = time.Hour
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	if _, err := RunOne(ctx, f.cfg); err != nil {
		t.Fatalf("RunOne: %v", err)
	}
	if report := f.service.report(t); report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Errorf("the outcome is %v, want succeeded", report.GetOutcome())
	}
}

// TestACancelSeenByTheHeartbeatAfterTheWaitKeepsTheForgeAdapterFromStarting:
// a cancel that the control plane gives in answer to the heartbeat that the
// runner sends when the wait ends, with no heartbeat during the wait, reports
// the read cancelled without starting the forge adapter.
//
// Verifies: CIR-005
func TestACancelSeenByTheHeartbeatAfterTheWaitKeepsTheForgeAdapterFromStarting(t *testing.T) {
	t.Parallel()
	f := readFixture(t, passedAndPending)
	f.cfg.CheckInterval = 200 * time.Millisecond
	// A lease of an hour sends the first heartbeat after 20 minutes, so the
	// only heartbeat before the adapter would start is the one after the wait.
	f.service.claim.LeaseTimeout = durationpb.New(time.Hour)
	f.service.leaseTimeout = time.Hour
	f.service.cancelAt = 1
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	if _, err := RunOne(ctx, f.cfg); err != nil {
		t.Fatalf("RunOne: %v", err)
	}
	report := f.service.report(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED || len(report.GetEvents()) != 0 {
		t.Errorf("the report is %v with the events %v, want cancelled with none", report.GetOutcome(), report.GetEvents())
	}
	f.checkNotStarted(t)
}
