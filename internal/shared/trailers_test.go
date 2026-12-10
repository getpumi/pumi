// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package shared

import (
	"slices"
	"testing"
)

// TestTrailersAreTheLastBlockOfTheMessage: the trailers of a merge message are
// the lines of its last paragraph, in order, whatever the paragraphs before it
// look like, and a message with no paragraph after its title has none.
//
// Verifies: AMG-008, AMG-009
func TestTrailersAreTheLastBlockOfTheMessage(t *testing.T) {
	t.Parallel()
	for message, want := range map[string][]string{
		"Plan a1\n\nNote: not a trailer.\n\nSigned-off-by: J <j@x>\nAssisted-by: h (m)\nPumi-Tree: t1\n": {"Signed-off-by|J <j@x>", "Assisted-by|h (m)", "Pumi-Tree|t1"},
		"Plan a1\n\nPumi-Tree: t1": {"Pumi-Tree|t1"},
		"Plan a1":                  nil,
		"":                         nil,
	} {
		var got []string
		for _, tr := range Trailers(message) {
			got = append(got, tr.GetKey()+"|"+tr.GetValue())
		}
		if !slices.Equal(got, want) {
			t.Errorf("Trailers(%q) = %q, want %q", message, got, want)
		}
	}
}
