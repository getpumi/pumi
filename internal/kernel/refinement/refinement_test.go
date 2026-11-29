// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package refinement_test

import (
	"slices"
	"strings"
	"testing"

	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/kernel/refinement"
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
	def, byName := states(t)
	if def.GetInitial() != "check" {
		t.Fatalf("initial state = %q, want check", def.GetInitial())
	}
	check := byName["check"]
	inv := check.GetInvoke()
	if check.GetGate() != "refinementCheck" || inv.GetRole() != workflowv1alpha1.Invoke_ROLE_GATE ||
		inv.GetKind() != workflowv1alpha1.Invoke_KIND_HARNESS || inv.GetModelRole() != "refinement-checker" ||
		inv.GetTask() != "check-epic" || inv.GetOutputMessage() != "pumi.workflow.v1alpha1.RefinementCheckOutput" || !inv.GetHandoff() {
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

// Verifies: HND-004, NCK-008
func TestRefinementWorkflowEndsInRefinedOrSentBackAndMergesNeither(t *testing.T) {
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

// Verifies: HND-004
func TestOnlyTheCheckInvokesAndRefiningWaitsForAPerson(t *testing.T) {
	_, byName := states(t)
	// Only the check invokes. The waiting state refining goes to refined on
	// a person's approval.
	for name, s := range byName {
		if _, ok := s.GetEntry().(*workflowv1alpha1.State_Invoke); ok && name != "check" {
			t.Errorf("state %q invokes, want only check to", name)
		}
	}
	if byName["refining"].GetWait() == nil {
		t.Errorf("refining does not wait")
	}
	if got := targets(byName["refining"], "advance"); !slices.Equal(got, []string{"refined"}) {
		t.Errorf("an approval in refining goes to %q, want refined", got)
	}
	// A cancel moves a plan from any state that is not final to sent-back.
	if got := targets(byName["active"], "cancel"); !slices.Equal(got, []string{"sent-back"}) {
		t.Errorf("a cancel goes to %q, want sent-back", got)
	}
}

// Verifies: NCK-008
func TestAPersonAnswersOrOverridesAnEscalatedCheck(t *testing.T) {
	_, byName := states(t)
	escalated := byName["check-escalated"]
	if escalated.GetWait() == nil {
		t.Fatal("check-escalated does not wait")
	}
	// An answer runs the check again as a new invocation, and an override
	// goes on to refining, decided again by the refinementCheck gate.
	if got := targets(escalated, "resume"); !slices.Equal(got, []string{"check"}) {
		t.Errorf("an answer goes to %q, want check", got)
	}
	if got := targets(escalated, "refinementCheck"); !slices.Equal(got, []string{"refining"}) {
		t.Errorf("an override goes to %q, want refining", got)
	}
}

// Verifies: NCK-006
func TestRefinementWorkflowNamesTheModelRoleOfItsCheck(t *testing.T) {
	wf, err := refinement.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := wf.ModelRoles(); !slices.Equal(got, []string{"refinement-checker"}) {
		t.Errorf("ModelRoles() = %q, want refinement-checker alone", got)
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
