// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	controlplanev1alpha1 "getpumi.dev/pumi/api/gen/pumi/controlplane/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
)

// pumi report prints what each change cost, from the events of a log
// (requirements RPT-001 to RPT-006).

// reportFlags are the flags of pumi report.
type reportFlags struct {
	config, log string
	asJSON      bool
	plans       plans
	tracks      plans
	readLog     func(path string) ([]*cloudeventsv1.CloudEvent, error)
}

// reportTypes are the types of the events that the report reads.
var reportTypes = []string{
	events.TypePlanAdded, events.TypeTransitionFired, events.TypeDecisionMade,
	events.TypeInvocationRequested, events.TypeInvocationStarted, events.TypeInvocationResult,
	events.TypeWarningRaised, events.TypeOverrideRecorded, events.TypeRulingReversed,
}

// report runs pumi report.
func (f *reportFlags) report(ctx context.Context, name string, args []string, env Env) error {
	if _, err := parse(name, args, env, 0, func(fs *flag.FlagSet) {
		fs.StringVar(&f.config, "config", "", "the configuration file, needed when no pumi run runs and --log is not given")
		fs.StringVar(&f.log, "log", "", "a copy of a clone's log.jsonl to report on, read with no clone and no session")
		fs.BoolVar(&f.asJSON, "json", false, "print the report as one JSON object")
		fs.Var(&f.plans, "plan", "a plan to report on; may be given more than once")
		fs.Var(&f.tracks, "track", "a track to report on; may be given more than once")
	}); err != nil {
		return err
	}
	evs, err := f.read(ctx, name, env)
	if err != nil {
		return err
	}
	rep, err := buildReport(evs, f.plans, f.tracks)
	if err != nil {
		return fmt.Errorf("pumi %s: %w", name, err)
	}
	if f.asJSON {
		enc := json.NewEncoder(env.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	return writeReport(env.Stdout, rep)
}

// read returns the events that the report reads: those of the copy that --log
// names, read with no session, or those of the clone's log, read through the
// person's session.
func (f *reportFlags) read(ctx context.Context, name string, env Env) ([]*cloudeventsv1.CloudEvent, error) {
	if f.log != "" {
		if f.readLog == nil {
			return nil, fmt.Errorf("pumi %s: this build cannot read a copy of a log", name)
		}
		evs, err := f.readLog(f.log)
		if err != nil {
			return nil, fmt.Errorf("pumi %s: %w", name, err)
		}
		return evs, nil
	}
	s, err := env.Connect(ctx, f.config)
	if err != nil {
		return nil, fmt.Errorf("pumi %s: %w", name, err)
	}
	res, err := s.Client.Query(ctx, &controlplanev1alpha1.QueryRequest{Filter: &controlplanev1alpha1.Filter{Types: reportTypes}})
	if cerr := s.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, fmt.Errorf("pumi %s: cannot read the log: %w", name, err)
	}
	var evs []*cloudeventsv1.CloudEvent
	for _, entry := range res.GetEvents() {
		evs = append(evs, entry.GetEvent())
	}
	return evs, nil
}

// gateOutcomes counts the enforced decisions of a gate.
type gateOutcomes struct {
	Allow int `json:"allow"`
	Deny  int `json:"deny"`
}

// stopTotal is the number and the total length of the stops of one cause.
type stopTotal struct {
	Count int `json:"count"`
	// Seconds is the total of the lengths that are known.
	Seconds int64 `json:"seconds"`
}

// comparisonCounts counts the enforced decisions of a gate by how their shadow
// decisions compare.
type comparisonCounts struct {
	Agree        int `json:"agree"`
	Disagree     int `json:"disagree"`
	NotEvaluated int `json:"not_evaluated"`
}

// reportMetrics are the run metrics of a plan, a track or the whole report
// (decision 0061), with the cost in microdollars and the lengths in seconds.
type reportMetrics struct {
	Tokens           int64 `json:"tokens"`
	CostMicrodollars int64 `json:"cost_microdollars"`
	// CutOffRuns is how many runs started and have no result, whose spend the
	// tokens and the cost leave out (requirement RPT-006).
	CutOffRuns int `json:"cut_off_runs"`
	// WallSeconds is the wall time, or null when it is not known.
	WallSeconds *int64                      `json:"wall_seconds"`
	Attempts    map[string]int              `json:"attempts"`
	Gates       map[string]gateOutcomes     `json:"gates"`
	Warnings    int                         `json:"warnings"`
	Overrides   int                         `json:"overrides"`
	Reversals   int                         `json:"reversals"`
	Stops       map[string]stopTotal        `json:"stops"`
	Comparison  map[string]comparisonCounts `json:"comparison"`
}

func newMetrics() reportMetrics {
	return reportMetrics{
		Attempts: map[string]int{}, Gates: map[string]gateOutcomes{},
		Stops: map[string]stopTotal{}, Comparison: map[string]comparisonCounts{},
	}
}

// jsonStop is one wait of a plan for a person (requirement RPT-002).
type jsonStop struct {
	Cause string `json:"cause"`
	// Start and End are RFC 3339 times, or empty when the log gives none, and
	// End is empty for an open stop.
	Start string `json:"start"`
	End   string `json:"end"`
	Open  bool   `json:"open"`
	// Seconds is the length, up to the last event of the log for an open stop,
	// or null when it is not known.
	Seconds *int64 `json:"seconds"`
}

// jsonDifference is a decision whose shadow decision did not agree, or was not
// evaluated (requirement RPT-003).
type jsonDifference struct {
	Plan         string   `json:"plan"`
	Gate         string   `json:"gate"`
	Enforced     string   `json:"enforced"`
	Shadow       string   `json:"shadow"`
	MissingFacts []string `json:"missing_facts"`
}

// jsonPlan is the report of one plan.
type jsonPlan struct {
	Plan string `json:"plan"`
	reportMetrics
	StopList      []jsonStop       `json:"stop_list"`
	Disagreements []jsonDifference `json:"disagreements"`
	NotEvaluated  []jsonDifference `json:"not_evaluated"`
	// CutOff holds the invocations that started and have no result.
	CutOff []string `json:"cut_off"`
}

// jsonTrack is the report of one track.
type jsonTrack struct {
	Track string        `json:"track"`
	Total reportMetrics `json:"total"`
	Plans []jsonPlan    `json:"plans"`
}

// jsonReport is the report, which pumi report --json prints (requirement
// RPT-004).
type jsonReport struct {
	// HasShadow is whether the log holds a decision with MODE_SHADOW.
	HasShadow bool          `json:"has_shadow"`
	Total     reportMetrics `json:"total"`
	Tracks    []jsonTrack   `json:"tracks"`
}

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
// and the tracks of tracks, or for every plan when both are empty.
func buildReport(evs []*cloudeventsv1.CloudEvent, onlyPlans, onlyTracks []string) (*jsonReport, error) {
	r := &reportReader{byName: map[string]*planAcc{}, byInvocation: map[string]*planAcc{}, enforcedByID: map[string]decisionRef{}}
	for _, e := range evs {
		if at, ok := events.TimeOf(e); ok {
			r.lastTime = at
		}
		if !slices.Contains(reportTypes, e.GetType()) {
			continue
		}
		data, err := events.Data(e.GetType())
		if err != nil {
			return nil, err
		}
		if err := e.GetProtoData().UnmarshalTo(data); err != nil {
			return nil, fmt.Errorf("the data of the event %s: %w", e.GetId(), err)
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
		if _, ok := r.byName[d.GetPlan()]; !ok {
			p := &planAcc{name: d.GetPlan(), track: d.GetTrack(), added: timeOf(e), results: map[string]bool{}}
			p.Plan, p.reportMetrics = d.GetPlan(), newMetrics()
			r.byName[p.name] = p
			r.order = append(r.order, p)
		}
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

// readDecision counts an enforced decision for its gate, or pairs a shadow
// decision with the enforced decision that caused it (requirements RPT-001 and
// RPT-003).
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
	if !ok {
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
// the log does not have.
func checkNamed(order []*planAcc, onlyPlans, onlyTracks []string) error {
	names, tracks := map[string]bool{}, map[string]bool{}
	for _, p := range order {
		names[p.name], tracks[p.track] = true, true
	}
	for _, n := range onlyPlans {
		if !names[n] {
			return fmt.Errorf("the log has no plan %q", n)
		}
	}
	for _, n := range onlyTracks {
		if !tracks[n] {
			return fmt.Errorf("the log has no track %q", n)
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

// groupDigits writes n with a comma between each three digits.
func groupDigits(n int64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// dollars writes micro microdollars as dollars and cents.
func dollars(micro int64) string {
	cents := (micro + 5000) / 10000
	return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
}

// lengthWords writes a length in seconds, such as 2h30m.
func lengthWords(s int64) string {
	h, m, sec := s/3600, s%3600/60, s%60
	var b strings.Builder
	if h > 0 {
		fmt.Fprintf(&b, "%dh", h)
	}
	if m > 0 || (h > 0 && sec > 0) {
		fmt.Fprintf(&b, "%dm", m)
	}
	if sec > 0 || b.Len() == 0 {
		fmt.Fprintf(&b, "%ds", sec)
	}
	return b.String()
}

// runsCutOff writes how many runs cut off, such as "1 run cut off".
func runsCutOff(n int) string {
	if n == 1 {
		return "1 run cut off"
	}
	return fmt.Sprintf("%d runs cut off", n)
}

// writeReport writes the report as text.
func writeReport(w io.Writer, rep *jsonReport) error {
	var b strings.Builder
	b.WriteString("Report\n")
	writeMetrics(&b, "  ", &rep.Total, rep.HasShadow)
	if !rep.HasShadow {
		b.WriteString("  shadow: the log has no shadow decisions\n")
	}
	for _, t := range rep.Tracks {
		fmt.Fprintf(&b, "\nTrack %s\n", t.Track)
		writeMetrics(&b, "  ", &t.Total, rep.HasShadow)
		for _, p := range t.Plans {
			fmt.Fprintf(&b, "  Plan %s\n", p.Plan)
			writeMetrics(&b, "    ", &p.reportMetrics, rep.HasShadow)
			writePlanLists(&b, "    ", &p)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// writeMetrics writes the metrics m, each as a line at indent.
func writeMetrics(b *strings.Builder, indent string, m *reportMetrics, shadow bool) {
	line := func(key, value string) { fmt.Fprintf(b, "%s%s: %s\n", indent, key, value) }
	line("tokens", groupDigits(m.Tokens))
	line("cost", dollars(m.CostMicrodollars))
	if m.CutOffRuns > 0 {
		line("leaves out", "the spend of "+runsCutOff(m.CutOffRuns))
	}
	wall := "not known"
	if m.WallSeconds != nil {
		wall = lengthWords(*m.WallSeconds)
	}
	line("wall time", wall)
	line("attempts", joinSorted(m.Attempts, func(g string, n int) string { return fmt.Sprintf("%s %d", g, n) }))
	line("gate outcomes", joinSorted(m.Gates, func(g string, o gateOutcomes) string {
		return fmt.Sprintf("%s allow %d deny %d", g, o.Allow, o.Deny)
	}))
	line("warnings", fmt.Sprint(m.Warnings))
	line("overrides", fmt.Sprint(m.Overrides))
	line("reversals", fmt.Sprint(m.Reversals))
	line("stops by cause", joinCauses(m.Stops))
	if shadow {
		line("comparison", joinSorted(m.Comparison, func(g string, k comparisonCounts) string {
			return fmt.Sprintf("%s agree %d disagree %d not evaluated %d", g, k.Agree, k.Disagree, k.NotEvaluated)
		}))
	}
}

// joinSorted writes the entries of m, sorted by key, each as word writes it,
// joined by "; ", or "none" for an empty m.
func joinSorted[V any](m map[string]V, word func(key string, v V) string) string {
	if len(m) == 0 {
		return "none"
	}
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(m)) {
		parts = append(parts, word(k, m[k]))
	}
	return strings.Join(parts, "; ")
}

// joinCauses writes the stops by cause, in the order of the causes.
func joinCauses(m map[string]stopTotal) string {
	if len(m) == 0 {
		return "none"
	}
	rank := func(cause string) int {
		for c := range eventsv1alpha1.WaitCause_name {
			if causeWords(eventsv1alpha1.WaitCause(c)) == cause {
				return int(c)
			}
		}
		return 1 << 20
	}
	causes := slices.SortedFunc(maps.Keys(m), func(a, b string) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a, b))
	})
	var parts []string
	for _, c := range causes {
		parts = append(parts, fmt.Sprintf("%s %d totalling %s", c, m[c].Count, lengthWords(m[c].Seconds)))
	}
	return strings.Join(parts, "; ")
}

// writePlanLists writes a plan's stops, its runs cut off, and its decisions
// whose shadow decision disagreed or was not evaluated.
func writePlanLists(b *strings.Builder, indent string, p *jsonPlan) {
	for _, s := range p.StopList {
		length := "length not known"
		if s.Seconds != nil {
			length = lengthWords(*s.Seconds)
			if s.Open {
				length += " so far"
			}
		}
		switch {
		case s.Open && s.Start != "":
			fmt.Fprintf(b, "%sstop: %s, from %s, open, %s\n", indent, s.Cause, s.Start, length)
		case s.Open:
			fmt.Fprintf(b, "%sstop: %s, time not known, open, %s\n", indent, s.Cause, length)
		case s.Start != "" && s.End != "":
			fmt.Fprintf(b, "%sstop: %s, %s to %s, %s\n", indent, s.Cause, s.Start, s.End, length)
		default:
			fmt.Fprintf(b, "%sstop: %s, time not known, %s\n", indent, s.Cause, length)
		}
	}
	for _, inv := range p.CutOff {
		fmt.Fprintf(b, "%scut off: %s, spend not known\n", indent, inv)
	}
	for _, d := range p.Disagreements {
		fmt.Fprintf(b, "%sdisagreement: %s of plan %s, %s under the profile in use, %s under the shadow profile\n",
			indent, d.Gate, d.Plan, d.Enforced, d.Shadow)
	}
	for _, d := range p.NotEvaluated {
		facts := "none named"
		if len(d.MissingFacts) > 0 {
			facts = strings.Join(d.MissingFacts, ", ")
		}
		fmt.Fprintf(b, "%snot evaluated: %s of plan %s, %s under the profile in use, missing facts: %s\n",
			indent, d.Gate, d.Plan, d.Enforced, facts)
	}
}
