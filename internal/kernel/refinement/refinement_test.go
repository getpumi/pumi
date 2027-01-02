// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package refinement_test

import (
	"slices"
	"strings"
	"testing"

	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/internal/kernel/refinement"
	"form31.dev/form31/internal/kernel/workflow/workflowtest"
)

// states returns the states of the refinement workflow by name.
func states(t *testing.T) (*workflowv1alpha1.Workflow, map[string]*workflowv1alpha1.State) {
	t.Helper()
	wf, err := refinement.Load()
	if err != nil {
		t.Fatal(err)
	}
	def := wf.Definition()
	out := map[string]*workflowv1alpha1.State{}
	for _, s := range def.GetStates() {
		out[s.GetName()] = s
	}
	return def, out
}

// targets returns the target of each transition of s on action, in order.
func targets(s *workflowv1alpha1.State, action string) []string {
	var out []string
	for _, tr := range s.GetTransitions() {
		if tr.GetAction() == action {
			out = append(out, tr.GetTarget())
		}
	}
	return out
}

// Verifies: HND-004, NCK-006, NCK-008
func TestRefinementWorkflowStartsInTheCheckOfTheNarratives(t *testing.T) {
	t.Parallel()
	def, byName := states(t)
	if def.GetInitial() != "check" {
		t.Fatalf("initial state = %q, want check", def.GetInitial())
	}
	check := byName["check"]
	inv := check.GetInvoke()
	if check.GetGate() != "refinementCheck" || inv.GetRole() != workflowv1alpha1.Invoke_ROLE_GATE ||
		inv.GetKind() != workflowv1alpha1.Invoke_KIND_HARNESS || inv.GetModelRole() != "refinement-checker" ||
		inv.GetTask() != "check-epic" || inv.GetOutputMessage() != "form31.workflow.v1alpha1.RefinementCheckOutput" || !inv.GetHandoff() {
		t.Errorf("the check is %v, want a harness in the gate role on the model role refinement-checker, with the task check-epic, the output message RefinementCheckOutput and the handoff document", check)
	}
	// A pass goes to refining, a send-back that holds to sent-back, and any
	// other verdict to a person, with no retry (requirement NCK-008).
	if got := targets(check, "refinementCheck"); !slices.Equal(got, []string{"refining"}) {
		t.Errorf("the refinementCheck gate goes to %q, want refining", got)
	}
	if got := targets(check, "sendBack"); !slices.Equal(got, []string{"sent-back"}) {
		t.Errorf("sendBack goes to %q, want sent-back", got)
	}
	var onResult []string
	for _, tr := range check.GetTransitions() {
		if tr.GetTrigger().GetResult() != nil {
			onResult = append(onResult, tr.GetAction()+" to "+tr.GetTarget())
		}
	}
	if want := []string{"refinementCheck to refining", "sendBack to sent-back", "escalate to check-escalated"}; !slices.Equal(onResult, want) {
		t.Errorf("the check's transitions on its result are %q, want %q, with no retry", onResult, want)
	}
}

// Verifies: ASK-005
func TestTheCheckAndTheRefiningAskForAGrantAndWaitForAPerson(t *testing.T) {
	t.Parallel()
	wf, err := refinement.Load()
	if err != nil {
		t.Fatal(err)
	}
	for state, escalated := range map[string]string{"check": "check-escalated", "refining": "confirming-escalated"} {
		workflowtest.CheckAsking(t, wf, state, escalated)
	}
}

// Verifies: HND-004, NCK-008
func TestRefinementWorkflowEndsInRefinedOrSentBackAndMergesNeither(t *testing.T) {
	t.Parallel()
	def, _ := states(t)
	finals := map[string]bool{}
	for _, s := range def.GetStates() {
		if s.GetName() == "door" {
			t.Errorf("the workflow has a door state")
		}
		if f := s.GetFinal(); f != nil {
			if f.GetMerged() {
				t.Errorf("final state %q merges", s.GetName())
			}
			finals[s.GetName()] = true
		}
	}
	if len(finals) != 2 || !finals["refined"] || !finals["sent-back"] {
		t.Fatalf("final states = %v, want refined and sent-back", finals)
	}
}

// onTrigger returns the action and target of each transition of s whose
// trigger is is, in order.
func onTrigger(s *workflowv1alpha1.State, is func(*workflowv1alpha1.Trigger) bool) []string {
	var out []string
	for _, tr := range s.GetTransitions() {
		if is(tr.GetTrigger()) {
			out = append(out, tr.GetAction()+" to "+tr.GetTarget())
		}
	}
	return out
}

// Verifies: HND-004, PLN-001, HND-006
func TestRefiningWritesTheChangesOnThePlannerModelRole(t *testing.T) {
	t.Parallel()
	_, byName := states(t)
	// Only the check and refining invoke.
	for name, s := range byName {
		if _, ok := s.GetEntry().(*workflowv1alpha1.State_Invoke); ok && name != "check" && name != "refining" {
			t.Errorf("state %q invokes, want only check and refining to", name)
		}
	}
	refining := byName["refining"]
	inv := refining.GetInvoke()
	if inv.GetRole() != workflowv1alpha1.Invoke_ROLE_AGENT || inv.GetKind() != workflowv1alpha1.Invoke_KIND_HARNESS ||
		inv.GetModelRole() != "planner" || inv.GetTask() != "write-changes" ||
		inv.GetOutputMessage() != "form31.workflow.v1alpha1.RefiningOutput" || !inv.GetHandoff() {
		t.Errorf("refining is %v, want a harness in the agent role on the model role planner, with the task write-changes, the output message RefiningOutput and the handoff document", refining)
	}
	for _, tt := range []struct {
		name string
		is   func(*workflowv1alpha1.Trigger) bool
		want []string
	}{
		{"its result", func(tr *workflowv1alpha1.Trigger) bool { return tr.GetResult() != nil },
			[]string{"advance to confirming", "escalate to confirming-escalated"}},
		{"in doubt", func(tr *workflowv1alpha1.Trigger) bool { return tr.GetInDoubt() != nil },
			[]string{"retry to refining", "escalate to confirming-escalated"}},
		{"a failure", func(tr *workflowv1alpha1.Trigger) bool { return tr.GetFailed() != nil },
			[]string{"retry to refining", "escalate to confirming-escalated"}},
		{"a cap", func(tr *workflowv1alpha1.Trigger) bool { return tr.GetCapReached() != nil },
			[]string{"escalate to confirming-escalated"}},
	} {
		if got := onTrigger(refining, tt.is); !slices.Equal(got, tt.want) {
			t.Errorf("refining's transitions on %s are %q, want %q", tt.name, got, tt.want)
		}
	}
	// An answer to the writing's escalation runs the writing again.
	escalated := byName["confirming-escalated"]
	if escalated.GetWait() == nil {
		t.Fatal("confirming-escalated does not wait")
	}
	if got := targets(escalated, "resume"); !slices.Equal(got, []string{"refining"}) {
		t.Errorf("an answer in confirming-escalated goes to %q, want refining", got)
	}
}

// Verifies: HND-004, PLN-002, PLN-005
func TestConfirmingWaitsForAPersonsConfirmation(t *testing.T) {
	t.Parallel()
	_, byName := states(t)
	confirming := byName["confirming"]
	if confirming.GetWait() == nil || confirming.GetGate() != "confirmation" {
		t.Fatalf("confirming is %v, want a waiting state of the confirmation gate", confirming)
	}
	approval := func(tr *workflowv1alpha1.Trigger) bool { return tr.GetEvent() == "dev.form31.approval.recorded" }
	if got, want := onTrigger(confirming, approval), []string{"confirmation to refined", "escalate to confirming"}; !slices.Equal(got, want) {
		t.Errorf("confirming's transitions on an approval are %q, want %q", got, want)
	}
	// Nothing else moves the plan out of confirming but a cancel.
	for _, tr := range confirming.GetTransitions() {
		if !approval(tr.GetTrigger()) {
			t.Errorf("confirming moves on %v, want only an approval", tr.GetTrigger())
		}
	}
	// A cancel moves a plan from any state that is not final to sent-back.
	if got := targets(byName["active"], "cancel"); !slices.Equal(got, []string{"sent-back"}) {
		t.Errorf("a cancel goes to %q, want sent-back", got)
	}
	for _, name := range []string{"check", "check-escalated", "refining", "confirming-escalated", "confirming"} {
		if byName[name].GetParent() != "active" {
			t.Errorf("state %q is not in active, so a cancel does not reach it", name)
		}
	}
}

// Verifies: NCK-008, WRN-013
func TestAPersonAnswersOrOverridesAnEscalatedCheck(t *testing.T) {
	t.Parallel()
	_, byName := states(t)
	escalated := byName["check-escalated"]
	approval := func(tr *workflowv1alpha1.Trigger) bool { return tr.GetEvent() == "dev.form31.approval.recorded" }
	if escalated.GetWait() == nil {
		t.Fatal("check-escalated does not wait")
	}
	// An answer runs the check again as a new invocation, and an override
	// goes on to refining, decided again by the refinementCheck gate.
	if got := targets(escalated, "resume"); !slices.Equal(got, []string{"check"}) {
		t.Errorf("an answer goes to %q, want check", got)
	}
	// A person's approval of the tree decides the gate again, as an
	// override does (warn-instead-of-stop WRN-013).
	if got := targets(escalated, "refinementCheck"); !slices.Equal(got, []string{"refining", "refining"}) {
		t.Errorf("an override and an approval go to %q, want refining for each", got)
	}
	for _, tr := range escalated.GetTransitions() {
		if tr.GetAction() == "refinementCheck" && !approval(tr.GetTrigger()) && tr.GetTrigger().GetEvent() != "dev.form31.override.recorded" {
			t.Errorf("the refinementCheck gate is decided again on %v, want an override or an approval", tr.GetTrigger())
		}
	}
}

// Verifies: NCK-006
func TestRefinementWorkflowNamesTheModelRoleOfItsCheck(t *testing.T) {
	t.Parallel()
	wf, err := refinement.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := wf.ModelRoles(); !slices.Equal(got, []string{"planner", "refinement-checker"}) {
		t.Errorf("ModelRoles() = %q, want planner and refinement-checker", got)
	}
	if got := wf.Checks(); len(got) != 0 {
		t.Errorf("Checks() = %q, want none: the check is an agent run", got)
	}
	task, ok := wf.Task("check-epic")
	if !ok {
		t.Fatal("the workflow has no text for the task check-epic")
	}
	for _, want := range []string{"Intended difference:", "KIND_CONTRADICTION", "KIND_GAP", "KIND_OUTSIDE_GOAL", "VERDICT_SEND_BACK", "notes"} {
		if !strings.Contains(task, want) {
			t.Errorf("the task text does not mention %q", want)
		}
	}
	if strings.Contains(task, "SPDX") {
		t.Errorf("the task text holds the SPDX header, which is not part of the task")
	}
}

// Verifies: PLN-014
func TestTheTaskOfTheWritingAsksForWhyAndWhatChanges(t *testing.T) {
	t.Parallel()
	wf, err := refinement.Load()
	if err != nil {
		t.Fatal(err)
	}
	task, ok := wf.Task("write-changes")
	if !ok {
		t.Fatal("the workflow has no text for the task write-changes")
	}
	// Only the sentence that asks for the two sections counts: the rest of
	// the task names the rough definition of done and the intended
	// difference too.
	start := strings.Index(task, "two more sections")
	if start < 0 {
		t.Fatal("the task text does not ask for two more sections")
	}
	ask := task[start:]
	if end := strings.IndexByte(ask, '\n'); end >= 0 {
		ask = ask[:end]
	}
	for _, want := range []string{"`## Why`", "one paragraph", "`## What Changes`", "rough definition of done"} {
		if !strings.Contains(ask, want) {
			t.Errorf("the ask for the two sections, %q, does not mention %q", ask, want)
		}
	}
	if i := strings.Index(task[:start], "`Intended difference:` paragraph"); i < 0 {
		t.Errorf("the task text names the intended difference only after the ask for the two sections; want the sections after it")
	}
}

// Verifies: PLN-001, PLN-008, PLN-002
func TestTheTaskOfTheWritingNamesThePartsOfAChange(t *testing.T) {
	t.Parallel()
	wf, err := refinement.Load()
	if err != nil {
		t.Fatal(err)
	}
	task, ok := wf.Task("write-changes")
	if !ok {
		t.Fatal("the workflow has no text for the task write-changes")
	}
	for _, want := range []string{
		"openspec/changes/<plan>/", "proposal.md", "design.md", "## Narrative", "word for word", "agreement line",
		"Intended difference:", "background", "rough definition of done", "depends_on", "reason",
	} {
		if !strings.Contains(task, want) {
			t.Errorf("the task text does not mention %q", want)
		}
	}
	if strings.Contains(task, "SPDX") {
		t.Errorf("the task text holds the SPDX header, which is not part of the task")
	}
}
