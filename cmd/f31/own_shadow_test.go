// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bytes"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane"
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

// recordedDecisions returns how many enforced and how many shadow decision.made
// events the log holds for the plan, counted straight from the log.
func recordedDecisions(t *testing.T, evs []*cloudeventsv1.CloudEvent, plan string) (enforced, shadow int) {
	t.Helper()
	for _, e := range ofType(evs, events.TypeDecisionMade) {
		d := dataOf(t, e, &eventsv1alpha1.DecisionMade{})
		if d.GetPlan() != plan {
			continue
		}
		if d.GetMode() == eventsv1alpha1.DecisionMade_MODE_SHADOW {
			shadow++
		} else {
			enforced++
		}
	}
	return enforced, shadow
}

// TestTheReportOfAPlanPlayedWithTheOwnShadowSettings plays a plan to its merge
// with the own level's shadow settings, which takes over a second because form31
// run takes the plan through every state of the first workflow, and reads its
// log with f31 report --json.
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
		t.Fatalf("f31 report: %v\n%s", err, out.String())
	}
	rep := parseReport(t, out.Bytes())
	if len(rep.Tracks) != 1 || len(rep.Tracks[0].Plans) != 1 || rep.Tracks[0].Plans[0].Plan != "a1" {
		t.Fatalf("the report's tracks are %s, want the plan a1 alone", out.String())
	}
	p := rep.Tracks[0].Plans[0]
	attempts := recordedAttempts(t, c, "a1")
	checkComparisonAddsUp(t, p)
	checkOutcomesAreOnePerAttempt(t, p, attempts, c.log())
	if !slices.ContainsFunc(p.StopList, func(s reportStop) bool { return s.Cause == "approval" }) {
		t.Errorf("the report's stops are %+v, want one of the cause approval", p.StopList)
	}
	if want := recordedUsage(t, c); p.usage != want {
		t.Errorf("the report's usage is %+v, want the log's %+v", p.usage, want)
	}
	checkReportedAttempts(t, p.Attempts, attempts)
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

// checkOutcomesAreOnePerAttempt fails the test when a gate has more enforced
// outcomes than attempts, which are the counted transitions into its state in
// the log and the one before the first of them, or when the report counts more
// outcomes or compared attempts than the log has decisions. It takes both bounds
// straight from the log, so it does not depend on the rule that groups the
// decisions by attempt.
func checkOutcomesAreOnePerAttempt(t *testing.T, p reportPlan, attempts map[string]int, evs []*cloudeventsv1.CloudEvent) {
	t.Helper()
	enforced, shadow := recordedDecisions(t, evs, p.Plan)
	outcomes, compared := 0, 0
	for gate, g := range p.Gates {
		n := g.Allow + g.Deny
		if bound := attempts[gate] + 1; n > bound {
			t.Errorf("gate %s: the report counts %d enforced outcomes, more than its %d attempts counted in the log, the one before the first included", gate, n, bound)
		}
		outcomes += n
	}
	for _, c := range p.Comparison {
		compared += c.Agree + c.Disagree + c.NotEvaluated
	}
	if outcomes > enforced {
		t.Errorf("the report counts %d enforced outcomes, the log has %d enforced decisions", outcomes, enforced)
	}
	if compared == 0 || compared > shadow {
		t.Errorf("the report compares %d attempts, the log has %d shadow decisions", compared, shadow)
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
