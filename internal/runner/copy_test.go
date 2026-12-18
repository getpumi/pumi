// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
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
type pausedCopy struct {
	// dir is the directory of the copy, and source the directory of the
	// program, whose name is "adapter".
	dir, source *os.Root
	// writer is the writer of the named pipe, and done receives the result of
	// copyChecked.
	writer *os.File
	done   chan copyResult
}

// startPausedCopy starts copyChecked on a named pipe and returns once the
// copy's file exists, which writeCopy creates after it has taken
// syscall.ForkLock and before it reads the program.
func startPausedCopy(t *testing.T) *pausedCopy {
	t.Helper()
	sourceDir, dir := t.TempDir(), t.TempDir()
	path := filepath.Join(sourceDir, "adapter")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	p := &pausedCopy{done: make(chan copyResult, 1)}
	var err error
	if p.source, err = os.OpenRoot(sourceDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.source.Close() })
	if p.dir, err = os.OpenRoot(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.dir.Close() })
	go func() {
		program, sum, err := copyChecked(dir, path)
		p.done <- copyResult{program: program, sha256: sum, err: err}
	}()
	// The open of a named pipe for writing returns once copyChecked has
	// opened it for reading.
	if p.writer, err = p.source.OpenFile("adapter", os.O_WRONLY, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = p.writer.Close()
		if r := <-p.done; r.program != nil {
			r.program.close()
		}
	})
	for {
		if _, err := p.dir.Lstat(copyName); err == nil {
			return p
		} else if !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
}

// finish writes program to the named pipe, closes its writer, so that the copy
// reads to the end, and returns what copyChecked returned. The program that
// finish returns is closed when the test ends.
func (p *pausedCopy) finish(t *testing.T, program []byte) copyResult {
	t.Helper()
	if _, err := p.writer.Write(program); err != nil {
		t.Fatal(err)
	}
	if err := p.writer.Close(); err != nil {
		t.Fatal(err)
	}
	r := <-p.done
	p.done <- copyResult{}
	if r.program != nil {
		t.Cleanup(r.program.close)
	}
	return r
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
// putting a directory at the copy's name during the copy, so that the copy
// that is opened and hashed is that directory.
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
	if r.program != nil {
		t.Error("copyChecked returned a program with its error")
	}
	if _, err := p.dir.Lstat(copyName); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the copy's name is left after the failed hash (%v)", err)
	}
}
