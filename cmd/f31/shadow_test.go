// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"fmt"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	forgev1alpha1 "form31.dev/form31/api/gen/form31/forge/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/kernel/firstworkflow"
)

// differentShadow gives the control plane the settings of a shadow profile
// that differs from the profile in use in its reviewers, thresholds, outside
// checks, responses and parallelism.
func differentShadow(cfg *controlplane.Config) {
	s := cfg.Settings
	s.MaxAttempts = maps.Clone(cfg.Settings.MaxAttempts)
	s.Reviewers = map[string]int64{"planReview": 2, "conformance": 2}
	s.MetricThresholds = map[string]int64{"function.parameters": 7}
	s.OutsideChecksEnforced = []string{"e2e"}
	s.Responses = map[string]string{"scope": "warn", "spec": "warn"}
	s.Parallelism = cfg.Settings.Parallelism + 2
	cfg.Shadow = &s
}

// playToMerge plays a plan of the first workflow to its merge with f31 run,
// whose control plane's configuration is changed by adjust, and returns the
// log.
func playToMerge(t *testing.T, adjust func(*controlplane.Config)) []*cloudeventsv1.CloudEvent {
	t.Helper()
	return playToMergeIn(t, adjust).log()
}

// playToMergeIn plays a plan as playToMerge does and returns the clone, whose
// log holds the plan's events.
func playToMergeIn(t *testing.T, adjust func(*controlplane.Config)) *commandClone {
	t.Helper()
	setenv(t, testForgeVariable, "token-of-the-shadow-test")
	c := newMergingClone(t, forgeSection(t))
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "config", "user.name", "Test Person"))
	var r *running
	if adjust == nil {
		r = c.start()
	} else {
		r = c.startWith(adjust)
	}
	c.must("add", "--track", "a", "--signoff", "a1")
	c.waitState(r, "a1", "awaiting-approval")
	c.must("approve", "a1")
	c.waitState(r, "a1", "merged")
	r.stop(t)
	return c
}

// requestedOf returns, for each invocation.requested of evs, the fields of its
// document that its run is chosen by. It leaves out the reads of the reviews,
// which the kernel requests again each time one ends while the plan waits for
// its approval (review-comments RVW-001), so that their number depends on how
// long the wait lasts and not on the profile, and it leaves out the invocation's
// number, which those reads take from the invocations after them.
func requestedOf(t *testing.T, evs []*cloudeventsv1.CloudEvent) []string {
	t.Helper()
	var out []string
	for _, e := range ofType(evs, events.TypeInvocationRequested) {
		doc, err := events.Document(dataOf(t, e, &eventsv1alpha1.InvocationRequested{}))
		if err != nil {
			t.Fatal(err)
		}
		if doc.GetOutputMessage() == string((&forgev1alpha1.Reviews{}).ProtoReflect().Descriptor().FullName()) {
			continue
		}
		out = append(out, fmt.Sprintf("%s %v %s %s task=%q tree=%s base=%s budget=%v thresholds=%v",
			doc.GetRole(), doc.GetComponent(), doc.GetOutputMessage(), doc.GetModelRole(),
			doc.GetInput().GetTask(), doc.GetInput().GetTree(), doc.GetInput().GetBaseTree(), doc.GetBudget(), doc.GetMetricThresholds()))
	}
	return out
}

// firedOf returns the transitions that evs fire, as text, with no decision id.
func firedOf(t *testing.T, evs []*cloudeventsv1.CloudEvent) []string {
	t.Helper()
	var out []string
	for _, e := range ofType(evs, events.TypeTransitionFired) {
		f := dataOf(t, e, &eventsv1alpha1.TransitionFired{})
		out = append(out, fmt.Sprintf("%s %s>%s on %s gate=%s action=%s", f.GetPlan(), f.GetFromState(), f.GetToState(), f.GetTrigger(), f.GetGate(), f.GetAction()))
	}
	return out
}

// decisionsOf returns the decision.made events of evs of the mode, with their
// data.
func decisionsOf(t *testing.T, evs []*cloudeventsv1.CloudEvent, mode eventsv1alpha1.DecisionMade_Mode) (found []*cloudeventsv1.CloudEvent, data []*eventsv1alpha1.DecisionMade) {
	t.Helper()
	for _, e := range ofType(evs, events.TypeDecisionMade) {
		d := dataOf(t, e, &eventsv1alpha1.DecisionMade{})
		if d.GetMode() == mode {
			found, data = append(found, e), append(data, d)
		}
	}
	return found, data
}

// TestAPlanPlayedToItsMergeIsTheSameWithAShadowProfile plays a plan of the first
// workflow to its merge twice, with no shadow profile and with one that differs,
// and compares the two logs.
//
// It takes about two seconds, because f31 run takes the plan through every
// state of the first workflow, and it does so twice, in parallel. It stays
// because SHD-007 claims something about two runs of the same plan, which no
// test of one run, such as TestARunMergesWithNoPersonButTheOneWhoApproves, and no
// test of the control plane or the kernel alone can show: that the kernel, the
// runner and the check programs read only the profile in use. The rules of the
// shadow decisions themselves are proved alone in the control plane's tests, so
// this test checks only that one follows each gate decision and that the merge
// is enforced.
//
// Verifies: SHD-002, SHD-003, SHD-007
func TestAPlanPlayedToItsMergeIsTheSameWithAShadowProfile(t *testing.T) {
	t.Parallel()
	var plain, shadowed []*cloudeventsv1.CloudEvent
	t.Run("runs", func(t *testing.T) {
		t.Run("with no shadow profile", func(t *testing.T) {
			t.Parallel()
			plain = playToMerge(t, nil)
		})
		t.Run("with a shadow profile that differs", func(t *testing.T) {
			t.Parallel()
			shadowed = playToMerge(t, differentShadow)
		})
	})
	if t.Failed() || plain == nil || shadowed == nil {
		return
	}
	if a, b := requestedOf(t, plain), requestedOf(t, shadowed); !slices.Equal(a, b) {
		t.Errorf("the invocations requested differ:\nwithout a shadow profile %q\nwith one %q", a, b)
	}
	if a, b := firedOf(t, plain), firedOf(t, shadowed); !slices.Equal(a, b) {
		t.Errorf("the transitions fired differ:\nwithout a shadow profile %q\nwith one %q", a, b)
	}
	if found, _ := decisionsOf(t, plain, eventsv1alpha1.DecisionMade_MODE_SHADOW); len(found) != 0 {
		t.Errorf("the log of the run with no shadow profile has %d shadow decisions, want none", len(found))
	}
	checkShadowDecisionsFollowGates(t, shadowed)
	checkTheMergeIsEnforced(t, shadowed)
}

// Verifies: SHD-001, SHD-007
func TestTheWiringGivesTheShadowSettingsToTheControlPlaneOnly(t *testing.T) {
	t.Parallel()
	c := newLevelClone(t)
	c.writeLevel(2, 1)
	c.write("form31.lock.txtpb", levelLock(t, levelSet(t, 2, 1))+"shadow_profile: \"default\"\nshadow_profile_set: \"public\"\n")
	c.commit()
	level, err := c.level()
	if err != nil {
		t.Fatal(err)
	}
	if level.Shadow == nil || level.Shadow.Parallelism != 3 {
		t.Fatalf("the control plane's shadow settings are %+v, want the public default's", level.Shadow)
	}
	if level.Settings.Parallelism != 2 || level.Settings.MaxAttempts["planReview"] != 2 {
		t.Errorf("the settings in use are parallelism %d and planReview attempts %d, want the chosen profile's 2 and 2",
			level.Settings.Parallelism, level.Settings.MaxAttempts["planReview"])
	}
	kernel := kernelConfig(&config{}, level)
	if kernel.Parallelism != 2 {
		t.Errorf("the kernel's parallelism is %d, want the profile in use's 2", kernel.Parallelism)
	}
}

// TestOnlyTheProfileInUsesThresholdsNeedAMetricsProgram: a level whose profile
// in use sets no metric threshold and whose shadow profile does loads, with the
// configuration naming no program for metrics, because f31 run checks the
// thresholds that thresholdsChecked returns, which are the profile in use's;
// the same thresholds in the profile in use are refused (shadow-profile
// SHD-001, code-metrics MTR-005).
//
// Verifies: SHD-001
func TestOnlyTheProfileInUsesThresholdsNeedAMetricsProgram(t *testing.T) {
	t.Parallel()
	c := newLevelClone(t)
	c.write("form31.txtpb", levelConfig(`policy_lock: "form31.lock.txtpb"`+"\n"+builtInPrograms+"\n"))
	c.writeLevel(2, 1)
	c.write("form31.lock.txtpb", levelLock(t, levelSet(t, 2, 1))+"shadow_profile: \"default\"\nshadow_profile_set: \"public\"\n")
	c.commit()
	cfg, level := readLevel(t, c)
	if len(level.Settings.MetricThresholds) != 0 {
		t.Fatalf("the profile in use sets the thresholds %v, want none", level.Settings.MetricThresholds)
	}
	if level.Shadow == nil || len(level.Shadow.MetricThresholds) == 0 {
		t.Fatalf("the shadow settings are %+v, want metric thresholds", level.Shadow)
	}
	wf, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := checkPrograms(cfg, wf, thresholdsChecked(level)); err != nil {
		t.Errorf("checkPrograms with the shadow's thresholds only = %v, want no error", err)
	}
	// The control: the same thresholds in the profile in use are refused.
	used := level
	used.Settings.MetricThresholds = level.Shadow.MetricThresholds
	if err := checkPrograms(cfg, wf, thresholdsChecked(used)); err == nil || !strings.Contains(err.Error(), "MTR-005") {
		t.Errorf("checkPrograms with the thresholds in the profile in use = %v, want a refusal of MTR-005", err)
	}
}

// checkShadowDecisionsFollowGates fails the test unless the log evs has one
// shadow decision right after each enforced decision of a gate, or after its
// warning, caused by it, with its action and plan, and none for any other
// decision.
func checkShadowDecisionsFollowGates(t *testing.T, evs []*cloudeventsv1.CloudEvent) {
	t.Helper()
	shadows, _ := decisionsOf(t, evs, eventsv1alpha1.DecisionMade_MODE_SHADOW)
	gates := 0
	_, enforced := decisionsOf(t, evs, eventsv1alpha1.DecisionMade_MODE_ENFORCED)
	for _, d := range enforced {
		if slices.Contains(policy.Gates(), d.GetAction()) {
			gates++
		}
	}
	if gates == 0 || len(shadows) != gates {
		t.Errorf("the log has %d shadow decisions for %d gate decisions, want one each", len(shadows), gates)
	}
	for i, e := range evs {
		if !slices.Contains(shadows, e) {
			continue
		}
		before := i - 1
		if before > 0 && evs[before].GetType() == events.TypeWarningRaised {
			before--
		}
		made := dataOf(t, e, &eventsv1alpha1.DecisionMade{})
		prior := dataOf(t, evs[max(before, 0)], &eventsv1alpha1.DecisionMade{})
		if evs[before].GetType() != events.TypeDecisionMade || evs[before].GetId() != e.GetAttributes()[events.ExtensionCause].GetCeString() ||
			prior.GetMode() != eventsv1alpha1.DecisionMade_MODE_ENFORCED || prior.GetAction() != made.GetAction() || prior.GetPlan() != made.GetPlan() {
			t.Errorf("the shadow decision of %s at line %d does not follow the enforced decision that caused it", made.GetAction(), i+1)
		}
	}
}

// checkTheMergeIsEnforced fails the test unless the merge that the log evs
// holds was allowed by an enforced decision whose mode the trailers name.
func checkTheMergeIsEnforced(t *testing.T, evs []*cloudeventsv1.CloudEvent) {
	t.Helper()
	performed := ofType(evs, events.TypeMergePerformed)
	if len(performed) != 1 {
		t.Fatalf("the log has %d merge.performed, want 1", len(performed))
	}
	values := map[string]string{}
	for _, trailer := range dataOf(t, performed[0], &eventsv1alpha1.MergePerformed{}).GetTrailers() {
		values[trailer.GetKey()] = trailer.GetValue()
	}
	if values["Form31-Mode"] != "enforced" {
		t.Errorf("the merge's trailers say Form31-Mode %q, want enforced", values["Form31-Mode"])
	}
	checkTheDecisionOfTheMerge(t, evs, values)
	for _, e := range evs {
		if e.GetId() != values["Form31-Decision"] {
			continue
		}
		if mode := dataOf(t, e, &eventsv1alpha1.DecisionMade{}).GetMode(); mode != eventsv1alpha1.DecisionMade_MODE_ENFORCED {
			t.Errorf("the merge decision has the mode %v, want enforced", mode)
		}
	}
}
