// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"testing"

	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
)

// TestTheDocumentOfTheMergeNamesTheHeadCommitAndTheTrunk: the document of the
// first workflow's merging state is an external action whose forge action is
// the merge of the plan's head commit of the input tree into the trunk, and a
// state that is no external action has none.
//
// Verifies: FRG-003
func TestTheDocumentOfTheMergeNamesTheHeadCommitAndTheTrunk(t *testing.T) {
	k, r := headCommitKernel(t, &headCommitWriter{}, "Ann <ann@example.com>", "c0")
	k.cfg.TrunkBranch = "main"
	doc := documentOfState(t, k, r, "merging")
	if doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_EXTERNAL_ACTION {
		t.Fatalf("merging requests a %v, want an external action", doc.GetComponent().GetKind())
	}
	action := doc.GetForgeAction()
	if action.GetKind() != harnessv1alpha1.ForgeAction_KIND_MERGE || action.GetTrunk() != "main" {
		t.Errorf("the forge action is %v, want the merge into main", action)
	}
	if head := action.GetHeadCommit(); head.GetName() != "head-"+inputTree || head.GetText() == "" {
		t.Errorf("the forge action has the head commit %v, want the plan's head commit of %s", head, inputTree)
	}
	if got := documentOfState(t, k, r, "implementing").GetForgeAction(); got != nil {
		t.Errorf("implementing has the forge action %v, want none", got)
	}
}
