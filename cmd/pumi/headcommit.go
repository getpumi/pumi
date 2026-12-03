// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"getpumi.dev/pumi/internal/kernel"
	"getpumi.dev/pumi/internal/shared"
)

// headCommit writes the plan's head commit of c's tree in the clone that dir
// is in, and returns its name and its text (merge gates MRG-001). The commit
// is by shared.PumiIdentity at the committer date of c's parent, so that the
// kernel and pumi branch write the same commit for the same plan and tree, in
// any process. The git arguments are constant, because gosec reports a
// command built from variables (G204); the parent and the text go on standard
// input.
func headCommit(ctx context.Context, dir string, c kernel.PlanCommit) (name, text string, err error) {
	date, err := committerDate(ctx, dir, c.Parent)
	if err != nil {
		return "", "", err
	}
	text = shared.HeadCommitText(c.Tree, c.Parent, date, c.Plan, c.Track, c.SignedOffBy)
	name, err = gitRun(dir, text, exec.CommandContext(ctx, "git", "hash-object", "-t", "commit", "-w", "--stdin"))
	if err != nil {
		return "", "", err
	}
	// The text must hash to the name, as the DCO check requires.
	want, err := shared.CommitName(text, len(name))
	if err != nil {
		return "", "", fmt.Errorf("git named the head commit %s: %w", name, err)
	}
	if want != name {
		return "", "", fmt.Errorf("git named the head commit %s, which its text does not hash to", name)
	}
	return name, text, nil
}

// committerDate returns the committer date of the commit parent of the clone
// that dir is in, as "<seconds> <zone>".
func committerDate(ctx context.Context, dir, parent string) (string, error) {
	out, err := gitRun(dir, parent+"^{commit}\n", exec.CommandContext(ctx, "git", "cat-file", "--batch"))
	if err != nil {
		return "", err
	}
	header, body, _ := strings.Cut(out, "\n")
	if strings.HasSuffix(header, " missing") || !strings.Contains(header, " commit ") {
		return "", fmt.Errorf("the clone has no commit %s", parent)
	}
	for line := range strings.SplitSeq(body, "\n") {
		if line == "" {
			break
		}
		if rest, ok := strings.CutPrefix(line, "committer "); ok {
			fields := strings.Fields(rest)
			if len(fields) < 3 {
				break
			}
			return strings.Join(fields[len(fields)-2:], " "), nil
		}
	}
	return "", fmt.Errorf("the commit %s has no committer line", parent)
}

// gitUser returns the git user.name and user.email of the clone that dir is
// in, which may be empty (merge gates MRG-002). git config exits with 1 for a
// key that is not set, which is no error here.
func gitUser(ctx context.Context, dir string) (name, email string, err error) {
	name, err = gitConfig(dir, exec.CommandContext(ctx, "git", "config", "--get", "user.name"))
	if err != nil {
		return "", "", err
	}
	email, err = gitConfig(dir, exec.CommandContext(ctx, "git", "config", "--get", "user.email"))
	return name, email, err
}

// gitConfig runs cmd, a git config --get, in dir and returns its output, or
// empty when git config says the key is not set.
func gitConfig(dir string, cmd *exec.Cmd) (string, error) {
	cmd.Dir = dir
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("git config: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}
