// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package shared_test

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	"getpumi.dev/pumi/internal/shared"
)

// Verifies: MRG-001
func TestTheHeadCommitTextHasTheTreeTheParentAndPumiAsAuthorAndCommitter(t *testing.T) {
	got := shared.HeadCommitText("t1", "c0", "1700000000 +0100", "p", "t", "Ann <ann@example.com>")
	want := "tree t1\nparent c0\n" +
		"author Pumi <pumi@pumi.invalid> 1700000000 +0100\n" +
		"committer Pumi <pumi@pumi.invalid> 1700000000 +0100\n" +
		"\nPlan p\n\nTrack: t\n\nSigned-off-by: Ann <ann@example.com>\n"
	if got != want {
		t.Errorf("HeadCommitText = %q, want %q", got, want)
	}
}

// Verifies: MRG-001
func TestTheHeadCommitTextOfAPlanWithNoSignOffHasNoSignedOffByLine(t *testing.T) {
	got := shared.HeadCommitText("t1", "c0", "1700000000 +0000", "p", "t", "")
	if !strings.HasSuffix(got, "\n\nPlan p\n\nTrack: t\n") || strings.Contains(got, "Signed-off-by") {
		t.Errorf("HeadCommitText = %q, want the message Plan p, a blank line and Track: t, with no Signed-off-by line", got)
	}
}

// Verifies: MRG-001
func TestTheHeadCommitTextIsTheSameForTheSameInputs(t *testing.T) {
	a := shared.HeadCommitText("t1", "c0", "1700000000 +0000", "p", "t", "Ann <ann@example.com>")
	b := shared.HeadCommitText("t1", "c0", "1700000000 +0000", "p", "t", "Ann <ann@example.com>")
	if a != b {
		t.Errorf("the same inputs gave %q and %q", a, b)
	}
	if c := shared.HeadCommitText("t2", "c0", "1700000000 +0000", "p", "t", "Ann <ann@example.com>"); c == a {
		t.Error("another tree gave the same text")
	}
}

// hashObject returns the name that git gives the commit text in a repository
// of the object format format, with constant git arguments.
func hashObject(t *testing.T, format, text string) string {
	t.Helper()
	dir := t.TempDir()
	var cmd *exec.Cmd
	if format == "sha256" {
		cmd = exec.CommandContext(t.Context(), "git", "init", "--quiet", "--object-format=sha256")
	} else {
		cmd = exec.CommandContext(t.Context(), "git", "init", "--quiet", "--object-format=sha1")
	}
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	hash := exec.CommandContext(t.Context(), "git", "hash-object", "-t", "commit", "--literally", "--stdin")
	hash.Dir = dir
	hash.Stdin = strings.NewReader(text)
	var stdout, stderr bytes.Buffer
	hash.Stdout, hash.Stderr = &stdout, &stderr
	if err := hash.Run(); err != nil {
		t.Fatalf("git hash-object: %v: %s", err, stderr.String())
	}
	return strings.TrimSpace(stdout.String())
}

// Verifies: MRG-001
func TestACommitNameIsTheNameThatGitGivesInTheObjectFormat(t *testing.T) {
	text := shared.HeadCommitText("t1", "c0", "1700000000 +0000", "p", "t", "Ann <ann@example.com>")
	for format, length := range map[string]int{"sha1": 40, "sha256": 64} {
		want := hashObject(t, format, text)
		if len(want) != length {
			t.Fatalf("git named the commit %q, want %d digits", want, length)
		}
		got, err := shared.CommitName(text, length)
		if err != nil || got != want {
			t.Errorf("CommitName with the length %d = %q, %v; want %q", length, got, err, want)
		}
	}
	if got, err := shared.CommitName(text, 12); err == nil {
		t.Errorf("CommitName with the length 12 = %q, want an error", got)
	}
}
