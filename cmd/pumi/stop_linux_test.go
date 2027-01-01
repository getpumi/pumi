// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"getpumi.dev/pumi/internal/kernel"
)

// TestAStopWhileThePartsStartIsNoError: a stop that kills the git that the
// kernel's part runs while it starts is a stop, not an error. The git waits at
// a named pipe in the place of the repository's configuration, so the stop always meets it.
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
		done <- runKernel(ctx, kernel.Config{}, git, filepath.Join(dir, "pumi.txtpb"), "main", io.Discard)
	}()
	// The open returns once git has opened the pipe to read it.
	w, err := gitDir.OpenFile("config", os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	err = <-done
	_ = w.Close()
	if !errors.Is(err, context.Canceled) {
		t.Errorf("runKernel = %v after a stop, want context.Canceled", err)
	}
}
