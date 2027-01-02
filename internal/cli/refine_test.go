// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"strings"
	"testing"
)

const complete = "## Epic narrative\n\nThe story.\n\n## Background\n\nWhy.\n\n## Sub-narratives\n\n" +
	"### One\n\nFirst piece.\n\nDone when: it works.\n\n### Two\n\nSecond piece.\n\nDone when: it also works,\nacross two lines.\n\n" +
	"Intended difference: on purpose.\n\n## Extra\n\nIgnored.\n"

// Verifies: HND-001
func TestParseHandoffReadsACompleteDocument(t *testing.T) {
	t.Parallel()
	h := parseHandoff(complete)
	if gaps := h.missing(); len(gaps) != 0 {
		t.Fatalf("a complete document is missing %v", gaps)
	}
	if len(h.subs) != 2 || h.subs[0].title != "One" || h.subs[1].done != "it also works, across two lines." {
		t.Errorf("the sub-narratives are %+v", h.subs)
	}
	if h.subs[1].narrative != "Second piece." || h.subs[1].intended != "on purpose." {
		t.Errorf("the second sub-narrative has the narrative %q and the intended difference %q, want %q and %q",
			h.subs[1].narrative, h.subs[1].intended, "Second piece.", "on purpose.")
	}
}

// Verifies: HND-002
func TestParseHandoffIgnoresHeadingsInCodeBlocks(t *testing.T) {
	t.Parallel()
	text := strings.Replace(complete, "## Background\n\nWhy.\n", "```\n## Background\nWhy.\n```\n", 1)
	gaps := parseHandoff(text).missing()
	if len(gaps) != 1 || !strings.Contains(gaps[0], "background") {
		t.Errorf("the document is missing %v, want only the background", gaps)
	}
}
