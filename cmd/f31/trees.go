// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	"form31.dev/form31/internal/shared"
)

// The git commands of this file take constant arguments and read the names
// of objects on standard input (gosec G204).

// readTreeFile returns the file at path, relative to the root of tree, in the
// clone git, and whether tree has a file there: a blob, not a directory
// or a submodule. A tree that the clone does not have is an error. form31
// confirm reads the written changes with it (requirement PLN-012).
func readTreeFile(ctx context.Context, git clone, tree, path string) ([]byte, bool, error) {
	cmd := git.command(exec.CommandContext(ctx, "git", "cat-file", "--batch"))
	cmd.Stdin = strings.NewReader(tree + "^{tree}\n" + tree + ":" + path + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, false, fmt.Errorf("git cat-file: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	r := bufio.NewReader(bytes.NewReader(out))
	typ, _, err := batchObject(r)
	if err != nil {
		return nil, false, err
	}
	if typ != "tree" {
		return nil, false, fmt.Errorf("the clone has no tree %s", tree)
	}
	typ, content, err := batchObject(r)
	if err != nil || typ != "blob" {
		return nil, false, err
	}
	return content, true, nil
}

// batchObject reads one object of the output of git cat-file --batch from
// r: its type and content, or the type missing.
func batchObject(r *bufio.Reader) (string, []byte, error) {
	header, err := r.ReadString('\n')
	if err != nil {
		return "", nil, fmt.Errorf("git cat-file printed %q: %w", header, err)
	}
	fields := strings.Fields(header)
	if len(fields) != 3 || fields[2] == "missing" || fields[2] == "ambiguous" {
		// "<name> missing" or "<name> ambiguous".
		return "missing", nil, nil
	}
	size, err := strconv.Atoi(fields[2])
	if err != nil {
		return "", nil, fmt.Errorf("git cat-file printed the header %q", header)
	}
	content := make([]byte, size+1)
	if _, err := io.ReadFull(r, content); err != nil {
		return "", nil, fmt.Errorf("git cat-file printed less than %d bytes of %s: %w", size, fields[0], err)
	}
	return fields[1], content[:size], nil
}

// changeTree returns a tree that holds only the folder of tree at folder,
// at the same path, in the clone git, and whether tree has a folder
// there. tree may be a tree or a commit, which git cat-file reads alike;
// one that the clone does not have has no folder. folder must be clean,
// with no empty part: a trailing "/" would write a tree entry with no name.
// f31 confirm adds each plan with the tree of its change folder
// (requirement PLN-003), and f31 add --change with that of a commit
// (requirement PLN-016).
func changeTree(ctx context.Context, git clone, tree, folder string) (string, bool, error) {
	object, err := objectOf(ctx, git, tree+":"+folder, "tree")
	if err != nil || object == "" {
		return "", false, err
	}
	names := strings.Split(folder, "/")
	for i := len(names) - 1; i >= 0; i-- {
		object, err = gitRun(git, "040000 tree "+object+"\t"+names[i]+"\n", exec.CommandContext(ctx, "git", "mktree"))
		if err != nil {
			return "", false, err
		}
	}
	return object, true, nil
}

// addChange returns the tree of tree with the files of change added, in the
// clone git: the base tree of a plan added with a change tree, which is
// the trunk's tree with its change folder (decisions 0320 and 0343). It
// fills an index file of its own with both trees, change last, and writes
// the tree of the index.
func addChange(ctx context.Context, git clone, tree, change string) (string, error) {
	scratch, err := os.MkdirTemp("", "form31-change-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	index := "GIT_INDEX_FILE=" + filepath.Join(scratch, "index")
	for _, t := range []string{tree, change} {
		info, err := treeIndexInfo(ctx, git, t)
		if err != nil {
			return "", err
		}
		cmd := exec.CommandContext(ctx, "git", "update-index", "-z", "--index-info")
		cmd.Env = append(git.environ(), index)
		if _, err := gitRun(git, info, cmd); err != nil {
			return "", err
		}
	}
	cmd := exec.CommandContext(ctx, "git", "write-tree")
	cmd.Env = append(git.environ(), index)
	return gitRun(git, "", cmd)
}

// entriesTree returns the tree of tree with each entry's whole content at its
// path and nothing else changed, in the clone git, and each entry's path with
// its object in that tree: what a person's yes to an exception puts in the plan's
// tree (requirement EXC-011). It stores each content with git hash-object -w
// --stdin, fills an index file of its own with the tree and then the entries,
// and writes the tree of the index. A tree that the clone does not have, and a
// path that is not one in the workspace, are errors.
func entriesTree(ctx context.Context, git clone, tree string, entries []*harnessv1alpha1.ExceptionRequest_Entry) (string, []*harnessv1alpha1.PersonChange, error) {
	if err := checkEntries(ctx, git, tree, entries); err != nil {
		return "", nil, err
	}
	scratch, err := os.MkdirTemp("", "form31-entries-")
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	index := "GIT_INDEX_FILE=" + filepath.Join(scratch, "index")
	info, err := treeIndexInfo(ctx, git, tree)
	if err != nil {
		return "", nil, err
	}
	entered, changes, err := storeEntries(ctx, git, entries)
	if err != nil {
		return "", nil, err
	}
	// The entries come last, so each replaces what the tree holds at its path.
	cmd := exec.CommandContext(ctx, "git", "update-index", "-z", "--index-info")
	cmd.Env = append(git.environ(), index)
	if _, err := gitRun(git, info+entered, cmd); err != nil {
		return "", nil, err
	}
	cmd = exec.CommandContext(ctx, "git", "write-tree")
	cmd.Env = append(git.environ(), index)
	written, err := gitRun(git, "", cmd)
	if err != nil {
		return "", nil, err
	}
	return written, changes, nil
}

// checkEntries refuses a tree that the clone git does not have and an entry
// whose path is not one in the workspace.
func checkEntries(ctx context.Context, git clone, tree string, entries []*harnessv1alpha1.ExceptionRequest_Entry) error {
	object, err := objectOf(ctx, git, tree+"^{tree}", "tree")
	switch {
	case err != nil:
		return err
	case object == "":
		return fmt.Errorf("the clone has no tree %s", tree)
	}
	for _, e := range entries {
		if err := shared.CheckWorkspacePath(e.GetPath()); err != nil {
			return fmt.Errorf("the entry: %w", err)
		}
	}
	return nil
}

// treeIndexInfo returns the input of git update-index -z --index-info that fills
// an index with the tree tree of the clone git.
func treeIndexInfo(ctx context.Context, git clone, tree string) (string, error) {
	empty, err := gitRun(git, "", exec.CommandContext(ctx, "git", "mktree"))
	if err != nil {
		return "", err
	}
	raw, err := gitRun(git, empty+" "+tree+"\n", exec.CommandContext(ctx, "git", "diff-tree", "--stdin", "-r", "-z", "--no-renames"))
	if err != nil {
		return "", err
	}
	return indexInfo(raw)
}

// storeEntries stores the content of each entry in the clone git with git
// hash-object -w --stdin, and returns the input of git update-index -z
// --index-info that puts each at its path, and each path with its object. An
// entry for a path that an earlier entry has replaces it.
func storeEntries(ctx context.Context, git clone, entries []*harnessv1alpha1.ExceptionRequest_Entry) (string, []*harnessv1alpha1.PersonChange, error) {
	var entered strings.Builder
	var changes []*harnessv1alpha1.PersonChange
	for _, e := range entries {
		object, err := gitRun(git, e.GetContent(), exec.CommandContext(ctx, "git", "hash-object", "-w", "--stdin"))
		if err != nil {
			return "", nil, err
		}
		fmt.Fprintf(&entered, "100644 %s\t%s\x00", object, e.GetPath())
		changes = append(slices.DeleteFunc(changes, func(c *harnessv1alpha1.PersonChange) bool { return c.GetPath() == e.GetPath() }),
			&harnessv1alpha1.PersonChange{Path: e.GetPath(), Object: object})
	}
	return entered.String(), changes, nil
}

// indexInfo turns the output of git diff-tree --stdin -r -z from the empty
// tree into the input of git update-index -z --index-info, with
// shared.IndexInfo. gitRun drops the newline after the input line when no
// path follows, so such output is a tree with no paths.
func indexInfo(raw string) (string, error) {
	if !strings.Contains(raw, "\n") {
		return "", nil
	}
	return shared.IndexInfo(raw)
}

// changedPaths returns the paths, relative to the trees' root, of the files
// that differ between the trees from and to of the clone git (merge-message
// MSG-004). Each must be the full name of a tree that the clone has.
func changedPaths(ctx context.Context, git clone, from, to string) ([]string, error) {
	// git diff-tree --stdin passes over a line with a name that is not an
	// object's full name, such as a ref or a short id, or that names an object
	// it does not have, with no error, so the trees are checked first.
	for _, tree := range []string{from, to} {
		cmd := exec.CommandContext(ctx, "git", "cat-file", "--batch-check=%(objectname) %(objecttype)")
		out, err := gitRun(git, tree+"\n", cmd)
		if err != nil {
			return nil, err
		}
		object, typ, _ := strings.Cut(out, " ")
		if object != tree || typ != "tree" {
			return nil, fmt.Errorf("%s is not the full name of a tree of the clone: git cat-file gave the object %s of the type %s", tree, object, typ)
		}
	}
	out, err := gitRun(git, from+" "+to+"\n", exec.CommandContext(ctx, "git", "diff-tree", "--stdin", "-r", "--name-only", "-z"))
	if err != nil {
		return nil, err
	}
	// git diff-tree prints the input line back first.
	_, names, _ := strings.Cut(out, "\n")
	var paths []string
	for name := range strings.SplitSeq(names, "\x00") {
		if name != "" {
			paths = append(paths, name)
		}
	}
	return paths, nil
}

// treeChanges returns the tree of the commit to in the clone git, and
// each path whose object differs between the tree from and that tree, with
// its object there, all zeros where that tree has none. f31 answer --tree
// gives a plan that waits for its tasks for a person the person's tree with
// these changes (decision 0470).
func treeChanges(ctx context.Context, git clone, from, to string) (string, []*harnessv1alpha1.PersonChange, error) {
	tree, err := objectOf(ctx, git, to+"^{tree}", "tree")
	switch {
	case err != nil:
		return "", nil, err
	case tree == "":
		return "", nil, fmt.Errorf("the clone has no commit %s", to)
	}
	cmd := exec.CommandContext(ctx, "git", "diff-tree", "--stdin", "-r", "-z", "--no-renames")
	raw, err := gitRun(git, from+" "+tree+"\n", cmd)
	if err != nil {
		return "", nil, err
	}
	if !strings.Contains(raw, "\n") {
		// gitRun drops the newline after the input line when no path
		// follows.
		return tree, nil, nil
	}
	diff, err := shared.ParseDiffTree(raw)
	if err != nil {
		return "", nil, err
	}
	changes := make([]*harnessv1alpha1.PersonChange, 0, len(diff))
	for _, c := range diff {
		changes = append(changes, &harnessv1alpha1.PersonChange{Path: c.Path, Object: c.NewObject})
	}
	return tree, changes, nil
}
