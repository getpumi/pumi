// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import "time"

// timers is the seam for the timers of the product that the package's tests
// would otherwise wait out. Each field, when set, makes its timer in place of
// the time package's; a nil field leaves the product's timer, so nothing
// changes for any caller. Only the package's tests set them, to fire a timer at
// the moment its subject needs.
//
// The seam holds the wall-time limit and the grace period of a supervision,
// which an adapter's run and a rerun of the evidence check share, and the check
// interval of a read. It does not hold the other timers of the product: the
// lease keeper's one-shot wait to an absolute time, the heartbeat and log
// tickers of a supervision, and the grace period as the WaitDelay of the
// adapter's command, which stays the Grace of the Config. Faking wall does not
// change the clock of the evidence check's timeLeft, which reads the real time
// that is left of the limit.
type timers struct {
	// wall makes the wall-time limit of a supervision for the duration d: the
	// channel that fires when it has passed and the function that stops it.
	wall func(d time.Duration) (<-chan time.Time, func())
	// grace makes the timer of the grace period d after a stop request: the
	// channel that fires when the runner must kill the adapter and the function
	// that stops it.
	grace func(d time.Duration) (<-chan time.Time, func())
	// interval makes the check interval d that a read of the check results or
	// of the reviews waits: the channel that fires when it has passed and the
	// function that stops it.
	interval func(d time.Duration) (<-chan time.Time, func())
}

// wallLimit returns the wall-time limit of d and the function that stops it.
func (t timers) wallLimit(d time.Duration) (<-chan time.Time, func()) {
	if t.wall != nil {
		return t.wall(d)
	}
	return realTimer(d)
}

// graceEnd returns the channel that fires when the grace period d has passed
// and the function that stops it.
func (t timers) graceEnd(d time.Duration) (<-chan time.Time, func()) {
	if t.grace != nil {
		return t.grace(d)
	}
	return realTimer(d)
}

// checkInterval returns the check interval d and the function that stops it.
func (t timers) checkInterval(d time.Duration) (<-chan time.Time, func()) {
	if t.interval != nil {
		return t.interval(d)
	}
	return realTimer(d)
}

// realTimer is the time package's timer for d, as a channel and a stop.
func realTimer(d time.Duration) (<-chan time.Time, func()) {
	timer := time.NewTimer(d)
	return timer.C, func() { timer.Stop() }
}
