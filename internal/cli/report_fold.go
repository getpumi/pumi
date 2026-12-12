// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	"getpumi.dev/pumi/api/policy"
)

// The fold over the events of a log into the report of each plan.

// planAcc is what the report reads of one plan.
type planAcc struct {
	name, track string
	added, last time.Time
	hasLast     bool
	jsonPlan
	started []string
	results map[string]bool
	// stopOpen is whether the last of StopList has no end yet.
	stopOpen bool
	// stopStart and stopEnd are the times of the stops, parallel to StopList;
	// the end of an open stop is zero.
	stopStart []time.Time
	stopEnd   []time.Time
	// asking and asker are the state of the last stop to ask and the state whose
	// run asked, for an arbitration, as attemptCount keeps them.
	asking, asker string
}

// decisionRef is an enforced decision, kept to pair its shadow decision.
type decisionRef struct {
	plan, gate string
	outcome    eventsv1alpha1.DecisionMade_Outcome
}

// outcomeWords names an outcome in words.
func outcomeWords(o eventsv1alpha1.DecisionMade_Outcome) string {
	if o == eventsv1alpha1.DecisionMade_OUTCOME_UNSPECIFIED {
		return "unknown"
	}
	return strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(o.String(), "OUTCOME_"), "_", " "))
}

// causeWords names a wait cause in words.
func causeWords(c eventsv1alpha1.WaitCause) string {
	if w, ok := waitCauseWords[c]; ok {
		return w
	}
	return fmt.Sprintf("cause %d", int32(c))
}

// buildReport builds the report of evs, in their order, for the plans of plans
// and the tracks of tracks, or for every plan when both are empty. It counts
// the events of reportTypes, and takes the time of the last event of the log
// from every event, whatever its type.
func buildReport(evs []*cloudeventsv1.CloudEvent, onlyPlans, onlyTracks []string) (*jsonReport, error) {
	r := &reportReader{byName: map[string]*planAcc{}, byInvocation: map[string]*planAcc{}, enforcedByID: map[string]decisionRef{}}
	for _, e := range evs {
		if at, ok := events.TimeOf(e); ok {
			r.lastTime = at
		}
		if !slices.Contains(reportTypes, e.GetType()) {
			continue
		}
		data, err := eventData(e)
		if err != nil {
			return nil, err
		}
		r.read(e, data)
	}
	for _, p := range r.order {
		p.finish(r.lastTime)
	}
	return assemble(r.order, onlyPlans, onlyTracks, r.hasShadow)
}

// reportReader holds what buildReport has read of the events so far.
type reportReader struct {
	order []*planAcc
	// byName holds each plan, and byInvocation the plan of each invocation that
	// the log requested.
	byName       map[string]*planAcc
	byInvocation map[string]*planAcc
	// enforcedByID holds each enforced decision by the id of its event.
	enforcedByID map[string]decisionRef
	// lastTime is the time of the last event that has one.
	lastTime  time.Time
	hasShadow bool
}

// read adds what the event e, whose data is data, says to the report.
func (r *reportReader) read(e *cloudeventsv1.CloudEvent, data any) {
	switch d := data.(type) {
	case *eventsv1alpha1.PlanAdded:
		indexPlan(&r.order, r.byName, d, func() *planAcc {
			p := &planAcc{name: d.GetPlan(), track: d.GetTrack(), added: timeOf(e), results: map[string]bool{}}
			p.Plan, p.reportMetrics = d.GetPlan(), newMetrics()
			return p
		})
	case *eventsv1alpha1.TransitionFired:
		if p, ok := r.byName[d.GetPlan()]; ok {
			p.readTransition(e, d)
		}
	case *eventsv1alpha1.DecisionMade:
		r.readDecision(e, d)
	case *eventsv1alpha1.InvocationRequested:
		if p, ok := r.byName[d.GetPlan()]; ok {
			r.byInvocation[d.GetInvocation()] = p
		}
	case *eventsv1alpha1.InvocationStarted:
		if p, ok := r.byInvocation[d.GetInvocation()]; ok && !slices.Contains(p.started, d.GetInvocation()) {
			p.started = append(p.started, d.GetInvocation())
		}
	case *eventsv1alpha1.InvocationResult:
		if p, ok := r.byInvocation[d.GetInvocation()]; ok && !p.results[d.GetInvocation()] {
			p.results[d.GetInvocation()] = true
			p.Tokens += d.GetUsage().GetTokens()
			p.CostMicrodollars += d.GetUsage().GetCostMicrodollars()
		}
	default:
		r.readCount(data)
	}
}

// readCount counts a warning, an override or a reversal for its plan.
func (r *reportReader) readCount(data any) {
	var plan string
	var count func(p *planAcc) *int
	switch d := data.(type) {
	case *eventsv1alpha1.WarningRaised:
		plan, count = d.GetPlan(), func(p *planAcc) *int { return &p.Warnings }
	case *eventsv1alpha1.OverrideRecorded:
		plan, count = d.GetPlan(), func(p *planAcc) *int { return &p.Overrides }
	case *eventsv1alpha1.RulingReversed:
		plan, count = d.GetPlan(), func(p *planAcc) *int { return &p.Reversals }
	default:
		return
	}
	if p, ok := r.byName[plan]; ok {
		*count(p)++
	}
}

// readDecision counts an enforced decision of a gate for its gate, or pairs a
// shadow decision with the enforced decision that caused it (requirements
// RPT-001 and RPT-003). An enforced decision of an action that is no gate, such
// as a permission, a retry or a merge, is no gate outcome.
func (r *reportReader) readDecision(e *cloudeventsv1.CloudEvent, d *eventsv1alpha1.DecisionMade) {
	if d.GetMode() == eventsv1alpha1.DecisionMade_MODE_SHADOW {
		r.hasShadow = true
		if ref, ok := r.enforcedByID[e.GetAttributes()[events.ExtensionCause].GetCeString()]; ok {
			if p, ok := r.byName[cmp.Or(d.GetPlan(), ref.plan)]; ok {
				p.compare(ref, d)
			}
		}
		return
	}
	r.enforcedByID[e.GetId()] = decisionRef{plan: d.GetPlan(), gate: d.GetAction(), outcome: d.GetOutcome()}
	p, ok := r.byName[d.GetPlan()]
	if !ok || !slices.Contains(policy.Gates(), d.GetAction()) {
		return
	}
	g := p.Gates[d.GetAction()]
	allowed := d.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW
	if !allowed && d.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_DENY {
		return
	}
	if allowed {
		g.Allow++
	} else {
		g.Deny++
	}
	p.Gates[d.GetAction()] = g
}

// readTransition notes a transition.fired of the plan: its attempt, the end of
// the stop it ends and the start of the stop it begins (requirements RPT-001
// and RPT-002).
func (p *planAcc) readTransition(e *cloudeventsv1.CloudEvent, d *eventsv1alpha1.TransitionFired) {
	at := timeOf(e)
	p.hasLast, p.last = true, at
	p.countAttempt(d)
	if p.stopOpen {
		p.StopList[len(p.StopList)-1].Open = false
		p.stopEnd[len(p.stopEnd)-1] = at
		p.stopOpen = false
	}
	if d.GetWaitCause() == eventsv1alpha1.WaitCause_WAIT_CAUSE_UNSPECIFIED {
		return
	}
	p.StopList = append(p.StopList, jsonStop{Cause: causeWords(d.GetWaitCause()), Open: true})
	p.stopStart = append(p.stopStart, at)
	p.stopEnd = append(p.stopEnd, time.Time{})
	p.stopOpen = true
}

// countAttempt counts the transition d as an attempt of its gate as the
// attempts fact counts it (requirement RPT-001): the rerun after a stop to ask,
// the wait state entered again before it is left and the return by resume to
// the state that asked after an arbitration use no attempt. It copies the
// rules of attemptCount.add in internal/controlplane/projections, whose type
// is not exported.
func (p *planAcc) countAttempt(d *eventsv1alpha1.TransitionFired) {
	switch {
	case d.GetTrigger() == "asked" && d.GetAction() == "arbitrate":
		p.asking, p.asker = "", d.GetFromState()
	case p.asker != "" && d.GetToState() == p.asker && d.GetAction() == "resume":
		p.asker = ""
	case d.GetTrigger() == "asked":
		p.asking = d.GetToState()
	case p.asking != "" && d.GetFromState() == p.asking && d.GetToState() == p.asking:
	case p.asking != "" && d.GetFromState() == p.asking &&
		(d.GetTrigger() == events.TypeGrantAllowed || d.GetTrigger() == events.TypeGrantRefused):
		p.asking = ""
	default:
		p.asking = ""
		if d.GetGate() != "" && !d.GetChecksPending() {
			p.Attempts[d.GetGate()]++
		}
	}
}

// compare counts the shadow decision d against the enforced decision ref.
func (p *planAcc) compare(ref decisionRef, d *eventsv1alpha1.DecisionMade) {
	gate := cmp.Or(d.GetAction(), ref.gate)
	c := p.Comparison[gate]
	diff := jsonDifference{
		Plan: p.name, Gate: gate, Enforced: outcomeWords(ref.outcome), Shadow: outcomeWords(d.GetOutcome()),
		MissingFacts: slices.Clone(d.GetMissingFacts()),
	}
	switch {
	case d.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_NOT_EVALUATED:
		c.NotEvaluated++
		p.NotEvaluated = append(p.NotEvaluated, diff)
	case d.GetOutcome() == ref.outcome:
		c.Agree++
	default:
		c.Disagree++
		p.Disagreements = append(p.Disagreements, diff)
	}
	p.Comparison[gate] = c
}

// seconds returns the whole seconds between from and to, and whether both
// times are known.
func seconds(from, to time.Time) (int64, bool) {
	if from.IsZero() || to.IsZero() {
		return 0, false
	}
	return max(int64(to.Sub(from)/time.Second), 0), true
}

// finish settles the plan once every event is read: its wall time, the length
// of each stop, with an open one running up to lastTime, the time of the last
// event of the log, and the runs cut off.
func (p *planAcc) finish(lastTime time.Time) {
	if p.hasLast {
		if s, ok := seconds(p.added, p.last); ok {
			p.WallSeconds = &s
		}
	}
	for i := range p.StopList {
		s := &p.StopList[i]
		start, end := p.stopStart[i], p.stopEnd[i]
		s.Start = formatTime(start)
		s.End = formatTime(end)
		if s.Open {
			end = lastTime
		}
		if n, ok := seconds(start, end); ok {
			s.Seconds = &n
		}
		t := p.Stops[s.Cause]
		t.Count++
		if s.Seconds != nil {
			t.Seconds += *s.Seconds
		}
		p.Stops[s.Cause] = t
	}
	for _, inv := range p.started {
		if !p.results[inv] {
			p.CutOff = append(p.CutOff, inv)
		}
	}
	p.CutOffRuns = len(p.CutOff)
}

// formatTime writes t in RFC 3339, or "" when it is zero.
func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
