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
	f := warned(t)
	out, err := personRun(t, f, "warnings")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"warning-1", "spec", "p1", "tree-1", "The spec check reported the change not valid."} {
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
// tree-1, and the scope gate's denying decision d-scope for it.
func denied(t *testing.T) *fakeLog {
	t.Helper()
	f := &fakeLog{t: t}
	f.add(events.New(&eventsv1alpha1.PlanAdded{Plan: "p1", Track: "t"}, f.next()))
	f.add(events.New(requested(t, "p1", "p1/1", "tree-1", ""), f.next()))
	f.add(events.New(&eventsv1alpha1.DecisionMade{
		Outcome: eventsv1alpha1.DecisionMade_OUTCOME_ALLOW, Action: "scope", Plan: "p1",
	}, events.Attributes{ID: "d-allow", Source: "/control-plane", Subject: "p1", Tenant: "local"}))
	f.add(events.New(&eventsv1alpha1.DecisionMade{
		Outcome: eventsv1alpha1.DecisionMade_OUTCOME_DENY, Action: "scope", Plan: "p1", DeterminingPolicies: []string{"gate.scope"},
	}, events.Attributes{ID: "d-scope", Source: "/control-plane", Subject: "p1", Tenant: "local"}))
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
// is not settable, the confirmation gate, a plan that the log does not
// have and a gate that has not denied the plan, and appends nothing.
//
// Verifies: WRN-010
func TestOverrideRefuses(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"p1", "scope"}, "reason"},
		{[]string{"p1", "scope", " "}, "reason"},
		{[]string{"p1", "retry", "Why."}, "retry"},
		{[]string{"p1", "confirmation", "Why."}, "confirmation"},
		{[]string{"p9", "scope", "Why."}, "p9"},
		{[]string{"p1", "budgets", "Why."}, "budgets"},
	} {
		f := denied(t)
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

// TestAPersonApprovesAPlansTree: pumi approve appends the person's
// approval of the plan's current tree, and refuses a plan that the log
// does not have or that has no tree.
//
// Verifies: WRN-013
func TestAPersonApprovesAPlansTree(t *testing.T) {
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
}
