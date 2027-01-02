// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import (
	"slices"
	"testing"
)

// TestWithdrawnListsEachEarlierChangeTheLastOutputLeftOut: a change of an
// earlier planning output that a later one leaves out, or words otherwise, is
// withdrawn; one that a still later output holds again is no longer, and none
// is listed twice (decision 0457).
func TestWithdrawnListsEachEarlierChangeTheLastOutputLeftOut(t *testing.T) {
	t.Parallel()
	same := func(a, b string) bool { return a == b }
	cases := []struct {
		name                      string
		withdrawn, earlier, later []string
		want                      []string
	}{
		{"first output", nil, nil, []string{"c1"}, nil},
		{"the same changes again", nil, []string{"c1", "c2"}, []string{"c2", "c1"}, nil},
		{"one left out", nil, []string{"c1", "c2"}, []string{"c2"}, []string{"c1"}},
		{"all left out", nil, []string{"c1"}, nil, []string{"c1"}},
		{"one worded otherwise", nil, []string{"c1", "c2"}, []string{"c1", "c2 reworded"}, []string{"c2"}},
		{"earlier withdrawn kept", []string{"c0"}, []string{"c1"}, []string{"c1"}, []string{"c0"}},
		{"withdrawn made again", []string{"c0"}, []string{"c1"}, []string{"c0", "c1"}, nil},
		{"withdrawn and left out again, once", []string{"c1"}, []string{"c1"}, nil, []string{"c1"}},
	}
	for _, c := range cases {
		if got := Withdrawn(c.withdrawn, c.earlier, c.later, same); !slices.Equal(got, c.want) {
			t.Errorf("%s: Withdrawn(%q, %q, %q) = %q, want %q", c.name, c.withdrawn, c.earlier, c.later, got, c.want)
		}
	}
}
