// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// change is one path that differs between two trees.
type change struct {
	// path is the path, relative to the root of the repository.
	path string
	// status is git's letter for the change: A, M, D or T.
	status string
	// old and new are the objects of the path in the base tree and in the
	// head tree, which are all zeros where the path is not there.
	old, new string
}

// git runs cmd, a git command whose arguments are all constants, in the
// workspace dir with stdin on its standard input and returns its standard
// output. It reads no configuration of the user's or of the system's.
func git(dir string, cmd *exec.Cmd, stdin string) (string, error) {
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s: %w: %s", strings.Join(cmd.Args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// changedPaths returns the paths that differ between the workspace's ref
// refs/pumi/base, which must point at the tree base (decision 0285), and the
// tree of the workspace's HEAD, which must be the tree head, with git, whose
// arguments stay constant: the trees are given on standard input.
func changedPaths(ctx context.Context, dir, base, head string) ([]change, error) {
	out, err := git(dir, exec.CommandContext(ctx, "git", "rev-parse", "refs/pumi/base^{tree}", "HEAD^{tree}"), "")
	if err != nil {
		return nil, fmt.Errorf("the workspace has no base tree at refs/pumi/base or no HEAD: %w", err)
	}
	trees := strings.Fields(out)
	if len(trees) != 2 {
		return nil, fmt.Errorf("git rev-parse printed %q, want the base tree and the tree of HEAD", out)
	}
	if trees[0] != base {
		return nil, fmt.Errorf("the base tree of the workspace is %s, not the input's base tree %s", trees[0], base)
	}
	if trees[1] != head {
		return nil, fmt.Errorf("the tree of the workspace's HEAD is %s, not the input tree %s", trees[1], head)
	}
	raw, err := git(dir, exec.CommandContext(ctx, "git", "diff-tree", "--stdin", "-r", "-z", "--no-renames"), base+" "+head+"\n")
	if err != nil {
		return nil, err
	}
	return parseChanges(raw)
}

// parseChanges reads the output of git diff-tree --stdin -r -z: the input
// line, ended by a newline, and then for each path a field ":<old mode> <new
// mode> <old object> <new object> <status>" and the path, each ended by a NUL.
func parseChanges(raw string) ([]change, error) {
	_, rest, ok := strings.Cut(raw, "\n")
	if !ok {
		return nil, fmt.Errorf("git diff-tree printed %q", raw)
	}
	if rest == "" {
		return nil, nil
	}
	fields := strings.Split(strings.TrimSuffix(rest, "\x00"), "\x00")
	if len(fields)%2 != 0 {
		return nil, fmt.Errorf("git diff-tree printed an odd number of fields")
	}
	changes := make([]change, 0, len(fields)/2)
	for i := 0; i < len(fields); i += 2 {
		meta := strings.Fields(fields[i])
		if len(meta) != 5 || !strings.HasPrefix(meta[0], ":") {
			return nil, fmt.Errorf("git diff-tree printed the field %q", fields[i])
		}
		changes = append(changes, change{path: fields[i+1], status: meta[4], old: meta[2], new: meta[3]})
	}
	return changes, nil
}
