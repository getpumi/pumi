// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"fmt"
	"slices"
	"time"
)

// The grouping of the plans of a report into tracks, with the totals of each
// track and of the whole report.

// assemble limits the plans to those named and groups them in tracks, with the
// totals of each track and of the whole report.
func assemble(order []*planAcc, onlyPlans, onlyTracks []string, hasShadow bool) (*jsonReport, error) {
	if err := checkNamed(order, onlyPlans, onlyTracks); err != nil {
		return nil, err
	}
	rep := &jsonReport{HasShadow: hasShadow, Tracks: []jsonTrack{}}
	whole := &aggregate{m: newMetrics()}
	var trackAggs []*aggregate
	for _, p := range order {
		if !named(p.name, onlyPlans) || !named(p.track, onlyTracks) {
			continue
		}
		i := slices.IndexFunc(rep.Tracks, func(t jsonTrack) bool { return t.Track == p.track })
		if i < 0 {
			rep.Tracks = append(rep.Tracks, jsonTrack{Track: p.track, Plans: []jsonPlan{}})
			trackAggs = append(trackAggs, &aggregate{m: newMetrics()})
			i = len(rep.Tracks) - 1
		}
		jp := p.jsonPlan
		jp.Plan = p.name
		jp.StopList = nilToEmpty(jp.StopList)
		jp.Disagreements = nilToEmpty(jp.Disagreements)
		jp.NotEvaluated = nilToEmpty(jp.NotEvaluated)
		jp.CutOff = nilToEmpty(jp.CutOff)
		jp.Running = nilToEmpty(jp.Running)
		jp.SpendSoFar = nilToEmpty(jp.SpendSoFar)
		rep.Tracks[i].Plans = append(rep.Tracks[i].Plans, jp)
		trackAggs[i].add(p)
		whole.add(p)
	}
	for i, a := range trackAggs {
		rep.Tracks[i].Total = a.finish()
	}
	rep.Total = whole.finish()
	return rep, nil
}

// named reports whether name is one of only, which names everything when it is
// empty.
func named(name string, only []string) bool {
	return len(only) == 0 || slices.Contains(only, name)
}

// checkNamed fails when onlyPlans or onlyTracks names a plan or a track that
// the log does not have, or when both are named and a plan named is in none of
// the tracks named, which would leave it out of the report without a word.
func checkNamed(order []*planAcc, onlyPlans, onlyTracks []string) error {
	names, tracks := map[string]*planAcc{}, map[string]bool{}
	for _, p := range order {
		names[p.name], tracks[p.track] = p, true
	}
	for _, n := range onlyPlans {
		if names[n] == nil {
			return fmt.Errorf("the log has no plan %q", n)
		}
	}
	for _, n := range onlyTracks {
		if !tracks[n] {
			return fmt.Errorf("the log has no track %q", n)
		}
	}
	for _, n := range onlyPlans {
		if p := names[n]; !named(p.track, onlyTracks) {
			return fmt.Errorf("the plan %q is in the track %q, which --track does not name", n, p.track)
		}
	}
	return nil
}

// nilToEmpty returns s, or an empty slice for nil, so that JSON has [] and not
// null.
func nilToEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// aggregate sums the metrics of the plans of a track or of the report.
type aggregate struct {
	m           reportMetrics
	first, last time.Time
	wallKnown   bool
}

func (a *aggregate) add(p *planAcc) {
	m := &a.m
	m.Tokens += p.Tokens
	m.CostMicrodollars += p.CostMicrodollars
	m.CutOffRuns += p.CutOffRuns
	m.UnreportedRuns += p.UnreportedRuns
	m.Warnings += p.Warnings
	m.Overrides += p.Overrides
	m.Reversals += p.Reversals
	for g, n := range p.Attempts {
		m.Attempts[g] += n
	}
	for g, o := range p.Gates {
		t := m.Gates[g]
		t.Allow += o.Allow
		t.Deny += o.Deny
		m.Gates[g] = t
	}
	for c, s := range p.Stops {
		t := m.Stops[c]
		t.Count += s.Count
		t.Seconds += s.Seconds
		m.Stops[c] = t
	}
	for g, k := range p.Comparison {
		t := m.Comparison[g]
		t.Agree += k.Agree
		t.Disagree += k.Disagree
		t.NotEvaluated += k.NotEvaluated
		m.Comparison[g] = t
	}
	if p.WallSeconds != nil {
		if !a.wallKnown || p.added.Before(a.first) {
			a.first = p.added
		}
		if !a.wallKnown || p.last.After(a.last) {
			a.last = p.last
		}
		a.wallKnown = true
	}
}

// finish returns the metrics of the sum. Its wall time runs from the first plan
// added to the last transition of any plan whose wall time is known.
func (a *aggregate) finish() reportMetrics {
	if a.wallKnown {
		s, _ := seconds(a.first, a.last)
		a.m.WallSeconds = &s
	}
	return a.m
}
