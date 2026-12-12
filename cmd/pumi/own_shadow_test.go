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
	"getpumi.dev/pumi/internal/controlplane"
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

// recordedComparison returns, for each gate, how the shadow decision.made
// events of the log compare with the enforced decisions that they name as their
// cause: the same outcome, another, or none for lack of facts.
func recordedComparison(t *testing.T, evs []*cloudeventsv1.CloudEvent) map[string]reportComparison {
	t.Helper()
	enforced := map[string]*eventsv1alpha1.DecisionMade{}
	got := map[string]reportComparison{}
	for _, e := range ofType(evs, events.TypeDecisionMade) {
		d := dataOf(t, e, &eventsv1alpha1.DecisionMade{})
		if d.GetMode() != eventsv1alpha1.DecisionMade_MODE_SHADOW {
			enforced[e.GetId()] = d
			continue
		}
		ref, ok := enforced[e.GetAttributes()[events.ExtensionCause].GetCeString()]
		if !ok {
			t.Fatalf("the shadow decision %s names no enforced decision as its cause", e.GetId())
		}
		c := got[ref.GetAction()]
		switch {
		case d.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_NOT_EVALUATED:
			c.NotEvaluated++
		case d.GetOutcome() == ref.GetOutcome():
			c.Agree++
		default:
			c.Disagree++
		}
		got[ref.GetAction()] = c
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
// decisions and, for each, its agreements, disagreements and not evaluated add
// up to their number.
func checkComparisonAddsUp(t *testing.T, p reportPlan) {
	t.Helper()
	if len(p.Gates) == 0 {
		t.Fatal("the report has no gate with an enforced decision")
	}
	for gate, g := range p.Gates {
		n, c := g.Allow+g.Deny, p.Comparison[gate]
		if sum := c.Agree + c.Disagree + c.NotEvaluated; sum != n {
			t.Errorf("gate %s: %d agreements, %d disagreements and %d not evaluated add up to %d, want its %d enforced decisions",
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
