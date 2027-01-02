// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package markdown_test

import (
	"testing"

	"form31.dev/form31/internal/runner/quote/markdown"
	"form31.dev/form31/internal/runner/quote/unit"
)

const doc = "Intro line.\n\n## A\n\nFirst paragraph\nstill first.\n\n- one\n- two\n  more\n\n```go\nx := 1\n\ny := 2\n```\n\n> quoted\n> again\n\n### A.1\n\nInside.\n\n## B ##\n\n1. a\n2. b\n"

func text(u unit.Unit) string { return doc[u.Start:u.End] }

// Verifies: QIX-002
func TestTheMarkdownParserNestsHeadingsBlocksAndItems(t *testing.T) {
	t.Parallel()
	units := markdown.Units([]byte(doc))
	if len(units) != 3 || text(units[0]) != "Intro line." || units[1].Name != "A" || units[2].Name != "B" {
		t.Fatalf("the top units are %+v, want the intro paragraph and headings A and B", units)
	}
	a := units[1]
	if got := text(a); got[:4] != "## A" || got[len(got)-7:] != "Inside." {
		t.Fatalf("heading A spans %q, want up to the end of A.1", got)
	}
	if len(a.Units) != 5 {
		t.Fatalf("heading A holds %d units, want a paragraph, a list, a code block, a quote and A.1", len(a.Units))
	}
	if text(a.Units[0]) != "First paragraph\nstill first." {
		t.Fatalf("the paragraph is %q", text(a.Units[0]))
	}
	list := a.Units[1]
	if len(list.Units) != 2 || text(list.Units[1]) != "- two\n  more" {
		t.Fatalf("the list holds %+v, want two items, the second with its continuation", list.Units)
	}
	if got := text(a.Units[2]); got != "```go\nx := 1\n\ny := 2\n```" {
		t.Fatalf("the code block is %q, want it whole with its blank line", got)
	}
	if text(a.Units[3]) != "> quoted\n> again" || a.Units[4].Name != "A.1" {
		t.Fatalf("the quote and subheading are %q and %q", text(a.Units[3]), a.Units[4].Name)
	}
	if b := units[2]; len(b.Units) != 1 || len(b.Units[0].Units) != 2 {
		t.Fatalf("heading B holds %+v, want one list of two items", b.Units)
	}
}

// Verifies: QIX-002
func TestAFenceClosesOnlyOnItsMarkerAlone(t *testing.T) {
	t.Parallel()
	const fenced = "```text\na\n```go\nb\n````\n\nafter\n"
	units := markdown.Units([]byte(fenced))
	if len(units) != 2 || fenced[units[0].Start:units[0].End] != "```text\na\n```go\nb\n````" {
		t.Fatalf("the units are %+v, want one code block up to the bare closing fence and the paragraph after it", units)
	}
}
