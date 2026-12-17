// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestTheCopyDoesNotPassThroughTheRunnersMemory: copyChecked copies a large
// program and hashes the copy without holding the program in the runner's
// memory, so that the copy of every invocation stays fast for a program as
// large as the test binary under -race (getpumi/pumi#360). The hash is the
// program's.
//
// It does not run in parallel, because it counts the bytes that the whole
// process allocates while it copies.
//
// Verifies: CST-001
func TestTheCopyDoesNotPassThroughTheRunnersMemory(t *testing.T) {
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
