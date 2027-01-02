// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package embeddedlog

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// attr returns the string attribute name of e, or "" when it has none.
func attr(e *cloudeventsv1.CloudEvent, name string) string {
	return e.GetAttributes()[name].GetCeString()
}

func TestWorktreeAndMainCloneOpenTheSameLog(t *testing.T) {
	t.Parallel()
	main := newClone(t)
	worktree := addWorktree(t, main)

	l := open(t, worktree)
	want, err := filepath.EvalSymlinks(filepath.Join(main, ".git", "form31"))
	if err == nil {
		got, _ := filepath.EvalSymlinks(l.Dir())
		if got != want {
			t.Errorf("the log of the worktree is in %s, want %s", got, want)
		}
	} else {
		t.Fatalf("the worktree's log is not in the main clone's git directory: %v", err)
	}
	mustAppend(t, l, planAdded(t, "e1", "plan-1"))
	closeLog(t, l)

	l = open(t, main)
	entries, head, err := l.Read(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(entries); !slices.Equal(got, []string{"1:e1"}) || head != 1 {
		t.Errorf("the main clone reads %v with head %d, want [1:e1] with head 1", got, head)
	}
}

// TestTheLogsGitCommandGetsTheGivenEnvironment: Open and DirOf run their git
// command with the environment that Environ gives, not the process's own. With
// GIT_DIR in that environment naming another clone's git directory, the log's
// directory is in that clone.
//
// Verifies: CST-003
func TestTheLogsGitCommandGetsTheGivenEnvironment(t *testing.T) {
	t.Parallel()
	here, other := newClone(t), newClone(t)
	env := append(os.Environ(), "GIT_DIR="+filepath.Join(other, ".git"))
	want := filepath.Join(other, ".git", "form31")
	got, err := DirOf(t.Context(), here, Environ(env))
	if err != nil || got != want {
		t.Errorf("DirOf = %q, %v; want %s", got, err, want)
	}
	l, err := Open(t.Context(), here, Environ(env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	if l.Dir() != want {
		t.Errorf("Open's log is in %s, want %s", l.Dir(), want)
	}
}

// TestTheLogsGitCommandNeverGetsTheProcessEnvironment: without Environ, Open and
// DirOf run their git command with an empty environment, not the process's own,
// so that a caller that gives none keeps nothing of it out by luck. With GIT_DIR
// in the process environment naming another clone's git directory, the log is in
// the clone that Open is given. It runs alone, not in parallel, because it sets
// the process environment (decision 0587).
//
// Verifies: CST-003
func TestTheLogsGitCommandNeverGetsTheProcessEnvironment(t *testing.T) {
	here, other := newClone(t), newClone(t)
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	want := filepath.Join(here, ".git", "form31")
	got, err := DirOf(t.Context(), here)
	if err != nil || got != want {
		t.Errorf("DirOf = %q, %v; want %s", got, err, want)
	}
	l, err := Open(t.Context(), here)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	if l.Dir() != want {
		t.Errorf("Open's log is in %s, want %s", l.Dir(), want)
	}
}

// TestOpenOutsideAGitCloneFails: Open finds the clone with git, which reads
// GIT_CEILING_DIRECTORIES from the environment that Environ gives, so that the
// test sets it there, and a repository above the temporary directory is not
// found.
func TestOpenOutsideAGitCloneFails(t *testing.T) {
	t.Parallel()
	env := append(os.Environ(), "GIT_CEILING_DIRECTORIES="+os.TempDir())
	if l, err := Open(t.Context(), t.TempDir(), Environ(env)); err == nil {
		_ = l.Close()
		t.Fatal("Open succeeded outside a git clone")
	}
}

func TestEachEventIsOneLineChainedByPrevhash(t *testing.T) {
	t.Parallel()
	l := open(t, newClone(t))
	first := mustAppend(t, l, planAdded(t, "e1", "plan-1"), planAdded(t, "e2", "plan-2"), leaseGranted(t, "e3", "lease-1"))
	second := mustAppend(t, l, planAdded(t, "e4", "plan-1"))
	if !slices.Equal(first, []uint64{1, 2, 3}) || !slices.Equal(second, []uint64{4}) {
		t.Fatalf("positions %v and %v, want [1 2 3] and [4]", first, second)
	}

	lines := readLines(t, l.Dir())
	if len(lines) != 4 {
		t.Fatalf("log.jsonl has %d lines, want 4", len(lines))
	}
	for i, line := range lines {
		want := ""
		if i > 0 {
			want = hashOf(lines[i-1])
		}
		checkLine(t, i+1, line, want)
	}

	var h struct {
		Position uint64 `json:"position"`
		Hash     string `json:"hash"`
	}
	b, err := os.ReadFile(filepath.Join(l.Dir(), "head"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &h); err != nil {
		t.Fatalf("head is not JSON: %v", err)
	}
	if h.Position != 4 || h.Hash != hashOf(lines[3]) {
		t.Errorf("head is %+v, want position 4 and the hash of line 4", h)
	}
}

// TestAppendWritesTheTimeOfTheClockOnceForEachAppend: an append writes the time
// of the clock the Log was opened with in each event's time attribute, in place
// of any the appender gave, the same for the events of one append, before the
// events are chained; a Log opened with no clock writes the system's time
// (requirement WAI-004).
//
// Verifies: WAI-004
func TestAppendWritesTheTimeOfTheClockOnceForEachAppend(t *testing.T) {
	t.Parallel()
	forged := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	calls := 0
	clock := func() time.Time {
		calls++
		return now.Add(time.Duration(calls) * time.Hour)
	}
	l, err := Open(t.Context(), newClone(t), WithClock(clock))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	given := planAdded(t, "e1", "plan-1")
	events.SetTime(given, forged)
	mustAppend(t, l, given, planAdded(t, "e2", "plan-2"))
	mustAppend(t, l, planAdded(t, "e3", "plan-1"))

	lines := readLines(t, l.Dir())
	if len(lines) != 3 {
		t.Fatalf("log.jsonl has %d lines, want 3", len(lines))
	}
	want := []time.Time{now.Add(time.Hour), now.Add(time.Hour), now.Add(2 * time.Hour)}
	for i, line := range lines {
		e := decodeLine(t, line)
		got, ok := events.TimeOf(e)
		if !ok || !got.Equal(want[i]) {
			t.Errorf("line %d has the time %v (%v), want %v", i+1, got, ok, want[i])
		}
		if i > 0 && attr(e, events.ExtensionPrevHash) != hashOf(lines[i-1]) {
			t.Errorf("line %d does not chain the line before it as stored", i+1)
		}
	}
	if calls != 2 {
		t.Errorf("the clock was read %d times for two appends, want 2", calls)
	}
	// The appender's own event is not changed.
	if got, ok := events.TimeOf(given); !ok || !got.Equal(forged) {
		t.Errorf("the appender's event has the time %v (%v), want it unchanged", got, ok)
	}
}

// TestALogWithNoClockWritesTheSystemsTime: a Log opened with no clock writes the
// system's time in the events it appends (requirement WAI-004).
//
// Verifies: WAI-004
func TestALogWithNoClockWritesTheSystemsTime(t *testing.T) {
	t.Parallel()
	before := time.Now()
	l := open(t, newClone(t))
	mustAppend(t, l, planAdded(t, "e1", "plan-1"))
	got, ok := events.TimeOf(decodeLine(t, readLines(t, l.Dir())[0]))
	if !ok {
		t.Fatal("a Log with no clock wrote no time")
	}
	if got.Before(before.Add(-time.Second)) || got.After(time.Now().Add(time.Second)) {
		t.Errorf("a Log with no clock wrote the time %v, want the system's time", got)
	}
}

// decodeLine returns the event that line is the protojson of.
func decodeLine(t *testing.T, line []byte) *cloudeventsv1.CloudEvent {
	t.Helper()
	var e cloudeventsv1.CloudEvent
	if err := protojson.Unmarshal(line, &e); err != nil {
		t.Fatal(err)
	}
	return &e
}

// checkLine checks that line n is the protojson of a valid Form 31 event of
// the tenant Tenant whose prevhash is prevhash.
func checkLine(t *testing.T, n int, line []byte, prevhash string) {
	t.Helper()
	var e cloudeventsv1.CloudEvent
	if err := protojson.Unmarshal(line, &e); err != nil {
		t.Fatalf("line %d is not the protojson of a CloudEvent: %v", n, err)
	}
	if err := events.Validate(&e); err != nil {
		t.Errorf("line %d: %v", n, err)
	}
	if got := attr(&e, events.ExtensionTenant); got != Tenant {
		t.Errorf("line %d has the tenant %q, want %q", n, got, Tenant)
	}
	if got := attr(&e, events.ExtensionPrevHash); got != prevhash {
		t.Errorf("line %d has the prevhash %q, want %q", n, got, prevhash)
	}
}

func TestAppendWritesOnceSyncsThenReplacesHead(t *testing.T) {
	t.Parallel()
	l := open(t, newClone(t))
	var steps []string
	l.trace = func(step string) { steps = append(steps, step) }
	mustAppend(t, l, planAdded(t, "e1", "plan-1"), planAdded(t, "e2", "plan-2"))
	want := []string{"write log", "sync log", "write head.tmp", "sync head.tmp", "rename head.tmp to head", "sync directory"}
	if !slices.Equal(steps, want) {
		t.Errorf("an append of two events took the steps %q, want %q", steps, want)
	}
}

func TestAppendDoesNotChangeTheCallersEvents(t *testing.T) {
	t.Parallel()
	l := open(t, newClone(t))
	mustAppend(t, l, planAdded(t, "e1", "plan-1"))
	e := planAdded(t, "e2", "plan-1")
	mustAppend(t, l, e)
	if got := attr(e, events.ExtensionTenant); got != "set by the caller" {
		t.Errorf("Append changed the caller's tenant to %q", got)
	}
	if got := attr(e, events.ExtensionPrevHash); got != "" {
		t.Errorf("Append set the caller's prevhash to %q", got)
	}
}

// TestAReadGivesTheCallerItsOwnCopy: a caller that changes an event that Read
// gave it changes nothing that a later Read gives, and an event reads the same
// before and after the log is opened again.
func TestAReadGivesTheCallerItsOwnCopy(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	l := open(t, dir)
	mustAppend(t, l, planAdded(t, "e1", "plan-1"))
	first, _, err := l.Read(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	want := proto.Clone(first[0].Event)
	first[0].Event.Id = "changed by the caller"
	again, _, err := l.Read(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(again[0].Event, want) {
		t.Errorf("Read gave %v after the caller changed its copy, want %v", again[0].Event, want)
	}
	closeLog(t, l)
	reopened, _, err := open(t, dir).Read(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(reopened[0].Event, want) {
		t.Errorf("Read gave %v after the log was opened again, want %v", reopened[0].Event, want)
	}
}

func TestAppendRefusedByItsCheckWritesNothing(t *testing.T) {
	t.Parallel()
	l := open(t, newClone(t))
	mustAppend(t, l, planAdded(t, "e1", "plan-1"))
	refused := errors.New("plan-1 is not at version 0")
	_, err := l.Append([]*cloudeventsv1.CloudEvent{planAdded(t, "e2", "plan-2")}, func(version func(string) uint64) error {
		if version("plan-1") != 0 {
			return refused
		}
		return nil
	})
	if !errors.Is(err, refused) {
		t.Fatalf("Append returned %v, want the check's error", err)
	}
	if got := len(readLines(t, l.Dir())); got != 1 || l.Head() != 1 {
		t.Errorf("after a refused append the log has %d lines and head %d, want 1 and 1", got, l.Head())
	}
}

func TestAppendRefusesAnInvalidEventAndWritesNothing(t *testing.T) {
	t.Parallel()
	l := open(t, newClone(t))
	bad := planAdded(t, "e2", "plan-1")
	bad.Id = ""
	if _, err := l.Append([]*cloudeventsv1.CloudEvent{planAdded(t, "e1", "plan-1"), bad}, nil); err == nil {
		t.Fatal("Append accepted an event with no id")
	}
	if _, err := l.Append(nil, nil); err == nil {
		t.Fatal("Append accepted no events")
	}
	if l.Head() != 0 || len(readLines(t, l.Dir())) != 0 {
		t.Error("a refused append wrote to the log")
	}
}

func TestAFailedHeadWriteUndoesTheAppend(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	l := open(t, dir)
	mustAppend(t, l, planAdded(t, "e1", "plan-1"))
	// A directory in the place of head.tmp makes writing it fail.
	if err := os.Mkdir(filepath.Join(l.Dir(), "head.tmp"), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Append([]*cloudeventsv1.CloudEvent{planAdded(t, "e2", "plan-1")}, nil); err == nil {
		t.Fatal("Append succeeded without writing head")
	}
	if got := len(readLines(t, l.Dir())); got != 1 || l.Head() != 1 || l.Version("plan-1") != 1 {
		t.Errorf("after a failed append the log has %d lines, head %d and plan-1 at version %d, want 1, 1 and 1",
			got, l.Head(), l.Version("plan-1"))
	}
	if err := os.Remove(filepath.Join(l.Dir(), "head.tmp")); err != nil {
		t.Fatal(err)
	}
	if got := mustAppend(t, l, planAdded(t, "e3", "plan-1")); !slices.Equal(got, []uint64{2}) {
		t.Errorf("the next append got positions %v, want [2]", got)
	}
}

func TestLinesAfterTheCommittedHeadAreDroppedOnOpen(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	l := open(t, dir)
	mustAppend(t, l, planAdded(t, "e1", "plan-1"), planAdded(t, "e2", "plan-1"))
	form31 := l.Dir()
	closeLog(t, l)

	// An append that wrote its lines and never replaced head, followed by a
	// line that was cut off.
	lines := readLines(t, form31)
	f, err := openRoot(t, form31).OpenFile("log.jsonl", os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(append(append(lines[1], '\n'), []byte(`{"id":"cut`)...)); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	l = open(t, dir)
	if l.Head() != 2 || l.Version("plan-1") != 2 {
		t.Errorf("after open the head is %d and plan-1 is at version %d, want 2 and 2", l.Head(), l.Version("plan-1"))
	}
	if got := readLines(t, form31); len(got) != 2 {
		t.Errorf("after open log.jsonl has %d lines, want 2", len(got))
	}
	if got := mustAppend(t, l, planAdded(t, "e3", "plan-2")); !slices.Equal(got, []uint64{3}) {
		t.Errorf("the next append got positions %v, want [3]", got)
	}
	lines = readLines(t, form31)
	entries, _, err := l.Read(Filter{After: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got := attr(entries[0].Event, events.ExtensionPrevHash); got != hashOf(lines[1]) {
		t.Errorf("the event after the dropped lines has the prevhash %q, want the hash of line 2", got)
	}
}

func TestIndexesAreRebuiltOnOpen(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	l := open(t, dir)
	mustAppend(t, l, planAdded(t, "e1", "plan-1"), leaseGranted(t, "e2", "lease-1"))
	mustAppend(t, l, planAdded(t, "e3", "plan-2"), leaseGranted(t, "e4", "plan-1"))
	mustAppend(t, l, planAdded(t, "e5", "plan-1"))
	closeLog(t, l)

	l = open(t, dir)
	for subject, want := range map[string]uint64{"plan-1": 3, "plan-2": 1, "lease-1": 1, "plan-3": 0} {
		if got := l.Version(subject); got != want {
			t.Errorf("Version(%q) = %d, want %d", subject, got, want)
		}
	}
	for _, c := range []struct {
		name   string
		filter Filter
		want   []string
	}{
		{"all", Filter{}, []string{"1:e1", "2:e2", "3:e3", "4:e4", "5:e5"}},
		{"subject", Filter{Subject: "plan-1"}, []string{"1:e1", "4:e4", "5:e5"}},
		{"one type", Filter{Types: []string{events.TypeLeaseGranted}}, []string{"2:e2", "4:e4"}},
		{"two types", Filter{Types: []string{events.TypeLeaseGranted, events.TypePlanAdded}}, []string{"1:e1", "2:e2", "3:e3", "4:e4", "5:e5"}},
		{"subject and type", Filter{Subject: "plan-1", Types: []string{events.TypePlanAdded}}, []string{"1:e1", "5:e5"}},
		{"after", Filter{After: 3}, []string{"4:e4", "5:e5"}},
		{"subject after", Filter{Subject: "plan-1", After: 1}, []string{"4:e4", "5:e5"}},
		{"limit", Filter{Limit: 2}, []string{"1:e1", "2:e2"}},
		{"after and limit", Filter{After: 1, Limit: 2, Types: []string{events.TypePlanAdded}}, []string{"3:e3", "5:e5"}},
		{"after the head", Filter{After: 5}, []string{}},
		{"unknown subject", Filter{Subject: "plan-3"}, []string{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			entries, head, err := l.Read(c.filter)
			if err != nil {
				t.Fatal(err)
			}
			if got := ids(entries); !slices.Equal(got, c.want) || head != 5 {
				t.Errorf("Read(%+v) = %v with head %d, want %v with head 5", c.filter, got, head, c.want)
			}
		})
	}
}

// TestDirOfNamesTheDirectoryOfTheLog: DirOf gives the form31 directory that
// Open uses, from a worktree too, without opening the log, so that a form31
// command finds the socket of a run that holds the log (decision 0206).
func TestDirOfNamesTheDirectoryOfTheLog(t *testing.T) {
	t.Parallel()
	main := newClone(t)
	worktree := addWorktree(t, main)
	got, err := DirOf(t.Context(), worktree)
	if err != nil {
		t.Fatal(err)
	}
	l := open(t, main)
	defer closeLog(t, l)
	want, _ := filepath.EvalSymlinks(l.Dir())
	if got, _ = filepath.EvalSymlinks(got); got != want {
		t.Errorf("DirOf(the worktree) = %s, want %s", got, want)
	}
}
