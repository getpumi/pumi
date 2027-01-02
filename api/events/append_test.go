// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package events

import (
	"slices"
	"testing"
)

// allAppenders are the appenders of decision 0156.
var allAppenders = []Appender{
	AppenderKernel,
	AppenderPerson,
	AppenderControlPlane,
	AppenderRunnerClaim,
	AppenderRunnerReportAgentRole,
	AppenderRunnerReportGateRole,
	AppenderRunnerReportExternalAction,
}

// everyReport is a runner's Report for an invocation of any kind and role.
var everyReport = []Appender{
	AppenderRunnerReportAgentRole,
	AppenderRunnerReportGateRole,
	AppenderRunnerReportExternalAction,
}

// decision0156 is the table of decision 0156, written out apart from
// append.go.
var decision0156 = map[string][]Appender{
	TypePlanAdded:           {AppenderPerson},
	TypeTransitionFired:     {AppenderKernel},
	TypeInvocationRequested: {AppenderKernel},
	TypeEscalationRaised:    {AppenderKernel},
	// The kernel cancels when a budget or policy stops a run. A person approves
	// or rejects, and the runner's report of a read of the reviews rejects
	// (requirement RVW-003).
	TypeCancelRequested:    {AppenderKernel, AppenderPerson},
	TypeApprovalRecorded:   {AppenderPerson, AppenderRunnerReportExternalAction},
	TypeOverrideRecorded:   {AppenderPerson},
	TypeEscalationResolved: {AppenderPerson},
	TypeWarningReviewed:    {AppenderPerson},
	TypeInvocationStarted:  {AppenderRunnerClaim},
	TypeInvocationResult:   everyReport,
	// The kernel resolves an external action in doubt that happened
	// (decision 0202).
	TypeInvocationFinished: append([]Appender{AppenderKernel}, everyReport...),
	TypeVerdictRecorded:    {AppenderRunnerReportGateRole},
	// The control plane appends a warned gate's warning with its decision
	// (decision 0352).
	TypeWarningRaised: {AppenderRunnerReportGateRole, AppenderControlPlane},
	// The kernel records a merge in doubt that the forge adapter says
	// happened (approved-merge AMG-009).
	TypeMergePerformed: {AppenderKernel, AppenderRunnerReportExternalAction},
	// A person brings in the result of an outside check with f31 ingest
	// until the forge adapter does (merge gates MRG-006).
	TypeCheckIngested: {AppenderRunnerReportExternalAction, AppenderPerson},
	// The kernel's trunk check records a commit without an attestation
	// (trunk-check TRK-007).
	//
	// Verifies: TRK-007
	TypeTrunkUnattested: {AppenderKernel, AppenderRunnerReportExternalAction},
	TypeDecisionMade:    {AppenderControlPlane},
	TypeLeaseGranted:    {AppenderControlPlane},
	TypeLeaseReleased:   {AppenderControlPlane},
	TypeLeaseExpired:    {AppenderControlPlane},
	// The runner switches a model role to its fallback in the Report of
	// the agent run that a limit stopped, and a person switches it back
	// (decision 0246).
	TypeModelRoleSwitched: {AppenderRunnerReportAgentRole, AppenderPerson},
	// The kernel asks for the commands beyond the ceiling, and a person
	// answers (decisions 0356 and 0361).
	TypeGrantRequested: {AppenderKernel},
	TypeGrantAllowed:   {AppenderPerson},
	TypeGrantRefused:   {AppenderPerson},
	// Only the kernel records an arbitration's ruling (requirement ARB-016).
	TypeArbitrationRuled: {AppenderKernel},
	// Only the kernel records an exception request (requirement EXC-014).
	TypeExceptionRequested: {AppenderKernel},
	// Only a person reverses a ruling (requirement RVS-003).
	TypeRulingReversed: {AppenderPerson},
	// Only the control plane records a running invocation's usage, from a
	// heartbeat (requirement SPD-002).
	TypeUsageRecorded: {AppenderControlPlane},
}

func TestAppendTableListsEveryTypeAndNoOther(t *testing.T) {
	t.Parallel()
	for _, typ := range Types() {
		if len(appendTable[typ]) == 0 {
			t.Errorf("the append table has no appender for %s", typ)
		}
	}
	for typ := range appendTable {
		if _, err := Data(typ); err != nil {
			t.Errorf("the append table names %q, which is not an event type: %v", typ, err)
		}
	}
}

func TestAppendTableNamesOnlyKnownAppenders(t *testing.T) {
	t.Parallel()
	for typ, appenders := range appendTable {
		for _, a := range appenders {
			if !slices.Contains(allAppenders, a) {
				t.Errorf("the append table names %q for %s, which is not an appender of decision 0156", a, typ)
			}
		}
		if sorted := slices.Compact(slices.Sorted(slices.Values(appenders))); len(sorted) != len(appenders) {
			t.Errorf("the append table names an appender more than once for %s: %q", typ, appenders)
		}
	}
}

func TestAppendTableIsDecision0156(t *testing.T) {
	t.Parallel()
	if len(decision0156) != len(Types()) {
		t.Fatalf("the test's table has %d types, want %d", len(decision0156), len(Types()))
	}
	for typ, want := range decision0156 {
		want = slices.Sorted(slices.Values(want))
		if got := Appenders(typ); !slices.Equal(got, want) {
			t.Errorf("Appenders(%s) = %q, want %q", typ, got, want)
		}
	}
}

func TestMayAppend(t *testing.T) {
	t.Parallel()
	for _, typ := range Types() {
		for _, a := range allAppenders {
			want := slices.Contains(decision0156[typ], a)
			if got := MayAppend(typ, a); got != want {
				t.Errorf("MayAppend(%s, %q) = %v, want %v", typ, a, got, want)
			}
		}
	}
	if MayAppend("dev.form31.no.such.type", AppenderKernel) {
		t.Error("MayAppend allows a type that does not exist")
	}
}

// TestAReadOfTheReviewsReportsRejections: an external action's report may
// append approval.recorded, and no other runner's report may.
//
// Verifies: RVW-005
func TestAReadOfTheReviewsReportsRejections(t *testing.T) {
	t.Parallel()
	if !MayAppend(TypeApprovalRecorded, AppenderRunnerReportExternalAction) {
		t.Error("an external action's Report may not append approval.recorded")
	}
}

// TestAnAgentRoleReportWritesOnlyItsResult:an agent-role Report writes
// its result and its end, and, when the provider's limit switched the
// model role to its fallback, the switch (decisions 0156 and 0246).
func TestAnAgentRoleReportWritesOnlyItsResult(t *testing.T) {
	t.Parallel()
	got := []string{}
	for _, typ := range Types() {
		if MayAppend(typ, AppenderRunnerReportAgentRole) {
			got = append(got, typ)
		}
	}
	want := []string{TypeInvocationFinished, TypeInvocationResult, TypeModelRoleSwitched}
	if !slices.Equal(got, want) {
		t.Errorf("an agent-role Report may append %q, want only %q", got, want)
	}
}

func TestAppendersReturnsACopy(t *testing.T) {
	t.Parallel()
	got := Appenders(TypeCancelRequested)
	if len(got) == 0 {
		t.Fatal("Appenders(cancel.requested) is empty")
	}
	got[0] = "changed"
	if slices.Contains(Appenders(TypeCancelRequested), "changed") {
		t.Error("changing the result of Appenders changed the table")
	}
}
