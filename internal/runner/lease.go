// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"connectrpc.com/connect/v2"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
)

// lease is a run's lease: when it was last renewed and for how long, and the
// keeper that renews it while no supervision does, from the claim to the
// report (decision 0666).
//
// While the keeper runs, only its goroutine reads and writes these fields,
// except end, which the run reads for the last log batch; the run reads and
// writes the others only after stopKeeper, which waits for the goroutine to
// end.
type lease struct {
	// renewed is when the runner sent the call that last renewed the lease,
	// the claim or a heartbeat, and leaseTimeout the timeout that the call
	// gave; renewed is zero until the lease is first counted.
	renewed      time.Time
	leaseTimeout time.Duration
	// end is when the lease ends unless a heartbeat renews it, renewed plus
	// leaseTimeout, or nil until the lease is first counted; only renewAt
	// writes it. It is the one field that the run reads while the keeper
	// runs, for the deadline of the last log batch.
	end atomic.Pointer[time.Time]
	// keepsLease is set for a run of an invocation of the log, which RunOne
	// claims; it is not set for a run that is no invocation of the log, such
	// as a merge status (merge.go).
	keepsLease bool
	// keeper is the running keeper, or nil.
	keeper *keeper
	// What the keeper's heartbeats brought, for the next supervision:
	// cancelSeen is a cancel request, reviewsSeen whether one said
	// that the reviews are available, which the control plane says only
	// once, and lost the error that ended the lease, after which the run
	// starts no process and reports nothing.
	cancelSeen  *runnerv1alpha1.HeartbeatResponse_Cancel
	reviewsSeen bool
	lost        error
}

// keeper is the goroutine that renews the lease of a run on its schedule
// while no supervision does: while the runner prepares the run, between its
// processes, and after the last one until the report (getpumi/pumi#329).
type keeper struct {
	stop chan struct{}
	done chan struct{}
}

// countLease counts the lease from the claim, when nothing renewed it yet.
func (r *run) countLease() {
	if r.renewed.IsZero() {
		r.renewAt(r.claimed, r.claim.GetLeaseTimeout().AsDuration())
	}
}

// renewAt counts the lease from sent, the time the call that renewed it was
// sent, for timeout.
func (r *run) renewAt(sent time.Time, timeout time.Duration) {
	r.renewed, r.leaseTimeout = sent, timeout
	end := sent.Add(timeout)
	r.end.Store(&end)
}

// leaseEnd is when the lease ends unless a heartbeat renews it.
// It is the zero time until the lease is first counted.
func (r *run) leaseEnd() time.Time {
	if end := r.end.Load(); end != nil {
		return *end
	}
	return time.Time{}
}

// nextBeat is when the next heartbeat is due: one interval after the call
// that last renewed the lease.
func (r *run) nextBeat() time.Time {
	return r.renewed.Add(r.beatInterval())
}

// defaultBeatInterval is the time between heartbeats for the lease timeout:
// a third of it, so that two heartbeats can fail before the lease ends.
func defaultBeatInterval(timeout time.Duration) time.Duration {
	if d := timeout / 3; d > 0 {
		return d
	}
	return time.Second
}

// beatInterval is the time between the run's heartbeats: the configuration's
// HeartbeatInterval, or a third of the lease timeout when it sets none.
func (r *run) beatInterval() time.Duration {
	if d := r.cfg.HeartbeatInterval; d > 0 {
		return d
	}
	return defaultBeatInterval(r.leaseTimeout)
}

// heartbeat sends a heartbeat of the run's lease with the usage so far, which
// the run's spend counts, and, when the call succeeds, renews the lease from
// before it was sent, with the timeout that the response gives, or the last
// one when it gives none. It returns the response, or the error of the call.
// It is the one place that builds a HeartbeatRequest, for the supervisor and
// the keeper alike (requirement SPD-001).
func (r *run) heartbeat(ctx context.Context) (*runnerv1alpha1.HeartbeatResponse, error) {
	sent := time.Now()
	res, err := r.cfg.Service.Heartbeat(ctx, &runnerv1alpha1.HeartbeatRequest{
		Invocation: r.doc.GetInvocation(), LeaseNumber: r.claim.GetLeaseNumber(), Usage: r.spend.soFar(),
	})
	if err != nil {
		return nil, fmt.Errorf("runner: a heartbeat of %s: %w", r.doc.GetInvocation(), err)
	}
	timeout := r.leaseTimeout
	if res.GetLeaseTimeout() != nil {
		timeout = res.GetLeaseTimeout().AsDuration()
	}
	r.renewAt(sent, timeout)
	return res, nil
}

// errLeaseEnded is the cause of a call that byLeaseEnd gave up because the
// lease ended before the control plane answered.
var errLeaseEnded = errors.New("the lease ended before the control plane answered")

// heartbeatByLeaseEnd sends a heartbeat through byLeaseEnd. The keeper and
// the supervision send their heartbeats through it.
func (r *run) heartbeatByLeaseEnd(ctx context.Context) (*runnerv1alpha1.HeartbeatResponse, error) {
	var res *runnerv1alpha1.HeartbeatResponse
	err := r.byLeaseEnd(ctx, func(ctx context.Context) error {
		var err error
		res, err = r.heartbeat(ctx)
		return err
	})
	return res, err
}

// byLeaseEnd makes the call of a heartbeat or a log batch with the lease end
// as its deadline, so that a call that hangs, rather than failing, cannot hold
// the keeper, a supervision or the report past the lease end (decision 0205,
// getpumi/pumi#344, getpumi/pumi#380). A call given up there fails with
// errLeaseEnded, which lostBy takes as a control plane that could not be
// reached: the lease is lost when it has ended, which it has unless the keeper
// renewed it during the call, as it can during the last log batch. A call that
// failed with an error of its own, such as a lease that is not current, keeps
// it, also when the deadline passed before it returned. A run that keeps no
// lease, such as a merge status, has no lease end, and its calls get no
// deadline. Every run counts its lease before its first call, so a call before
// that would be given up at once.
func (r *run) byLeaseEnd(ctx context.Context, call func(context.Context) error) error {
	if !r.keepsLease {
		return call(ctx)
	}
	callCtx, cancel := context.WithDeadlineCause(ctx, r.leaseEnd(), errLeaseEnded)
	defer cancel()
	err := call(callCtx)
	if givenUp(err) && errors.Is(context.Cause(callCtx), errLeaseEnded) {
		return fmt.Errorf("%w: %w", errLeaseEnded, err)
	}
	return err
}

// givenUp reports whether a call failed because its deadline passed, rather
// than with an error of its own.
func givenUp(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || connect.CodeOf(err) == connect.CodeDeadlineExceeded
}

// lostBy returns the error that ends the lease when a heartbeat or a log
// batch failed with err, or nil while the lease holds: while the control
// plane cannot be reached, or did not answer before byLeaseEnd gave the call
// up, the lease holds until it would end, counted from the claim or the last
// heartbeat that renewed it; any other error, such as a lease that is not
// current, ends it at once (decision 0205). It reads the lease's fields, so it
// runs on the keeper's goroutine or after stopKeeper.
func (r *run) lostBy(err error) error {
	if connect.CodeOf(err) != connect.CodeUnavailable && !errors.Is(err, errLeaseEnded) {
		return err
	}
	if end := r.leaseEnd(); !time.Now().Before(end) {
		return fmt.Errorf("runner: the lease of %s ended at %s while the control plane could not be reached or did not answer: %w",
			r.doc.GetInvocation(), end.Format(time.RFC3339Nano), err)
	}
	return nil
}

// startKeeper starts the keeper of a run whose lease the runner renews,
// unless it runs or the lease is lost. The keeper renews the lease on its
// schedule and keeps what the responses carry for the next supervision. A
// heartbeat that takes until the lease would end is given up, so that
// stopKeeper never waits longer. When the lease is lost, the keeper keeps
// the error and ends; the run then starts no process and reports nothing.
func (r *run) startKeeper(ctx context.Context) {
	if !r.keepsLease || r.keeper != nil || r.lost != nil {
		return
	}
	r.countLease()
	k := &keeper{stop: make(chan struct{}), done: make(chan struct{})}
	r.keeper = k
	go func() {
		defer close(k.done)
		next := r.nextBeat()
		for ok := true; ok && k.wait(ctx, next); {
			next, ok = r.keepOnce(ctx)
		}
	}()
}

// keepOnce sends the keeper's heartbeat and keeps what its response carries.
// It returns when the next heartbeat is due, and false when the lease is lost,
// whose error it keeps.
func (r *run) keepOnce(ctx context.Context) (time.Time, bool) {
	res, err := r.heartbeatByLeaseEnd(ctx)
	if err != nil {
		if r.lost = r.lostBy(err); r.lost != nil {
			return time.Time{}, false
		}
		r.log.note("the control plane could not be reached; the lease of %s ends at %s: %v",
			r.doc.GetInvocation(), r.leaseEnd().Format(time.RFC3339Nano), err)
		return time.Now().Add(r.beatInterval()), true
	}
	if res.GetCancel() != nil {
		r.cancelSeen = res.GetCancel()
	}
	r.reviewsSeen = r.reviewsSeen || res.GetReviewsAvailable()
	return r.nextBeat(), true
}

// wait waits until next and reports whether the keeper should send a
// heartbeat: false when it was asked to stop or ctx is done, also when that
// happened while next had already passed.
func (k *keeper) wait(ctx context.Context, next time.Time) bool {
	timer := time.NewTimer(time.Until(next))
	defer timer.Stop()
	select {
	case <-k.stop:
		return false
	case <-ctx.Done():
		return false
	case <-timer.C:
	}
	select {
	case <-k.stop:
		return false
	default:
		return ctx.Err() == nil
	}
}

// stopKeeper stops the keeper and waits for it to end, so that only the
// caller renews the lease after it returns.
func (r *run) stopKeeper() {
	if r.keeper == nil {
		return
	}
	close(r.keeper.stop)
	<-r.keeper.done
	r.keeper = nil
}

// leaseLost stops the keeper and returns how the invocation ends when the
// keeper found the lease lost, or restarts the keeper and returns nil while
// the lease holds. The run calls it before it starts a process.
func (r *run) leaseLost(ctx context.Context) *execution {
	r.stopKeeper()
	if r.lost != nil {
		return &execution{ended: r.lost}
	}
	r.startKeeper(ctx)
	return nil
}
