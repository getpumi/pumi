// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"form31.dev/form31/internal/shared"
)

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
// refs/form31/base, which must point at the tree base (decision 0285), and the
// tree of the workspace's HEAD, which must be the tree head, with git, whose
// arguments stay constant: the trees are given on standard input.
func changedPaths(ctx context.Context, dir, base, head string) ([]shared.DiffTreeChange, error) {
	out, err := git(dir, exec.CommandContext(ctx, "git", "rev-parse", "refs/form31/base^{tree}", "HEAD^{tree}"), "")
	if err != nil {
		return nil, fmt.Errorf("the workspace has no base tree at refs/form31/base or no HEAD: %w", err)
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
	return shared.ParseDiffTree(raw)
}
