// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package embeddedlog

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// copyOfLog appends three events to the log of a new clone, closes it, and
// copies its log.jsonl, and its head when withHead, to a new directory that
// is in no clone. It returns the directory and the lines of the log.
func copyOfLog(t *testing.T, withHead bool) (string, [][]byte) {
	t.Helper()
	l := open(t, newClone(t))
	mustAppend(t, l, planAdded(t, "e1", "a"), planAdded(t, "e2", "b"), planAdded(t, "e3", "c"))
	form31 := l.Dir()
	closeLog(t, l)
	lines := readLines(t, form31)
	dir := t.TempDir()
	writeIn(t, dir, "log.jsonl", joinLines(lines))
	if withHead {
		b, err := openRoot(t, form31).ReadFile("head")
		if err != nil {
			t.Fatal(err)
		}
		writeIn(t, dir, "head", b)
	}
	return dir, lines
}

// writeIn replaces the file name in dir with b.
func writeIn(t *testing.T, dir, name string, b []byte) {
	t.Helper()
	if err := openRoot(t, dir).WriteFile(name, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// idsOfCopy returns the ids of the events that ReadCopy returns for the log in dir.
func idsOfCopy(t *testing.T, dir string) []string {
	t.Helper()
	evs, err := ReadCopy(filepath.Join(dir, "log.jsonl"))
	if err != nil {
		t.Fatalf("ReadCopy: %v", err)
	}
	var got []string
	for _, e := range evs {
		got = append(got, e.GetId())
	}
	return got
}

// dirContents returns the name and content of each file in dir.
func dirContents(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, dir)
	out := map[string]string{}
	for _, e := range entries {
		b, err := root.ReadFile(e.Name())
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = string(b)
	}
	return out
}

// TestReadCopyReadsTheEventsOfACopyOutsideAClone: ReadCopy reads the events of
// a copy of log.jsonl in a directory that is in no clone, and creates, locks
// and changes no file.
//
// Verifies: RPT-005
func TestReadCopyReadsTheEventsOfACopyOutsideAClone(t *testing.T) {
	t.Parallel()
	dir, _ := copyOfLog(t, true)
	before := dirContents(t, dir)
	if got, want := idsOfCopy(t, dir), []string{"e1", "e2", "e3"}; !slices.Equal(got, want) {
		t.Errorf("ReadCopy returned the events %q, want %q", got, want)
	}
	if after := dirContents(t, dir); !maps.Equal(before, after) {
		t.Errorf("the directory of the copy changed: before %q, after %q", before, after)
	}
	// A second read at once shows that nothing holds a lock.
	if got := idsOfCopy(t, dir); len(got) != 3 {
		t.Errorf("a second ReadCopy returned %d events, want 3", len(got))
	}
}

// TestReadCopyLeavesOutTheLinesAfterTheHead: ReadCopy leaves out the lines after
// the position of the head file beside the copy.
//
// Verifies: RPT-005
func TestReadCopyLeavesOutTheLinesAfterTheHead(t *testing.T) {
	t.Parallel()
	dir, lines := copyOfLog(t, false)
	b, err := json.Marshal(head{Position: 2, Hash: hashOf(lines[1])})
	if err != nil {
		t.Fatal(err)
	}
	writeIn(t, dir, "head", append(b, '\n'))
	if got, want := idsOfCopy(t, dir), []string{"e1", "e2"}; !slices.Equal(got, want) {
		t.Errorf("ReadCopy returned the events %q, want %q, the lines up to the head", got, want)
	}
}

// TestReadCopyReadsEveryLineWithNoHead: ReadCopy reads every line that chains
// when no head file is beside the copy.
//
// Verifies: RPT-005
func TestReadCopyReadsEveryLineWithNoHead(t *testing.T) {
	t.Parallel()
	dir, _ := copyOfLog(t, false)
	if got, want := idsOfCopy(t, dir), []string{"e1", "e2", "e3"}; !slices.Equal(got, want) {
		t.Errorf("ReadCopy returned the events %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "head")); err == nil {
		t.Error("ReadCopy created a head file")
	}
}

// writeHead writes a head file in dir that commits the position and the hash.
func writeHead(t *testing.T, dir string, position uint64, hash string) {
	t.Helper()
	b, err := json.Marshal(head{Position: position, Hash: hash})
	if err != nil {
		t.Fatal(err)
	}
	writeIn(t, dir, "head", append(b, '\n'))
}

// TestReadCopyFailsWhenTheLastLineIsNotTheOneHeadCommits: ReadCopy fails naming
// the last line that head commits when its content changed but it still chains,
// so that only the hash that head holds shows it.
//
// Verifies: RPT-005
func TestReadCopyFailsWhenTheLastLineIsNotTheOneHeadCommits(t *testing.T) {
	t.Parallel()
	dir, lines := copyOfLog(t, true)
	lines[2] = remarshal(t, lines[2], func(e *cloudeventsv1.CloudEvent) { setAttr(e, "subject", "changed") })
	writeIn(t, dir, "log.jsonl", joinLines(lines))
	_, err := ReadCopy(filepath.Join(dir, "log.jsonl"))
	if err == nil || !strings.Contains(err.Error(), "line 3") || !strings.Contains(err.Error(), "head commits") {
		t.Errorf("ReadCopy returned the error %v, want one that names line 3 and the hash that head commits", err)
	}
}

// TestReadCopyFailsOnAHeadItCannotFollow: ReadCopy fails on a head that is not
// the JSON of a head, on a head whose position is past the end of the copy, and
// on a last line with no newline when head commits it; with no head it reads a
// last line that has no newline.
//
// Verifies: RPT-005
func TestReadCopyFailsOnAHeadItCannotFollow(t *testing.T) {
	t.Parallel()
	t.Run("a malformed head", func(t *testing.T) {
		t.Parallel()
		dir, _ := copyOfLog(t, false)
		writeIn(t, dir, "head", []byte("not json\n"))
		_, err := ReadCopy(filepath.Join(dir, "log.jsonl"))
		if err == nil || !strings.Contains(err.Error(), "head") {
			t.Errorf("ReadCopy returned the error %v, want one that names the head", err)
		}
	})
	t.Run("a head past the end of the copy", func(t *testing.T) {
		t.Parallel()
		dir, lines := copyOfLog(t, false)
		writeHead(t, dir, 5, hashOf(lines[2]))
		_, err := ReadCopy(filepath.Join(dir, "log.jsonl"))
		if err == nil || !strings.Contains(err.Error(), "line 4") || !strings.Contains(err.Error(), "missing") {
			t.Errorf("ReadCopy returned the error %v, want one that names line 4 as missing", err)
		}
	})
	t.Run("a last line with no newline and a head", func(t *testing.T) {
		t.Parallel()
		dir, lines := copyOfLog(t, false)
		writeIn(t, dir, "log.jsonl", bytes.TrimSuffix(joinLines(lines), []byte("\n")))
		writeHead(t, dir, 3, hashOf(lines[2]))
		_, err := ReadCopy(filepath.Join(dir, "log.jsonl"))
		if err == nil || !strings.Contains(err.Error(), "line 3") || !strings.Contains(err.Error(), "no newline") {
			t.Errorf("ReadCopy returned the error %v, want one that names line 3 as having no newline", err)
		}
	})
	t.Run("a last line with no newline and no head", func(t *testing.T) {
		t.Parallel()
		dir, lines := copyOfLog(t, false)
		writeIn(t, dir, "log.jsonl", bytes.TrimSuffix(joinLines(lines), []byte("\n")))
		if got, want := idsOfCopy(t, dir), []string{"e1", "e2", "e3"}; !slices.Equal(got, want) {
			t.Errorf("ReadCopy returned the events %q, want %q", got, want)
		}
	})
}

// TestReadCopyFollowsALink: ReadCopy reads a copy through a symbolic link to a
// log in another directory, with the head file beside the log that the link
// names, and reads a copy that is named with no directory.
//
// Verifies: RPT-005
func TestReadCopyFollowsALink(t *testing.T) {
	dir, lines := copyOfLog(t, false)
	writeHead(t, dir, 2, hashOf(lines[1]))
	elsewhere := t.TempDir()
	link := filepath.Join(elsewhere, "latest.jsonl")
	if err := os.Symlink(filepath.Join(dir, "log.jsonl"), link); err != nil {
		t.Skipf("no symbolic links: %v", err)
	}
	evs, err := ReadCopy(link)
	if err != nil {
		t.Fatalf("ReadCopy of a link: %v", err)
	}
	if len(evs) != 2 {
		t.Errorf("ReadCopy of a link returned %d events, want 2, the lines up to the head beside the log", len(evs))
	}

	t.Chdir(dir)
	evs, err = ReadCopy("log.jsonl")
	if err != nil {
		t.Fatalf("ReadCopy of log.jsonl in the working directory: %v", err)
	}
	if len(evs) != 2 {
		t.Errorf("ReadCopy of log.jsonl returned %d events, want 2", len(evs))
	}
}

// TestReadCopyFailsNamingTheLineThatDoesNotChainOrParse: ReadCopy fails naming
// the line of a copy that does not parse as an event or does not chain to the
// line before it, and changes no file.
//
// Verifies: RPT-005
func TestReadCopyFailsNamingTheLineThatDoesNotChainOrParse(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		damage func(t *testing.T, lines [][]byte)
		want   string
	}{
		{"a line that does not parse", func(_ *testing.T, lines [][]byte) { lines[1] = []byte(`{"id":`) }, "line 2"},
		{"a line that was changed", func(t *testing.T, lines [][]byte) {
			lines[1] = remarshal(t, lines[1], func(e *cloudeventsv1.CloudEvent) { setAttr(e, "subject", "changed") })
		}, "line 3"},
		{"the first line with a prevhash", func(t *testing.T, lines [][]byte) {
			lines[0] = remarshal(t, lines[0], func(e *cloudeventsv1.CloudEvent) { setAttr(e, events.ExtensionPrevHash, hashOf([]byte("x"))) })
		}, "line 1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir, lines := copyOfLog(t, false)
			c.damage(t, lines)
			writeIn(t, dir, "log.jsonl", joinLines(lines))
			before := dirContents(t, dir)
			_, err := ReadCopy(filepath.Join(dir, "log.jsonl"))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("ReadCopy returned the error %v, want one that names %q", err, c.want)
			}
			if after := dirContents(t, dir); !maps.Equal(before, after) {
				t.Errorf("the directory of the copy changed: before %q, after %q", before, after)
			}
		})
	}
}
