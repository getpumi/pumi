// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"

	"form31.dev/form31/internal/kernel"
	"form31.dev/form31/internal/shared"
)

// headCommit writes the plan's head commit of pc's tree in the clone git, and
// returns its name and its text (merge gates MRG-001). The commit
// is by shared.Form31Identity at the committer date of pc's parent, so that the
// kernel and f31 branch write the same commit for the same plan and tree, in
// any process. The git arguments are constant, because gosec reports a
// command built from variables (G204); the parent and the text go on standard
// input.
func headCommit(ctx context.Context, git clone, pc kernel.PlanCommit) (name, text string, err error) {
	date, err := committerDate(ctx, git, pc.Parent)
	if err != nil {
		return "", "", err
	}
	text = shared.HeadCommitText(pc.Tree, pc.Parent, date, pc.Title, pc.Plan, pc.Track, pc.SignedOffBy)
	name, err = gitRun(git, text, exec.CommandContext(ctx, "git", "hash-object", "-t", "commit", "-w", "--stdin"))
	if err != nil {
		return "", "", err
	}
	return name, text, nil
}

// committerDate returns the committer date of the commit parent of the clone
// git, as "<seconds> <zone>". git cat-file reads the name on
// standard input, so its arguments are constant (gosec G204).
func committerDate(ctx context.Context, git clone, parent string) (string, error) {
	cmd := git.command(exec.CommandContext(ctx, "git", "cat-file", "--batch"))
	cmd.Stdin = strings.NewReader(parent + "^{commit}\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git cat-file: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	typ, content, err := batchObject(bufio.NewReader(bytes.NewReader(out)))
	if err != nil {
		return "", err
	}
	if typ != "commit" {
		return "", fmt.Errorf("the clone has no commit %s", parent)
	}
	header, _, _ := strings.Cut(string(content), "\n\n")
	for line := range strings.Lines(header) {
		rest, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "committer ")
		if fields := strings.Fields(rest); ok && len(fields) >= 3 {
			return strings.Join(fields[len(fields)-2:], " "), nil
		}
	}
	return "", fmt.Errorf("the commit %s has no committer line", parent)
}
