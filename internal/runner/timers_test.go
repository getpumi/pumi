// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
)

// A test fires the timers of the product through the seam of timers.go at the
// moment its subject needs, instead of waiting the time out.

// firedAtOnce is a timer of the seam that has fired when it is made, for the
// wall-time limit, the grace period or the check interval.
func firedAtOnce(time.Duration) (<-chan time.Time, func()) {
	c := make(chan time.Time, 1)
	c <- time.Now()
	return c, func() {}
}

// withLimitPassedAtOnce gives the fixture's invocation a wall-time limit that
// passes as soon as the adapter runs, through the seam.
func (f *fixture) withLimitPassedAtOnce() {
	f.withLimit(3_600)
	f.cfg.timers.wall = firedAtOnce
}

// runOneKilledAfter runs one invocation whose adapter does not stop when asked
// to, and fires the end of its grace period, through the seam, once the log
// holds text. The adapter must be running until then, which the test checks
// when it wrote its process id.
func (f *fixture) runOneKilledAfter(t *testing.T, text string) *runnerv1alpha1.ReportRequest {
	t.Helper()
	grace := newFiredByTest()
	f.cfg.timers.grace = grace.make
	return f.runOneDriven(t, func() {
		defer grace.fire(t)
		waitFor(t, f.logHolds(text))
		// The adapter is not killed before the grace period ends, which this
		// function fires last, so it writes its process id.
		waitFor(t, func() bool { return exists(filepath.Join(f.pidDir, "pid")) })
		pid, err := openRoot(t, f.pidDir).ReadFile("pid")
		if err != nil {
			t.Errorf("the adapter's process id cannot be read, so the test cannot tell that it still ran when the grace period ended: %v", err)
			return
		}
		if !running(t, string(pid)) {
			t.Errorf("the adapter, whose process id is %s, ended before the grace period did", pid)
		}
	})
}

// fireTheGraceWhenItStarts makes the end of the grace period, through the seam,
// fire as soon as the product starts it, which is when it asks the adapter or a
// rerun to stop. It returns the function that waits for the goroutine that fires
// it, which the test calls once the run is over.
func (f *fixture) fireTheGraceWhenItStarts(t *testing.T) (join func()) {
	t.Helper()
	grace := newFiredByTest()
	f.cfg.timers.grace = grace.make
	done := make(chan struct{})
	go func() {
		defer close(done)
		grace.fire(t)
	}()
	return func() { <-done }
}

// fireTheLimitThenTheGrace waits until ready holds, fires the wall-time limit,
// waits until the supervisor took it, and then fires the end of the grace
// period, so that the supervisor has dealt with the limit before it kills the
// adapter. It is the body of the function that runOneDriven runs.
func fireTheLimitThenTheGrace(t *testing.T, wall, grace *firedByTest, ready func() bool) {
	t.Helper()
	defer grace.fire(t)
	waitFor(t, ready)
	wall.fire(t)
	waitFor(t, wall.taken)
}

// firedByTest is a timer of the seam that the test fires, by calling fire.
type firedByTest struct {
	c       chan time.Time
	started chan struct{}
	once    sync.Once
	fired   atomic.Bool
}

// newFiredByTest returns a timer that has not started and does not fire.
func newFiredByTest() *firedByTest {
	return &firedByTest{c: make(chan time.Time, 1), started: make(chan struct{})}
}

// make is the timer function of the seam: it records that the product started
// the timer and returns the timer's channel and a stop that does nothing.
func (f *firedByTest) make(time.Duration) (<-chan time.Time, func()) {
	f.once.Do(func() { close(f.started) })
	return f.c, func() {}
}

// taken reports whether the product received the time that fire sent, so that
// what it does with it is done before it receives anything else. It is false
// until fire was called.
func (f *firedByTest) taken() bool {
	return f.fired.Load() && len(f.c) == 0
}

// fire makes the timer fire, after it started.
func (f *firedByTest) fire(t *testing.T) {
	t.Helper()
	// The test's goroutine that drives a run calls it, which may not call
	// t.Fatal.
	select {
	case <-f.started:
	case <-time.After(time.Minute):
		t.Error("the product did not start the timer")
		return
	}
	select {
	case f.c <- time.Now():
	default:
	}
	f.fired.Store(true)
}
