// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"context"
	"time"

	"connectrpc.com/connect/v2"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
)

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
		r.renewed, r.timeout = r.claimed, r.claim.GetLeaseTimeout().AsDuration()
	}
}

// leaseEnd is when the lease ends unless a heartbeat renews it.
func (r *run) leaseEnd() time.Time {
	return r.renewed.Add(r.timeout)
}

// nextBeat is when the next heartbeat is due: one interval after the call
// that last renewed the lease.
func (r *run) nextBeat() time.Time {
	return r.renewed.Add(heartbeatInterval(r.timeout))
}

// heartbeatRequest is the heartbeat of the run's lease.
func (r *run) heartbeatRequest() *runnerv1alpha1.HeartbeatRequest {
	return &runnerv1alpha1.HeartbeatRequest{Invocation: r.doc.GetInvocation(), LeaseNumber: r.claim.GetLeaseNumber()}
}

// renew records that the heartbeat sent at sent renewed the lease: the lease
// is renewed from before the heartbeat was sent, with the timeout that the
// response gives, or the last one when it gives none. It reports whether
// the response gave a timeout.
func (r *run) renew(sent time.Time, res *runnerv1alpha1.HeartbeatResponse) bool {
	r.renewed = sent
	if res.GetLeaseTimeout() == nil {
		return false
	}
	r.timeout = res.GetLeaseTimeout().AsDuration()
	return true
}

// keep starts the keeper of a run whose lease the runner renews, unless it
// runs. The keeper renews the lease and keeps what a response carries for
// the next supervision: a cancel request, which it applies at once, and the
// word that the reviews are available, which the control plane gives only
// once, for the next supervision that waits for them. An error of a
// heartbeat reaches the run at the next supervision's heartbeat or at the
// report, and a lease that is not current stops the keeper.
func (r *run) keep(ctx context.Context) {
	if !r.keepsLease || r.keeper != nil {
		return
	}
	r.countLease()
	k := &keeper{stop: make(chan struct{}), done: make(chan struct{})}
	r.keeper = k
	go func() {
		defer close(k.done)
		next := r.nextBeat()
		for {
			timer := time.NewTimer(time.Until(next))
			select {
			case <-k.stop:
				timer.Stop()
				return
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			sent := time.Now()
			res, err := r.cfg.Service.Heartbeat(ctx, r.heartbeatRequest())
			switch {
			case connect.CodeOf(err) == connect.CodeUnavailable:
				next = time.Now().Add(heartbeatInterval(r.timeout))
				continue
			case err != nil:
				return
			}
			r.renew(sent, res)
			if res.GetCancel() != nil && r.cancelSeen == nil {
				r.cancelSeen = res.GetCancel()
			}
			r.reviewsSeen = r.reviewsSeen || res.GetReviewsAvailable()
			next = r.nextBeat()
		}
	}()
}

// pause stops the keeper and waits for it to end, so that only the caller
// renews the lease after it returns.
func (r *run) pause() {
	if r.keeper == nil {
		return
	}
	close(r.keeper.stop)
	<-r.keeper.done
	r.keeper = nil
}
