// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package shared_test

import (
	"strings"
	"testing"

	"getpumi.dev/pumi/internal/shared"
)

// Verifies: MRG-001
func TestTheHeadCommitTextHasTheTreeTheParentAndPumiAsAuthorAndCommitter(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
	got := shared.HeadCommitText("t1", "c0", "1700000000 +0000", "p", "t", "")
	if !strings.HasSuffix(got, "\n\nPlan p\n\nTrack: t\n") || strings.Contains(got, "Signed-off-by") {
		t.Errorf("HeadCommitText = %q, want the message Plan p, a blank line and Track: t, with no Signed-off-by line", got)
	}
}

// Verifies: MRG-001
func TestTheHeadCommitTextIsTheSameForTheSameInputs(t *testing.T) {
	t.Parallel()
	a := shared.HeadCommitText("t1", "c0", "1700000000 +0000", "p", "t", "Ann <ann@example.com>")
	b := shared.HeadCommitText("t1", "c0", "1700000000 +0000", "p", "t", "Ann <ann@example.com>")
	if a != b {
		t.Errorf("the same inputs gave %q and %q", a, b)
	}
	if c := shared.HeadCommitText("t2", "c0", "1700000000 +0000", "p", "t", "Ann <ann@example.com>"); c == a {
		t.Error("another tree gave the same text")
	}
}
