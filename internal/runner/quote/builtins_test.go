// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package quote_test

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"form31.dev/form31/internal/runner/quote"
)

var update = flag.Bool("update", false, "write the built parser modules to wasm/")

// Verifies: QIX-002
// Slow: it builds the three parser modules with the go command, a few
// seconds when the build cache is cold.
func TestTheCommittedParsersAreCurrent(t *testing.T) {
	t.Parallel()
	for _, name := range quote.Builtins {
		built := buildModule(t, filepath.Join("wasm", name), "-trimpath", "-buildvcs=false", "-ldflags=-s")
		if *update {
			if err := os.WriteFile(filepath.Join("wasm", name+".wasm"), built, 0o600); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if !bytes.Equal(built, quote.Builtin(name).Module) {
			t.Errorf("the committed wasm/%s.wasm is not what its build gives; run make parsers", name)
		}
	}
}

// buildModule builds the package in the directory pkg, relative to this one,
// as a WebAssembly module for wasip1 with the build flags, and returns it.
// The go command gets constant arguments: the output file and the flags reach
// it in GOFLAGS, and the package is the working directory.
func buildModule(t *testing.T, pkg string, flags ...string) []byte {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.CommandContext(t.Context(), "go", "build", ".")
	cmd.Dir = pkg
	goflags := append([]string{"-o=" + filepath.Join(dir, "module.wasm"), "-buildvcs=false"}, flags...)
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0", "GOFLAGS="+strings.Join(goflags, " "))
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building %s failed: %v\n%s", pkg, err, b)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	built, err := root.ReadFile("module.wasm")
	if err != nil {
		t.Fatal(err)
	}
	return built
}
