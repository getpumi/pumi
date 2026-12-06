// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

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
	"strconv"
	"strings"

	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	"getpumi.dev/pumi/internal/shared"
)

// The git commands of this file take constant arguments and read the names
// of objects on standard input (gosec G204).

// readTreeFile returns the file at path, relative to the root of tree, in the
// clone at dir, and whether tree has a file there: a blob, not a directory
// or a submodule. A tree that the clone does not have is an error. pumi
// confirm reads the written changes with it (requirement PLN-012).
func readTreeFile(ctx context.Context, dir, tree, path string) ([]byte, bool, error) {
	cmd := exec.CommandContext(ctx, "git", "cat-file", "--batch")
	cmd.Dir = dir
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
// at the same path, in the clone at dir, and whether tree has a folder
// there. pumi confirm adds each plan with the tree of its change folder
// (requirement PLN-003).
func changeTree(ctx context.Context, dir, tree, folder string) (string, bool, error) {
	object, err := objectOf(ctx, dir, tree+":"+folder, "tree")
	if err != nil || object == "" {
		return "", false, err
	}
	names := strings.Split(folder, "/")
	for i := len(names) - 1; i >= 0; i-- {
		object, err = gitRun(dir, "040000 tree "+object+"\t"+names[i]+"\n", exec.CommandContext(ctx, "git", "mktree"))
		if err != nil {
			return "", false, err
		}
	}
	return object, true, nil
}

// addChange returns the tree of tree with the files of change added, in the
// clone at dir: the base tree of a plan added with a change tree, which is
// the trunk's tree with its change folder (decisions 0320 and 0343). It
// fills an index file of its own with both trees, change last, and writes
// the tree of the index.
func addChange(ctx context.Context, dir, tree, change string) (string, error) {
	scratch, err := os.MkdirTemp("", "pumi-change-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	index := "GIT_INDEX_FILE=" + filepath.Join(scratch, "index")
	empty, err := gitRun(dir, "", exec.CommandContext(ctx, "git", "mktree"))
	if err != nil {
		return "", err
	}
	for _, t := range []string{tree, change} {
		cmd := exec.CommandContext(ctx, "git", "diff-tree", "--stdin", "-r", "-z", "--no-renames")
		raw, err := gitRun(dir, empty+" "+t+"\n", cmd)
		if err != nil {
			return "", err
		}
		info, err := indexInfo(raw)
		if err != nil {
			return "", err
		}
		cmd = exec.CommandContext(ctx, "git", "update-index", "-z", "--index-info")
		cmd.Env = append(os.Environ(), index)
		if _, err := gitRun(dir, info, cmd); err != nil {
			return "", err
		}
	}
	cmd := exec.CommandContext(ctx, "git", "write-tree")
	cmd.Env = append(os.Environ(), index)
	return gitRun(dir, "", cmd)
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

// treeChanges returns the tree of the commit to in the clone at dir, and
// each path whose object differs between the tree from and that tree, with
// its object there, all zeros where that tree has none. pumi answer --tree
// gives a plan that waits for its tasks for a person the person's tree with
// these changes (decision 0470).
func treeChanges(ctx context.Context, dir, from, to string) (string, []*harnessv1alpha1.PersonChange, error) {
	tree, err := objectOf(ctx, dir, to+"^{tree}", "tree")
	switch {
	case err != nil:
		return "", nil, err
	case tree == "":
		return "", nil, fmt.Errorf("the clone has no commit %s", to)
	}
	cmd := exec.CommandContext(ctx, "git", "diff-tree", "--stdin", "-r", "-z", "--no-renames")
	raw, err := gitRun(dir, from+" "+tree+"\n", cmd)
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
