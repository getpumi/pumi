// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package shared_test

import (
	"testing"

	"getpumi.dev/pumi/api/events"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	"getpumi.dev/pumi/internal/shared"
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

// TestRejectionsCountUnlessAReadReportsThemLate: a person's rejection counts,
// also while an approval of its tree stands, and takes the person's approval
// back; a
// rejection that a read of the reviews reports counts unless the read's cancel
// was requested before it or a person's approval of its tree stands (decisions
// 0572 and 0684). An approval is no rejection.
func TestRejectionsCountUnlessAReadReportsThemLate(t *testing.T) {
	t.Parallel()
	approve := func(person, tree string) *eventsv1alpha1.ApprovalRecorded {
		return &eventsv1alpha1.ApprovalRecorded{Person: person, Tree: tree, Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED}
	}
	reject := func(person, tree, read string) *eventsv1alpha1.ApprovalRecorded {
		return &eventsv1alpha1.ApprovalRecorded{Person: person, Tree: tree, Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED, Invocation: read}
	}
	var r shared.Rejections
	steps := []struct {
		name   string
		cancel string
		answer *eventsv1alpha1.ApprovalRecorded
		want   bool
	}{
		{name: "a person's rejection", answer: reject("ann", "t1", ""), want: true},
		{name: "a read's rejection", answer: reject("rev", "t1", "read-1"), want: true},
		{name: "an approval", answer: approve("ann", "t2")},
		{name: "a read's rejection while an approval of its tree stands", answer: reject("rev", "t2", "read-2")},
		{name: "a read's rejection of another tree", answer: reject("rev", "t3", "read-2"), want: true},
		{name: "a person's rejection while an approval of its tree stands", answer: reject("ann", "t2", ""), want: true},
		{name: "the approval taken back by the person's rejection", answer: reject("rev", "t2", "read-3"), want: true},
		{name: "a read's rejection after its cancel", cancel: "read-4", answer: reject("rev", "t4", "read-4")},
		{name: "a read's rejection after another read's cancel", answer: reject("rev", "t4", "read-5"), want: true},
	}
	for _, s := range steps {
		if s.cancel != "" {
			r.Cancel(s.cancel)
		}
		if got := r.Counts(s.answer); got != s.want {
			t.Errorf("%s: counts %v, want %v", s.name, got, s.want)
		}
	}
}
