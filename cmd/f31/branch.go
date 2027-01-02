// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"

	"form31.dev/form31/internal/cli"
	"form31.dev/form31/internal/kernel"
)

// writeBranch writes the plan's head commit of b's tree, with b's parent, by
// Form 31, on the new branch b.Name of the clone git, and returns the
// commit (decisions 0289, 0313 and 0314, merge gates MRG-011). It fails when
// the branch exists. The git arguments are constant, because gosec reports
// a command built from variables (G204); the names and the commit go on
// standard input.
func writeBranch(ctx context.Context, git clone, b cli.Branch) (string, error) {
	if strings.HasPrefix(b.Name, "-") {
		return "", fmt.Errorf("%q is not a branch name", b.Name)
	}
	ref := "refs/heads/" + b.Name
	types, err := gitRun(git, b.Tree+"^{tree}\n"+b.Parent+"^{commit}\n"+ref+"\n",
		exec.CommandContext(ctx, "git", "cat-file", "--batch-check=%(objecttype)"))
	if err != nil {
		return "", err
	}
	switch lines := strings.Split(types, "\n"); {
	case len(lines) != 3:
		return "", fmt.Errorf("git cat-file wrote %q", types)
	case lines[0] != "tree":
		return "", fmt.Errorf("the clone has no tree %s", b.Tree)
	case lines[1] != "commit":
		return "", fmt.Errorf("the clone has no commit %s", b.Parent)
	case lines[2] != ref+" missing":
		return "", fmt.Errorf("the branch %s exists", b.Name)
	}
	// The commit is the plan's head commit, which the kernel's wiring writes
	// for the same plan and tree (merge gates MRG-011).
	commit, _, err := headCommit(ctx, git, kernel.PlanCommit{
		Plan: b.Plan, Track: b.Track, SignedOffBy: b.SignedOffBy, Parent: b.Parent, Tree: b.Tree, Title: b.Title,
	})
	if err != nil {
		return "", err
	}
	// create fails when the branch exists, also when it was made after the
	// check above.
	if _, err := gitRun(git, "create "+ref+" "+commit+"\n", exec.CommandContext(ctx, "git", "update-ref", "--stdin")); err != nil {
		if strings.Contains(err.Error(), "reference already exists") {
			return "", fmt.Errorf("the branch %s exists", b.Name)
		}
		return "", err
	}
	return commit, nil
}

// clone is the git clone at dir and the environment of every git command that
// f31 runs in it. The environment is explicit: a command of f31 run runs with
// the one that runner.Config.GitEnviron gives, which has no provider API key and
// not the forge's token, and a command that has no configuration, which knows
// no credential, runs with the environment f31 was given (requirement CST-003).
// A clone with no environment runs its commands in an empty one, never in the
// process's own, which no caller gives it by chance.
type clone struct {
	dir string
	env []string
}

// environ returns a copy of the clone's environment, which is empty and not nil
// for a clone that has none, so that a command started with it never runs in the
// process's own.
func (git clone) environ() []string {
	return append([]string{}, git.env...)
}

// command sets the directory and the environment of the git command cmd, whose
// arguments are constant, to the clone's, and returns it. A command that needs
// more environment, such as an index file, appends it to cmd.Env after this.
func (git clone) command(cmd *exec.Cmd) *exec.Cmd {
	cmd.Dir = git.dir
	cmd.Env = git.environ()
	return cmd
}

// gitRun runs the git command cmd, whose arguments are constant, in the clone
// git, with stdin on its standard input, and returns its standard output
// without the last newline. A cmd.Env that the caller set, from git.environ, is
// kept.
func gitRun(git clone, stdin string, cmd *exec.Cmd) (string, error) {
	cmd.Dir = git.dir
	if cmd.Env == nil {
		cmd.Env = git.environ()
	}
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", cmd.Args[1], err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSuffix(stdout.String(), "\n"), nil
}
