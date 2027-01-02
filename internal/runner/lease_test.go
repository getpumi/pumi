// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	"form31.dev/form31/api/gen/form31/runner/v1alpha1/runnerv1alpha1connect"
	"google.golang.org/protobuf/types/known/durationpb"
)

// The tests of the lease's renewal (decision 0666) run the runner with
// RunOne where a rule shows through it, and drive the keeper and a
// supervision directly only for the rules that RunOne cannot reach in a test:
// the word that the reviews are available, which only a read of the reviews
// waits for, and the time at which a supervision sends its first heartbeat.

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

// TestTheLeaseIsRenewedWhileTheRunnerStoresTheLog: the runner renews the
// lease on its schedule after the adapter exits, while it stores the log of
// the report, its last step before the report.
func TestTheLeaseIsRenewedWhileTheRunnerStoresTheLog(t *testing.T) {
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
// it reports, because the report ends the lease. The report takes ten
// heartbeat intervals, and a keeper left running would send a heartbeat within
// one.
func TestNoHeartbeatFollowsTheReport(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	var reporting atomic.Bool
	var during atomic.Int32
	f.service.onHeartbeat = func(context.Context) error {
		if reporting.Load() {
			during.Add(1)
		}
		return nil
	}
	f.service.onReport = func() {
		reporting.Store(true)
		time.Sleep(10 * testBeat)
		reporting.Store(false)
	}
	f.runOne(t)
	if got := during.Load(); got != 0 {
		t.Errorf("the runner sent %d heartbeats while it reported, want none", got)
	}
}

// TestACancelSeenWhileTheRunnerPreparesStopsTheAdapter: a cancel request that
// a heartbeat carries while the runner prepares the run stops the adapter as
// soon as it starts, and the invocation is reported cancelled.
func TestACancelSeenWhileTheRunnerPreparesStopsTheAdapter(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "waits")
	f.service.cancelAt = 1
	f.gateway.onOpen = func() { f.service.awaitHeartbeats(1) }
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED {
		t.Errorf("the outcome is %v, want cancelled; the log is\n%s", report.GetOutcome(), f.service.log())
	}
}

// TestALeaseLostWhileTheRunnerPreparesStartsNoAdapter: when a heartbeat while
// the runner prepares the run says that the lease is not current, when the
// control plane cannot be reached until the lease would end, or when a
// heartbeat does not answer before the lease would end, the runner starts no
// adapter and reports nothing, because the invocation may be granted again
// (decision 0205).
func TestALeaseLostWhileTheRunnerPreparesStartsNoAdapter(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		// heartbeat answers a heartbeat, and reports whether the lease is
		// lost with its error.
		heartbeat func(context.Context) (lost bool, err error)
	}{
		{"not current", func(context.Context) (bool, error) { return true, leaseNotCurrent }},
		{"unreachable", func(ctx context.Context) (bool, error) {
			// The runner gives each heartbeat the lease's end as its deadline.
			end, ok := ctx.Deadline()
			return ok && !time.Now().Before(end), unreachable
		}},
		{"no answer", func(ctx context.Context) (bool, error) {
			<-ctx.Done()
			return true, ctx.Err()
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, "success")
			var lost atomic.Bool
			f.service.onHeartbeat = func(ctx context.Context) error {
				ended, err := c.heartbeat(ctx)
				if ended {
					lost.Store(true)
				}
				return err
			}
			// The claim's lease is short, as every case loses it, and the
			// gateway opens the invocation once it is lost.
			f.service.claim.LeaseTimeout = durationpb.New(300 * time.Millisecond)
			f.gateway.onOpen = func() { waitFor(t, lost.Load) }
			if ran, err := RunOne(t.Context(), f.cfg); !ran || err == nil {
				t.Errorf("RunOne = %v, %v; want true and the error of the lost lease", ran, err)
			}
			f.checkNotStarted(t)
			if len(f.service.reports) != 0 {
				t.Errorf("the runner reported %v, want nothing", f.service.reports)
			}
		})
	}
}

// leaseNotCurrent is the error of a heartbeat or a log batch whose lease the
// control plane no longer holds as current.
var leaseNotCurrent = connect.NewError(connect.CodeAborted, "the lease is not current")

// leaseLoser makes the heartbeats of the fixture's service fail with err, as a
// failingHeartbeats does, from the time the function it returns is called, and
// that function waits until the lease is lost to the runner's keeper: until a
// heartbeat failed, and for an error that says that the control plane cannot be
// reached, until one failed after the lease had ended, counted from the last
// heartbeat that succeeded. For that error it first lets one heartbeat renew the
// lease for a short time, as the fixture's lease outlasts the test. It fails t
// when that does not come, as the hooks of
// the fakes that call it have no other test to report to.
func (f *fixture) leaseLoser(t *testing.T, err error) func() {
	t.Helper()
	var mu sync.Mutex
	var failing bool
	var failed, ended bool
	untilEnd := connect.CodeOf(err) == connect.CodeUnavailable
	f.cfg.Service = &failingHeartbeats{fakeService: f.service, err: err, whenCtx: func(ctx context.Context) bool {
		mu.Lock()
		defer mu.Unlock()
		if !failing {
			return false
		}
		failed = true
		// The keeper counts the lease from the time it sent its last good
		// heartbeat, which is earlier than any time that the fake sees, and
		// gives each heartbeat that count as its deadline. The lease has
		// ended for the keeper when a heartbeat fails at or after it, so the
		// test uses the keeper's own count and not one of its own, which
		// can differ by as much as the delay of a call.
		if d, ok := ctx.Deadline(); ok && !time.Now().Before(d) {
			ended = true
		}
		return true
	}}
	return func() {
		if untilEnd {
			f.service.setLeaseTimeout(time.Second)
			if !f.service.awaitHeartbeats(1) {
				t.Error("no heartbeat renewed the lease for the short time")
			}
		}
		mu.Lock()
		failing = true
		mu.Unlock()
		waitFor(t, func() bool {
			mu.Lock()
			defer mu.Unlock()
			if untilEnd {
				return ended
			}
			return failed
		})
	}
}

// loseTheLeaseAfterTheAdapterExits makes the heartbeats fail with err from the
// time the runner closes the gateway's token, which it does after the adapter
// exited, and waits until the keeper lost the lease (leaseLoser).
func (f *fixture) loseTheLeaseAfterTheAdapterExits(t *testing.T, err error) {
	t.Helper()
	f.gateway.onClose = f.leaseLoser(t, err)
}

// TestALeaseLostBeforeTheReportSendsNoReport: a run whose lease is lost after
// the adapter exited, while the runner stores the log, sends no report, and
// RunOne returns the error of the lost lease (requirement END-001, decision
// 0666).
//
// Verifies: END-001
func TestALeaseLostBeforeTheReportSendsNoReport(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		err  error
		want string
	}{
		{"not current", leaseNotCurrent, "the lease is not current"},
		{"unreachable until the lease would end", unreachable, "the lease of plan-1/1 ended"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, "success")
			// The log is the last thing the runner stores before the report.
			f.blobs.onPut = f.leaseLoser(t, c.err)
			ran, err := RunOne(t.Context(), f.cfg)
			if !ran || err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("RunOne = %v, %v; want true and an error that says %q", ran, err, c.want)
			}
			if len(f.service.reports) != 0 {
				t.Errorf("the runner reported %v after it lost the lease", f.service.reports)
			}
		})
	}
}

// TestAReportStartsNothingOnceTheLeaseIsLost: when the keeper found the lease
// lost before the runner begins its report, the runner neither stores the log
// nor sends a last batch, and reports nothing; RunOne returns the lost lease's
// error (requirement END-001).
//
// Verifies: END-001
func TestAReportStartsNothingOnceTheLeaseIsLost(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	var lost, batchesAfter atomic.Int32
	lose := f.leaseLoser(t, leaseNotCurrent)
	f.gateway.onClose = func() {
		lose()
		lost.Store(1)
	}
	f.service.onSendLog = func(context.Context) error {
		if lost.Load() == 1 {
			batchesAfter.Add(1)
		}
		return nil
	}
	ran, err := RunOne(t.Context(), f.cfg)
	if !ran || err == nil || !strings.Contains(err.Error(), "the lease is not current") {
		t.Errorf("RunOne = %v, %v; want true and the lease's error", ran, err)
	}
	if stored := f.blobs.stored(); len(stored) != 0 {
		t.Errorf("the runner stored %d blobs after it lost the lease, want none", len(stored))
	}
	if n := batchesAfter.Load(); n != 0 {
		t.Errorf("the runner sent %d log batches after it lost the lease, want none", n)
	}
	if len(f.service.reports) != 0 {
		t.Errorf("the runner reported %v after it lost the lease", f.service.reports)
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
	r.stopKeeper()
	var told atomic.Bool
	idleSupervision(r, func() { told.Store(true) }).supervise(t.Context())
	if !told.Load() {
		t.Error("the supervision that waits for the reviews was not told that they are available")
	}
}

// TestTheKeeperTriesAgainWhileTheControlPlaneCannotBeReached: a heartbeat
// outside a supervision that cannot reach the control plane is sent again
// an interval later, while the lease holds.
func TestTheKeeperTriesAgainWhileTheControlPlaneCannotBeReached(t *testing.T) {
	t.Parallel()
	service := &fakeService{}
	var calls atomic.Int32
	// failedAt is when the first heartbeat failed and retriedAt when the
	// next one came; only the fake's hook writes them, before the keeper
	// stops.
	var failedAt, retriedAt time.Time
	service.onHeartbeat = func(context.Context) error {
		if calls.Add(1) == 1 {
			failedAt = time.Now()
			return unreachable
		}
		retriedAt = time.Now()
		return nil
	}
	r := leasedRun(service)
	r.startKeeper(t.Context())
	renewed := service.awaitHeartbeats(1)
	r.stopKeeper()
	if !renewed {
		t.Fatalf("the keeper did not renew the lease after %d calls, the first of which could not reach the control plane; it ended with %v", calls.Load(), r.lost)
	}
	// A late wake only makes the gap longer, so the lower bound holds on a
	// busy machine.
	if gap := retriedAt.Sub(failedAt); gap < testBeat/2 {
		t.Errorf("the keeper sent the heartbeat again %v after the one that failed, want about an interval, %v", gap, testBeat)
	}
}

// TestASupervisionBeatsAtOnceWhenAHeartbeatIsDue: the time before a
// supervision counts, so a supervision that starts more than an interval after
// the last renewal sends a heartbeat at once, also when its process ends
// before the first tick.
// The run has the heartbeat interval of the product, a third of the lease. The
// renewal of the case "due" is half the lease ago, so that the heartbeat
// is due and the lease has not ended, which would give the heartbeat up at once
// (getpumi/pumi#344).
func TestASupervisionBeatsAtOnceWhenAHeartbeatIsDue(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		renewed time.Duration
		want    int
	}{{"due", -time.Hour / 2, 1}, {"not due", 0, 0}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			service := &fakeService{leaseTimeout: time.Hour}
			r := leasedRun(service)
			r.cfg.HeartbeatInterval = 0
			r.renewAt(time.Now().Add(c.renewed), time.Hour)
			s := idleSupervision(r, nil)
			_ = s.stdin.Close()
			s.supervise(t.Context())
			r.stopKeeper()
			if got := service.heartbeatCount(); got != c.want {
				t.Errorf("the supervision sent %d heartbeats, want %d", got, c.want)
			}
		})
	}
}

// TestASupervisionThatEndsTheInvocationDoesNotRestartTheKeeper: after a
// heartbeat says that the lease is not current, the keeper does not start
// again.
func TestASupervisionThatEndsTheInvocationDoesNotRestartTheKeeper(t *testing.T) {
	t.Parallel()
	service := &fakeService{onHeartbeat: func(context.Context) error {
		return connect.NewError(connect.CodeAborted, "the lease is not current")
	}}
	r := leasedRun(service)
	r.renewAt(time.Now().Add(-time.Hour), time.Hour)
	ex := idleSupervision(r, nil).supervise(t.Context())
	if ex.ended == nil {
		t.Fatalf("the supervision did not end the invocation: %+v", ex)
	}
	if r.keeper != nil {
		r.stopKeeper()
		t.Error("the keeper renews the lease of an invocation that ended")
	}
}

// TestASupervisionAfterTheLeaseWasLostEndsTheInvocation: a supervision that
// starts after the keeper found the lease lost, such as a rerun of a judge's
// command after the adapter exited, ends the invocation at once with the
// keeper's error.
func TestASupervisionAfterTheLeaseWasLostEndsTheInvocation(t *testing.T) {
	t.Parallel()
	// Only the keeper's first heartbeat fails, so that the supervision's
	// own heartbeats would not end the invocation.
	var failed atomic.Bool
	service := &fakeService{onHeartbeat: func(context.Context) error {
		if !failed.Swap(true) {
			return connect.NewError(connect.CodeAborted, "the lease is not current")
		}
		return nil
	}}
	r := leasedRun(service)
	r.startKeeper(t.Context())
	waitFor(t, func() bool {
		r.stopKeeper()
		lost := r.lost != nil
		r.startKeeper(t.Context())
		return lost
	})
	ex := idleSupervision(r, nil).supervise(t.Context())
	if ex.ended == nil || !strings.Contains(ex.ended.Error(), "the lease is not current") {
		t.Errorf("the supervision ended with %v, want the keeper's error", ex.ended)
	}
}

// TestTheTimeoutOfAHeartbeatResponseReplacesTheClaims: the claim gives a long
// lease timeout and a heartbeat's response a shorter one, after which the next
// heartbeat is due a third of the shorter one after that heartbeat was sent,
// and the lease ends the whole of it after. The test reads when they are due,
// which the keeper and a supervision wait for, instead of waiting for them.
//
// Verifies: GRD-004
func TestTheTimeoutOfAHeartbeatResponseReplacesTheClaims(t *testing.T) {
	t.Parallel()
	const answered = 30 * time.Minute
	r := leasedRun(&fakeService{leaseTimeout: answered})
	r.cfg.HeartbeatInterval = 0
	r.claim.LeaseTimeout = durationpb.New(3 * time.Hour)
	r.countLease()
	if got := r.nextBeat().Sub(r.claimed); got != time.Hour {
		t.Fatalf("the first heartbeat is due %v after the claim, want a third of its lease, %v", got, time.Hour)
	}
	next, ok := r.keepOnce(t.Context())
	if !ok {
		t.Fatalf("the keeper lost the lease: %v", r.lost)
	}
	if got := next.Sub(r.renewed); got != answered/3 {
		t.Errorf("the next heartbeat is due %v after the last, want a third of the response's timeout, %v", got, answered/3)
	}
	if got := r.leaseEnd().Sub(r.renewed); got != answered {
		t.Errorf("the lease ends %v after the last heartbeat, want the response's timeout, %v", got, answered)
	}
}

// TestNoKeeperStartsAfterTheLeaseIsLost: the keeper found the lease lost while
// no process ran, after which no keeper starts and no heartbeat is sent.
//
// Verifies: GRD-004
func TestNoKeeperStartsAfterTheLeaseIsLost(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	service := &fakeService{onHeartbeat: func(context.Context) error {
		calls.Add(1)
		return connect.NewError(connect.CodeAborted, "the lease is not current")
	}}
	r := leasedRun(service)
	r.renewAt(time.Now().Add(-time.Hour), time.Hour)
	r.startKeeper(t.Context())
	// The keeper's one heartbeat fails and ends it, so stopKeeper only waits.
	waitFor(t, func() bool { return calls.Load() > 0 })
	r.stopKeeper()
	if r.lost == nil {
		t.Fatal("the keeper did not find the lease lost")
	}
	r.startKeeper(t.Context())
	if r.keeper != nil {
		r.stopKeeper()
		t.Fatal("a keeper started after the lease was lost")
	}
	// A keeper that started would send a heartbeat at once, because the
	// lease was renewed an hour ago.
	time.Sleep(100 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		t.Errorf("the service had %d heartbeats, want only the one that found the lease lost", got)
	}
}

// leasedRun returns a run of the fake service's invocation, claimed now with
// the test's lease, whose lease the runner renews each testBeat.
func leasedRun(service runnerv1alpha1connect.RunnerServiceClient) *run {
	return &run{
		cfg:   Config{Service: service, LogInterval: 20 * time.Millisecond, HeartbeatInterval: testBeat},
		claim: &runnerv1alpha1.ClaimResponse{LeaseNumber: 4, LeaseTimeout: durationpb.New(testLeaseTimeout)},
		doc:   &runnerv1alpha1.Invocation{Invocation: "plan-1/1"}, claimed: time.Now(), lease: lease{keepsLease: true}, log: &logBuffer{},
	}
}

// keptRun returns a leased run whose keeper runs until the test ends.
func keptRun(t *testing.T, service runnerv1alpha1connect.RunnerServiceClient) *run {
	t.Helper()
	r := leasedRun(service)
	r.startKeeper(t.Context())
	t.Cleanup(r.stopKeeper)
	return r
}

// idleSupervision returns a supervision of r with no process, as a wait
// before a read is: it ends when the runner asks it to stop, or after a time
// far longer than a test needs. available, when set, is called when the
// reviews are available, and ends it.
func idleSupervision(r *run, available func()) *supervisor {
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

// heartbeatCount returns the number of heartbeats so far.
func (f *fakeService) heartbeatCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.heartbeats
}

// awaitHeartbeats waits until the service has had n more heartbeats than when
// it was called, and reports whether they came. It gives up after 30 s, far
// longer than they take also under load. The hooks of the fakes call it, which
// have no test to report to, so it does not use waitFor.
func (f *fakeService) awaitHeartbeats(n int) bool {
	want := f.heartbeatCount() + n
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); {
		if f.heartbeatCount() >= want {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

// TestAHeartbeatRenewsTheLeaseFromWhenItWasSent: the lease that a heartbeat
// renews is counted from when the runner sent it, not from when the control
// plane answered, so a slow answer cannot make the runner believe that the
// lease lasts longer than the control plane holds it (decision 0205,
// getpumi/pumi#362).
func TestAHeartbeatRenewsTheLeaseFromWhenItWasSent(t *testing.T) {
	t.Parallel()
	const answer = 200 * time.Millisecond
	service := &fakeService{onHeartbeat: func(context.Context) error {
		time.Sleep(answer)
		return nil
	}}
	r := leasedRun(service)
	sent := time.Now()
	if _, err := r.heartbeat(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r.renewed.Before(sent) || !r.renewed.Before(sent.Add(answer)) {
		t.Errorf("the lease was renewed from %v, %v after the heartbeat was sent; want from when it was sent, before the answer %v later",
			r.renewed, r.renewed.Sub(sent), answer)
	}
}

// TestTheFakeRefusesACallAfterItsDeadline: a real control plane cannot
// answer a call after the call's deadline, so the fake service refuses a
// heartbeat or a log batch whose deadline has passed when it would answer,
// also when its hook made it wait past the deadline, and renews no lease and
// keeps no lines then (getpumi/pumi#343, getpumi/pumi#380). Otherwise a
// runner test could pass only because the fake renewed a lease after the
// call's deadline, as the test of the keeper did in getpumi/pumi#340.
func TestTheFakeRefusesACallAfterItsDeadline(t *testing.T) {
	t.Parallel()
	waits := func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	}
	calls := []struct {
		name string
		// call makes the call with hook as the fake's hook and returns
		// what the fake kept of it, or "" for nothing, and its error.
		call func(ctx context.Context, hook func(context.Context) error) (string, error)
	}{
		{"heartbeat", func(ctx context.Context, hook func(context.Context) error) (string, error) {
			service := &fakeService{onHeartbeat: hook}
			_, err := service.Heartbeat(ctx, &runnerv1alpha1.HeartbeatRequest{Invocation: "plan-1/1", LeaseNumber: 4})
			if n := service.heartbeatCount(); n != 0 {
				return fmt.Sprintf("%d renewals of the lease", n), err
			}
			return "", err
		}},
		{"log batch", func(ctx context.Context, hook func(context.Context) error) (string, error) {
			service := &fakeService{onSendLog: hook}
			_, err := service.SendLog(ctx, &runnerv1alpha1.SendLogRequest{Invocation: "plan-1/1", LeaseNumber: 4, Output: []byte("a line\n")})
			return service.log(), err
		}},
	}
	for _, c := range []struct {
		name string
		// ended returns the context of the call, which has ended or ends
		// soon.
		ended func(context.Context) (context.Context, context.CancelFunc)
		hook  func(context.Context) error
		want  connect.Code
	}{
		{"passed before the call", func(ctx context.Context) (context.Context, context.CancelFunc) {
			return context.WithDeadline(ctx, time.Now())
		}, nil, connect.CodeDeadlineExceeded},
		{"passed while the hook waited", func(ctx context.Context) (context.Context, context.CancelFunc) {
			return context.WithTimeout(ctx, 50*time.Millisecond)
		}, waits, connect.CodeDeadlineExceeded},
		{"cancelled", func(ctx context.Context) (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(ctx)
			cancel()
			return ctx, cancel
		}, nil, connect.CodeCanceled},
	} {
		for _, call := range calls {
			t.Run(call.name+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				ctx, cancel := c.ended(t.Context())
				defer cancel()
				kept, err := call.call(ctx, c.hook)
				if got := connect.CodeOf(err); got != c.want {
					t.Errorf("the %s after its context ended returned %v with the code %v, want %v", call.name, err, got, c.want)
				}
				if kept != "" {
					t.Errorf("the fake kept %q of a %s after the call's context ended, want nothing", kept, call.name)
				}
			})
		}
	}
}

// TestAHeartbeatThatHangsEndsAtTheLeaseEnd: the supervision's heartbeat, like
// the keeper's, is given up when the lease would end, so a heartbeat that
// hangs, rather than failing at once, cannot keep the adapter running after
// the lease ended (decision 0205, getpumi/pumi#344). The heartbeats are those
// of failHeartbeatsAfterTheAdapterStarts, which renew the lease for a second once
// the adapter started, except that the first that would fail hangs instead,
// until the call's deadline or for hang, far longer than the lease, and then
// answers, so that the fake refuses it as a real control plane would. The test
// takes about a second, because the rule is a lease that ends in real time, and
// runs the whole RunOne because the rule is that the adapter stops.
func TestAHeartbeatThatHangsEndsAtTheLeaseEnd(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "stop")
	const hang = 30 * time.Second
	f.failHeartbeatsAfterTheAdapterStarts(t, endingLease)
	fail := f.service.onHeartbeat
	// hungAt is when the heartbeat began to hang; only the hook writes it,
	// before RunOne returns. Only one hangs, and the later ones fail at once,
	// so that a runner that renews the lease with the hanging one still ends.
	var hungAt time.Time
	var hung atomic.Bool
	f.service.onHeartbeat = func(ctx context.Context) error {
		if err := fail(ctx); err == nil || hung.Swap(true) {
			return err
		}
		hungAt = time.Now()
		select {
		case <-ctx.Done():
		case <-time.After(hang):
		}
		return nil
	}
	ran, err := RunOne(t.Context(), f.cfg)
	if hungAt.IsZero() {
		t.Fatalf("no heartbeat hung; RunOne = %v, %v", ran, err)
	}
	if after := time.Since(hungAt); after >= hang/2 {
		t.Errorf("the runner stopped the adapter %v after the heartbeat began to hang for %v; want at the lease end, within the lease of %v", after, hang, endingLease)
	}
	if want := "the lease of plan-1/1 ended at"; !ran || err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("RunOne = %v, %v; want true and an error that says %q", ran, err, want)
	}
	if len(f.service.reports) != 0 {
		t.Errorf("the runner reported %v after the lease ended", f.service.reports)
	}
	f.checkGone(t)
}

// TestASupervisionOfARunWithNoLeaseGivesItsHeartbeatsNoDeadline: a run that
// keeps no lease, such as a merge status, has no lease end, so its
// supervision's heartbeats are not given up at one; otherwise each would be
// sent with a deadline that had passed, the claim time, and end the run with
// a service that honors deadlines (getpumi/pumi#344).
func TestASupervisionOfARunWithNoLeaseGivesItsHeartbeatsNoDeadline(t *testing.T) {
	t.Parallel()
	service := &fakeService{}
	r := leasedRun(service)
	r.keepsLease = false
	// Only the first heartbeat is due during the test.
	r.cfg.HeartbeatInterval = time.Hour
	r.claim.LeaseTimeout = nil
	r.claimed = time.Now().Add(-time.Hour)
	s := idleSupervision(r, nil)
	s.beatFirst = true
	_ = s.stdin.Close()
	ex := s.supervise(t.Context())
	if ex.ended != nil {
		t.Errorf("the supervision of a run with no lease ended it with %v", ex.ended)
	}
	if got := service.heartbeatCount(); got != 1 {
		t.Errorf("the supervision's heartbeat was answered %d times, want 1", got)
	}
}

// hangOnce returns a hook of the fake service's SendLog that makes the first
// batch for which when returns true hang, until the call's context ends or for
// hang, and then answer, so that the fake refuses it if its context ended, as
// a real control plane would; every other batch goes through. hungAt returns
// when the batch began to hang, and false while none has.
func hangOnce(when func() bool, hang time.Duration) (hook func(context.Context) error, hungAt func() (time.Time, bool)) {
	var mu sync.Mutex
	var at time.Time
	hook = func(ctx context.Context) error {
		mu.Lock()
		if !at.IsZero() || !when() {
			mu.Unlock()
			return nil
		}
		at = time.Now()
		mu.Unlock()
		select {
		case <-ctx.Done():
		case <-time.After(hang):
		}
		return nil
	}
	hungAt = func() (time.Time, bool) {
		mu.Lock()
		defer mu.Unlock()
		return at, !at.IsZero()
	}
	return hook, hungAt
}

// TestALogBatchThatHangsEndsAtTheLeaseEnd: a log batch that the supervision
// sends while the adapter runs is given up when the lease would end, as its
// heartbeat is, so a batch that hangs, rather than failing at once, cannot
// keep the adapter running after the lease ended (decision 0205,
// getpumi/pumi#380); the run ends with the error that names the lease end.
// The heartbeats are those of failHeartbeatsAfterTheAdapterStarts, which renew
// the lease for lasts once the adapter started; the first batch after one of
// them failed, which carries the runner's note of that, hangs for hang, far
// longer than the lease. The test takes about four seconds, because the rule is
// a lease that ends in real time, within which a slow computer has to send a
// heartbeat and then the batch, and runs the whole RunOne because the rule is
// that the adapter stops.
func TestALogBatchThatHangsEndsAtTheLeaseEnd(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "stop")
	const lasts, hang = 4 * time.Second, 30 * time.Second
	hook, hungAt := hangOnce(f.failHeartbeatsAfterTheAdapterStarts(t, lasts), hang)
	f.service.onSendLog = hook
	ran, err := RunOne(t.Context(), f.cfg)
	at, hung := hungAt()
	// Where the lease ends before the batch is sent, as it can on a slow
	// computer, none hangs, and the run ends in the same way.
	if after := time.Since(at); hung && after >= hang/2 {
		t.Errorf("the runner stopped the adapter %v after the log batch began to hang for %v; want at the lease end, within the lease of %v", after, hang, lasts)
	}
	if want := "the lease of plan-1/1 ended at"; !ran || err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("RunOne = %v, %v; want true and an error that says %q", ran, err, want)
	}
	if len(f.service.reports) != 0 {
		t.Errorf("the runner reported %v after the lease ended", f.service.reports)
	}
	f.checkGone(t)
	if !hung {
		t.Skip("no log batch was sent before the lease ended, so none hung")
	}
}

// TestALastLogBatchThatHangsEndsAtTheLeaseEnd: the last log batch, which the
// runner sends for the report while the keeper renews the lease, is given up
// when the lease ends, so a batch that hangs cannot hold the runner past the
// lease end either (getpumi/pumi#380); the runner reports nothing and returns
// the error that names the lease end. The heartbeats cannot reach the control
// plane, and the batch hangs for hang, far longer than the lease. The test takes
// about a second, because the rule is a lease that ends in real time. It makes
// only the report and not a whole run, whose work after the adapter exits a slow
// computer may not end within the lease; where the lease ends before the batch
// is sent, the report ends in the same way.
func TestALastLogBatchThatHangsEndsAtTheLeaseEnd(t *testing.T) {
	t.Parallel()
	const hang = 30 * time.Second
	hook, _ := hangOnce(func() bool { return true }, hang)
	service := &fakeService{onSendLog: hook, onHeartbeat: func(context.Context) error { return unreachable }}
	r := leasedRun(service)
	r.cfg.Blobs = &fakeBlobs{}
	r.claim.LeaseTimeout = durationpb.New(endingLease)
	r.startKeeper(t.Context())
	t.Cleanup(r.stopKeeper)
	r.log.note("a last line")
	start := time.Now()
	err := r.report(t.Context(), &eventsv1alpha1.InvocationResult{}, eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, nil)
	if after := time.Since(start); after >= hang/2 {
		t.Errorf("the report returned after %v, while the last log batch hung for %v; want at the lease end, within the lease of %v", after, hang, endingLease)
	}
	if want := "the lease of plan-1/1 ended at"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("the report returned %v, want an error that says %q", err, want)
	}
	if len(service.reports) != 0 {
		t.Errorf("the runner reported %v after the lease ended", service.reports)
	}
}

// TestALogBatchGivenUpAfterARenewalMovedTheLeaseEndKeepsTheLease: the last log
// batch is sent while the keeper may renew the lease, and is given up at the
// lease end as it was when the batch was sent; when a renewal moved the end
// during the batch, the lease holds, so the batch's failure is a control
// plane that did not answer, which does not end the lease (decision 0205,
// getpumi/pumi#380). The batch here renews the lease itself, in place of the
// keeper, before it waits, so the renewal comes before the first end whatever
// the load; the end is 50 ms away, which the batch waits out.
func TestALogBatchGivenUpAfterARenewalMovedTheLeaseEndKeepsTheLease(t *testing.T) {
	t.Parallel()
	const first = 50 * time.Millisecond
	const hang = 30 * time.Second
	service := &fakeService{}
	r := leasedRun(service)
	r.renewAt(time.Now(), first)
	r.log.note("a line")
	service.onSendLog = func(ctx context.Context) error {
		r.renewAt(time.Now(), time.Hour)
		select {
		case <-ctx.Done():
		case <-time.After(hang):
		}
		return nil
	}
	sent := time.Now()
	err := r.sendLog(t.Context())
	if took := time.Since(sent); took >= hang/2 {
		t.Fatalf("the log batch was given up after %v, want at the lease end of %v", took, first)
	}
	if err == nil {
		t.Fatal("the log batch that hung until the lease end succeeded")
	}
	if lost := r.lostBy(err); lost != nil {
		t.Errorf("lostBy(%v) = %v; want nil, as the renewal moved the lease end", err, lost)
	}
}

// TestACallThatFailsForItsOwnReasonAtTheLeaseEndKeepsItsError: a call that
// fails with an error of its own, such as a lease that is not current, is not
// taken as one given up at the lease end, also when the lease end passed
// before it returned, so that the error still ends the lease at once when a
// renewal moved the end during the call (decision 0205, found by the code
// review of getpumi/pumi#381). The end is 50 ms away, which the call waits
// out.
func TestACallThatFailsForItsOwnReasonAtTheLeaseEndKeepsItsError(t *testing.T) {
	t.Parallel()
	service := &fakeService{}
	r := leasedRun(service)
	r.renewAt(time.Now(), 50*time.Millisecond)
	r.log.note("a line")
	service.onSendLog = func(ctx context.Context) error {
		r.renewAt(time.Now(), time.Hour)
		<-ctx.Done()
		return leaseNotCurrent
	}
	err := r.sendLog(t.Context())
	if lost := r.lostBy(err); lost == nil || connect.CodeOf(lost) != connect.CodeAborted {
		t.Errorf("lostBy(%v) = %v; want the call's own error, that the lease is not current", err, lost)
	}
}

// TestTheLastLogBatchReadsTheLeaseEndWhileTheKeeperRenewsIt: the last log
// batch is sent while the keeper runs, and it reads the lease end that the
// keeper's heartbeats write, which the race detector checks
// (getpumi/pumi#380). The claim was made a third of its lease ago, so the
// keeper's first heartbeat is due at once, and the batch waits until that
// heartbeat began before it answers. The batch learns of the heartbeat only
// from the heartbeat's hook, which runs before the keeper writes the lease
// end, and not through the fake's lock, which the keeper takes before it
// writes, so that the race detector sees the batch's read and the keeper's
// write as concurrent unless the lease end is written safely. For the same
// reason the keeper's context is not the test's: a context made from the
// test's, as each call's deadline is, takes the test context's lock.
func TestTheLastLogBatchReadsTheLeaseEndWhileTheKeeperRenewsIt(t *testing.T) {
	t.Parallel()
	const lease = time.Minute
	beat := make(chan struct{})
	var once sync.Once
	service := &fakeService{leaseTimeout: lease, onHeartbeat: func(context.Context) error {
		once.Do(func() { close(beat) })
		return nil
	}}
	r := leasedRun(service)
	r.claim.LeaseTimeout = durationpb.New(lease)
	r.claimed = time.Now().Add(-defaultBeatInterval(lease))
	r.startKeeper(context.WithoutCancel(t.Context()))
	t.Cleanup(r.stopKeeper)
	r.log.note("a line")
	service.onSendLog = func(ctx context.Context) error {
		select {
		case <-beat:
			return nil
		case <-ctx.Done():
			return errors.New("the keeper sent no heartbeat during the batch")
		}
	}
	if err := r.sendLog(t.Context()); err != nil {
		t.Errorf("the last log batch failed: %v", err)
	}
}

// TestALogBatchOfARunWithNoLeaseHasNoDeadline: a run that keeps no lease, such
// as a merge status, has no lease end, so its log batches are not given up at
// one; otherwise each would be sent with a deadline that had passed, the claim
// time, with a service that honors deadlines (getpumi/pumi#380).
func TestALogBatchOfARunWithNoLeaseHasNoDeadline(t *testing.T) {
	t.Parallel()
	service := &fakeService{}
	r := leasedRun(service)
	r.keepsLease = false
	r.claim.LeaseTimeout = nil
	r.claimed = time.Now().Add(-time.Hour)
	// A supervision counts the lease of every run, which for this one ends
	// at the claim.
	r.countLease()
	r.log.note("a line")
	if err := r.sendLog(t.Context()); err != nil {
		t.Errorf("the log batch of a run with no lease failed: %v", err)
	}
	if got := service.log(); !strings.Contains(got, "a line") {
		t.Errorf("the fake got %q, want the batch's line", got)
	}
}
