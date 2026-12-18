// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
)

// The tests of the usage so far that each heartbeat carries (requirement
// SPD-001, getpumi/pumi#322).

// heartbeatCap is how many heartbeats a test waits for the usage it expects
// before it cancels the run anyway, so that a run that never carries it ends
// and the test fails instead of hanging: the heartbeats of 10 s on the
// fixture's lease, so that the wait does not grow with the lease.
var heartbeatCap = int(10 * time.Second / heartbeatInterval(testLeaseTimeout))

// cancelOnUsage makes the heartbeats carry a cancel request once a heartbeat
// carried a usage for which seen is true, or after heartbeatCap heartbeats. It
// returns whether the cap made it cancel: a test that expects a heartbeat
// during the run to carry the usage fails when it did, because after the
// adapter exited the heartbeats of the evidence checks carry the final count
// too.
func (f *fixture) cancelOnUsage(seen func(*eventsv1alpha1.InvocationResult_Usage) bool) *atomic.Bool {
	var capped atomic.Bool
	f.service.cancelWhen = func() bool {
		if f.service.heartbeats >= heartbeatCap {
			capped.Store(true)
			return true
		}
		for _, u := range f.service.usages {
			if u != nil && seen(u) {
				return true
			}
		}
		return false
	}
	return &capped
}

// carried returns the usages that heartbeats carried, and nil entries left out.
func (f *fixture) carried() []*eventsv1alpha1.InvocationResult_Usage {
	f.service.mu.Lock()
	defer f.service.mu.Unlock()
	out := []*eventsv1alpha1.InvocationResult_Usage{}
	for _, u := range f.service.usages {
		if u != nil {
			out = append(out, u)
		}
	}
	return out
}

// checkCarriedDuringTheRun fails the test unless a heartbeat carried a usage
// for which want is true and the cap did not end the run, which would let the
// heartbeats after the adapter exited satisfy want.
func (f *fixture) checkCarriedDuringTheRun(t *testing.T, capped *atomic.Bool, want func(*eventsv1alpha1.InvocationResult_Usage) bool, what string) {
	t.Helper()
	if capped.Load() {
		t.Errorf("no heartbeat during the run carried %s; the run was cancelled by the cap of %d heartbeats; they carried %v", what, heartbeatCap, f.carried())
		return
	}
	for _, u := range f.carried() {
		if want(u) {
			return
		}
	}
	t.Errorf("no heartbeat carried %s; they carried %v", what, f.carried())
}

// Verifies: SPD-001
func TestHeartbeatsCarryTheGatewaysTotalsSoFar(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "stop")
	f.gateway.totals = GatewayTotals{Tokens: 1_000, CostMicrodollars: 3_000}
	want := func(u *eventsv1alpha1.InvocationResult_Usage) bool {
		return u.GetTokens() == 1_000 && u.GetCostMicrodollars() == 3_000 && u.GetSeconds() >= 1
	}
	capped := f.cancelOnUsage(want)
	f.runOne(t)
	f.checkCarriedDuringTheRun(t, capped, want, "1,000 tokens, 3,000 microdollars and the seconds since the adapter started")
}

// Verifies: SPD-001
func TestHeartbeatsCarryTheSignInCountSoFar(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "figures then waits")
	f.signIn()
	want := func(u *eventsv1alpha1.InvocationResult_Usage) bool {
		return u.GetTokens() == 2*oneFigureTokens && u.GetCostMicrodollars() == microdollars(2*figurePicodollars)
	}
	capped := f.cancelOnUsage(want)
	f.runOne(t)
	f.checkCarriedDuringTheRun(t, capped, want, "the count of two figures")
}

// Verifies: SPD-001
func TestHeartbeatsOfAFallbackCarryTheFirstRunsUsage(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "limited but the fallback waits")
	f.withFallback(t, false)
	// The fake gateway's totals are those of each run, so the fallback's
	// heartbeats carry the first run's and the fallback's own.
	want := func(u *eventsv1alpha1.InvocationResult_Usage) bool {
		return u.GetTokens() == 2*gatewayTokens && u.GetCostMicrodollars() == 2*gatewayCost
	}
	capped := f.cancelOnUsage(want)
	f.runOne(t)
	f.checkCarriedDuringTheRun(t, capped, want, "the first run's usage and the fallback's")
}

// spentRun returns a minimal run of an agent run through the gateway g, with
// the spend of run.go's wiring, whose log is its own.
func spentRun(g Gateway) *run {
	log := &logBuffer{}
	r := &run{
		cfg: Config{Gateway: g}, log: log, adapter: fakeAdapterName, budget: &harnessv1alpha1.Usage{},
		doc: &runnerv1alpha1.Invocation{
			Invocation: "plan-1/1",
			Component:  &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN},
			Capabilities: &harnessv1alpha1.Capabilities{
				Network: &harnessv1alpha1.Capabilities_Network{Access: harnessv1alpha1.Capabilities_Network_ACCESS_GATEWAY},
			},
		},
	}
	r.spend = newSpend(g, log.note)
	return r
}

// Verifies: SPD-001
func TestTheUsageSoFarFollowsTheGatewayThroughTheRunsCalls(t *testing.T) {
	t.Parallel()
	g := &fakeGateway{}
	r := spentRun(g)
	if _, err := r.openGateway(Adapter{}); err != nil {
		t.Fatal(err)
	}
	g.grow(2_000, 6_000)
	if got := r.spend.soFar(); got.GetTokens() != 2_000 || got.GetCostMicrodollars() != 6_000 {
		t.Errorf("the usage so far with the token open is %v, want the gateway's 2,000 tokens and 6,000 microdollars", got)
	}
	g.read = false
	totals, err := r.closeGateway()
	if err != nil {
		t.Fatal(err)
	}
	if !g.read || totals.Tokens != 2_000 || totals.CostMicrodollars != 6_000 {
		t.Errorf("closeGateway returned %+v after reading the totals %v, want 2,000 tokens and 6,000 microdollars read", totals, g.read)
	}
	if _, stillOpen := g.state(); stillOpen {
		t.Error("closeGateway left the token open")
	}
	if got := r.spend.soFar(); got.GetTokens() != 2_000 || got.GetCostMicrodollars() != 6_000 {
		t.Errorf("the usage so far after the gateway closed is %v, want the adapter's final 2,000 tokens and 6,000 microdollars", got)
	}
}

// Verifies: SPD-001
func TestAGatewayWhoseTotalsCannotBeReadLeavesNoCount(t *testing.T) {
	t.Parallel()
	g := &fakeGateway{}
	r := spentRun(g)
	if _, err := r.openGateway(Adapter{}); err != nil {
		t.Fatal(err)
	}
	g.totalsErr = errors.New("the gateway is gone")
	if _, err := r.closeGateway(); err == nil {
		t.Fatal("closeGateway returned no error for totals that cannot be read")
	}
	if got := r.spend.soFar(); got != nil {
		t.Errorf("the usage so far after a failed read is %v, want none", got)
	}
	if text := logText(r.log); strings.Contains(text, "for the usage so far") {
		t.Errorf("a heartbeat read the totals of the closed token: the log says\n%s", text)
	}
}

// Verifies: SPD-001
func TestTheSignInCountThatSettleHandsOverIsThatOfTheResult(t *testing.T) {
	t.Parallel()
	r := spentRun(nil)
	r.cfg.Price = testPrice
	r.meter = newMeter(r.budget, r.cfg.Price)
	r.spend.metered(r.meter)
	// An adapter that passes no figures, as Codex does, has the count of its
	// result's usage, which the heartbeats of an evidence check carry.
	res := &harnessv1alpha1.Result{Usage: &harnessv1alpha1.Usage{Tokens: 500, CostMicrodollars: 700}}
	if got := r.spend.soFar(); got != nil {
		t.Fatalf("the usage so far before the result is %v, want none", got)
	}
	r.usage(res, GatewayTotals{}, &eventsv1alpha1.InvocationResult{})
	if got := r.spend.soFar(); got.GetTokens() != 500 || got.GetCostMicrodollars() != 700 {
		t.Errorf("the usage so far after the result is %v, want the result's 500 tokens and 700 microdollars", got)
	}
}

// Verifies: SPD-001
func TestTheEndedAttemptsCountWhileNoSourceIsOpen(t *testing.T) {
	t.Parallel()
	sp := newSpend(&fakeGateway{}, func(string, ...any) {})
	if got := sp.soFar(); got != nil {
		t.Fatalf("the usage so far of a run with no count is %v, want none", got)
	}
	sp.endAttempt(&eventsv1alpha1.InvocationResult_Usage{Tokens: 1_000, CostMicrodollars: 2_000})
	if got := sp.soFar(); got.GetTokens() != 1_000 || got.GetCostMicrodollars() != 2_000 {
		t.Errorf("the usage so far between the attempts is %v, want the first run's 1,000 tokens and 2,000 microdollars", got)
	}
}

// Verifies: SPD-001
func TestALaterStartDoesNotMoveTheStartTime(t *testing.T) {
	t.Parallel()
	sp := newSpend(&fakeGateway{}, func(string, ...any) {})
	sp.endAttempt(&eventsv1alpha1.InvocationResult_Usage{Tokens: 1})
	sp.adapterStarted(time.Now().Add(-10 * time.Second))
	sp.adapterStarted(time.Now())
	if got := sp.soFar(); got.GetSeconds() < 10 {
		t.Errorf("the usage so far has %d s, want at least the 10 s since the first adapter started", got.GetSeconds())
	}
}

// Verifies: SPD-001
func TestManyFailedReadsOfTheTotalsMakeOneNote(t *testing.T) {
	t.Parallel()
	g := &fakeGateway{}
	var notes []string
	sp := newSpend(g, func(format string, _ ...any) { notes = append(notes, format) })
	token, err := g.Open("plan-1/1", fakeAdapterName, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	sp.opened(token)
	g.totalsErr = errors.New("the gateway is gone")
	for range 5 {
		if got := sp.soFar(); got != nil {
			t.Fatalf("the usage so far after a failed read is %v, want none", got)
		}
	}
	if len(notes) != 1 {
		t.Errorf("the failed reads made %d notes, want one: %q", len(notes), notes)
	}
}

// Verifies: SPD-001
func TestHeartbeatsCarryNoUsageWithoutFigures(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "stop")
	f.signIn()
	// The cancel waits for the adapter to have written its process id, which
	// is when it runs. Once it exited, the runner has settled the count of its
	// result's usage, which the later heartbeats carry, so the test looks only
	// at the heartbeats up to the one that answered with the cancel.
	cancelled := 0
	f.service.cancelWhen = func() bool {
		if _, err := os.Stat(filepath.Join(f.pidDir, "pid")); err != nil {
			return false
		}
		if cancelled == 0 {
			cancelled = f.service.heartbeats
		}
		return true
	}
	f.runOne(t)
	f.service.mu.Lock()
	defer f.service.mu.Unlock()
	if cancelled < 1 {
		t.Fatalf("the runner sent %d heartbeats before the cancel, want at least 1", cancelled)
	}
	for i, u := range f.service.usages[:cancelled] {
		if u != nil {
			t.Errorf("heartbeat %d carried the usage %v, want none on the sign-in path before any figure", i+1, u)
		}
	}
}
