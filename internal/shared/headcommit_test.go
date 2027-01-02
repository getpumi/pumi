// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared_test

import (
	"strings"
	"testing"

	"form31.dev/form31/internal/shared"
)

// Verifies: MRG-001
func TestTheHeadCommitTextHasTheTreeTheParentAndForm31AsAuthorAndCommitter(t *testing.T) {
	t.Parallel()
	got := shared.HeadCommitText("t1", "c0", "1700000000 +0100", "Adds X", "p", "t", "Ann <ann@example.com>")
	want := "tree t1\nparent c0\n" +
		"author Form 31 <form31@form31.invalid> 1700000000 +0100\n" +
		"committer Form 31 <form31@form31.invalid> 1700000000 +0100\n" +
		"\nAdds X\n\nPlan: p\nTrack: t\n\nSigned-off-by: Ann <ann@example.com>\n"
	if got != want {
		t.Errorf("HeadCommitText = %q, want %q", got, want)
	}
}

// Verifies: MRG-001
func TestTheHeadCommitTextOfAPlanWithNoSignOffHasNoSignedOffByLine(t *testing.T) {
	t.Parallel()
	got := shared.HeadCommitText("t1", "c0", "1700000000 +0000", "Adds X", "p", "t", "")
	if !strings.HasSuffix(got, "\n\nAdds X\n\nPlan: p\nTrack: t\n") || strings.Contains(got, "Signed-off-by") {
		t.Errorf("HeadCommitText = %q, want the message Adds X, a blank line, Plan: p and Track: t, with no Signed-off-by line", got)
	}
}

// Verifies: MRG-001
func TestTheHeadCommitTextIsTheSameForTheSameInputs(t *testing.T) {
	t.Parallel()
	a := shared.HeadCommitText("t1", "c0", "1700000000 +0000", "Adds X", "p", "t", "Ann <ann@example.com>")
	b := shared.HeadCommitText("t1", "c0", "1700000000 +0000", "Adds X", "p", "t", "Ann <ann@example.com>")
	if a != b {
		t.Errorf("the same inputs gave %q and %q", a, b)
	}
	if c := shared.HeadCommitText("t2", "c0", "1700000000 +0000", "Adds X", "p", "t", "Ann <ann@example.com>"); c == a {
		t.Error("another tree gave the same text")
	}
	if c := shared.HeadCommitText("t1", "c0", "1700000000 +0000", "Adds Y", "p", "t", "Ann <ann@example.com>"); c == a {
		t.Error("another title gave the same text")
	}
}

// Verifies: MRG-001, MSG-002
func TestTheHeadCommitTextTakesNoTrailerAsItsTitle(t *testing.T) {
	t.Parallel()
	text := shared.HeadCommitText("t1", "c0", "1700000000 +0000", "Signed-off-by: X <x@y>", "p", "t", "")
	_, message, _ := strings.Cut(text, "\n\n")
	if !strings.HasPrefix(message, "Plan p\n") {
		t.Errorf("the message %q does not start with Plan p", message)
	}
	if got := shared.SignOffs(message); len(got) != 0 {
		t.Errorf("the message has the sign-offs %v, want none", got)
	}
}

// Verifies: MSG-002
func TestAPlansTitleIsOneLineThatStartsNoTrailer(t *testing.T) {
	t.Parallel()
	for _, tc := range [][2]string{
		{"Adds X", "Adds X"},
		{"Adds X\n  and Y ", "Adds X and Y"},
		{"", "Plan p"},
		{" \n", "Plan p"},
		{"Signed-off-by: Jane <jane@example.com>", "Plan p"},
		{"  reviewed-by : Jane <jane@example.com>", "Plan p"},
		{"Co-authored-by: Jane <jane@example.com>", "Plan p"},
		{"Form31-Tree: t1", "Plan p"},
		{"Fixes: #1", "Plan p"},
		{"Adds X: and Y", "Adds X: and Y"},
		{"Reviewed-by names the published identity: name and address", "Reviewed-by names the published identity: name and address"},
	} {
		if got := shared.PlanTitle(tc[0], "p"); got != tc[1] {
			t.Errorf("PlanTitle(%q) = %q, want %q", tc[0], got, tc[1])
		}
	}
}

// Verifies: MRG-001, MSG-002
func TestAHeadCommitCarriesNoForgedSignOff(t *testing.T) {
	t.Parallel()
	title := shared.PlanTitle("Signed-off-by: Jane <jane@example.com>", "p")
	text := shared.HeadCommitText("t1", "c0", "1700000000 +0000", title, "p", "t", "")
	_, message, _ := strings.Cut(text, "\n\n")
	if !strings.HasPrefix(message, "Plan p\n") {
		t.Errorf("the message %q does not start with Plan p", message)
	}
	if got := shared.SignOffs(message); len(got) != 0 {
		t.Errorf("the message has the sign-offs %v, want none", got)
	}
}
