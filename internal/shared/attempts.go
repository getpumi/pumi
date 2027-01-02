// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import (
	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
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
// attempts of their gates. The attempts fact of the control plane and form31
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
// reruns after a person's answer, runs again an agent run that a stop of Form 31 cut
// off, returns by resume after an arbitration, or
// reads the check results again while a result is pending (decision 0525).
// The caller decides which gate the attempt is of.
func (a *Attempts) Counts(fired *eventsv1alpha1.TransitionFired) bool {
	switch {
	case fired.GetLostRun():
		// The run was cut off by a stop of Form 31, so running it again is no
		// attempt of the in-doubt attempts or of a gate (requirement SVC-008,
		// decision 0761).
		a.asking = ""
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
