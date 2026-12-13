// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"bytes"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	"getpumi.dev/pumi/api/policy"
	"getpumi.dev/pumi/internal/controlplane"
	"getpumi.dev/pumi/internal/shared"
)

// Verifies: SHD-008
func TestTheOwnLevelsShadowSettingsAreThePublicDefaults(t *testing.T) {
	t.Parallel()
	own := ownLevel(t)
	if own.Shadow == nil {
		t.Fatal("the own level has no shadow settings")
	}
	want := publicDefaultLevel(t).Settings
	if reflect.DeepEqual(*own.Shadow, want) {
		return
	}
	differing := ""
	got, w := reflect.ValueOf(*own.Shadow), reflect.ValueOf(want)
	for i := range got.NumField() {
		if !reflect.DeepEqual(got.Field(i).Interface(), w.Field(i).Interface()) {
			differing = got.Type().Field(i).Name
			break
		}
	}
	t.Errorf("the own level's shadow settings differ from the public default's in the field %q:\nown %+v\npublic default %+v",
		differing, *own.Shadow, want)
}

// recordedAttempts returns the attempts of each gate of the plan that the
// transition.fired events of the clone's log use, as the control plane's
// attempts fact projects them from the log, which must not be empty.
func recordedAttempts(t *testing.T, c *commandClone, plan string) map[string]int {
	t.Helper()
	evs := c.log()
	got := map[string]int{}
	for _, e := range ofType(evs, events.TypeTransitionFired) {
		fired := dataOf(t, e, &eventsv1alpha1.TransitionFired{})
		gate := fired.GetGate()
		if fired.GetPlan() != plan || gate == "" {
			continue
		}
		if n := attemptsFact(t, plan, gate, evs); n > 0 {
			got[gate] = int(n)
		}
	}
	if len(got) == 0 {
		t.Fatal("the log's transitions count no attempt, so the comparison with the report would prove nothing")
	}
	return got
}

// recordedAttemptOf is the shadow decisions of one attempt of a gate, or of one
// decision of an action that is no gate: its gate, and whether a shadow decision
// differed from its enforced decision or was not evaluated.
type recordedAttemptOf struct {
	gate                   string
	differed, notEvaluated bool
	shadowed               bool
}

// recordedKey names an attempt of a gate of a plan: the number n of attempts of
// the gate counted so far.
type recordedKey struct {
	plan, gate string
	n          int
}

// attemptRecorder groups the decisions of a log by attempt.
type attemptRecorder struct {
	counters  map[string]*shared.Attempts
	counted   map[recordedKey]int
	open      map[recordedKey]*recordedAttemptOf
	all       []*recordedAttemptOf
	enforced  map[string]*eventsv1alpha1.DecisionMade
	attemptOf map[string]*recordedAttemptOf
}

// transition counts the attempt that a transition.fired uses, as the attempts
// fact does.
func (r *attemptRecorder) transition(fired *eventsv1alpha1.TransitionFired) {
	if r.counters[fired.GetPlan()] == nil {
		r.counters[fired.GetPlan()] = &shared.Attempts{}
	}
	if r.counters[fired.GetPlan()].Counts(fired) && fired.GetGate() != "" {
		r.counted[recordedKey{plan: fired.GetPlan(), gate: fired.GetGate()}]++
	}
}

// enforce puts the enforced decision d, whose event has the id, in its attempt.
func (r *attemptRecorder) enforce(id string, d *eventsv1alpha1.DecisionMade) {
	r.enforced[id] = d
	key := recordedKey{plan: d.GetPlan(), gate: d.GetAction()}
	key.n = r.counted[key]
	a, ok := r.open[key]
	if !ok || !slices.Contains(policy.Gates(), d.GetAction()) {
		a = &recordedAttemptOf{gate: d.GetAction()}
		r.all = append(r.all, a)
		r.open[key] = a
	}
	r.attemptOf[id] = a
}

// shadow notes the shadow decision d of the enforced decision with the id cause.
func (r *attemptRecorder) shadow(cause string, d *eventsv1alpha1.DecisionMade) {
	a := r.attemptOf[cause]
	a.shadowed = true
	switch {
	case d.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_NOT_EVALUATED:
		a.notEvaluated = true
	case d.GetOutcome() != r.enforced[cause].GetOutcome():
		a.differed = true
	}
}

// recordedComparison returns, for each gate, how the shadow decision.made
// events of the log compare with the enforced decisions that they name as their
// cause, once per attempt of the gate (change-report RPT-007): a disagreement
// when any of the attempt's shadow decisions had another outcome, else not
// evaluated when any lacked facts, else an agreement. The attempts are those that
// shared.Attempts counts on the plan's transition.fired events before the
// decision, and each decision of an action that is no gate counts alone.
func recordedComparison(t *testing.T, evs []*cloudeventsv1.CloudEvent) map[string]reportComparison {
	t.Helper()
	r := &attemptRecorder{
		counters: map[string]*shared.Attempts{}, counted: map[recordedKey]int{}, open: map[recordedKey]*recordedAttemptOf{},
		enforced: map[string]*eventsv1alpha1.DecisionMade{}, attemptOf: map[string]*recordedAttemptOf{},
	}
	for _, e := range evs {
		switch e.GetType() {
		case events.TypeTransitionFired:
			r.transition(dataOf(t, e, &eventsv1alpha1.TransitionFired{}))
		case events.TypeDecisionMade:
			d := dataOf(t, e, &eventsv1alpha1.DecisionMade{})
			if d.GetMode() != eventsv1alpha1.DecisionMade_MODE_SHADOW {
				r.enforce(e.GetId(), d)
				continue
			}
			cause := e.GetAttributes()[events.ExtensionCause].GetCeString()
			if _, ok := r.enforced[cause]; !ok {
				t.Fatalf("the shadow decision %s names no enforced decision as its cause", e.GetId())
			}
			r.shadow(cause, d)
		}
	}
	got := map[string]reportComparison{}
	for _, a := range r.all {
		if !a.shadowed {
			continue
		}
		c := got[a.gate]
		switch {
		case a.differed:
			c.Disagree++
		case a.notEvaluated:
			c.NotEvaluated++
		default:
			c.Agree++
		}
		got[a.gate] = c
	}
	if len(got) == 0 {
		t.Fatal("the log has no shadow decision, so the comparison with the report would prove nothing")
	}
	return got
}

// TestTheReportOfAPlanPlayedWithTheOwnShadowSettings plays a plan to its merge
// with the own level's shadow settings, which takes over a second because pumi
// run takes the plan through every state of the first workflow, and reads its
// log with pumi report --json.
//
// Verifies: SHD-008
func TestTheReportOfAPlanPlayedWithTheOwnShadowSettings(t *testing.T) {
	t.Parallel()
	shadow := ownLevel(t).Shadow
	if shadow == nil {
		t.Fatal("the own level has no shadow settings")
	}
	c := playToMergeIn(t, func(cfg *controlplane.Config) { cfg.Shadow = shadow })
	copied := copyLogOf(t, c)
	var out bytes.Buffer
	args := []string{"report", "--json", "--log", filepath.Join(copied, "log.jsonl")}
	if err := execute(t.Context(), c.environ(), t.TempDir(), args, &out, &out); err != nil {
		t.Fatalf("pumi report: %v\n%s", err, out.String())
	}
	rep := parseReport(t, out.Bytes())
	if len(rep.Tracks) != 1 || len(rep.Tracks[0].Plans) != 1 || rep.Tracks[0].Plans[0].Plan != "a1" {
		t.Fatalf("the report's tracks are %s, want the plan a1 alone", out.String())
	}
	p := rep.Tracks[0].Plans[0]
	checkComparisonAddsUp(t, p)
	if want := recordedComparison(t, c.log()); !maps.Equal(p.Comparison, want) {
		t.Errorf("the report's comparison is %+v, want the log's shadow decisions against the enforced ones, %+v", p.Comparison, want)
	}
	if !slices.ContainsFunc(p.StopList, func(s reportStop) bool { return s.Cause == "approval" }) {
		t.Errorf("the report's stops are %+v, want one of the cause approval", p.StopList)
	}
	if want := recordedUsage(t, c); p.usage != want {
		t.Errorf("the report's usage is %+v, want the log's %+v", p.usage, want)
	}
	checkReportedAttempts(t, p.Attempts, recordedAttempts(t, c, "a1"))
}

// checkComparisonAddsUp fails the test unless the plan has a gate with enforced
// outcomes, one per attempt, and, for each, its agreements, disagreements and
// not evaluated add up to their number.
func checkComparisonAddsUp(t *testing.T, p reportPlan) {
	t.Helper()
	if len(p.Gates) == 0 {
		t.Fatal("the report has no gate with an enforced outcome")
	}
	for gate, g := range p.Gates {
		n, c := g.Allow+g.Deny, p.Comparison[gate]
		if sum := c.Agree + c.Disagree + c.NotEvaluated; sum != n {
			t.Errorf("gate %s: %d agreements, %d disagreements and %d not evaluated add up to %d, want its %d enforced outcomes",
				gate, c.Agree, c.Disagree, c.NotEvaluated, sum, n)
		}
	}
}

// checkReportedAttempts fails the test for each gate whose count in got differs
// from the log's in want, naming both numbers.
func checkReportedAttempts(t *testing.T, got, want map[string]int) {
	t.Helper()
	for gate, n := range want {
		if got[gate] != n {
			t.Errorf("gate %s: the report counts %d attempts, the log %d", gate, got[gate], n)
		}
	}
	for gate, n := range got {
		if _, ok := want[gate]; !ok {
			t.Errorf("gate %s: the report counts %d attempts, the log 0", gate, n)
		}
	}
}
