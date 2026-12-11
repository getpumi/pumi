// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"bufio"
	"bytes"
	"context"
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
	text = shared.HeadCommitText(c.Tree, c.Parent, date, c.Title, c.Plan, c.Track, c.SignedOffBy)
	name, err = gitRun(dir, text, exec.CommandContext(ctx, "git", "hash-object", "-t", "commit", "-w", "--stdin"))
	if err != nil {
		return "", "", err
	}
	return name, text, nil
}

// committerDate returns the committer date of the commit parent of the clone
// that dir is in, as "<seconds> <zone>". git cat-file reads the name on
// standard input, so its arguments are constant (gosec G204).
func committerDate(ctx context.Context, dir, parent string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "cat-file", "--batch")
	cmd.Dir = dir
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
