// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import (
	"maps"
	"slices"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
)

// Rejections follows the answers about the trees of one plan, in order: which
// person's approval of each tree stands, and which of the plan's rejections
// count. A rejection that a read of the reviews reports after the read's cancel
// was requested, or while a person's approval of its tree stands, does not
// count: it neither takes an approval back nor sends the plan back (decision
// 0572). A rejection that counts also gives the plan's gates fresh attempts
// (decision 0684). The kernel, the projections of approved.by and attempts and
// f31 report all follow the answers with it, so that they say the same.
//
// The kernel also counts a read as cancelled when it gives up on a read whose
// lease ended with no result, which appends no event, so the projections and
// f31 report cannot see it. A read is an external action, which the control
// plane grants only once and whose report it refuses once the lease has ended,
// so such a read reports no rejection that could tell them apart.
type Rejections struct {
	// approved holds the answer that stands of each person about each tree, by
	// tree and person: true when it approved.
	approved map[string]map[string]bool
	// cancelled holds the reads of the reviews whose cancel was requested.
	cancelled map[string]bool
}

// Cancel notes that the cancel of the invocation was requested.
func (r *Rejections) Cancel(invocation string) {
	if r.cancelled == nil {
		r.cancelled = map[string]bool{}
	}
	r.cancelled[invocation] = true
}

// Late reports whether a is a rejection that a read of the reviews reports
// after the read's cancel was requested, or while a person's approval of its
// tree stands, which does not count. It changes nothing.
func (r *Rejections) Late(a *eventsv1alpha1.ApprovalRecorded) bool {
	return a.GetAnswer() == eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED && a.GetInvocation() != "" &&
		(r.cancelled[a.GetInvocation()] || len(r.Approvers(a.GetTree())) > 0)
}

// Follow takes the plan's next approval.recorded: unless it is a late
// rejection, its answer becomes the person's answer that stands about its
// tree. It reports whether a is a rejection that counts.
func (r *Rejections) Follow(a *eventsv1alpha1.ApprovalRecorded) bool {
	if r.Late(a) {
		return false
	}
	if r.approved == nil {
		r.approved = map[string]map[string]bool{}
	}
	if r.approved[a.GetTree()] == nil {
		r.approved[a.GetTree()] = map[string]bool{}
	}
	r.approved[a.GetTree()][a.GetPerson()] = a.GetAnswer() == eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED
	return a.GetAnswer() == eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED
}

// Approvers returns the people whose approval of the tree stands, sorted.
func (r *Rejections) Approvers(tree string) []string {
	var people []string
	for _, person := range slices.Sorted(maps.Keys(r.approved[tree])) {
		if r.approved[tree][person] {
			people = append(people, person)
		}
	}
	return people
}
