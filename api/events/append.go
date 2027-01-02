// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package events

import "slices"

// Appender is a caller that may append events through the control plane,
// and, for a runner, the call it makes and the invocation it holds
// (decision 0156). Runners append only through RunnerService, and adapters
// never append. No request names its own appender: the control plane takes
// it from the caller's identity.
type Appender string

// The appenders of decision 0156.
const (
	// AppenderKernel is the kernel.
	AppenderKernel Appender = "kernel"
	// AppenderPerson is a person.
	AppenderPerson Appender = "person"
	// AppenderControlPlane is the control plane itself, which appends the
	// decisions of Decide and holds the lease timers.
	AppenderControlPlane Appender = "control plane"
	// AppenderRunnerClaim is a runner's Claim.
	AppenderRunnerClaim Appender = "runner Claim"
	// AppenderRunnerReportAgentRole is a runner's Report for an invocation
	// in the agent role.
	AppenderRunnerReportAgentRole Appender = "runner Report of an agent-role invocation"
	// AppenderRunnerReportGateRole is a runner's Report for an invocation in
	// the gate role.
	AppenderRunnerReportGateRole Appender = "runner Report of a gate-role invocation"
	// AppenderRunnerReportExternalAction is a runner's Report for an
	// external-action invocation, such as the forge adapter's merge.
	AppenderRunnerReportExternalAction Appender = "runner Report of an external-action invocation"
)

// appendTable gives, for each event type, the appenders that may append it
// (decision 0156). A test checks that it lists every event type and no
// other. The control plane also decides writeVerdict, approve, override and
// cancel with Cedar before it appends a verdict, an approval, an override or
// a cancel, so the invariants on them hold even if this table were wrong.
var appendTable = map[string][]Appender{
	// A person adds a plan to a track (decision 0198).
	TypePlanAdded:           {AppenderPerson},
	TypeTransitionFired:     {AppenderKernel},
	TypeInvocationRequested: {AppenderKernel},
	TypeEscalationRaised:    {AppenderKernel},
	// The kernel cancels when a budget or a policy stops a run.
	TypeCancelRequested: {AppenderKernel, AppenderPerson},

	// A runner's report of a read of the reviews rejects for each review that
	// requests changes (review-comments RVW-003), and the control plane allows
	// no other answer from it (RVW-005).
	TypeApprovalRecorded:   {AppenderPerson, AppenderRunnerReportExternalAction},
	TypeOverrideRecorded:   {AppenderPerson},
	TypeEscalationResolved: {AppenderPerson},
	TypeWarningReviewed:    {AppenderPerson},

	// Claim also writes the lease, which the control plane appends because
	// it holds the lease timers.
	TypeInvocationStarted: {AppenderRunnerClaim},
	// Every Report writes the result and the end of its invocation; an
	// agent-role invocation writes nothing more but a model role's switch.
	TypeInvocationResult: {
		AppenderRunnerReportAgentRole, AppenderRunnerReportGateRole, AppenderRunnerReportExternalAction,
	},
	// The kernel also finishes an external action in doubt that its adapter
	// says happened, with the outcome resolved on recovery (decision 0202).
	TypeInvocationFinished: {
		AppenderKernel,
		AppenderRunnerReportAgentRole, AppenderRunnerReportGateRole, AppenderRunnerReportExternalAction,
	},
	TypeVerdictRecorded: {AppenderRunnerReportGateRole},
	// The control plane appends a warned gate's warning with the decision
	// that let the work go on (decision 0352).
	TypeWarningRaised: {AppenderRunnerReportGateRole, AppenderControlPlane},
	// The kernel also records a merge in doubt that the forge adapter says
	// happened (approved-merge AMG-009).
	TypeMergePerformed: {AppenderKernel, AppenderRunnerReportExternalAction},
	// A person brings in the result of an outside check with f31 ingest until
	// the forge adapter of epic E11 does (merge gates MRG-006).
	TypeCheckIngested: {AppenderPerson, AppenderRunnerReportExternalAction},
	// The kernel's trunk check records a commit without an attestation
	// (trunk-check TRK-007).
	TypeTrunkUnattested: {AppenderKernel, AppenderRunnerReportExternalAction},
	// The runner switches a model role to its fallback in the Report of
	// the agent run that the provider's limit stopped, and a person
	// switches it back (decisions 0246 and 0266).
	TypeModelRoleSwitched: {AppenderRunnerReportAgentRole, AppenderPerson},

	// The kernel asks a person for the commands of a plan that are beyond
	// the ceiling, and only a person answers (decisions 0356 and 0361).
	TypeGrantRequested: {AppenderKernel},
	TypeGrantAllowed:   {AppenderPerson},
	TypeGrantRefused:   {AppenderPerson},

	// Only the kernel records an arbitration's ruling (requirement ARB-016).
	TypeArbitrationRuled: {AppenderKernel},
	// Only the kernel records an exception request (requirement EXC-014).
	TypeExceptionRequested: {AppenderKernel},
	// Only a person reverses a ruling, and the control plane decides approve
	// for the plan first (requirement RVS-003).
	TypeRulingReversed: {AppenderPerson},

	TypeDecisionMade:  {AppenderControlPlane},
	TypeLeaseGranted:  {AppenderControlPlane},
	TypeLeaseReleased: {AppenderControlPlane},
	TypeLeaseExpired:  {AppenderControlPlane},
	// Only the control plane records a running invocation's usage, from a
	// heartbeat (requirement SPD-002, decision 0685).
	TypeUsageRecorded: {AppenderControlPlane},
}

// Appenders returns the appenders that may append events of typ, sorted.
func Appenders(typ string) []Appender {
	return slices.Sorted(slices.Values(appendTable[typ]))
}

// MayAppend reports whether a may append events of typ.
func MayAppend(typ string, a Appender) bool {
	return slices.Contains(appendTable[typ], a)
}
