// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package quote_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"getpumi.dev/pumi/internal/runner/quote"
)

// quoteDir writes a workspace with a Go file and the directory of pumi-quote
// beside it, with a handoff document, and returns the program's path.
func quoteDir(t *testing.T) (program, workspace string) {
	t.Helper()
	root := t.TempDir()
	workspace = filepath.Join(root, "work")
	if err := os.MkdirAll(filepath.Join(workspace, "cmd"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "cmd", "a.go"), []byte(goSource), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "quote")
	handoff := "# Handoff\n\n## Epic narrative\n\nJudges quote units.\n"
	if err := quote.WriteDir(dir, quote.Setup{Program: os.Args[0], Workspace: workspace, Handoff: handoff}); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "pumi-quote"), workspace
}

// Verifies: QIX-005, QIX-006, QIX-007
func TestPumiQuotePrintsTheIndexAndAUnit(t *testing.T) {
	t.Parallel()
	program, workspace := quoteDir(t)
	if info, err := os.Lstat(program); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("pumi-quote is not a link to the program: %v %v", info, err)
	}
	// Paths are read from the workspace's root, wherever the judge is.
	run := func(_ string, args ...string) (string, int) {
		var out, errOut bytes.Buffer
		code := quote.Main(t.Context(), program, args, &out, &errOut)
		return out.String() + errOut.String(), code
	}
	out, code := run(filepath.Join(workspace, "cmd"), "index", "cmd/a.go")
	if code != 0 || !strings.Contains(out, "f/2/1") || !strings.Contains(out, "6-6") || !strings.Contains(out, "parser go") {
		t.Fatalf("pumi-quote index gave %d:\n%s", code, out)
	}
	if out, code = run(workspace, "show", "cmd/a.go", "f/2/1"); code != 0 || strings.TrimSpace(out) != "return err" {
		t.Fatalf("pumi-quote show gave %d: %q", code, out)
	}
	if out, code = run(workspace, "show", "cmd/a.go", "nothing"); code != 1 || !strings.Contains(out, `no unit "nothing"`) {
		t.Fatalf("pumi-quote show of a missing unit gave %d: %q", code, out)
	}
	if out, code = run(workspace, "index", "../x"); code != 1 {
		t.Fatalf("pumi-quote index of a path outside the workspace gave %d: %q", code, out)
	}
	if out, code = run(workspace, "index", "--handoff"); code != 0 || !strings.Contains(out, "Handoff/Epic narrative/1") {
		t.Fatalf("pumi-quote index --handoff gave %d:\n%s", code, out)
	}
	if out, code = run(workspace, "show", "--handoff", "Handoff/Epic narrative/1"); code != 0 || strings.TrimSpace(out) != "Judges quote units." {
		t.Fatalf("pumi-quote show --handoff gave %d: %q", code, out)
	}
	if info, err := os.Stat(filepath.Join(filepath.Dir(program), "handoff.md")); err != nil || info.Mode().Perm()&0o222 != 0 {
		t.Fatalf("the handoff document is %v, %v, want read-only", info, err)
	}
}
