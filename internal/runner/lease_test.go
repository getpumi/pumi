// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	"getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1/runnerv1alpha1connect"
	"google.golang.org/protobuf/types/known/durationpb"
)

// TestTheLeaseIsRenewedWhileTheRunnerPrepares: the runner renews the lease on
// its schedule from the claim also while it prepares the run, before the
// adapter starts, so that a slow preparation does not let the lease end. In
// getpumi/pumi#329 a checkout under CI's load took longer than the lease,
// with no heartbeat, and the control plane aborted the lease.
func TestTheLeaseIsRenewedWhileTheRunnerPrepares(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	var renewed atomic.Bool
	f.gateway.onOpen = func() { renewed.Store(f.service.awaitHeartbeats(2)) }
	f.runOne(t)
	if !renewed.Load() {
		t.Errorf("the runner sent no heartbeats while the gateway opened the invocation; the log is\n%s", f.service.log())
	}
}

// TestTheLeaseIsRenewedUntilTheReport: the runner renews the lease on its
// schedule after the adapter exits, while it stores the outputs and the
// log, until it reports.
func TestTheLeaseIsRenewedUntilTheReport(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	var puts, renewed atomic.Int32
	f.blobs.onPut = func() {
		puts.Add(1)
		if f.service.awaitHeartbeats(2) {
			renewed.Add(1)
		}
	}
	f.runOne(t)
	if puts.Load() == 0 || renewed.Load() != puts.Load() {
		t.Errorf("the runner renewed the lease during %d of the %d stores of a blob, want all; the log is\n%s", renewed.Load(), puts.Load(), f.service.log())
	}
}

// TestNoHeartbeatFollowsTheReport: the runner stops renewing the lease before
// it reports, because the report ends the lease.
func TestNoHeartbeatFollowsTheReport(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	reporting := &slowReports{fakeService: f.service}
	f.cfg.Service = reporting
	f.runOne(t)
	if got := reporting.during.Load(); got != 0 {
		t.Errorf("the runner sent %d heartbeats while it reported, want none", got)
	}
}

// TestTheKeeperKeepsACancelForTheNextSupervision: a cancel request that a
// heartbeat outside a supervision carries stops the next supervision's process
// as soon as it starts.
func TestTheKeeperKeepsACancelForTheNextSupervision(t *testing.T) {
	t.Parallel()
	service := &fakeService{cancelAt: 1}
	r := keptRun(t, service)
	if !service.awaitHeartbeats(1) {
		t.Fatal("the keeper sent no heartbeat")
	}
	r.pause()
	ex := waitUntilStopped(t, r, nil).supervise(t.Context())
	if !ex.cancelled {
		t.Errorf("the supervision after the keeper's heartbeat that carried a cancel was not cancelled: %+v", ex)
	}
}

// TestTheKeeperKeepsTheWordThatTheReviewsAreAvailable: the control plane says
// once that the reviews are available; when a heartbeat outside a
// supervision carries it, the next supervision that waits for them ends its
// wait at once.
func TestTheKeeperKeepsTheWordThatTheReviewsAreAvailable(t *testing.T) {
	t.Parallel()
	var said atomic.Bool
	service := &fakeService{availableWhen: func() bool { return !said.Swap(true) }}
	r := keptRun(t, service)
	if !service.awaitHeartbeats(1) {
		t.Fatal("the keeper sent no heartbeat")
	}
	r.pause()
	var told atomic.Bool
	s := waitUntilStopped(t, r, func() { told.Store(true) })
	s.supervise(t.Context())
	if !told.Load() {
		t.Error("the supervision that waits for the reviews was not told that they are available")
	}
}

// TestTheKeeperTriesAgainWhileTheControlPlaneCannotBeReached: a heartbeat
// outside a supervision that cannot reach the control plane is sent again
// an interval later.
func TestTheKeeperTriesAgainWhileTheControlPlaneCannotBeReached(t *testing.T) {
	t.Parallel()
	service := &fakeService{}
	var calls atomic.Int32
	r := keptRun(t, &failingHeartbeats{fakeService: service, when: func() bool { return calls.Add(1) <= 2 }, err: unreachable})
	defer r.pause()
	if !service.awaitHeartbeats(1) {
		t.Errorf("the keeper renewed the lease after %d calls that could not reach the control plane, want once after two", calls.Load())
	}
}

// TestASupervisionBeatsAtOnceWhenAHeartbeatIsDue: the time before a
// supervision counts, so a supervision that starts more than an interval after
// the last renewal sends a heartbeat at once, also when its process ends
// before the first tick.
func TestASupervisionBeatsAtOnceWhenAHeartbeatIsDue(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		renewed time.Duration
		want    int
	}{{"due", -time.Hour, 1}, {"not due", 0, 0}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			service := &fakeService{}
			r := leasedRun(service)
			r.renewed, r.timeout = time.Now().Add(c.renewed), time.Hour
			done := make(chan error, 1)
			done <- nil
			written := make(chan struct{})
			close(written)
			(&supervisor{run: r, stdin: &waiter{stopped: make(chan struct{})}, written: written, done: done}).supervise(t.Context())
			if service.heartbeats != c.want {
				t.Errorf("the supervision sent %d heartbeats, want %d", service.heartbeats, c.want)
			}
		})
	}
}

// TestASupervisionThatEndsTheInvocationDoesNotHandTheLeaseBack: after a
// heartbeat says that the lease is not current, the keeper does not start
// again.
func TestASupervisionThatEndsTheInvocationDoesNotHandTheLeaseBack(t *testing.T) {
	t.Parallel()
	service := &fakeService{}
	stale := connect.NewError(connect.CodeAborted, "the lease is not current")
	r := leasedRun(&failingHeartbeats{fakeService: service, when: func() bool { return true }, err: stale})
	r.renewed, r.timeout = time.Now().Add(-time.Hour), time.Hour
	ex := waitUntilStopped(t, r, nil).supervise(t.Context())
	if ex.ended == nil {
		t.Fatalf("the supervision did not end the invocation: %+v", ex)
	}
	if r.keeper != nil {
		r.pause()
		t.Error("the keeper renews the lease of an invocation that ended")
	}
}

// slowReports is the fake RunnerService whose Report takes several heartbeat
// intervals, and that counts the heartbeats sent meanwhile.
type slowReports struct {
	*fakeService
	reporting atomic.Bool
	during    atomic.Int32
}

func (s *slowReports) Heartbeat(ctx context.Context, req *runnerv1alpha1.HeartbeatRequest) (*runnerv1alpha1.HeartbeatResponse, error) {
	if s.reporting.Load() {
		s.during.Add(1)
	}
	return s.fakeService.Heartbeat(ctx, req)
}

func (s *slowReports) Report(ctx context.Context, req *runnerv1alpha1.ReportRequest) (*runnerv1alpha1.ReportResponse, error) {
	s.reporting.Store(true)
	defer s.reporting.Store(false)
	time.Sleep(5 * testLeaseTimeout)
	return s.fakeService.Report(ctx, req)
}

// leasedRun returns a run of the fake service's invocation, claimed now with
// the test's lease, whose lease the runner renews.
func leasedRun(service runnerv1alpha1connect.RunnerServiceClient) *run {
	return &run{
		cfg:   Config{Service: service, LogInterval: 20 * time.Millisecond},
		claim: &runnerv1alpha1.ClaimResponse{LeaseNumber: 4, LeaseTimeout: durationpb.New(testLeaseTimeout)},
		doc:   &runnerv1alpha1.Invocation{Invocation: "plan-1/1"}, claimed: time.Now(), keepsLease: true, log: &logBuffer{},
	}
}

// keptRun returns a leased run whose keeper runs until the test ends.
func keptRun(t *testing.T, service runnerv1alpha1connect.RunnerServiceClient) *run {
	t.Helper()
	r := leasedRun(service)
	r.keep(t.Context())
	t.Cleanup(r.pause)
	return r
}

// waitUntilStopped returns a supervision of r with no process: it waits until
// the runner asks it to stop, or until a time far longer than the test needs.
// available, when set, is called when the reviews are available, and stops
// the wait.
func waitUntilStopped(t *testing.T, r *run, available func()) *supervisor {
	t.Helper()
	input := &waiter{stopped: make(chan struct{})}
	written := make(chan struct{})
	close(written)
	done := make(chan error, 1)
	go func() {
		select {
		case <-input.stopped:
		case <-time.After(5 * time.Second):
		}
		done <- nil
	}()
	s := &supervisor{run: r, stdin: input, written: written, done: done}
	if available != nil {
		s.available = func() { available(); _ = input.Close() }
	}
	return s
}

// awaitHeartbeats waits until the service has had n more heartbeats than when
// it was called, and reports whether they came. It gives up after a time far
// longer than n heartbeats take on the fixture's lease, even under load.
func (f *fakeService) awaitHeartbeats(n int) bool {
	f.mu.Lock()
	want := f.heartbeats + n
	f.mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		got := f.heartbeats
		f.mu.Unlock()
		if got >= want {
			return true
		}
		time.Sleep(testLeaseTimeout / 10)
	}
	return false
}
