// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"sync/atomic"
	"testing"
	"time"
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
