// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import (
	"reflect"
	"testing"
)

// TestParseDiffTreeReadsEachPathAfterTheInputLine: the parser skips the
// input line that git diff-tree --stdin prints back and reads the modes,
// objects, status and path of each changed path.
func TestParseDiffTreeReadsEachPathAfterTheInputLine(t *testing.T) {
	t.Parallel()
	raw := "base head\n" +
		":000000 100644 0000 1111 A\x00docs/new.md\x00" +
		":100644 100755 2222 3333 M\x00a file\twith a tab\x00" +
		":100644 000000 4444 0000 D\x00old.go\x00"
	got, err := ParseDiffTree(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := []DiffTreeChange{
		{Path: "docs/new.md", Status: "A", OldMode: "000000", NewMode: "100644", OldObject: "0000", NewObject: "1111"},
		{Path: "a file\twith a tab", Status: "M", OldMode: "100644", NewMode: "100755", OldObject: "2222", NewObject: "3333"},
		{Path: "old.go", Status: "D", OldMode: "100644", NewMode: "000000", OldObject: "4444", NewObject: "0000"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseDiffTree = %#v, want %#v", got, want)
	}
}

// TestParseDiffTreeOfNoChangesIsEmpty: the input line alone means that the
// trees do not differ.
func TestParseDiffTreeOfNoChangesIsEmpty(t *testing.T) {
	t.Parallel()
	got, err := ParseDiffTree("base head\n")
	if err != nil || len(got) != 0 {
		t.Errorf("ParseDiffTree = %#v, %v, want no changes and no error", got, err)
	}
}

// TestParseDiffTreeRefusesMalformedOutput: output without the input line,
// with a field and no path, or with a field that is not git's is an error
// that quotes what git printed.
func TestParseDiffTreeRefusesMalformedOutput(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ raw, want string }{
		{"base head", `git diff-tree printed "base head"`},
		{"", `git diff-tree printed ""`},
		{"base head\n:000000 100644 0000 1111 A\x00", "git diff-tree printed an odd number of fields"},
		{"base head\n:000000 100644 0000 1111\x00a.go\x00", `git diff-tree printed the field ":000000 100644 0000 1111"`},
		{"base head\n000000 100644 0000 1111 A\x00a.go\x00", `git diff-tree printed the field "000000 100644 0000 1111 A"`},
		{"base head\n:000000 100644 0000 1111 A extra\x00a.go\x00", `git diff-tree printed the field ":000000 100644 0000 1111 A extra"`},
	} {
		got, err := ParseDiffTree(c.raw)
		if err == nil || err.Error() != c.want {
			t.Errorf("ParseDiffTree(%q) = %#v, %v, want the error %q", c.raw, got, err, c.want)
		}
	}
}

// TestIndexInfoListsEachAddedPathForUpdateIndex: the output of git
// diff-tree from the empty tree becomes one entry "<mode> <object>\t<path>"
// per path, each ended by a NUL, as git update-index -z --index-info reads.
func TestIndexInfoListsEachAddedPathForUpdateIndex(t *testing.T) {
	t.Parallel()
	raw := "empty tree\n" +
		":000000 100644 0000 1111 A\x00docs/new.md\x00" +
		":000000 100755 0000 2222 A\x00a file\twith a tab\x00"
	got, err := IndexInfo(raw)
	if want := "100644 1111\tdocs/new.md\x00100755 2222\ta file\twith a tab\x00"; err != nil || got != want {
		t.Errorf("IndexInfo = %q, %v, want %q", got, err, want)
	}
	if got, err := IndexInfo("empty tree\n"); err != nil || got != "" {
		t.Errorf("IndexInfo of no paths = %q, %v, want nothing", got, err)
	}
}

// TestIndexInfoRefusesAPathThatIsNotAdded: a diff that is not from the empty
// tree, with a status other than A, is an error that names the status and
// the path, and a malformed output is ParseDiffTree's error.
func TestIndexInfoRefusesAPathThatIsNotAdded(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ raw, want string }{
		{"base head\n:100644 100644 0000 1111 M\x00a.go\x00", `git diff-tree printed the status "M" for "a.go"`},
		{"base head", `git diff-tree printed "base head"`},
	} {
		got, err := IndexInfo(c.raw)
		if err == nil || err.Error() != c.want {
			t.Errorf("IndexInfo(%q) = %q, %v, want the error %q", c.raw, got, err, c.want)
		}
	}
}
