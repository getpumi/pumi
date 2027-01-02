// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/shared"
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
	// recorded is the last usage.recorded of each invocation, and leased
	// whether the last lease event of each is a grant, so that its lease has not
	// ended (requirement RPT-006).
	recorded map[string]*eventsv1alpha1.InvocationResult_Usage
	leased   map[string]bool
	// stopOpen is whether the last of StopList has no end yet.
	stopOpen bool
	// stopStart and stopEnd are the times of the stops, parallel to StopList;
	// the end of an open stop is zero.
	stopStart []time.Time
	stopEnd   []time.Time
	// attempts is the rule by which the plan's transitions use attempts, and
	// rejections the rule by which its rejections give its gates fresh attempts
	// (decision 0684), the ones the attempts fact counts with.
	attempts   shared.Attempts
	rejections shared.Rejections
	// entries counts the attempts of each gate over the plan's whole life, which
	// a rejection does not start over, so that the attempts before and after it
	// stay apart.
	entries map[string]int
	// open holds the attempt of each gate that is in progress, by the number of
	// attempts of the gate that entries counted when its decisions were read, and
	// groups holds every attempt in the order of its first decision (requirement
	// RPT-007).
	open   map[attemptKey]*attemptAcc
	groups []*attemptAcc
}

// attemptKey names an attempt of a gate of a plan: the action of its decisions
// and the number of attempts of it counted so far.
type attemptKey struct {
	action string
	n      int
}

// positioned is a pair of decisions that settled an attempt, with the position
// in the log of its shadow decision.
type positioned struct {
	pos  int
	diff jsonDifference
}

// attemptAcc is what the report reads of one attempt of a gate, or of one
// decision of an action that is no gate (requirement RPT-007).
type attemptAcc struct {
	// action is the action of the decisions: a gate, or an action that is none.
	action string
	// gated is whether the action is a gate, whose outcome the report counts.
	gated bool
	// decided is whether an enforced decision allowed or denied, and allowed the
	// outcome of the last one that did.
	decided, allowed bool
	// shadowed is whether the attempt has a shadow decision; differs and
	// notEvaluated are the first pair that differed and the first that was not
	// evaluated.
	shadowed              bool
	differs, notEvaluated *positioned
}

// attemptFor returns the attempt in progress of the action, with the number of
// attempts of it that countAttempt has counted, and starts and registers it when
// there is none. An action that is no gate gets a new attempt for each call.
func (p *planAcc) attemptFor(action string, gated bool) *attemptAcc {
	key := attemptKey{action: action, n: p.entries[action]}
	if gated {
		if a, ok := p.open[key]; ok {
			return a
		}
	}
	a := &attemptAcc{action: action, gated: gated}
	if gated {
		if p.open == nil {
			p.open = map[attemptKey]*attemptAcc{}
		}
		p.open[key] = a
	}
	p.groups = append(p.groups, a)
	return a
}

// decisionRef is an enforced decision, kept to pair its shadow decision with
// its attempt.
type decisionRef struct {
	plan, gate string
	outcome    eventsv1alpha1.DecisionMade_Outcome
	attempt    *attemptAcc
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
	// shadows counts the shadow decisions read, to order the pairs.
	shadows int
}

// read adds what the event e, whose data is data, says to the report.
func (r *reportReader) read(e *cloudeventsv1.CloudEvent, data any) {
	switch d := data.(type) {
	case *eventsv1alpha1.PlanAdded:
		indexPlan(&r.order, r.byName, d, func() *planAcc {
			p := &planAcc{
				name: d.GetPlan(), track: d.GetTrack(), added: timeOf(e), results: map[string]bool{},
				recorded: map[string]*eventsv1alpha1.InvocationResult_Usage{}, leased: map[string]bool{},
			}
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
	case *eventsv1alpha1.UsageRecorded:
		if p, ok := r.byInvocation[d.GetInvocation()]; ok {
			p.recorded[d.GetInvocation()] = d.GetUsage()
		}
	case *eventsv1alpha1.ApprovalRecorded:
		if p, ok := r.byName[e.GetAttributes()["subject"].GetCeString()]; ok {
			p.readAnswer(d)
		}
	case *eventsv1alpha1.CancelRequested:
		r.readCancel(d)
	case *eventsv1alpha1.LeaseGranted:
		r.readLease(d.GetLease(), true)
	case *eventsv1alpha1.LeaseReleased:
		r.readLease(d.GetLease(), false)
	case *eventsv1alpha1.LeaseExpired:
		r.readLease(d.GetLease(), false)
	default:
		r.readCount(data)
	}
}

// readCancel notes the cancel of an invocation for the plan it names, or else
// the plan of the invocation, so that a rejection its read reports later does
// not count (decision 0572).
func (r *reportReader) readCancel(d *eventsv1alpha1.CancelRequested) {
	p, ok := r.byName[d.GetPlan()]
	if !ok {
		p, ok = r.byInvocation[d.GetInvocation()]
	}
	if ok {
		p.rejections.Cancel(d.GetInvocation())
	}
}

// readLease notes that the last lease event of the invocation is a grant, when
// granted, or the end of the lease.
func (r *reportReader) readLease(invocation string, granted bool) {
	if p, ok := r.byInvocation[invocation]; ok {
		p.leased[invocation] = granted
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

// readDecision puts an enforced decision in its attempt, which settle counts,
// or pairs a shadow decision with the enforced decision that caused it
// (requirements RPT-001 and RPT-003). An enforced decision of an action that is
// no gate, such as a permission, a retry or a merge, is no gate outcome.
func (r *reportReader) readDecision(e *cloudeventsv1.CloudEvent, d *eventsv1alpha1.DecisionMade) {
	if d.GetMode() == eventsv1alpha1.DecisionMade_MODE_SHADOW {
		r.readShadow(e, d)
		return
	}
	ref := decisionRef{plan: d.GetPlan(), gate: d.GetAction(), outcome: d.GetOutcome()}
	if p, ok := r.byName[d.GetPlan()]; ok {
		a := p.attemptFor(d.GetAction(), slices.Contains(policy.Gates(), d.GetAction()))
		if d.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW || d.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_DENY {
			a.decided, a.allowed = true, d.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW
		}
		ref.attempt = a
	}
	r.enforcedByID[e.GetId()] = ref
}

// readShadow notes the shadow decision d in the attempt of the enforced
// decision that caused it.
func (r *reportReader) readShadow(e *cloudeventsv1.CloudEvent, d *eventsv1alpha1.DecisionMade) {
	r.hasShadow = true
	r.shadows++
	cause := e.GetAttributes()[events.ExtensionCause].GetCeString()
	ref, ok := r.enforcedByID[cause]
	if !ok {
		return
	}
	if ref.attempt == nil {
		// An enforced decision of no known plan: the shadow decision's plan
		// keeps it, alone, and every shadow decision of the same cause joins
		// that attempt.
		if p, ok := r.byName[cmp.Or(d.GetPlan(), ref.plan)]; ok {
			ref.attempt = p.attemptFor(ref.gate, false)
			r.enforcedByID[cause] = ref
		}
	}
	if ref.attempt != nil {
		ref.attempt.compare(cmp.Or(d.GetPlan(), ref.plan), ref, d, r.shadows)
	}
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
// attempts fact counts it (requirement RPT-001), with the same rule.
func (p *planAcc) countAttempt(d *eventsv1alpha1.TransitionFired) {
	if p.attempts.Counts(d) && d.GetGate() != "" {
		p.Attempts[d.GetGate()]++
		if p.entries == nil {
			p.entries = map[string]int{}
		}
		p.entries[d.GetGate()]++
	}
}

// readAnswer notes an answer about a tree of the plan: a rejection that counts
// gives the plan's gates fresh attempts, as in the attempts fact (decision
// 0684).
func (p *planAcc) readAnswer(a *eventsv1alpha1.ApprovalRecorded) {
	if p.rejections.Follow(a) {
		clear(p.Attempts)
	}
}

// compare notes the shadow decision d, at position pos of the log, against the
// enforced decision ref of the attempt a, of the plan named plan: the first pair
// that differs and the first that is not evaluated settle the attempt
// (requirement RPT-007).
func (a *attemptAcc) compare(plan string, ref decisionRef, d *eventsv1alpha1.DecisionMade, pos int) {
	a.shadowed = true
	diff := positioned{pos: pos, diff: jsonDifference{
		Plan: plan, Gate: cmp.Or(d.GetAction(), ref.gate), Enforced: outcomeWords(ref.outcome), Shadow: outcomeWords(d.GetOutcome()),
		MissingFacts: slices.Clone(d.GetMissingFacts()),
	}}
	switch {
	case d.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_NOT_EVALUATED:
		if a.notEvaluated == nil {
			a.notEvaluated = &diff
		}
	case d.GetOutcome() != ref.outcome:
		if a.differs == nil {
			a.differs = &diff
		}
	}
}

// settle counts each attempt of the plan once into its gate outcomes and its
// comparison, and lists each disagreement and not evaluated once, in the order
// of the pairs in the log (requirement RPT-007). It writes into the maps that
// newMetrics makes, and relies on each enforced decision coming before its
// shadow decision in the log, as the pairs are made when the shadow decision is
// read.
func (p *planAcc) settle() {
	var disagreements, notEvaluated []positioned
	for _, a := range p.groups {
		if a.gated && a.decided {
			g := p.Gates[a.action]
			if a.allowed {
				g.Allow++
			} else {
				g.Deny++
			}
			p.Gates[a.action] = g
		}
		if !a.shadowed {
			continue
		}
		c := p.Comparison[a.action]
		switch {
		case a.differs != nil:
			c.Disagree++
			disagreements = append(disagreements, *a.differs)
		case a.notEvaluated != nil:
			c.NotEvaluated++
			notEvaluated = append(notEvaluated, *a.notEvaluated)
		default:
			c.Agree++
		}
		p.Comparison[a.action] = c
	}
	byPosition := func(x, y positioned) int { return cmp.Compare(x.pos, y.pos) }
	slices.SortStableFunc(disagreements, byPosition)
	slices.SortStableFunc(notEvaluated, byPosition)
	for _, x := range disagreements {
		p.Disagreements = append(p.Disagreements, x.diff)
	}
	for _, x := range notEvaluated {
		p.NotEvaluated = append(p.NotEvaluated, x.diff)
	}
}

// seconds returns the whole seconds between from and to, and whether both
// times are known.
func seconds(from, to time.Time) (int64, bool) {
	if from.IsZero() || to.IsZero() {
		return 0, false
	}
	return max(int64(to.Sub(from)/time.Second), 0), true
}

// finish settles the plan once every event is read: its attempts, counted into
// its gate outcomes and comparison, its wall time, the length of each stop, with
// an open one running up to lastTime, the time of the last event of the log, and
// the runs with no result.
func (p *planAcc) finish(lastTime time.Time) {
	p.settle()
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
	p.settleRunsWithNoResult()
}

// settleRunsWithNoResult is the one rule for an invocation that started and has
// no result (requirement RPT-006): its last usage.recorded counts in the plan's
// tokens and cost, and it is listed as running while its last lease has not
// ended, else as cut off. One with no usage.recorded counts as a run with no
// reported spend, which the totals leave out.
func (p *planAcc) settleRunsWithNoResult() {
	for _, inv := range p.started {
		if p.results[inv] {
			continue
		}
		used := p.recorded[inv]
		spend := jsonSpend{
			Invocation: inv, Running: p.leased[inv], Reported: used != nil,
			Tokens: used.GetTokens(), CostMicrodollars: used.GetCostMicrodollars(), Seconds: used.GetSeconds(),
		}
		p.Tokens += spend.Tokens
		p.CostMicrodollars += spend.CostMicrodollars
		if used == nil {
			p.UnreportedRuns++
		}
		if spend.Running {
			p.Running = append(p.Running, inv)
		} else {
			p.CutOff = append(p.CutOff, inv)
		}
		p.SpendSoFar = append(p.SpendSoFar, spend)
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
