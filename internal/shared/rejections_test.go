// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared_test

import (
	"slices"
	"testing"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	"form31.dev/form31/internal/shared"
)

// TestRejectionsCountUnlessAReadReportsThemLate: the steps run in order on one
// Rejections. A person's rejection counts, also while an approval of its tree
// stands, and takes that person's approval back; a rejection that a read of
// the reviews reports counts unless the read's cancel was requested before it
// or a person's approval of its tree stands, and then it takes no approval
// back, also the approval of the person it names (decisions 0572 and 0684). An
// approval is no rejection and stands until the person's next answer counts.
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
		counts bool
		// approvers are the people whose approval of t2 stands after the step.
		approvers []string
	}{
		{name: "a person's rejection", answer: reject("ann", "t1", ""), counts: true},
		{name: "a read's rejection", answer: reject("rev", "t1", "read-1"), counts: true},
		{name: "an approval", answer: approve("ann", "t2"), approvers: []string{"ann"}},
		{name: "a read's rejection while an approval of its tree stands", answer: reject("rev", "t2", "read-2"), approvers: []string{"ann"}},
		{name: "a read's rejection, naming the approver, while that approval stands", answer: reject("ann", "t2", "read-2"), approvers: []string{"ann"}},
		{name: "a read's rejection of another tree", answer: reject("rev", "t3", "read-2"), counts: true, approvers: []string{"ann"}},
		{name: "a person's rejection while an approval of its tree stands", answer: reject("ann", "t2", ""), counts: true},
		{name: "a read's rejection once the approval is taken back", answer: reject("rev", "t2", "read-3"), counts: true},
		{name: "a read's rejection after its cancel", cancel: "read-4", answer: reject("rev", "t4", "read-4")},
		{name: "a read's rejection after another read's cancel", answer: reject("rev", "t4", "read-5"), counts: true},
	}
	for _, s := range steps {
		if s.cancel != "" {
			r.Cancel(s.cancel)
		}
		late := r.Late(s.answer)
		if again := r.Late(s.answer); again != late {
			t.Errorf("%s: Late answers %v and then %v, want the same: it changes nothing", s.name, late, again)
		}
		if got := r.Follow(s.answer); got != s.counts {
			t.Errorf("%s: Follow reports %v, want %v", s.name, got, s.counts)
		}
		if rejected := s.answer.GetAnswer() == eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED; late != (rejected && !s.counts) {
			t.Errorf("%s: Late reports %v, want %v", s.name, late, rejected && !s.counts)
		}
		if got := r.Approvers("t2"); !slices.Equal(got, s.approvers) {
			t.Errorf("%s: the approvers of t2 are %q, want %q", s.name, got, s.approvers)
		}
	}
}
