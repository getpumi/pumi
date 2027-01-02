// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"os/exec"
	"strings"
	"testing"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

// committedTree commits files, by path, in the clone dir, and returns the
// commit's tree.
func committedTree(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	for path, text := range files {
		writeFile(t, dir, path, text)
	}
	git(t, dir, exec.CommandContext(t.Context(), "git", "add", "--all"))
	git(t, dir, exec.CommandContext(t.Context(), "git", "commit", "--quiet", "--allow-empty", "--message=files"))
	return gitOutput(t, dir, exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD^{tree}"))
}

// filesOf returns the files of tree in the clone dir, one to a line, in
// git's order: the diff from the empty tree, after the input line that git
// diff-tree prints back. The tree goes on standard input, so the arguments
// are constant (gosec G204).
func filesOf(t *testing.T, dir, tree string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", "diff-tree", "--stdin", "-r", "--name-only", "--no-renames")
	empty := gitOutput(t, dir, exec.CommandContext(t.Context(), "git", "mktree"))
	cmd.Stdin = strings.NewReader(empty + " " + tree + "\n")
	_, files, _ := strings.Cut(gitOutput(t, dir, cmd), "\n")
	return files
}

// Verifies: PLN-012
func TestReadTreeFileReadsAFileOfATree(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	tree := committedTree(t, dir, map[string]string{"openspec/changes/a/proposal.md": "## Narrative\n\nA.\n"})
	got, ok, err := readTreeFile(t.Context(), plainClone(dir), tree, "openspec/changes/a/proposal.md")
	if err != nil || !ok || string(got) != "## Narrative\n\nA.\n" {
		t.Errorf("readTreeFile = %q, %v, %v, want the file", got, ok, err)
	}
	for _, path := range []string{"openspec/changes/a/design.md", "openspec/changes/a"} {
		if _, ok, err := readTreeFile(t.Context(), plainClone(dir), tree, path); ok || err != nil {
			t.Errorf("readTreeFile of %s = %v, %v, want no file", path, ok, err)
		}
	}
	if _, _, err := readTreeFile(t.Context(), plainClone(dir), "0123456789012345678901234567890123456789", "x"); err == nil {
		t.Error("readTreeFile of a tree the clone does not have = nil, want an error")
	}
}

// Verifies: PLN-003
func TestChangeTreeHoldsOnlyTheChangeFolder(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	tree := committedTree(t, dir, map[string]string{
		"openspec/changes/a/proposal.md":       "P.\n",
		"openspec/changes/a/specs/x/spec.md":   "S.\n",
		"openspec/changes/b/proposal.md":       "Q.\n",
		"openspec/changes/archive/old/file.md": "O.\n",
		"src/main.go":                          "package main\n",
	})
	change, ok, err := changeTree(t.Context(), plainClone(dir), tree, "openspec/changes/a")
	if err != nil || !ok {
		t.Fatalf("changeTree = %v, %v", ok, err)
	}
	if got, want := filesOf(t, dir, change), "openspec/changes/a/proposal.md\nopenspec/changes/a/specs/x/spec.md"; got != want {
		t.Errorf("the change tree holds\n%s\nwant\n%s", got, want)
	}
	if _, ok, err := changeTree(t.Context(), plainClone(dir), tree, "openspec/changes/c"); ok || err != nil {
		t.Errorf("changeTree of a missing folder = %v, %v, want no folder", ok, err)
	}
	if _, ok, err := changeTree(t.Context(), plainClone(dir), tree, "src/main.go"); ok || err != nil {
		t.Errorf("changeTree of a file = %v, %v, want no folder", ok, err)
	}
}

// Verifies: PLN-016
func TestChangeTreeTakesACommitThatNoBranchNames(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	committedTree(t, dir, map[string]string{
		"openspec/changes/a/proposal.md": "P.\n",
		"src/main.go":                    "package main\n",
	})
	commit := gitOutput(t, dir, exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD"))
	git(t, dir, exec.CommandContext(t.Context(), "git", "reset", "--quiet", "--hard", "HEAD~1"))
	change, ok, err := changeTree(t.Context(), plainClone(dir), commit, "openspec/changes/a")
	if err != nil || !ok {
		t.Fatalf("changeTree of the commit %s = %v, %v, want its change folder", commit, ok, err)
	}
	if got, want := filesOf(t, dir, change), "openspec/changes/a/proposal.md"; got != want {
		t.Errorf("the change tree holds\n%s\nwant\n%s", got, want)
	}
	missing := strings.Repeat("0", len(commit)-1) + "1"
	if _, ok, err := changeTree(t.Context(), plainClone(dir), missing, "openspec/changes/a"); ok || err != nil {
		t.Errorf("changeTree of a commit the clone does not have = %v, %v, want no folder", ok, err)
	}
}

// Verifies: PLN-004
func TestAddChangeAddsTheChangeFolderToTheTrunksTree(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	written := committedTree(t, dir, map[string]string{
		"openspec/changes/a/proposal.md": "P.\n",
		"openspec/changes/a/design.md":   "D.\n",
	})
	change, _, err := changeTree(t.Context(), plainClone(dir), written, "openspec/changes/a")
	if err != nil {
		t.Fatal(err)
	}
	git(t, dir, exec.CommandContext(t.Context(), "git", "rm", "--quiet", "-r", "openspec"))
	trunk := committedTree(t, dir, map[string]string{
		"openspec/changes/b/proposal.md": "Q.\n",
		"README.md":                      "R.\n",
	})
	got, err := addChange(t.Context(), plainClone(dir), trunk, change)
	if err != nil {
		t.Fatal(err)
	}
	want := "README.md\nopenspec/changes/a/design.md\nopenspec/changes/a/proposal.md\nopenspec/changes/b/proposal.md"
	if files := filesOf(t, dir, got); files != want {
		t.Errorf("the trunk's tree with the change holds\n%s\nwant\n%s", files, want)
	}
	if text, _, _ := readTreeFile(t.Context(), plainClone(dir), got, "openspec/changes/a/proposal.md"); string(text) != "P.\n" {
		t.Errorf("the change's proposal is %q in the new tree", text)
	}
}

// Verifies: PRS-003
func TestTreeChangesListsEachPathThePersonChangedWithItsObject(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	from := committedTree(t, dir, map[string]string{".form31/form31.txtpb": "a\n", "gone.txt": "g\n", "same.txt": "s\n"})
	git(t, dir, exec.CommandContext(t.Context(), "git", "rm", "--quiet", "gone.txt"))
	to := committedTree(t, dir, map[string]string{".form31/form31.txtpb": "b\n", "new/file.txt": "n\n"})
	commit := gitOutput(t, dir, exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD"))
	tree, changes, err := treeChanges(t.Context(), plainClone(dir), from, commit)
	if err != nil {
		t.Fatalf("treeChanges: %v", err)
	}
	if tree != to {
		t.Errorf("treeChanges gave the tree %s, want the commit's tree %s", tree, to)
	}
	blob := func(path string) string {
		cmd := exec.CommandContext(t.Context(), "git", "cat-file", "--batch-check=%(objectname)")
		cmd.Stdin = strings.NewReader("HEAD:" + path + "\n")
		return gitOutput(t, dir, cmd)
	}
	var got []string
	for _, c := range changes {
		got = append(got, c.GetPath()+" "+c.GetObject())
	}
	want := []string{
		".form31/form31.txtpb " + blob(".form31/form31.txtpb"),
		"gone.txt " + strings.Repeat("0", len(to)),
		"new/file.txt " + blob("new/file.txt"),
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("treeChanges listed\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if _, changes, err := treeChanges(t.Context(), plainClone(dir), to, commit); err != nil || len(changes) != 0 {
		t.Errorf("treeChanges of the same tree = %v, %v, want no changes", changes, err)
	}
	if _, _, err := treeChanges(t.Context(), plainClone(dir), from, "no-such-commit"); err == nil {
		t.Error("treeChanges of a commit the clone does not have = nil, want an error")
	}
}

// Verifies: EXC-011
func TestTheEntriesTree(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	tree := committedTree(t, dir, map[string]string{
		".form31/license-exceptions.json": "{}\n", "keep.txt": "k\n", "internal/x.go": "package x\n",
	})
	entries := []*harnessv1alpha1.ExceptionRequest_Entry{
		{Path: ".form31/license-exceptions.json", Content: "{\"mpl\":true}\n"},
		{Path: ".form31/new/allowlist.json", Content: "[]\n"},
	}
	got, changes, err := entriesTree(t.Context(), plainClone(dir), tree, entries)
	if err != nil {
		t.Fatalf("entriesTree: %v", err)
	}
	// The tree differs from the request's tree only at the entries' paths, each
	// holding the entry's content.
	cmd := exec.CommandContext(t.Context(), "git", "diff-tree", "--stdin", "-r", "--name-only", "--no-renames")
	cmd.Stdin = strings.NewReader(tree + " " + got + "\n")
	_, differing, _ := strings.Cut(gitOutput(t, dir, cmd), "\n")
	if want := ".form31/license-exceptions.json\n.form31/new/allowlist.json"; differing != want {
		t.Errorf("the tree differs from the request's tree at\n%s\nwant\n%s", differing, want)
	}
	for _, e := range entries {
		if text, ok, err := readTreeFile(t.Context(), plainClone(dir), got, e.GetPath()); err != nil || !ok || string(text) != e.GetContent() {
			t.Errorf("%s in the new tree is %q, %v, %v, want %q", e.GetPath(), text, ok, err, e.GetContent())
		}
	}
	if text, _, _ := readTreeFile(t.Context(), plainClone(dir), got, "keep.txt"); string(text) != "k\n" {
		t.Errorf("keep.txt in the new tree is %q, want it unchanged", text)
	}
	// The changes name each path with its object.
	var listed []string
	for _, c := range changes {
		cmd := exec.CommandContext(t.Context(), "git", "cat-file", "--batch-check=%(objectname)")
		cmd.Stdin = strings.NewReader(got + ":" + c.GetPath() + "\n")
		if want := gitOutput(t, dir, cmd); c.GetObject() != want {
			t.Errorf("the change of %s names the object %s, want %s", c.GetPath(), c.GetObject(), want)
		}
		listed = append(listed, c.GetPath())
	}
	if strings.Join(listed, "\n") != ".form31/license-exceptions.json\n.form31/new/allowlist.json" {
		t.Errorf("the changes name %q, want the two entries' paths", listed)
	}
}

// Verifies: EXC-011
func TestTheEntriesTreeOfOddEntries(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	tree := committedTree(t, dir, map[string]string{".form31/license-exceptions.json": "{}\n"})
	entries := []*harnessv1alpha1.ExceptionRequest_Entry{{Path: ".form31/license-exceptions.json", Content: "{\"mpl\":true}\n"}}
	// An entry that is not one file of the workspace is an error.
	for _, bad := range []string{".form31/../go.mod", ".form31/.git/config", "/etc/passwd", ""} {
		if _, _, err := entriesTree(t.Context(), plainClone(dir), tree, []*harnessv1alpha1.ExceptionRequest_Entry{{Path: bad, Content: "x"}}); err == nil {
			t.Errorf("entriesTree of the entry %q = nil, want an error", bad)
		}
	}
	// A later entry for the same path replaces an earlier one, and the path is
	// listed once.
	twice := []*harnessv1alpha1.ExceptionRequest_Entry{{Path: "a.json", Content: "1\n"}, {Path: "a.json", Content: "2\n"}}
	got, changes, err := entriesTree(t.Context(), plainClone(dir), tree, twice)
	if text, _, _ := readTreeFile(t.Context(), plainClone(dir), got, "a.json"); err != nil || string(text) != "2\n" || len(changes) != 1 {
		t.Errorf("entriesTree of two entries for a.json gives %q with %d changes, %v, want the later content and one change", text, len(changes), err)
	}
	// A tree that the clone does not have is an error.
	if _, _, err := entriesTree(t.Context(), plainClone(dir), "0123456789012345678901234567890123456789", entries); err == nil {
		t.Error("entriesTree of a tree the clone does not have = nil, want an error")
	}
}

// Verifies: PRS-003
func TestTreeChangesListsAMovedFileAtBothPaths(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	from := committedTree(t, dir, map[string]string{".form31/old.md": "same\n"})
	git(t, dir, exec.CommandContext(t.Context(), "git", "mv", ".form31/old.md", ".form31/new.md"))
	committedTree(t, dir, nil)
	commit := gitOutput(t, dir, exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD"))
	_, changes, err := treeChanges(t.Context(), plainClone(dir), from, commit)
	if err != nil {
		t.Fatalf("treeChanges: %v", err)
	}
	var paths []string
	for _, c := range changes {
		paths = append(paths, c.GetPath())
	}
	if want := []string{".form31/new.md", ".form31/old.md"}; strings.Join(paths, " ") != strings.Join(want, " ") {
		t.Errorf("treeChanges listed %q for a moved file, want both paths %q", paths, want)
	}
}
