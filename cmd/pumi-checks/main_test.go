// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"

	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/shared"
)

// files is the content of a tree by path.
type files map[string]string

// gitIn runs cmd, a git command with constant arguments, in dir with stdin on
// its standard input, and returns its standard output without the last
// newline.
func gitIn(t *testing.T, dir string, cmd *exec.Cmd, stdin string) string {
	t.Helper()
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Pumi", "GIT_AUTHOR_EMAIL=pumi@pumi.invalid",
		"GIT_COMMITTER_NAME=Pumi", "GIT_COMMITTER_EMAIL=pumi@pumi.invalid")
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = strings.NewReader(stdin), &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s: %v: %s", strings.Join(cmd.Args, " "), err, stderr.String())
	}
	return strings.TrimSuffix(stdout.String(), "\n")
}

// writeFiles replaces the files of the workspace dir, but its .git, with
// content.
func writeFiles(t *testing.T, dir string, content files) {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != ".git" {
			if err := root.RemoveAll(e.Name()); err != nil {
				t.Fatal(err)
			}
		}
	}
	for p, text := range content {
		if err := root.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := root.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// workspace makes a workspace as the runner makes one: a directory with the
// files of the head tree, whose .git holds one commit of the head tree on
// main and the ref refs/pumi/base, which points at the base tree. It
// returns the directory and the names of the base and head trees.
func workspace(t *testing.T, base, head files) (dir, baseTree, headTree string) {
	t.Helper()
	dir = t.TempDir()
	ctx := t.Context()
	gitIn(t, dir, exec.CommandContext(ctx, "git", "init", "--quiet", "--template=", "--initial-branch=main"), "")
	writeFiles(t, dir, base)
	gitIn(t, dir, exec.CommandContext(ctx, "git", "add", "--all"), "")
	baseTree = gitIn(t, dir, exec.CommandContext(ctx, "git", "write-tree"), "")
	gitIn(t, dir, exec.CommandContext(ctx, "git", "update-ref", "--stdin"), "update refs/pumi/base "+baseTree+"\n")
	writeFiles(t, dir, head)
	gitIn(t, dir, exec.CommandContext(ctx, "git", "add", "--all"), "")
	headTree = gitIn(t, dir, exec.CommandContext(ctx, "git", "write-tree"), "")
	// The commit is written from its text on standard input, so that the
	// arguments of git stay constant (gosec G204).
	const who = "Pumi <pumi@pumi.invalid> 0 +0000"
	commit := gitIn(t, dir, exec.CommandContext(ctx, "git", "hash-object", "-t", "commit", "-w", "--stdin"),
		"tree "+headTree+"\nauthor "+who+"\ncommitter "+who+"\n\nThe input tree of the invocation\n")
	gitIn(t, dir, exec.CommandContext(ctx, "git", "update-ref", "--stdin"), "update refs/heads/main "+commit+"\n")
	return dir, baseTree, headTree
}

// invocation returns the line that the runner writes to a check program.
func invocation(t *testing.T, dir string, in *harnessv1alpha1.Input) string {
	t.Helper()
	line, err := protojson.Marshal(&harnessv1alpha1.Invocation{
		Invocation: "p1/1", IdempotencyKey: "p1/1",
		Component: &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "checks"},
		Input:     in, Role: harnessv1alpha1.Role_ROLE_GATE, Workspace: dir,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(line) + "\n"
}

// outcome is what a run of the check program wrote.
type outcome struct {
	status harnessv1alpha1.Result_Status
	out    *workflowv1alpha1.CheckingOutput
	stderr string
}

// check runs the check program on the line of the invocation and returns the
// result that it wrote.
func check(t *testing.T, line string) outcome {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if err := run(t.Context(), nil, strings.NewReader(line), &stdout, &stderr); err != nil {
		t.Fatalf("run() = %v; stderr: %s", err, stderr.String())
	}
	if n := strings.Count(strings.TrimSuffix(stdout.String(), "\n"), "\n"); n != 0 {
		t.Fatalf("the program wrote %d lines, want one: %q", n+1, stdout.String())
	}
	var l harnessv1alpha1.Line
	if err := protojson.Unmarshal(stdout.Bytes(), &l); err != nil {
		t.Fatalf("the program's line %q does not parse: %v", stdout.String(), err)
	}
	res := l.GetResult()
	if res == nil {
		t.Fatalf("the program's line %q has no result", stdout.String())
	}
	o := outcome{status: res.GetStatus(), out: &workflowv1alpha1.CheckingOutput{}, stderr: stderr.String()}
	if res.GetOutput() != "" {
		if err := protojson.Unmarshal([]byte(res.GetOutput()), o.out); err != nil {
			t.Fatalf("the output %q does not parse: %v", res.GetOutput(), err)
		}
	}
	return o
}

// inputOf returns the input of a check of the workspace trees with the
// project's checks.
func inputOf(base, head string, pc *harnessv1alpha1.ProjectChecks) *harnessv1alpha1.Input {
	return &harnessv1alpha1.Input{Repo: "r", Tree: head, BaseTree: base, Task: "run-checks", ProjectChecks: pc}
}

func TestVersion(t *testing.T) {
	var stdout bytes.Buffer
	if err := run(t.Context(), []string{"--version"}, strings.NewReader(""), &stdout, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if want := "pumi-checks " + shared.Version() + "\n"; stdout.String() != want {
		t.Errorf("--version wrote %q, want %q", stdout.String(), want)
	}
}

// Verifies: BAS-001
func TestEveryCommandPasses(t *testing.T) {
	dir, base, head := workspace(t, files{"a.txt": "a"}, files{"a.txt": "b"})
	pc := &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"echo built", "echo tested"}}
	got := check(t, invocation(t, dir, inputOf(base, head, pc)))
	if got.status != harnessv1alpha1.Result_STATUS_COMPLETED {
		t.Fatalf("the status is %v, want completed; stderr: %s", got.status, got.stderr)
	}
	v := got.out.GetVerifyPassed()
	if !v.GetValue() || v.GetTree() != head || v.GetGateVersion() != shared.Version() {
		t.Errorf("verify.passed = %v, want true for %s with the gate version %s", v, head, shared.Version())
	}
	if !strings.Contains(got.stderr, "built") || !strings.Contains(got.stderr, "tested") {
		t.Errorf("the log %q does not hold the output of the commands", got.stderr)
	}
	if len(got.out.GetFindings()) != 0 {
		t.Errorf("findings = %q, want none", got.out.GetFindings())
	}
}

// Verifies: BAS-001
func TestACommandThatFailsStopsTheRest(t *testing.T) {
	dir, base, head := workspace(t, files{"a.txt": "a"}, files{"a.txt": "b"})
	pc := &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"echo built", "echo boom; exit 2", "touch ran-third"}}
	got := check(t, invocation(t, dir, inputOf(base, head, pc)))
	if v := got.out.GetVerifyPassed(); v.GetValue() || v.GetTree() != head || v.GetGateVersion() != shared.Version() {
		t.Errorf("verify.passed = %v, want false for %s with the gate version", v, head)
	}
	if _, err := os.Stat(filepath.Join(dir, "ran-third")); err == nil {
		t.Error("the command after the failing one ran")
	}
	findings := strings.Join(got.out.GetFindings(), "\n")
	for _, want := range []string{"echo boom; exit 2", "status 2", "boom"} {
		if !strings.Contains(findings, want) {
			t.Errorf("the findings %q do not hold %q", findings, want)
		}
	}
	if len(got.out.GetFindings()) != 1 || strings.Contains(findings, "touch ran-third") {
		t.Errorf("findings = %q, want one, for the failing command", got.out.GetFindings())
	}
}

// Verifies: BAS-001
func TestAFindingHoldsTheLast40LinesOfTheOutput(t *testing.T) {
	dir, base, head := workspace(t, files{"a.txt": "a"}, files{"a.txt": "b"})
	pc := &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"for i in $(seq 1 100); do echo line $i; done; exit 1"}}
	got := check(t, invocation(t, dir, inputOf(base, head, pc)))
	findings := strings.Join(got.out.GetFindings(), "\n")
	if !strings.Contains(findings, "line 100\n") && !strings.HasSuffix(findings, "line 100") {
		t.Errorf("the finding %q does not end with the last line", findings)
	}
	if !strings.Contains(findings, "line 61\n") || strings.Contains(findings, "line 60\n") {
		t.Errorf("the finding %q does not hold exactly the last 40 lines", findings)
	}
}

// Verifies: BAS-001
func TestNoCheckCommandsIsNotAPass(t *testing.T) {
	dir, base, head := workspace(t, files{"a.txt": "a"}, files{"a.txt": "b"})
	got := check(t, invocation(t, dir, inputOf(base, head, &harnessv1alpha1.ProjectChecks{})))
	if v := got.out.GetVerifyPassed(); v.GetValue() {
		t.Errorf("verify.passed = %v, want false with no check commands", v)
	}
	if findings := strings.Join(got.out.GetFindings(), "\n"); !strings.Contains(findings, "no check commands") {
		t.Errorf("the findings %q do not say that the project has no check commands", findings)
	}
}

// Verifies: BAS-001
func TestAnUnknownTaskFails(t *testing.T) {
	dir, base, head := workspace(t, files{"a.txt": "a"}, files{"a.txt": "b"})
	in := inputOf(base, head, &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"echo x"}})
	in.Task = "archive-change"
	got := check(t, invocation(t, dir, in))
	if got.status != harnessv1alpha1.Result_STATUS_FAILED || !strings.Contains(got.stderr, "archive-change") {
		t.Errorf("status %v, log %q, want failed, naming the task", got.status, got.stderr)
	}
}

// protectedOf runs the check program with the protected paths and the
// archived change on the workspace of base and head, with a command that
// passes, and returns what it reported as paths.protected.
func protectedOf(t *testing.T, base, head files, protected []string, archived string) outcome {
	t.Helper()
	dir, baseTree, headTree := workspace(t, base, head)
	pc := &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"echo ok"}, ProtectedPaths: protected, ArchivedChange: archived}
	return check(t, invocation(t, dir, inputOf(baseTree, headTree, pc)))
}

// Verifies: BAS-002
func TestAProtectedFileIsEdited(t *testing.T) {
	base := files{"AGENTS.md": "a", "internal/kernel/run.go": "a", ".github/workflows/ci.yml": "a"}
	head := files{"AGENTS.md": "b", "internal/kernel/run.go": "b", ".github/workflows/ci.yml": "a"}
	dir, baseTree, headTree := workspace(t, base, head)
	pc := &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"echo ok"}, ProtectedPaths: []string{"AGENTS.md", ".github/**"}}
	got := check(t, invocation(t, dir, inputOf(baseTree, headTree, pc)))
	p := got.out.GetPathsProtected()
	if !slices.Equal(p.GetValue(), []string{"AGENTS.md"}) || p.GetBaseTree() != baseTree || p.GetHeadTree() != headTree {
		t.Errorf("paths.protected = %v, want AGENTS.md for %s and %s", p, baseTree, headTree)
	}
	if findings := strings.Join(got.out.GetFindings(), "\n"); !strings.Contains(findings, "AGENTS.md") {
		t.Errorf("the findings %q do not name the protected path", findings)
	}
}

// Verifies: BAS-002
func TestAProtectedFileIsDeletedOrAdded(t *testing.T) {
	got := protectedOf(t, files{".github/workflows/ci.yml": "a", "z.txt": "z"}, files{"z.txt": "z", ".github/new.yml": "n", "AGENTS.md": "x"},
		[]string{".github/**", "AGENTS.md"}, "")
	want := []string{".github/new.yml", ".github/workflows/ci.yml", "AGENTS.md"}
	if v := got.out.GetPathsProtected().GetValue(); !slices.Equal(v, want) {
		t.Errorf("paths.protected = %q, want %q", v, want)
	}
}

// Verifies: BAS-002
func TestNoProtectedFileChanges(t *testing.T) {
	got := protectedOf(t, files{"AGENTS.md": "a", "internal/kernel/run.go": "a"}, files{"AGENTS.md": "a", "internal/kernel/run.go": "b"},
		[]string{"AGENTS.md", ".github/**"}, "")
	if p := got.out.GetPathsProtected(); p == nil || len(p.GetValue()) != 0 || p.GetHeadTree() == "" {
		t.Errorf("paths.protected = %v, want a fact with no paths", p)
	}
	if len(got.out.GetFindings()) != 0 {
		t.Errorf("findings = %q, want none", got.out.GetFindings())
	}
}

// Verifies: BAS-002
func TestNoBaseTreeFails(t *testing.T) {
	dir, _, head := workspace(t, files{"a.txt": "a"}, files{"a.txt": "b"})
	got := check(t, invocation(t, dir, inputOf("", head, &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"echo ok"}})))
	if got.status != harnessv1alpha1.Result_STATUS_FAILED || !strings.Contains(got.stderr, "base tree") {
		t.Errorf("status %v, log %q, want failed, saying that there is no base tree", got.status, got.stderr)
	}
}

// archive is the base tree of a plan c with its change and two living specs.
var archiveBase = files{
	"openspec/changes/c/proposal.md":                "proposal",
	"openspec/changes/c/tasks.md":                   "tasks",
	"openspec/changes/c/specs/basic-checks/spec.md": "delta",
	"openspec/specs/basic-checks/spec.md":           "old",
	"openspec/specs/other/spec.md":                  "other",
	"internal/a.go":                                 "a",
}

// archiveHead returns the tree that the archive step leaves: the change moved
// to the archive folder, with its files as given by edit, and the living spec
// of basic-checks written.
func archiveHead(edit files) files {
	head := files{
		"openspec/changes/archive/2026-12-02-c/proposal.md":                "proposal",
		"openspec/changes/archive/2026-12-02-c/tasks.md":                   "tasks",
		"openspec/changes/archive/2026-12-02-c/specs/basic-checks/spec.md": "delta",
		"openspec/specs/basic-checks/spec.md":                              "new",
		"openspec/specs/other/spec.md":                                     "other",
		"internal/a.go":                                                    "a",
	}
	for p, text := range edit {
		head[p] = text
	}
	return head
}

// archiveProtected are the protected patterns of the archive scenarios.
var archiveProtected = []string{"openspec/specs/**", "openspec/changes/*/proposal.md"}

// Verifies: BAS-003
func TestTheArchiveStepsTreeIsNotAProtectedChange(t *testing.T) {
	got := protectedOf(t, archiveBase, archiveHead(nil), archiveProtected, "c")
	if p := got.out.GetPathsProtected(); p == nil || len(p.GetValue()) != 0 {
		t.Errorf("paths.protected = %v, want it empty", p)
	}
}

// Verifies: BAS-003
func TestAnotherLivingSpecIsProtected(t *testing.T) {
	got := protectedOf(t, archiveBase, archiveHead(files{"openspec/specs/other/spec.md": "changed"}), archiveProtected, "c")
	if v := got.out.GetPathsProtected().GetValue(); !slices.Equal(v, []string{"openspec/specs/other/spec.md"}) {
		t.Errorf("paths.protected = %q, want only openspec/specs/other/spec.md", v)
	}
}

// Verifies: BAS-003
func TestAProposalEditedBeforeTheArchiveIsProtected(t *testing.T) {
	got := protectedOf(t, archiveBase, archiveHead(files{"openspec/changes/archive/2026-12-02-c/proposal.md": "edited"}), archiveProtected, "c")
	if v := got.out.GetPathsProtected().GetValue(); !slices.Equal(v, []string{"openspec/changes/c/proposal.md"}) {
		t.Errorf("paths.protected = %q, want openspec/changes/c/proposal.md", v)
	}
}

// Verifies: BAS-003
func TestNoArchivedChangeNamedLeavesNothingOut(t *testing.T) {
	base := files{"openspec/specs/basic-checks/spec.md": "old", "internal/a.go": "a"}
	head := files{"openspec/specs/basic-checks/spec.md": "new", "internal/a.go": "a"}
	got := protectedOf(t, base, head, archiveProtected, "")
	if v := got.out.GetPathsProtected().GetValue(); !slices.Equal(v, []string{"openspec/specs/basic-checks/spec.md"}) {
		t.Errorf("paths.protected = %q, want openspec/specs/basic-checks/spec.md", v)
	}
	// The archive step's tree with no change named is every protected change.
	got = protectedOf(t, archiveBase, archiveHead(nil), archiveProtected, "")
	want := []string{"openspec/changes/c/proposal.md", "openspec/specs/basic-checks/spec.md"}
	if v := got.out.GetPathsProtected().GetValue(); !slices.Equal(v, want) {
		t.Errorf("paths.protected = %q, want %q", v, want)
	}
}

// Verifies: BAS-003
func TestAnArchivedFolderThatIsNotTheChangesIsNotTheArchive(t *testing.T) {
	head := archiveHead(nil)
	for p, text := range head {
		if strings.Contains(p, "archive/2026-12-02-c/") {
			delete(head, p)
			head[strings.Replace(p, "2026-12-02-c", "2026-12-02-cc", 1)] = text
		}
	}
	got := protectedOf(t, archiveBase, head, archiveProtected, "c")
	want := []string{"openspec/changes/c/proposal.md", "openspec/specs/basic-checks/spec.md"}
	if v := got.out.GetPathsProtected().GetValue(); !slices.Equal(v, want) {
		t.Errorf("paths.protected = %q, want %q: the folder of another change is no archive of c", v, want)
	}
}

func TestTheProgramRefusesALineThatDoesNotParse(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := run(t.Context(), nil, strings.NewReader("{not json\n"), &stdout, &stderr); err == nil {
		t.Error("run() with a line that does not parse gives no error")
	}
	if err := run(t.Context(), nil, strings.NewReader(""), &stdout, &stderr); err == nil {
		t.Error("run() with no line gives no error")
	}
	if stdout.Len() != 0 {
		t.Errorf("run() wrote %q to standard output, want nothing", stdout.String())
	}
}

func TestAWorkspaceThatIsNotTheInputIsRefused(t *testing.T) {
	dir, base, head := workspace(t, files{"a.txt": "a"}, files{"a.txt": "b"})
	in := inputOf(base, head, &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"echo ok"}})
	in.Tree = strings.Repeat("0", len(head))
	got := check(t, invocation(t, dir, in))
	if got.status != harnessv1alpha1.Result_STATUS_FAILED || !strings.Contains(got.stderr, "tree") {
		t.Errorf("status %v, log %q, want failed, saying the workspace's tree is not the input's", got.status, got.stderr)
	}
}
