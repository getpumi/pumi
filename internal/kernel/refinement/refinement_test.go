// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package refinement_test

import (
	"testing"

	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/kernel/refinement"
)

// Verifies: HND-004
func TestRefinementWorkflowHoldsTheWaitAndTheTwoFinalStates(t *testing.T) {
	wf, err := refinement.Load()
	if err != nil {
		t.Fatal(err)
	}
	def := wf.Definition()
	if def.GetInitial() != "refining" {
		t.Fatalf("initial state = %q, want refining", def.GetInitial())
	}
	finals := map[string]bool{}
	for _, s := range def.GetStates() {
		if s.GetName() == "door" {
			t.Errorf("the workflow has a door state")
		}
		if _, ok := s.GetEntry().(*workflowv1alpha1.State_Invoke); ok {
			t.Errorf("state %q invokes, want no state that invokes", s.GetName())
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
