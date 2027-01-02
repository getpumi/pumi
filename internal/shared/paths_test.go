// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import "testing"

// TestStarMatchesWithinASegmentAndDoubleStarAcrossSegments: `*` matches
// within one segment of a path, `**` matches across segments, and a glob with
// neither matches only the same path.
func TestStarMatchesWithinASegmentAndDoubleStarAcrossSegments(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		glob string
		yes  []string
		no   []string
	}{
		{"internal/runner/**",
			[]string{"internal/runner/run.go", "internal/runner/testdata/a/b.txt"},
			[]string{"internal/runner", "internal/runnerx/a.go", "internal/kernel/run.go", "README.md"}},
		{"**",
			[]string{"README.md", "a/b/c"}, nil},
		{"**/*.go",
			[]string{"run.go", "internal/runner/run.go"},
			[]string{"go.mod", "internal/runner/doc.txt"}},
		{"docs/*.md",
			[]string{"docs/a.md"},
			[]string{"docs/a/b.md", "docs/a.txt", "a.md"}},
		{"api/**/gen/*",
			[]string{"api/gen/x.go", "api/a/b/gen/x.go"},
			[]string{"api/gen/a/x.go"}},
		{"README.md",
			[]string{"README.md"},
			[]string{"docs/README.md", "README.mdx"}},
	} {
		for _, p := range c.yes {
			if ok, err := MatchesAny(p, []string{c.glob}); err != nil || !ok {
				t.Errorf("MatchesAny(%q, %q) = %v, %v; want true", p, c.glob, ok, err)
			}
		}
		for _, p := range c.no {
			if ok, err := MatchesAny(p, []string{c.glob}); err != nil || ok {
				t.Errorf("MatchesAny(%q, %q) = %v, %v; want false", p, c.glob, ok, err)
			}
		}
	}
}

func TestMatchesAnyOfSeveralGlobs(t *testing.T) {
	t.Parallel()
	globs := []string{"a/**", "b/*.go"}
	for p, want := range map[string]bool{"a/x": true, "b/x.go": true, "c/x.go": false} {
		if ok, err := MatchesAny(p, globs); err != nil || ok != want {
			t.Errorf("MatchesAny(%q, %q) = %v, %v; want %v", p, globs, ok, err, want)
		}
	}
}

func TestNoGlobMatchesNothing(t *testing.T) {
	t.Parallel()
	if ok, err := MatchesAny("README.md", nil); err != nil || ok {
		t.Errorf("MatchesAny with no globs = %v, %v; want false", ok, err)
	}
}

func TestMatchesAnyRefusesAGlobItCannotRead(t *testing.T) {
	t.Parallel()
	for _, glob := range []string{"a/[", "/abs/**", "a/../b", ""} {
		if _, err := MatchesAny("a/b", []string{glob}); err == nil {
			t.Errorf("MatchesAny with the glob %q gives no error", glob)
		}
		if err := CheckGlob(glob); err == nil {
			t.Errorf("CheckGlob(%q) gives no error", glob)
		}
	}
}
