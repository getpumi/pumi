// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package lines_test

import (
	"testing"

	"form31.dev/form31/internal/runner/quote/lines"
)

// Verifies: QIX-002
func TestTheLineParserGroupsRunsOfLines(t *testing.T) {
	t.Parallel()
	data := "a\nb\n\n\nc\n"
	units := lines.Units([]byte(data))
	if len(units) != 2 || len(units[0].Units) != 2 || len(units[1].Units) != 1 {
		t.Fatalf("the units are %+v, want a run of two lines and a run of one", units)
	}
	if got := data[units[0].Start:units[0].End]; got != "a\nb" {
		t.Fatalf("the first run is %q", got)
	}
	if got := data[units[1].Units[0].Start:units[1].Units[0].End]; got != "c" {
		t.Fatalf("the last line is %q", got)
	}
}
