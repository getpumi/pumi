// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"slices"
	"testing"
)

func TestOutside(t *testing.T) {
	t.Parallel()
	got, err := outside([]string{"a/x", "README.md", "b/y"}, []string{"a/**"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"README.md", "b/y"}; !slices.Equal(got, want) {
		t.Errorf("outside = %q, want %q", got, want)
	}
}

func TestOutsideRefusesABadGlob(t *testing.T) {
	t.Parallel()
	if _, err := outside([]string{"a/x"}, []string{"a/["}); err == nil {
		t.Error("outside with a bad glob gives no error")
	}
}
