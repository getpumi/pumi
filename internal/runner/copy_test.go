// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

// copyResult is what copyChecked returned.
type copyResult struct {
	program *checkedProgram
	sha256  string
	err     error
}

// pausedCopy is a copy of a program by copyChecked that stops in the middle:
// the program is a named pipe, so the copy reads from it until the test
// closes its writer. While it waits, the copy's file exists in dir and its
// writer is open, so the test can act inside the running copy.
//
// While a copy is paused, writeCopy holds syscall.ForkLock for writing, so no
// other test of the package can start a process until finish or the cleanup
// closes the writer. The tests that pause do nothing that starts a process or
// waits on one before they finish.
type pausedCopy struct {
	// dir is the directory of the copy, and source the directory of the
	// program, whose name is "adapter".
	dir, source *os.Root
	// writer is the writer of the named pipe, and done receives the result of
	// copyChecked.
	writer *os.File
	done   chan copyResult
}

// copyWait bounds each wait of a test on a paused copy, so that a copy that
// fails or stops before the step the test waits for fails the test with
// copyChecked's error instead of holding it until the timeout of go test.
const copyWait = time.Minute

// startPausedCopy starts copyChecked on a named pipe and returns once the
// copy's file exists, which writeCopy creates after it has taken
// syscall.ForkLock and before it reads the program. It fails the test when
// copyChecked returns before then.
func startPausedCopy(t *testing.T) *pausedCopy {
	t.Helper()
	sourceDir, dir := t.TempDir(), t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(sourceDir, "adapter"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := &pausedCopy{source: openRoot(t, sourceDir), dir: openRoot(t, dir), done: make(chan copyResult, 1)}
	go func() {
		program, sum, err := copyChecked(dir, filepath.Join(sourceDir, "adapter"))
		p.done <- copyResult{program: program, sha256: sum, err: err}
	}()
	t.Cleanup(func() {
		if p.writer != nil {
			_ = p.writer.Close()
		}
		if r := p.result(t); r.program != nil {
			r.program.close()
		}
	})
	// A non-blocking open of a named pipe for writing fails with ENXIO
	// until copyChecked has opened it for reading.
	p.wait(t, func() bool {
		w, err := p.source.OpenFile("adapter", os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err != nil && !errors.Is(err, syscall.ENXIO) {
			t.Fatal(err)
		}
		p.writer = w
		return w != nil
	})
	p.wait(t, func() bool {
		_, err := p.dir.Lstat(copyName)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		return err == nil
	})
	return p
}

// wait waits until step reports true, and fails the test when copyChecked
// returns first, or when copyWait passes.
func (p *pausedCopy) wait(t *testing.T, step func() bool) {
	t.Helper()
	for deadline := time.Now().Add(copyWait); !step(); time.Sleep(time.Millisecond) {
		select {
		case r := <-p.done:
			p.done <- r
			t.Fatalf("copyChecked returned before the copy paused: %v", r.err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("the copy did not pause within %v", copyWait)
		}
	}
}

// result returns what copyChecked returned, and keeps it for a later call.
func (p *pausedCopy) result(t *testing.T) copyResult {
	t.Helper()
	select {
	case r := <-p.done:
		p.done <- r
		return r
	case <-time.After(copyWait):
		t.Fatalf("copyChecked did not return within %v after the writer of the named pipe was closed", copyWait)
		return copyResult{}
	}
}

// finish writes program to the named pipe, closes its writer, so that the copy
// reads to the end, and returns what copyChecked returned. The cleanup of
// startPausedCopy closes the program that finish returns.
func (p *pausedCopy) finish(t *testing.T, program []byte) copyResult {
	t.Helper()
	if _, err := p.writer.Write(program); err != nil {
		t.Fatal(err)
	}
	if err := p.writer.Close(); err != nil {
		t.Fatal(err)
	}
	p.writer = nil
	return p.result(t)
}

// TestTheForkLockIsHeldWhileTheCopyIsWritten: while the writer of the copy is
// open, syscall.ForkLock is held for writing, so no process that another
// goroutine starts can inherit the writer and make the start of the copy fail
// with ETXTBSY (decision 0679, getpumi/pumi#365).
//
// It does not run in parallel, because it reads the state of syscall.ForkLock,
// which every copy and every start of a process in the package takes.
//
// Verifies: CST-001
func TestTheForkLockIsHeldWhileTheCopyIsWritten(t *testing.T) {
	p := startPausedCopy(t)
	if syscall.ForkLock.TryRLock() {
		syscall.ForkLock.RUnlock()
		t.Error("a process could be started while the writer of the copy is open")
	}
	if r := p.finish(t, []byte("program")); r.err != nil {
		t.Fatal(r.err)
	}
	if !syscall.ForkLock.TryRLock() {
		t.Fatal("syscall.ForkLock is still held after the copy")
	}
	syscall.ForkLock.RUnlock()
}

// TestTheHashIsOfTheCopyWhenTheSourceChanges: when the file at the program's
// path is replaced during the copy, the SHA-256 that copyChecked returns is
// that of the bytes it copied, which are the bytes that are started, and not
// that of the file at the path or of a second read of the program
// (decision 0679, getpumi/pumi#365).
//
// Verifies: CST-001
func TestTheHashIsOfTheCopyWhenTheSourceChanges(t *testing.T) {
	t.Parallel()
	p := startPausedCopy(t)
	if err := p.source.WriteFile("other", []byte("another program"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.source.Rename("other", "adapter"); err != nil {
		t.Fatal(err)
	}
	program := []byte("the program that was copied")
	r := p.finish(t, program)
	if r.err != nil {
		t.Fatal(r.err)
	}
	want := sha256.Sum256(program)
	if r.sha256 != hex.EncodeToString(want[:]) {
		t.Errorf("the SHA-256 is %s, want %s, that of the bytes copied", r.sha256, hex.EncodeToString(want[:]))
	}
	copied, err := p.dir.ReadFile(copyName)
	if err != nil {
		t.Fatal(err)
	}
	if string(copied) != string(program) {
		t.Errorf("the copy holds %q, want %q", copied, program)
	}
}

// TestTheCopyIsRemovedWhenItsHashFails: when the read that hashes the copy
// fails, copyChecked returns the error and removes the copy's name from its
// directory (decision 0679, getpumi/pumi#365). The test makes the read fail by
// putting a directory at the copy's name during the copy: writeCopy opens the
// read-only descriptor of the copy by its name, so the copy that is opened and
// hashed is that directory, and its read fails with EISDIR.
//
// Verifies: CST-001
func TestTheCopyIsRemovedWhenItsHashFails(t *testing.T) {
	t.Parallel()
	p := startPausedCopy(t)
	if err := p.dir.Remove(copyName); err != nil {
		t.Fatal(err)
	}
	if err := p.dir.Mkdir(copyName, 0o700); err != nil {
		t.Fatal(err)
	}
	r := p.finish(t, []byte("program"))
	if r.err == nil {
		t.Fatal("copyChecked hashed a directory without an error")
	}
	if !errors.Is(r.err, syscall.EISDIR) {
		t.Errorf("the error is %v, want EISDIR from the read that hashes the copy", r.err)
	}
	if r.program != nil {
		t.Error("copyChecked returned a program with its error")
	}
	if _, err := p.dir.Lstat(copyName); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the copy's name is left after the failed hash (%v)", err)
	}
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
