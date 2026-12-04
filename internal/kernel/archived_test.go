// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"os"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/prototext"

	configv1alpha1 "getpumi.dev/pumi/api/gen/pumi/config/v1alpha1"
	"getpumi.dev/pumi/internal/kernel/workflow"
)

// archivedHeading is the heading of the section that tells an agent run what
// Pumi put in the tree.
const archivedHeading = "## What Pumi put in the tree"

// checkArchivedSection checks that the task of the next invocation of state
// holds the section on the archived change of p1.
func checkArchivedSection(t *testing.T, k *kernel, r *planRun, state string) {
	t.Helper()
	got := taskOfState(t, k, r, state)
	for _, want := range []string{archivedHeading, "openspec/changes/archive/<date>-p1/", "YYYY-MM-DD", "openspec/specs/"} {
		if !strings.Contains(got, want) {
			t.Errorf("the task of %s does not hold %q:\n%s", state, want, got)
		}
	}
}

// checkNoArchivedSection checks that the task of the next invocation of each
// of the states has no section on what Pumi put in the tree.
func checkNoArchivedSection(t *testing.T, k *kernel, r *planRun, states ...string) {
	t.Helper()
	for _, state := range states {
		if got := taskOfState(t, k, r, state); strings.Contains(got, archivedHeading) {
			t.Errorf("the task of %s holds %q:\n%s", state, archivedHeading, got)
		}
	}
}

// Verifies: SEE-003
func TestAnAgentRunOnTheArchivedTreeIsToldTheChangeIsArchived(t *testing.T) {
	const out = `{"summary":"s"}`
	archiving := func(t *testing.T, step configv1alpha1.Project_ArchiveStep) (*kernel, *planRun) {
		t.Helper()
		return firstWorkflowKernel(t, basicsProject(step), treeFiles{})
	}
	t.Run("the audit after the archive step after implementing", func(t *testing.T) {
		k, r := archiving(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING)
		checkNoArchivedSection(t, k, r, "implementing")
		succeeded(t, k, r, "implementing", out, "tree-impl")
		succeeded(t, k, r, "archiving", "", "tree-archived")
		checkArchivedSection(t, k, r, "conformance-audit")
	})
	t.Run("the audit before the archive step after the audit", func(t *testing.T) {
		k, r := archiving(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE)
		succeeded(t, k, r, "implementing", out, "tree-impl")
		checkNoArchivedSection(t, k, r, "conformance-audit")
		succeeded(t, k, r, "archiving", "", "tree-archived")
		checkArchivedSection(t, k, r, "archived-implementing")
	})
	t.Run("a later tree", func(t *testing.T) {
		k, r := archiving(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING)
		succeeded(t, k, r, "implementing", out, "tree-impl")
		succeeded(t, k, r, "archiving", "", "tree-archived")
		succeeded(t, k, r, "implementing", out, "tree-fix")
		checkNoArchivedSection(t, k, r, "implementing")
	})
	t.Run("no archive step has succeeded yet", func(t *testing.T) {
		k, r := archiving(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING)
		// Before any archive step, no tree, not even an empty name, is the
		// archived tree.
		if _, ok := r.archivedSection(""); ok {
			t.Error("the tree \"\" got the section before any archive step succeeded")
		}
		checkNoArchivedSection(t, k, r, "implementing")
	})
	t.Run("the archive step off", func(t *testing.T) {
		k, r := archiving(t, configv1alpha1.Project_ARCHIVE_STEP_OFF)
		succeeded(t, k, r, "implementing", out, "tree-impl")
		// Even a result that carries a tree from the archive state does not
		// make the project one that archives.
		succeeded(t, k, r, "archiving", "", "tree-archived")
		checkNoArchivedSection(t, k, r, "implementing", "conformance-audit")
	})
	t.Run("after a restart", func(t *testing.T) {
		k, r := archiving(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING)
		evs := succeeded(t, k, r, "implementing", out, "tree-impl")
		evs = append(evs, succeeded(t, k, r, "archiving", "", "tree-archived")...)
		k2, r2 := archiving(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING)
		for _, e := range evs {
			if err := k2.follow(e); err != nil {
				t.Fatal(err)
			}
		}
		checkArchivedSection(t, k2, r2, "conformance-audit")
	})
}

// TestPumisOwnAuditAfterTheArchiveStepIsToldTheChangeIsArchived runs the
// conformance audit of Pumi's own full workflow, with the archive step of
// Pumi's own configuration.
//
// Verifies: SEE-004
func TestPumisOwnAuditAfterTheArchiveStepIsToldTheChangeIsArchived(t *testing.T) {
	src, err := os.ReadFile("../../.pumi/pumi.txtpb")
	if err != nil {
		t.Fatal(err)
	}
	var cfg configv1alpha1.Config
	if err := prototext.Unmarshal(src, &cfg); err != nil {
		t.Fatal(err)
	}
	wf, err := workflow.Load(os.DirFS("../../.pumi/workflows/full"), "workflow.txtpb")
	if err != nil {
		t.Fatal(err)
	}
	k, r := workflowKernel(t, wf, Project{ArchiveStep: cfg.GetProject().GetArchiveStep()}, treeFiles{})
	succeeded(t, k, r, "implementing", `{"summary":"s"}`, "tree-impl")
	succeeded(t, k, r, "archiving", "", "tree-archived")
	if task := k.states["conformance-audit"].GetInvoke().GetTask(); task != "audit-conformance" {
		t.Fatalf("the conformance audit of Pumi's own workflow has the task %q, want audit-conformance", task)
	}
	got := taskOfState(t, k, r, "conformance-audit")
	for _, want := range []string{taskText(t, wf, "audit-conformance"), archivedHeading, "openspec/changes/archive/<date>-p1/"} {
		if !strings.Contains(got, want) {
			t.Errorf("the task of Pumi's own conformance audit does not hold %q:\n%s", want, got)
		}
	}
}
