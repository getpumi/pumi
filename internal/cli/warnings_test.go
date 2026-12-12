// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	controlplanev1alpha1 "getpumi.dev/pumi/api/gen/pumi/controlplane/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
)

// personRun runs the pumi command args on log as the person, and returns
// its output and its error.
func personRun(t *testing.T, log *fakeLog, args ...string) (string, error) {
	t.Helper()
	var out, stderr bytes.Buffer
	err := Main(t.Context(), args, Env{
		Stdout: &out, Stderr: &stderr,
		Connect: func(context.Context, string) (*Session, error) {
			return &Session{Client: log, Person: "person@example.com", Close: func() error { return nil }}, nil
		},
	})
	return out.String(), err
}

// appendedOne returns the one event that the person appended to log, or
// fails the test.
func appendedOne(t *testing.T, log *fakeLog) *cloudeventsv1.CloudEvent {
	t.Helper()
	if len(log.appends) != 1 || len(log.appends[0].GetEvents()) != 1 {
		t.Fatalf("the person appended %v, want one event", log.appends)
	}
	return log.appends[0].GetEvents()[0]
}

// warned returns a log with the plan p1 and one open warning of the spec
// gate for it, with the id warning-1.
func warned(t *testing.T) *fakeLog {
	t.Helper()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "p1", Track: "t"}, f.next()))
	f.add(events.New(&eventsv1alpha1.WarningRaised{
		Gate: "spec", Tree: "tree-1", Message: "The spec check reported the change not valid.", Project: "pumi", Plan: "p1", Decision: "d-1",
	}, events.Attributes{ID: "warning-1", Source: "/control-plane", Subject: "p1", Tenant: "local"}))
	return f
}

// TestAPersonListsAndReviewsAWarning: pumi warnings lists the open
// warning, pumi review appends the person's warning.reviewed of it, and
// pumi warnings then says that no warning is open.
//
// Verifies: WRN-004
func TestAPersonListsAndReviewsAWarning(t *testing.T) {
	t.Parallel()
	f := warned(t)
	out, err := personRun(t, f, "warnings")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"warning-1", "gate spec", "plan p1", "tree tree-1", "The spec check reported the change not valid."} {
		if !strings.Contains(out, want) {
			t.Errorf("pumi warnings wrote %q, want it to hold %q", out, want)
		}
	}
	if _, err := personRun(t, f, "review", "warning-1"); err != nil {
		t.Fatal(err)
	}
	e := appendedOne(t, f)
	var r eventsv1alpha1.WarningReviewed
	if e.GetType() != events.TypeWarningReviewed || e.GetProtoData().UnmarshalTo(&r) != nil ||
		r.GetWarning() != "warning-1" || r.GetPerson() != "person@example.com" {
		t.Fatalf("pumi review appended %v, want the person's warning.reviewed of warning-1", e)
	}
	if got := e.GetAttributes()["subject"].GetCeString(); got != "p1" {
		t.Errorf("pumi review appended its review with the subject %q, want the warning's, p1", got)
	}
	f.entries = append(f.entries, &controlplanev1alpha1.Entry{Position: uint64(len(f.entries) + 1), Event: e})
	out, err = personRun(t, f, "warnings")
	if err != nil {
		t.Fatal(err)
	}
	if out != "No warning is open.\n" {
		t.Errorf("pumi warnings after the review wrote %q, want that no warning is open", out)
	}
}

// TestReviewRefusesAWarningReviewedOrNotAWarning: pumi review refuses a
// warning that was already reviewed and an id that is not a warning,
// naming the id, and appends nothing.
//
// Verifies: WRN-004
func TestReviewRefusesAWarningReviewedOrNotAWarning(t *testing.T) {
	t.Parallel()
	f := warned(t)
	f.add(events.New(&eventsv1alpha1.WarningReviewed{Warning: "warning-1", Person: "other@example.com"}, f.next()))
	for _, id := range []string{"warning-1", "event-1", "nothing"} {
		_, err := personRun(t, f, "review", id)
		if err == nil || !strings.Contains(err.Error(), id) {
			t.Errorf("pumi review %s = %v, want a refusal that names it", id, err)
		}
	}
	if len(f.appends) != 0 {
		t.Errorf("pumi review appended %v after refusing", f.appends)
	}
}

// denied returns a log with the plan p1, whose last invocation ran on
// tree-1, and the scope gate's two denying decisions for it, d-scope the
// last, followed by an allow, and a denied retry.
func denied(t *testing.T) *fakeLog {
	t.Helper()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "p1", Track: "t"}, f.next()))
	f.add(events.New(requested(t, "p1", "p1/1", "tree-1", ""), f.next()))
	f.add(events.New(&eventsv1alpha1.DecisionMade{
		Outcome: eventsv1alpha1.DecisionMade_OUTCOME_DENY, Action: "scope", Plan: "p1", DeterminingPolicies: []string{"gate.scope"},
	}, events.Attributes{ID: "d-scope-first", Source: "/control-plane", Subject: "p1", Tenant: "local"}))
	f.add(events.New(&eventsv1alpha1.DecisionMade{
		Outcome: eventsv1alpha1.DecisionMade_OUTCOME_DENY, Action: "scope", Plan: "p1", DeterminingPolicies: []string{"gate.scope"},
	}, events.Attributes{ID: "d-scope", Source: "/control-plane", Subject: "p1", Tenant: "local"}))
	f.add(events.New(&eventsv1alpha1.DecisionMade{
		Outcome: eventsv1alpha1.DecisionMade_OUTCOME_ALLOW, Action: "scope", Plan: "p1",
	}, events.Attributes{ID: "d-allow", Source: "/control-plane", Subject: "p1", Tenant: "local"}))
	f.add(events.New(&eventsv1alpha1.DecisionMade{
		Outcome: eventsv1alpha1.DecisionMade_OUTCOME_DENY, Action: "retry", Plan: "p1", DeterminingPolicies: []string{"gate.approval.retry"},
	}, events.Attributes{ID: "d-retry", Source: "/control-plane", Subject: "p1", Tenant: "local"}))
	f.add(events.New(&eventsv1alpha1.DecisionMade{
		Outcome: eventsv1alpha1.DecisionMade_OUTCOME_DENY, Action: "budgets", Plan: "p2",
	}, events.Attributes{ID: "d-other", Source: "/control-plane", Subject: "p2", Tenant: "local"}))
	return f
}

// TestAPersonOverridesTheScopeGate: pumi override appends the person's
// override.recorded for the plan's tree, with the reason and the scope
// gate's denying decision.
//
// Verifies: WRN-010
func TestAPersonOverridesTheScopeGate(t *testing.T) {
	t.Parallel()
	f := denied(t)
	if _, err := personRun(t, f, "override", "p1", "scope", "The", "extra", "file", "is", "needed."); err != nil {
		t.Fatal(err)
	}
	e := appendedOne(t, f)
	var o eventsv1alpha1.OverrideRecorded
	if e.GetType() != events.TypeOverrideRecorded || e.GetProtoData().UnmarshalTo(&o) != nil {
		t.Fatalf("pumi override appended %v, want an override.recorded", e)
	}
	if o.GetPerson() != "person@example.com" || o.GetPlan() != "p1" || o.GetGate() != "scope" || o.GetTree() != "tree-1" ||
		o.GetDecision() != "d-scope" || o.GetReason() != "The extra file is needed." {
		t.Errorf("pumi override appended %v, want the person's override of scope for p1 on tree-1 with d-scope and the reason", &o)
	}
}

// TestOverrideRefuses: pumi override refuses an empty reason, a gate that
// is not settable, also one whose action denied the plan, such as retry,
// the confirmation gate, a plan that the log does not have, a plan with no
// tree and a gate that has not denied the plan, and appends nothing.
//
// Verifies: WRN-010, BAS-006
func TestOverrideRefuses(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"p1", "scope"}, "reason"},
		{[]string{"p1", "scope", " "}, "reason"},
		{[]string{"p1", "retry", "Why."}, "retry"},
		{[]string{"p1", "confirmation", "Why."}, "confirmation"},
		{[]string{"p1", "checks", "Why."}, "invariants guard"},
		{[]string{"p9", "scope", "Why."}, "p9"},
		{[]string{"p0", "scope", "Why."}, "p0"},
		{[]string{"p1", "budgets", "Why."}, "budgets"},
	} {
		f := denied(t)
		f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "p0", Track: "t"}, f.next()))
		_, err := personRun(t, f, append([]string{"override"}, c.args...)...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("pumi override %q = %v, want a refusal that names %q", c.args, err, c.want)
		}
		if len(f.appends) != 0 {
			t.Errorf("pumi override %q appended %v after refusing", c.args, f.appends)
		}
	}
	_, err := personRun(t, denied(t), "override", "p1", "budgets", "Why.")
	if err == nil || !strings.Contains(err.Error(), "p1") {
		t.Errorf("pumi override of a gate that has not denied = %v, want it to name the plan", err)
	}
}

// TestOverrideTakesNoShadowDecisionForADenial: a gate whose only denial of the
// plan is a shadow decision has not denied it, so pumi override refuses it and
// appends nothing, and a shadow deny after a gate's enforced denial is not the
// decision that the override names.
//
// Verifies: SHD-003
func TestOverrideTakesNoShadowDecisionForADenial(t *testing.T) {
	t.Parallel()
	shadow := func(id, action string) events.Attributes {
		return events.Attributes{ID: id, Source: "/control-plane", Subject: "p1", Tenant: "local", Cause: "d-" + action}
	}
	f := denied(t)
	f.add(events.New(&eventsv1alpha1.DecisionMade{
		Outcome: eventsv1alpha1.DecisionMade_OUTCOME_DENY, Action: "budgets", Plan: "p1", Mode: eventsv1alpha1.DecisionMade_MODE_SHADOW,
	}, shadow("d-budgets-shadow", "budgets")))
	_, err := personRun(t, f, "override", "p1", "budgets", "Why.")
	if err == nil || !strings.Contains(err.Error(), "budgets") {
		t.Errorf("pumi override of a gate that only a shadow decision denied = %v, want a refusal that names the gate", err)
	}
	if len(f.appends) != 0 {
		t.Errorf("pumi override appended %v after refusing", f.appends)
	}
	g := denied(t)
	g.add(events.New(&eventsv1alpha1.DecisionMade{
		Outcome: eventsv1alpha1.DecisionMade_OUTCOME_DENY, Action: "scope", Plan: "p1", Mode: eventsv1alpha1.DecisionMade_MODE_SHADOW,
	}, shadow("d-scope-shadow", "scope")))
	if _, err := personRun(t, g, "override", "p1", "scope", "Why."); err != nil {
		t.Fatal(err)
	}
	var o eventsv1alpha1.OverrideRecorded
	if e := appendedOne(t, g); e.GetProtoData().UnmarshalTo(&o) != nil || o.GetDecision() != "d-scope" {
		t.Errorf("pumi override named the decision %q, want the enforced denial d-scope", o.GetDecision())
	}
}

// TestAPersonApprovesAPlansTree: pumi approve appends the person's
// approval of the plan's current tree, and refuses a plan that the log
// does not have, a plan that has no tree, and a refinement plan, which a
// person confirms with pumi confirm.
//
// Verifies: WRN-013
func TestAPersonApprovesAPlansTree(t *testing.T) {
	t.Parallel()
	f := denied(t)
	if _, err := personRun(t, f, "approve", "p1"); err != nil {
		t.Fatal(err)
	}
	e := appendedOne(t, f)
	var a eventsv1alpha1.ApprovalRecorded
	if e.GetType() != events.TypeApprovalRecorded || e.GetProtoData().UnmarshalTo(&a) != nil ||
		a.GetPerson() != "person@example.com" || a.GetTree() != "tree-1" || a.GetAnswer() != eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED ||
		e.GetAttributes()["subject"].GetCeString() != "p1" {
		t.Fatalf("pumi approve appended %v, want the person's approval of tree-1 for p1", e)
	}
	g := &fakeLog{t: t}
	g.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "p1", Track: "t"}, g.next()))
	for _, plan := range []string{"p1", "p9"} {
		if _, err := personRun(t, g, "approve", plan); err == nil || !strings.Contains(err.Error(), plan) {
			t.Errorf("pumi approve %s = %v, want a refusal that names it", plan, err)
		}
	}
	if len(g.appends) != 0 {
		t.Errorf("pumi approve appended %v after refusing", g.appends)
	}
	r := &fakeLog{t: t}
	r.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "refine-e", Track: "e", Handoff: confirmHandoff()}, r.next()))
	r.add(events.New(requested(t, "refine-e", "refine-e/1", "tree-1", ""), r.next()))
	_, err := personRun(t, r, "approve", "refine-e")
	if err == nil || !strings.Contains(err.Error(), "refine-e") || !strings.Contains(err.Error(), "pumi confirm") {
		t.Errorf("pumi approve of a refinement plan = %v, want a refusal that names the plan and pumi confirm", err)
	}
	if len(r.appends) != 0 {
		t.Errorf("pumi approve appended %v for a refinement plan", r.appends)
	}
}

// TestAReviewOfAWarningWithNoPlanTakesTheWarningsSubject: a warning that a
// gate-role runner raised names no plan; pumi warnings says so, and pumi
// review appends its review with the subject of the warning's event.
//
// Verifies: WRN-004
func TestAReviewOfAWarningWithNoPlanTakesTheWarningsSubject(t *testing.T) {
	t.Parallel()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.WarningRaised{Gate: "budgets", Tree: "tree-2", Message: "Too big."},
		events.Attributes{ID: "warning-2", Source: "/runner", Subject: "p1/3", Tenant: "local"}))
	out, err := personRun(t, f, "warnings")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "plan none") {
		t.Errorf("pumi warnings wrote %q, want it to say the warning names no plan", out)
	}
	if _, err := personRun(t, f, "review", "warning-2"); err != nil {
		t.Fatal(err)
	}
	if got := appendedOne(t, f).GetAttributes()["subject"].GetCeString(); got != "p1/3" {
		t.Errorf("pumi review appended its review with the subject %q, want the warning's, p1/3", got)
	}
}
