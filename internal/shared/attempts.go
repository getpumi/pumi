// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package shared

import (
	"getpumi.dev/pumi/api/events"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
)

// Asked is the trigger of the transitions of an agent run that stopped to ask
// a person, into the state that waits for the answer (decision 0369).
const Asked = "asked"

// The actions by which a request of an agent run is followed through its
// arbitration, whatever the workflow names its states (requirement EXC-006): a
// transition on asked by arbitrate starts it, and the first transition back to
// the state that asked by resume ends it (requirement EXC-013).
const (
	arbitrateAction = "arbitrate"
	resumeAction    = "resume"
)

// Attempts holds the rule by which the transitions of one plan, in order, use
// attempts of their gates. The attempts fact of the control plane and pumi
// report both count with it, so that both say the same (decision 0136).
type Attempts struct {
	// asking is the state that the plan's last transition entered on asked, or
	// entered again by a transition from it to itself, until a transition leaves
	// it: one that leaves it on a person's answer is the rerun after the stop to
	// ask, which uses no attempt, while one on anything else, such as the
	// resolved escalation of a request that could not wait, counts as usual
	// (decisions 0357 and 0369).
	asking string
	// asker is the state whose run asked, when the plan went on asked into the
	// arbitration of the request, until a transition brings it back (requirement
	// EXC-013, decision 0437).
	asker string
}

// Counts takes the plan's next transition and reports whether it uses an
// attempt: it does not when it stops to ask, enters the wait state again,
// reruns after a person's answer, returns by resume after an arbitration, or
// reads the check results again while a result is pending (decision 0525).
// The caller decides which gate the attempt is of.
func (a *Attempts) Counts(fired *eventsv1alpha1.TransitionFired) bool {
	switch {
	case fired.GetTrigger() == Asked && fired.GetAction() == arbitrateAction:
		// The request goes to arbitration: the run's own retries count as any
		// run's retry does, and the return to the state that asked is no
		// attempt (requirement EXC-013).
		a.asking, a.asker = "", fired.GetFromState()
	case a.asker != "" && fired.GetToState() == a.asker && fired.GetAction() == resumeAction:
		a.asker = ""
	case fired.GetTrigger() == Asked:
		a.asking = fired.GetToState()
	case a.asking != "" && fired.GetFromState() == a.asking && fired.GetToState() == a.asking:
	case a.asking != "" && fired.GetFromState() == a.asking && answers(fired):
		a.asking = ""
	default:
		a.asking = ""
		return !fired.GetChecksPending()
	}
	return false
}

// answers reports whether the transition fired on a person's answer to a
// grant request, grant.allowed or grant.refused.
func answers(fired *eventsv1alpha1.TransitionFired) bool {
	return fired.GetTrigger() == events.TypeGrantAllowed || fired.GetTrigger() == events.TypeGrantRefused
}

// Rejections follows the answers about the trees of one plan, in order, to
// tell which of its rejections count: a rejection that a read of the reviews
// reports after the read's cancel was requested, or while a person's approval
// of its tree stands, does not (decision 0572). A rejection that counts gives
// the plan's gates fresh attempts (decision 0684), in the attempts fact of the
// control plane and in pumi report alike. The kernel's lateRejection in
// internal/kernel applies the same rule to what a rejection does there.
type Rejections struct {
	// approved holds the answer that stands of each person about each tree, by
	// tree and person.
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

// Counts takes the plan's next approval.recorded, keeps its answer unless it
// is a rejection that does not count, and reports whether it is a rejection
// that counts.
func (r *Rejections) Counts(a *eventsv1alpha1.ApprovalRecorded) bool {
	rejected := a.GetAnswer() == eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED
	if rejected && a.GetInvocation() != "" && (r.cancelled[a.GetInvocation()] || r.stands(a.GetTree())) {
		return false
	}
	if r.approved == nil {
		r.approved = map[string]map[string]bool{}
	}
	if r.approved[a.GetTree()] == nil {
		r.approved[a.GetTree()] = map[string]bool{}
	}
	r.approved[a.GetTree()][a.GetPerson()] = a.GetAnswer() == eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED
	return rejected
}

// stands reports whether a person's approval of the tree stands.
func (r *Rejections) stands(tree string) bool {
	for _, yes := range r.approved[tree] {
		if yes {
			return true
		}
	}
	return false
}
