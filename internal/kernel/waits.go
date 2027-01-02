// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"slices"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	"form31.dev/form31/internal/kernel/workflow"
)

// This file holds the kernel's part of the cause of a wait for a person
// (requirements WAI-001 to WAI-003): which transitions start a wait, and why.

// requestGrantAction is the Cedar action of the transitions that wait for a
// person's answer to a request for commands.
const requestGrantAction = "requestGrant"

// The gates whose states wait for a person's approval.
const (
	mergeApprovalGate = "mergeApproval"
	confirmationGate  = "confirmation"
)

// The policies whose denial of a transition names the cause of the wait that
// follows (requirement WAI-002). invariant.caps is defined in
// api/policy/invariants.cedar and core.attempts-left in api/policy/core.cedar,
// which every set holds; gate.approval and gate.approval.retry are defined in
// the public set's gates.cedar (api/policy/public/gates.cedar). A lower set that
// renames gate.approval or gate.approval.retry changes the cause of the waits
// that its gates denied: they become a question, a failed run or attempts used
// up, by the rest of the rule.
const (
	capsPolicy          = "invariant.caps"
	attemptsLeftPolicy  = "core.attempts-left"
	gateApprovalPolicy  = "gate.approval"
	gateApprovalRetryID = "gate.approval.retry"
)

// startsWait reports whether the transition t, which goes into its target, is
// into a wait for a person: its action is escalate or requestGrant, or its
// target's gate is mergeApproval or confirmation (requirement WAI-001).
func (r *planRun) startsWait(t workflow.Transition) bool {
	return t.Action == escalate || r.asksForApproval(t)
}

// asksForApproval reports whether the transition t is into a wait for a
// person's approval by what it is and not by what denied the transitions before
// it: its action is requestGrant, its target's gate is mergeApproval or
// confirmation, or its target waits for the approval of an exception
// (requirements WAI-001 and WAI-002).
func (r *planRun) asksForApproval(t workflow.Transition) bool {
	gate := r.states[t.Target].GetGate()
	return t.Action == requestGrantAction || gate == mergeApprovalGate || gate == confirmationGate || r.waitsForApproval(t.Target)
}

// waitCause returns the cause of the wait that the transition t, fired on
// trigger after the transitions that policies denied, starts, and unspecified
// when t is not into a wait for a person. The cause is the first that holds
// (requirement WAI-002): cap reached, in doubt, approval, attempts used up,
// failed run, and question otherwise.
func (r *planRun) waitCause(trigger string, t workflow.Transition, policies []string) eventsv1alpha1.WaitCause {
	if !r.startsWait(t) {
		return eventsv1alpha1.WaitCause_WAIT_CAUSE_UNSPECIFIED
	}
	switch {
	case trigger == string(workflow.CapReached) || slices.Contains(policies, capsPolicy):
		return eventsv1alpha1.WaitCause_WAIT_CAUSE_CAP
	case trigger == InDoubt:
		return eventsv1alpha1.WaitCause_WAIT_CAUSE_IN_DOUBT
	case r.asksForApproval(t) || slices.Contains(policies, gateApprovalPolicy) || slices.Contains(policies, gateApprovalRetryID):
		return eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL
	case slices.Contains(policies, attemptsLeftPolicy):
		return eventsv1alpha1.WaitCause_WAIT_CAUSE_ATTEMPTS
	case trigger == string(workflow.Failed):
		return eventsv1alpha1.WaitCause_WAIT_CAUSE_FAILED
	}
	return eventsv1alpha1.WaitCause_WAIT_CAUSE_QUESTION
}
