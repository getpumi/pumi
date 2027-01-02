// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package workflowtest holds the checks of a loaded workflow that the tests
// of the built-in workflows and of Form 31's own workflows share.
package workflowtest

import (
	"slices"
	"testing"

	"form31.dev/form31/api/events"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/internal/kernel/workflow"
)

// CheckAsking checks that the agent state name of wf tries requestGrant into
// its wait state name-asking first on asked and otherwise escalates to
// escalated, and that name-asking waits inside active, goes back to name by
// resume on a grant.allowed and on a grant.refused and otherwise stays, and
// has no transition on escalation.resolved (decisions 0357, 0367 and 0368).
// The moves in first, each as its target and action joined by a colon, are
// the transitions that the state tries on asked before requestGrant, such as
// the arbitration of a request (requirement ASK-005, decision 0434).
func CheckAsking(t testing.TB, wf *workflow.Workflow, name, escalated string, first ...string) {
	t.Helper()
	asking := name + "-asking"
	if got, want := Moves(wf, name, workflow.Asked), append(slices.Clone(first), asking+":requestGrant", escalated+":escalate"); !slices.Equal(got, want) {
		t.Errorf("%s on asked moves %q, want %q", name, got, want)
	}
	i := slices.IndexFunc(wf.Definition().GetStates(), func(s *workflowv1alpha1.State) bool { return s.GetName() == asking })
	if i < 0 {
		t.Errorf("the workflow has no state %q", asking)
		return
	}
	wait := wf.Definition().GetStates()[i]
	if wait.GetWait() == nil || wait.GetParent() != "active" {
		t.Errorf("%s does not wait inside active", asking)
	}
	for _, answer := range []string{events.TypeGrantAllowed, events.TypeGrantRefused} {
		if got, want := Moves(wf, asking, workflow.Event(answer)), []string{name + ":resume", asking + ":escalate"}; !slices.Equal(got, want) {
			t.Errorf("%s on %s moves %q, want %q", asking, answer, got, want)
		}
	}
	if got := Moves(wf, asking, workflow.Event(events.TypeEscalationResolved)); len(got) > 0 {
		t.Errorf("%s moves %q on %s, which only a cancel may replace (decision 0367)", asking, got, events.TypeEscalationResolved)
	}
}

// Moves returns the transitions that state itself declares on trigger, in
// file order, each as its target and action joined by a colon.
func Moves(wf *workflow.Workflow, state string, trigger workflow.Trigger) []string {
	var out []string
	for _, tr := range wf.Transitions() {
		if tr.State == state && tr.Trigger == trigger {
			out = append(out, tr.Target+":"+tr.Action)
		}
	}
	return out
}
