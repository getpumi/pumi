// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
)

// executableMode is the mode of the fake adapter that logs whether the path
// that its own program finds for it, os.Executable, names a file that exists,
// as the hook of an adapter that looks up its own path needs.
const executableMode = "executable"

// otherProgram returns a shell script that creates the file marker, which
// stands for another program than the one that the runner checked.
func otherProgram(marker string) []byte {
	return []byte("#!/bin/sh\n: > '" + marker + "'\n")
}

// replaceByRename replaces the file at path with a new file that holds script,
// as an update that renames a new file over the old one does.
func replaceByRename(path string, script []byte) error {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	name := filepath.Base(path)
	if err := root.WriteFile(name+".new", script, 0o700); err != nil {
		return err
	}
	return root.Rename(name+".new", name)
}

// rewriteInPlace truncates the file at path and writes script into it, so
// that its inode stays the same.
func rewriteInPlace(path string, script []byte) error {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	f, err := root.OpenFile(filepath.Base(path), os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	if _, err := f.Write(script); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// checkOtherProgramDidNotRun fails the test when the file marker exists.
func checkOtherProgramDidNotRun(t *testing.T, marker string) {
	t.Helper()
	if _, err := os.Stat(marker); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the other program ran: the marker %s is there (stat: %v)", marker, err)
	}
}

// TestTheStartedProgramIsTheCheckedOne: the program that the runner starts is
// the one whose SHA-256 it checked, whether the file at its path is replaced
// while the runner waits or rewritten in place before it starts.
//
// Verifies: CST-001
func TestTheStartedProgramIsTheCheckedOne(t *testing.T) {
	t.Parallel()
	t.Run("the forge adapter of a read, replaced during the wait", func(t *testing.T) {
		t.Parallel()
		// The wait is as long as the test lets it be: the fixture's availability
		// hook ends it, after the swap.
		f := reviewsFixture(t, `{"headCommit":"h2"}`, true)
		// The test replaces the file, so the forge adapter's copy is its own.
		f.cfg.Forge.Path = ownAdapterCopy(t, "forge-adapter")
		f.cfg.CheckInterval = time.Hour
		marker := filepath.Join(t.TempDir(), "ran")
		swapped := false
		// The service holds its lock when it calls the hook, so the hook reads
		// the log directly. The swap waits for the runner's check, which the log
		// says, so that it comes during the wait and not before, and the wait ends
		// only after it.
		f.service.availableWhen = func() bool {
			log := string(f.service.logs)
			if !swapped && strings.Contains(log, "runs the invocation") {
				if strings.Contains(log, startedAt) {
					t.Error("the adapter had started when the file was replaced, which is no swap during the wait")
				}
				swapped = true
				if err := replaceByRename(f.cfg.Forge.Path, otherProgram(marker)); err != nil {
					t.Error(err)
				}
			}
			return swapped
		}
		f.checkCheckedProgramRan(t, marker, &swapped)
	})
	t.Run("the harness adapter of an agent run, rewritten in place", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, "success")
		// The test rewrites the file, so the copy is its own.
		adapter := ownAdapterCopy(t, "adapter")
		f.cfg.Adapters[fakeAdapterName] = Adapter{Path: adapter, SHA256: fakeAdapterHash(t)}
		marker := filepath.Join(t.TempDir(), "ran")
		rewritten := false
		// The runner opens the gateway after it checked the adapter, before it
		// starts it.
		f.gateway.onOpen = func() {
			rewritten = true
			if err := rewriteInPlace(adapter, otherProgram(marker)); err != nil {
				t.Error(err)
			}
		}
		f.checkCheckedProgramRan(t, marker, &rewritten)
	})
}

// checkCheckedProgramRan runs the fixture's invocation, in which the file at
// the program's path is changed when *changed is set, and fails the test unless
// it was changed, the invocation succeeded as its adapter's mode says, the other
// program that created marker did not run and the log names the pinned SHA-256.
func (f *fixture) checkCheckedProgramRan(t *testing.T, marker string, changed *bool) {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	if _, err := RunOne(ctx, f.cfg); err != nil {
		t.Fatalf("RunOne: %v", err)
	}
	report := f.service.report(t)
	log := f.service.log()
	if !*changed {
		t.Fatalf("the file was not changed; the log is\n%s", log)
	}
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Errorf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), log)
	}
	checkOtherProgramDidNotRun(t, marker)
	if !strings.Contains(log, "SHA-256 "+fakeAdapterHash(t)) {
		t.Errorf("the log does not name the pinned SHA-256; it is\n%s", log)
	}
}

// TestTheCopyIsStartedByItsName: the adapter is started by the name of its copy,
// so that a program that looks up its own path finds a file, and so that a script
// that its interpreter opens by path starts.
//
// Verifies: CST-001
func TestTheCopyIsStartedByItsName(t *testing.T) {
	t.Parallel()
	t.Run("the adapter finds its own path", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, executableMode)
		adapter := copyAdapter(t, "adapter")
		f.cfg.Adapters[fakeAdapterName] = Adapter{Path: adapter, SHA256: fakeAdapterHash(t)}
		report := f.runOne(t)
		log := f.service.log()
		if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
			t.Fatalf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), log)
		}
		if !strings.Contains(log, fakeAdapterPrefix+"its executable ") || !strings.Contains(log, " exists true\n") {
			t.Errorf("the path that the adapter finds for itself names no file; the log is\n%s", log)
		}
	})
	t.Run("an adapter that is a script", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, "success")
		script := []byte("#!/bin/sh\nexec '" + testExecutable(t) + "' \"$@\"\n")
		dir := t.TempDir()
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = root.Close() }()
		if err := root.WriteFile("adapter.sh", script, 0o700); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(script)
		f.cfg.Adapters[fakeAdapterName] = Adapter{Path: filepath.Join(dir, "adapter.sh"), SHA256: hex.EncodeToString(sum[:])}
		report := f.runOne(t)
		if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
			t.Errorf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), f.service.log())
		}
	})
}

// modeProblems returns what is wrong with the modes of the invocation's
// directory in workDir and of the copy in it: the directory is for the runner's
// user alone, and nobody can write the copy.
func modeProblems(workDir string) []string {
	dirs, err := filepath.Glob(filepath.Join(workDir, "invocation-*"))
	if err != nil || len(dirs) != 1 {
		return []string{fmt.Sprintf("the invocation's directory is not found: %v, %v", dirs, err)}
	}
	var problems []string
	for path, want := range map[string]os.FileMode{dirs[0]: 0o700, filepath.Join(dirs[0], copyName): 0o500} {
		info, err := os.Stat(path)
		if err != nil {
			problems = append(problems, err.Error())
		} else if info.Mode().Perm() != want {
			problems = append(problems, fmt.Sprintf("%s has the mode %v, want %v", path, info.Mode().Perm(), want))
		}
	}
	return problems
}

// TestTheCopyIsPrivateAndCannotBeWritten: the copy is in the invocation's
// directory, which only the runner's user can read, with a mode that no one can
// write, while the adapter is started.
//
// Verifies: CST-001
func TestTheCopyIsPrivateAndCannotBeWritten(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "success")
	var problems []string
	// The runner opens the gateway after it checked the adapter and made the
	// copy, before it starts it.
	f.gateway.onOpen = func() { problems = modeProblems(f.cfg.WorkDir) }
	f.runOne(t)
	if len(problems) > 0 {
		t.Errorf("%q", problems)
	}
}

// openCopies returns the files under dir that the test process holds open, as
// the links in /proc/self/fd name them, a deleted file with its mark.
func openCopies(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	var open []string
	for _, e := range entries {
		// A descriptor can close between the listing and the read.
		target, err := os.Readlink(filepath.Join("/proc/self/fd", e.Name()))
		if err == nil && strings.HasPrefix(target, dir+string(filepath.Separator)) {
			open = append(open, target)
		}
	}
	return open
}

// TestNoCopyOfTheProgramIsLeft: after an invocation that succeeded, one whose
// adapter failed, one whose program differs at the check and one that was
// cancelled before its adapter started, the runner holds no copy of the program
// open and its work directory is empty.
//
// Verifies: CST-001
func TestNoCopyOfTheProgramIsLeft(t *testing.T) {
	t.Parallel()
	check := func(t *testing.T, f *fixture) {
		t.Helper()
		if open := openCopies(t, f.cfg.WorkDir); len(open) > 0 {
			t.Errorf("the runner holds %q open", open)
		}
		checkEmpty(t, f.cfg.WorkDir)
	}
	t.Run("an invocation that succeeds", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, "success")
		if report := f.runOne(t); report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
			t.Fatalf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), f.service.log())
		}
		check(t, f)
	})
	t.Run("an adapter that exits with a failure status", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, "exit 3")
		if report := f.runOne(t); report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
			t.Fatalf("the outcome is %v, want failed; the log is\n%s", report.GetOutcome(), f.service.log())
		}
		check(t, f)
	})
	t.Run("a program that differs at the check", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, "success")
		f.cfg.Adapters[fakeAdapterName] = Adapter{Path: copyAdapter(t, "adapter"), SHA256: strings.Repeat("0", 64)}
		if report := f.runOne(t); report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
			t.Fatalf("the outcome is %v, want failed; the log is\n%s", report.GetOutcome(), f.service.log())
		}
		f.checkNotStarted(t)
		check(t, f)
	})
	t.Run("a cancel while the runner waits before a read", func(t *testing.T) {
		t.Parallel()
		f := readFixture(t, passedAndPending)
		f.cfg.CheckInterval = time.Hour
		f.service.cancelAt = 2
		ctx, stop := context.WithTimeout(t.Context(), time.Minute)
		defer stop()
		if _, err := RunOne(ctx, f.cfg); err != nil {
			t.Fatalf("RunOne: %v", err)
		}
		if report := f.service.report(t); report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED {
			t.Fatalf("the outcome is %v, want cancelled", report.GetOutcome())
		}
		f.checkNotStarted(t)
		check(t, f)
	})
}

// TestTheCopyDoesNotHoldTheProgramInMemory: copyChecked copies a large program
// and hashes the copy without holding the whole program in the runner's
// memory, so that the copy of every invocation stays fast for a program as
// large as the test binary under -race (getpumi/pumi#360). The hash is the
// program's.
//
// It does not run in parallel, because it counts the bytes that the whole
// process allocates while it copies.
//
// Verifies: CST-001
func TestTheCopyDoesNotHoldTheProgramInMemory(t *testing.T) {
	const size = 16 << 20
	program := make([]byte, size)
	if _, err := rand.Read(program); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "adapter")
	if err := os.WriteFile(path, program, 0o600); err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256(program)
	work := t.TempDir()
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	p, got, err := copyChecked(work, path)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	if got != hex.EncodeToString(want[:]) {
		t.Errorf("the SHA-256 is %s, want %s", got, hex.EncodeToString(want[:]))
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > size/4 {
		t.Errorf("copyChecked allocated %d bytes for a program of %d bytes, want at most %d", allocated, size, size/4)
	}
	copied, err := os.ReadFile(p.copyPath)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(copied) != want {
		t.Error("the copy differs from the program")
	}
}
