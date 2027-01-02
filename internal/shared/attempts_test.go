// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared_test

import (
	"testing"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	"form31.dev/form31/internal/shared"
)

// TestAttemptsCountsEntriesAndLeavesOutStopsToAsk: an entry counts, while a
// stop to ask, the wait state entered again, the rerun after a person's answer
// to a grant request and the return by resume after an arbitration use no
// attempt (decisions 0357, 0369 and 0437).
func TestAttemptsCountsEntriesAndLeavesOutStopsToAsk(t *testing.T) {
	t.Parallel()
	steps := []struct {
		from, to, trigger, action string
		want                      bool
	}{
		{"planning", "plan-review", "result", "", true},
		{"plan-review", "plan-review-asking", shared.Asked, "", false},
		{"plan-review-asking", "plan-review-asking", events.TypeGrantAllowed, "", false},
		{"plan-review-asking", "plan-review", events.TypeGrantAllowed, "", false},
		{"plan-review", "arbitrating", shared.Asked, "arbitrate", false},
		{"arbitrating", "plan-review", "decided", "resume", false},
		{"planning", "plan-review", "result", "", true},
		// A stop to ask left on anything but a person's answer counts as usual.
		{"plan-review", "plan-review-asking", shared.Asked, "", false},
		{"plan-review-asking", "plan-review", "escalation.resolved", "", true},
	}
	var a shared.Attempts
	for i, s := range steps {
		got := a.Counts(&eventsv1alpha1.TransitionFired{FromState: s.from, ToState: s.to, Trigger: s.trigger, Action: s.action})
		if got != s.want {
			t.Errorf("step %d (%s to %s on %s): counts %v, want %v", i, s.from, s.to, s.trigger, got, s.want)
		}
	}
}

// TestALostRunUsesNoAttempt: the transition that runs an agent run again that a
// stop of Form 31 cut off uses no attempt, and one that is not marked does
// (decision 0761).
//
// Verifies: SVC-008
func TestALostRunUsesNoAttempt(t *testing.T) {
	t.Parallel()
	var a shared.Attempts
	for lost, want := range map[bool]bool{true: false, false: true} {
		got := a.Counts(&eventsv1alpha1.TransitionFired{
			FromState: "implementing", ToState: "implementing", Trigger: "in-doubt", LostRun: lost,
		})
		if got != want {
			t.Errorf("a run again with lost_run %v counts %v, want %v", lost, got, want)
		}
	}
}

// TestAttemptsDuringArbitrationCountTheRunsRetries: while a request is in
// arbitration, a transition that is not the return by resume to the state
// that asked counts as any run's retry does, and only the first resume back is
// free (requirement EXC-013).
func TestAttemptsDuringArbitrationCountTheRunsRetries(t *testing.T) {
	t.Parallel()
	var a shared.Attempts
	a.Counts(&eventsv1alpha1.TransitionFired{FromState: "implementing", ToState: "arbitrating", Trigger: shared.Asked, Action: "arbitrate"})
	if !a.Counts(&eventsv1alpha1.TransitionFired{FromState: "arbitrating", ToState: "arbitrating", Trigger: "failed"}) {
		t.Error("a retry during arbitration counts no attempt, want one")
	}
	if a.Counts(&eventsv1alpha1.TransitionFired{FromState: "arbitrating", ToState: "implementing", Trigger: "decided", Action: "resume"}) {
		t.Error("the return by resume to the state that asked counts an attempt, want none")
	}
	if !a.Counts(&eventsv1alpha1.TransitionFired{FromState: "arbitrating", ToState: "implementing", Trigger: "decided", Action: "resume"}) {
		t.Error("a second resume after the return counts no attempt, want one")
	}
}
