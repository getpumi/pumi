// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"os"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/prototext"

	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"

	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
)

// archivedHeading is the heading of the section that tells an agent run what
// Form 31 put in the tree.
const archivedHeading = "## What Form 31 put in the tree"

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
// of the states has no section on what Form 31 put in the tree.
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
	t.Parallel()
	const out = `{"summary":"s"}`
	archiving := func(t *testing.T, step configv1alpha1.Project_ArchiveStep) (*kernel, *planRun) {
		t.Helper()
		return firstWorkflowKernel(t, basicsProject(step), treeFiles{})
	}
	t.Run("the audit after the archive step after implementing", func(t *testing.T) {
		t.Parallel()
		k, r := archiving(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING)
		checkNoArchivedSection(t, k, r, "implementing")
		succeeded(t, k, r, "implementing", out, "tree-impl")
		succeeded(t, k, r, "archiving", "", "tree-archived")
		checkArchivedSection(t, k, r, "conformance-audit")
	})
	t.Run("the audit before the archive step after the audit", func(t *testing.T) {
		t.Parallel()
		k, r := archiving(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE)
		succeeded(t, k, r, "implementing", out, "tree-impl")
		checkNoArchivedSection(t, k, r, "conformance-audit")
		succeeded(t, k, r, "archiving", "", "tree-archived")
		checkArchivedSection(t, k, r, "archived-implementing")
	})
	t.Run("a later tree", func(t *testing.T) {
		t.Parallel()
		k, r := archiving(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING)
		succeeded(t, k, r, "implementing", out, "tree-impl")
		succeeded(t, k, r, "archiving", "", "tree-archived")
		succeeded(t, k, r, "implementing", out, "tree-fix")
		checkNoArchivedSection(t, k, r, "implementing")
	})
	t.Run("no archive step has succeeded yet", func(t *testing.T) {
		t.Parallel()
		k, r := archiving(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING)
		// Before any archive step, no tree, not even an empty name, is the
		// archived tree.
		if _, ok := r.archivedSection(""); ok {
			t.Error("the tree \"\" got the section before any archive step succeeded")
		}
		checkNoArchivedSection(t, k, r, "implementing")
	})
	t.Run("the archive step off", func(t *testing.T) {
		t.Parallel()
		k, r := archiving(t, configv1alpha1.Project_ARCHIVE_STEP_OFF)
		succeeded(t, k, r, "implementing", out, "tree-impl")
		// Even a result that carries a tree from the archive state does not
		// make the project one that archives.
		succeeded(t, k, r, "archiving", "", "tree-archived")
		checkNoArchivedSection(t, k, r, "implementing", "conformance-audit")
	})
	t.Run("after a restart", func(t *testing.T) {
		t.Parallel()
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

// TestForm31sOwnAuditAfterTheArchiveStepIsToldTheChangeIsArchived runs the
// conformance audit of Form 31's own full workflow, with the archive step of
// Form 31's own configuration.
//
// Verifies: SEE-004
func TestForm31sOwnAuditAfterTheArchiveStepIsToldTheChangeIsArchived(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile("../../.form31/form31.txtpb")
	if err != nil {
		t.Fatal(err)
	}
	var cfg configv1alpha1.Config
	if err := prototext.Unmarshal(src, &cfg); err != nil {
		t.Fatal(err)
	}
	wf := ownFullWorkflow(t)
	k, r := workflowKernel(t, wf, Project{ArchiveStep: cfg.GetProject().GetArchiveStep()}, treeFiles{})
	succeeded(t, k, r, "implementing", `{"summary":"s"}`, "tree-impl")
	succeeded(t, k, r, "archiving", "", "tree-archived")
	if task := k.states["conformance-audit"].GetInvoke().GetTask(); task != "audit-conformance" {
		t.Fatalf("the conformance audit of Form 31's own workflow has the task %q, want audit-conformance", task)
	}
	got := taskOfState(t, k, r, "conformance-audit")
	for _, want := range []string{taskText(t, wf, "audit-conformance"), archivedHeading, "openspec/changes/archive/<date>-p1/"} {
		if !strings.Contains(got, want) {
			t.Errorf("the task of Form 31's own conformance audit does not hold %q:\n%s", want, got)
		}
	}
}

// archivedTreeOf returns the archived tree that the document of the next
// invocation of state names.
func archivedTreeOf(t *testing.T, k *kernel, r *planRun, state string) string {
	t.Helper()
	return documentOfState(t, k, r, state).GetArchivedTree()
}

// checkNoArchivedTree checks that the documents of the next invocations of
// the states name no archived tree.
func checkNoArchivedTree(t *testing.T, k *kernel, r *planRun, states ...string) {
	t.Helper()
	for _, state := range states {
		if got := archivedTreeOf(t, k, r, state); got != "" {
			t.Errorf("the document of %s names the archived tree %q, want none", state, got)
		}
	}
}

// TestALaterArchiveStepIsGivenTheArchivedTree: the document of the archive
// step names the tree that the plan's last archive step that succeeded
// left, and no other document names one (decision 0443).
func TestALaterArchiveStepIsGivenTheArchivedTree(t *testing.T) {
	t.Parallel()
	const out = `{"summary":"s"}`
	t.Run("the first archive step", func(t *testing.T) {
		t.Parallel()
		k, r := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING), treeFiles{})
		succeeded(t, k, r, "implementing", out, "tree-impl")
		if got := archivedTreeOf(t, k, r, "archiving"); got != "" {
			t.Errorf("the first archive step is given the archived tree %q, want none", got)
		}
	})
	t.Run("a later round", func(t *testing.T) {
		t.Parallel()
		k, r := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING), treeFiles{})
		succeeded(t, k, r, "implementing", out, "tree-impl")
		succeeded(t, k, r, "archiving", "", "tree-archived")
		succeeded(t, k, r, "implementing", out, "tree-fix")
		if got := archivedTreeOf(t, k, r, "archiving"); got != "tree-archived" {
			t.Errorf("the later archive step is given the archived tree %q, want tree-archived", got)
		}
		checkNoArchivedTree(t, k, r, "implementing", "checking", "conformance-audit")
	})
	t.Run("after a restart", func(t *testing.T) {
		t.Parallel()
		k, r := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING), treeFiles{})
		evs := succeeded(t, k, r, "implementing", out, "tree-impl")
		evs = append(evs, succeeded(t, k, r, "archiving", "", "tree-archived")...)
		evs = append(evs, succeeded(t, k, r, "implementing", out, "tree-fix")...)
		k2, r2 := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING), treeFiles{})
		for _, e := range evs {
			if err := k2.follow(e); err != nil {
				t.Fatal(err)
			}
		}
		if got := archivedTreeOf(t, k2, r2, "archiving"); got != "tree-archived" {
			t.Errorf("after a restart the later archive step is given the archived tree %q, want tree-archived", got)
		}
	})
}

// TestALaterArchiveRoundWithNoTreeMakesItsInputTreeArchived: a later archive round
// that succeeds with no tree of its own found the workspace's openspec/
// folder equal to the tree that the last archive step left, but for the
// ticks of the archived tasks.md (decision 0443), so the tree it
// passed is the archived tree for the checks and the runs after it
// (decision 0444).
func TestALaterArchiveRoundWithNoTreeMakesItsInputTreeArchived(t *testing.T) {
	t.Parallel()
	const out = `{"summary":"s"}`
	rounds := func(t *testing.T) (*kernel, *planRun, []*cloudeventsv1.CloudEvent) {
		t.Helper()
		k, r := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING), treeFiles{})
		evs := succeeded(t, k, r, "implementing", out, "tree-impl")
		evs = append(evs, succeeded(t, k, r, "archiving", "", "tree-archived")...)
		evs = append(evs, succeeded(t, k, r, "implementing", out, "tree-fix")...)
		evs = append(evs, succeeded(t, k, r, "archiving", "", "")...)
		return k, r, evs
	}
	check := func(t *testing.T, k *kernel, r *planRun) {
		t.Helper()
		doc := documentOfState(t, k, r, "checking")
		if got := doc.GetInput().GetProjectChecks().GetArchivedChange(); got != "p1" || doc.GetInput().GetTree() != "tree-fix" {
			t.Errorf("the checks after the later archive round run on %q with the archived change %q, want tree-fix and p1",
				doc.GetInput().GetTree(), got)
		}
		checkArchivedSection(t, k, r, "conformance-audit")
	}
	t.Run("in the run", func(t *testing.T) {
		t.Parallel()
		k, r, _ := rounds(t)
		check(t, k, r)
	})
	t.Run("after a restart", func(t *testing.T) {
		t.Parallel()
		_, _, evs := rounds(t)
		k2, r2 := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING), treeFiles{})
		for _, e := range evs {
			if err := k2.follow(e); err != nil {
				t.Fatal(err)
			}
		}
		check(t, k2, r2)
	})
	t.Run("a first archive step with no tree", func(t *testing.T) {
		t.Parallel()
		k, r := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING), treeFiles{})
		succeeded(t, k, r, "implementing", out, "tree-impl")
		succeeded(t, k, r, "archiving", "", "")
		if got := documentOfState(t, k, r, "checking").GetInput().GetProjectChecks().GetArchivedChange(); got != "" {
			t.Errorf("the checks after a first archive step with no tree name the archived change %q, want none", got)
		}
	})
}
