// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"form31.dev/form31/internal/kernel"
)

// TestAStopWhileThePartsStartIsNoError: a stop that kills the git that the
// kernel's part runs while it starts is a stop, not an error. The git waits at
// a named pipe in the place of the repository's configuration, so the stop
// always meets it.
func TestAStopWhileThePartsStartIsNoError(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	gitDir, err := os.OpenRoot(filepath.Join(dir, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gitDir.Close() })
	if err := gitDir.Remove("config"); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, ".git", "config"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	git := clone{dir: dir, env: os.Environ()}
	done := make(chan error, 1)
	go func() {
		done <- runKernel(ctx, kernel.Config{}, git, filepath.Join(dir, "form31.txtpb"), "main", io.Discard)
	}()
	w := openForReader(t, gitDir, "config", done)
	cancel()
	select {
	case err = <-done:
	case <-time.After(commandWait):
		t.Fatal("runKernel did not return after the stop")
	}
	_ = w.Close()
	if !errors.Is(err, context.Canceled) {
		t.Errorf("runKernel = %v after a stop, want context.Canceled", err)
	}
}

// openForReader opens the named pipe name of root to write once a process has
// opened it to read, and fails the test when done gives an error before that.
func openForReader(t *testing.T, root *os.Root, name string, done <-chan error) *os.File {
	t.Helper()
	deadline := time.Now().Add(commandWait)
	for {
		// The open fails with ENXIO while no process reads the pipe.
		w, err := root.OpenFile(name, os.O_WRONLY|syscall.O_NONBLOCK, 0)
		if err == nil {
			return w
		}
		if !errors.Is(err, syscall.ENXIO) || time.Now().After(deadline) {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			t.Fatalf("runKernel returned %v before its git read the configuration", err)
		case <-time.After(5 * time.Millisecond):
		}
	}
}
