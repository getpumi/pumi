// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"sync"
	"time"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
)

// spend is the one place that counts a run's usage so far, which each
// heartbeat carries (requirement SPD-001, getpumi/pumi#322). It has its own
// mutex, because the keeper's goroutine sends heartbeats while the run's
// goroutine opens and closes the gateway after a supervision restarts the
// keeper.
//
// It holds the usage of the attempts that ended, which is the first run's on a
// fallback, the time the first adapter started, and the current attempt's
// source: the open gateway token, the figures that the meter counted, or the
// totals that the gateway closed with.
//
// A nil spend counts nothing, as that of a run that is no invocation of the
// log, such as a merge status (merge.go).
type spend struct {
	gateway Gateway
	// note writes a line to the invocation's log.
	note func(format string, args ...any)

	mu sync.Mutex
	// tokens and microdollars are the usage of the attempts that ended.
	tokens, microdollars int64
	// began is when the first adapter started, or zero before it did.
	began time.Time
	// token is the open gateway token, or empty.
	token string
	// closedTotals are the totals that the gateway closed the token with, when
	// the attempt's source is a gateway that closed.
	closedTotals *GatewayTotals
	// meter is the meter of an attempt on the sign-in path, or nil.
	meter *meter
	// readFailed is set once a failure to read the gateway's totals was noted.
	readFailed bool
}

// newSpend returns the spend of a run whose gateway is gateway, which may be
// nil, and that writes its notes with note.
func newSpend(gateway Gateway, note func(format string, args ...any)) *spend {
	return &spend{gateway: gateway, note: note}
}

// adapterStarted keeps the start of the first adapter, from which the seconds
// of the usage so far run; a later start changes nothing.
func (s *spend) adapterStarted(at time.Time) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.began.IsZero() {
		s.began = at
	}
}

// opened makes the open gateway token the source of the current attempt.
func (s *spend) opened(token string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token, s.closedTotals, s.meter = token, nil, nil
}

// closed makes the settled totals of the current attempt, which the gateway
// closed the token with or the runner counted on the sign-in path, its count, so
// that the heartbeats after the adapter exited, during
// an evidence check, carry its final count.
func (s *spend) closed(totals GatewayTotals) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token, s.closedTotals = "", &totals
}

// closedUnread ends the open gateway token of an attempt whose totals could not
// be read when it closed, which leaves the attempt with no count.
func (s *spend) closedUnread() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = ""
}

// metered makes m, the meter of a run on the sign-in path, the source of the
// current attempt.
func (s *spend) metered(m *meter) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token, s.closedTotals, s.meter = "", nil, m
}

// endAttempt adds the usage of the attempt that ended to the usage of the
// attempts before it and leaves the next attempt with no source.
func (s *spend) endAttempt(used *eventsv1alpha1.InvocationResult_Usage) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens += used.GetTokens()
	s.microdollars += used.GetCostMicrodollars()
	s.token, s.closedTotals, s.meter = "", nil, nil
}

// soFar returns the usage so far: the attempts that ended and the current
// attempt, with the whole seconds since the first adapter started, which on a
// fallback include the gap between the first run's end and the fallback's
// start. It returns nil when the run has no count, which is a run with no
// gateway and no figure yet, and when the gateway's totals cannot be read,
// which it notes once.
//
// The mutex is held across the gateway's Totals on purpose: the read and the
// state that it belongs to (the open token) must not change between them, or a
// heartbeat could read the totals of a token that closed (requirement SPD-001).
func (s *spend) soFar() *eventsv1alpha1.InvocationResult_Usage {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tokens, microdollars, counted := s.current()
	if !counted {
		return nil
	}
	var seconds int64
	if !s.began.IsZero() {
		seconds = wholeSeconds(time.Since(s.began))
	}
	return &eventsv1alpha1.InvocationResult_Usage{
		Tokens: s.tokens + tokens, CostMicrodollars: s.microdollars + microdollars, Seconds: seconds,
	}
}

// current returns the tokens and microdollars of the current attempt, and
// whether the run has a count (counted), which is also so when only the attempts
// that ended have one. The caller holds the mutex.
func (s *spend) current() (tokens, microdollars int64, counted bool) {
	switch {
	case s.token != "":
		totals, err := s.gateway.Totals(s.token)
		if err != nil {
			if !s.readFailed {
				s.readFailed = true
				s.note("the model gateway's totals could not be read for the usage so far; the heartbeats carry none until they can: %v", err)
			}
			return 0, 0, false
		}
		return totals.Tokens, totals.CostMicrodollars, true
	case s.closedTotals != nil:
		return s.closedTotals.Tokens, s.closedTotals.CostMicrodollars, true
	case s.meter != nil:
		if figures, seenTokens, seenMicrodollars := s.meter.seen(); figures > 0 {
			return seenTokens, seenMicrodollars, true
		}
	}
	if s.tokens != 0 || s.microdollars != 0 {
		return 0, 0, true
	}
	return 0, 0, false
}
