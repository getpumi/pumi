// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"form31.dev/form31/internal/kernel"
)

// withWritePaths lets the runs of the clone's configuration write under
// src/, and gives the clone's git user the name Person, for the commits of
// f31 branch.
func (c *commandClone) withWritePaths() *commandClone {
	c.t.Helper()
	b, err := os.ReadFile(c.config)
	if err != nil {
		c.t.Fatal(err)
	}
	text := strings.Replace(string(b), "capabilities { network", `capabilities { write_paths: "src/**" network`, 1)
	text = withGrantsWritePath(c.t, text, "src/**")
	if text == string(b) {
		c.t.Fatal("the configuration file has no capabilities to add write paths to")
	}
	writeFile(c.t, filepath.Dir(c.config), filepath.Base(c.config), text)
	git(c.t, c.dir, exec.CommandContext(c.t.Context(), "git", "config", "user.name", "Person"))
	return c
}

// TestTrunkHeadReadsTheCommitAndItsTree: the wiring gives the kernel the
// trunk's commit with its tree (decision 0313), and an error for a trunk
// the clone does not have.
func TestTrunkHeadReadsTheCommitAndItsTree(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	head, err := trunkHead(t.Context(), plainClone(dir), "main")
	if err != nil {
		t.Fatal(err)
	}
	commit := gitOutput(t, dir, exec.CommandContext(t.Context(), "git", "rev-parse", "main"))
	tree := gitOutput(t, dir, exec.CommandContext(t.Context(), "git", "rev-parse", "main^{tree}"))
	if head.Commit != commit || head.Tree != tree {
		t.Errorf("trunkHead = %+v, want the commit %s and the tree %s", head, commit, tree)
	}
	if _, err := trunkHead(t.Context(), plainClone(dir), "trunk"); err == nil || !strings.Contains(err.Error(), "no branch trunk") {
		t.Errorf("trunkHead of a branch the clone does not have = %v, want an error that names it", err)
	}
}

// TestBranchWritesThePlansLastTreeOnABranch: after a plan's run changes
// a file, f31 branch writes the result's tree as a commit whose parent is
// the trunk commit the plan started from, also when the trunk moved since,
// as the plan's head commit, by Form 31, on the new branch of the clone
// (decisions 0289, 0313 and 0314, merge gates MRG-011).
//
// Verifies: MRG-011
func TestBranchWritesThePlansLastTreeOnABranch(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterWritesAFile).withWritePaths()
	base := gitOutput(t, c.dir, exec.CommandContext(t.Context(), "git", "rev-parse", "main"))
	r := c.start()
	c.must("add", "--track", "a", "a1")
	c.waitState(r, "a1", "merged")
	r.stop(t)
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "commit", "--quiet", "--allow-empty", "--message=the trunk moves"))
	out := c.must("branch", "--config", c.config, "a1", "form31/a1")
	if !strings.Contains(out, "form31/a1") || !strings.Contains(out, "a1/1") {
		t.Errorf("f31 branch wrote %q, want a line that names the branch and the invocation", out)
	}
	if got := gitOutput(t, c.dir, exec.CommandContext(t.Context(), "git", "rev-parse", "form31/a1^")); got != base {
		t.Errorf("the branch's parent is %s, want %s, the trunk commit a1 started from", got, base)
	}
	if got := gitOutput(t, c.dir, exec.CommandContext(t.Context(), "git", "show", "form31/a1:"+writtenFilePath)); got+"\n" != writtenFileContent {
		t.Errorf("the branch's %s holds %q, want the adapter's %q", writtenFilePath, got, writtenFileContent)
	}
	if got := gitOutput(t, c.dir, exec.CommandContext(t.Context(), "git", "log", "-1", "--format=%B", "form31/a1")); strings.TrimSpace(got) != "Plan a1\n\nPlan: a1\nTrack: a" {
		t.Errorf("the commit's message is %q, want the plan's title, the plan and its track, with no sign-off for a plan added without one", got)
	}
	if got := gitOutput(t, c.dir, exec.CommandContext(t.Context(), "git", "log", "-1", "--format=%an <%ae> %cn <%ce>", "form31/a1")); got != "Form 31 <form31@form31.invalid> Form 31 <form31@form31.invalid>" {
		t.Errorf("the commit's author and committer are %q, want Form 31 <form31@form31.invalid>", got)
	}
	// The commit is the one that the kernel's wiring writes for the same plan
	// and tree.
	tree := gitOutput(t, c.dir, exec.CommandContext(t.Context(), "git", "rev-parse", "form31/a1^{tree}"))
	// The plan's log holds no planning output, so its title is Plan a1.
	name, _, err := headCommit(t.Context(), plainClone(c.dir), kernel.PlanCommit{Plan: "a1", Track: "a", Parent: base, Tree: tree, Title: "Plan a1"})
	if got := gitOutput(t, c.dir, exec.CommandContext(t.Context(), "git", "rev-parse", "form31/a1")); err != nil || got != name {
		t.Errorf("the branch points at %s, want %s, the head commit that the kernel's wiring writes (%v)", got, name, err)
	}
	if out, err := c.form31("branch", "--config", c.config, "a1", "form31/a1"); err == nil || !strings.Contains(err.Error(), "the branch form31/a1 exists") {
		t.Errorf("f31 branch onto the branch it wrote = %q, %v; want an error that says the branch exists", out, err)
	}
}

// TestBranchRefusesABranchThatExists: f31 branch does not move a branch
// that exists, such as the trunk, and says so.
func TestBranchRefusesABranchThatExists(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterWritesAFile).withWritePaths()
	main := gitOutput(t, c.dir, exec.CommandContext(t.Context(), "git", "rev-parse", "main"))
	r := c.start()
	c.must("add", "--track", "a", "a1")
	c.waitState(r, "a1", "merged")
	if out, err := c.form31("branch", "a1", "main"); err == nil || !strings.Contains(err.Error(), "the branch main exists") {
		t.Errorf("f31 branch a1 main = %q, %v; want an error that says the branch main exists", out, err)
	}
	if got := gitOutput(t, c.dir, exec.CommandContext(t.Context(), "git", "rev-parse", "main")); got != main {
		t.Errorf("main moved to %s, want it at %s", got, main)
	}
}
