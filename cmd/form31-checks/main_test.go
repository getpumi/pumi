// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/internal/shared"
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
		"GIT_AUTHOR_NAME=Form 31", "GIT_AUTHOR_EMAIL=form31@form31.invalid",
		"GIT_COMMITTER_NAME=Form 31", "GIT_COMMITTER_EMAIL=form31@form31.invalid")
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
// main and the ref refs/form31/base, which points at the base tree. It
// returns the directory and the names of the base and head trees.
func workspace(t *testing.T, base, head files) (dir, baseTree, headTree string) {
	t.Helper()
	dir = t.TempDir()
	ctx := t.Context()
	gitIn(t, dir, exec.CommandContext(ctx, "git", "init", "--quiet", "--template=", "--initial-branch=main"), "")
	writeFiles(t, dir, base)
	gitIn(t, dir, exec.CommandContext(ctx, "git", "add", "--all"), "")
	baseTree = gitIn(t, dir, exec.CommandContext(ctx, "git", "write-tree"), "")
	gitIn(t, dir, exec.CommandContext(ctx, "git", "update-ref", "--stdin"), "update refs/form31/base "+baseTree+"\n")
	writeFiles(t, dir, head)
	gitIn(t, dir, exec.CommandContext(ctx, "git", "add", "--all"), "")
	headTree = gitIn(t, dir, exec.CommandContext(ctx, "git", "write-tree"), "")
	// The commit is written from its text on standard input, so that the
	// arguments of git stay constant (gosec G204).
	const who = "Form 31 <form31@form31.invalid> 0 +0000"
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
	if err := run(t.Context(), waitDelay, nil, openStdin(t, line), &stdout, &stderr); err != nil {
		t.Fatalf("run() = %v; stderr: %s", err, stderr.String())
	}
	return outcomeOf(t, &stdout, &stderr)
}

// openStdin returns a standard input that gives the line and then stays open
// until the test ends, as the runner's does until it asks the program to stop.
func openStdin(t *testing.T, line string) io.Reader {
	t.Helper()
	r, w := io.Pipe()
	go func() { _, _ = w.Write([]byte(line)) }()
	t.Cleanup(func() { _ = w.Close() })
	return r
}

// outcomeOf reads the one line that the program wrote to stdout.
func outcomeOf(t *testing.T, stdout, stderr *bytes.Buffer) outcome {
	t.Helper()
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
	t.Parallel()
	var stdout bytes.Buffer
	if err := run(t.Context(), waitDelay, []string{"--version"}, strings.NewReader(""), &stdout, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if want := "form31-checks " + shared.Version() + "\n"; stdout.String() != want {
		t.Errorf("--version wrote %q, want %q", stdout.String(), want)
	}
}

// Verifies: BAS-001
func TestEveryCommandPasses(t *testing.T) {
	t.Parallel()
	dir, base, head := workspace(t,
		files{"openspec/changes/c/tasks.md": "- [ ] 1.1", "internal/kernel/run.go": "a"},
		files{"openspec/changes/c/tasks.md": "- [x] 1.1", "internal/kernel/run.go": "b"})
	pc := &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"echo built", "echo tested"}, Change: "c"}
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	dir, base, head := workspace(t, files{"a.txt": "a"}, files{"a.txt": "b"})
	in := inputOf(base, head, &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"echo x"}})
	in.Task = "archive-change"
	got := check(t, invocation(t, dir, in))
	if got.status != harnessv1alpha1.Result_STATUS_FAILED || !strings.Contains(got.stderr, "archive-change") {
		t.Errorf("status %v, log %q, want failed, naming the task", got.status, got.stderr)
	}
}

// dcoOf runs the check program for the task check-dco on the head commit of
// the plan signed off by signoff, as the kernel gives it, and returns what it
// wrote.
func dcoOf(t *testing.T, signoff string) (outcome, string) {
	t.Helper()
	text := shared.HeadCommitText("tree-1", "base-1", "1700000000 +0000", "Plan p1", "p1", "a", signoff)
	name := hashCommit(t, "sha1", text)
	return dcoInput(t, &harnessv1alpha1.Commit{Name: name, Text: text}), name
}

// hashCommit returns the name that git gives the commit text in a repository
// of the object format format, with constant git arguments.
func hashCommit(t *testing.T, format, text string) string {
	t.Helper()
	dir := t.TempDir()
	initCmd := exec.CommandContext(t.Context(), "git", "init", "--quiet", "--object-format=sha1")
	if format == "sha256" {
		initCmd = exec.CommandContext(t.Context(), "git", "init", "--quiet", "--object-format=sha256")
	}
	if _, err := git(dir, initCmd, ""); err != nil {
		t.Fatal(err)
	}
	out, err := git(dir, exec.CommandContext(t.Context(), "git", "hash-object", "-t", "commit", "--literally", "--stdin"), text)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

// Verifies: MRG-003
func TestTheDcoCheckNamesASha256HeadCommit(t *testing.T) {
	t.Parallel()
	text := shared.HeadCommitText("tree-1", "base-1", "1700000000 +0000", "Plan p1", "p1", "a", "Ann <ann@example.com>")
	name := hashCommit(t, "sha256", text)
	got := dcoInput(t, &harnessv1alpha1.Commit{Name: name, Text: text})
	if got.status != harnessv1alpha1.Result_STATUS_COMPLETED || !got.out.GetDcoSigned().GetValue() || got.out.GetDcoSigned().GetHeadCommit() != name {
		t.Errorf("status %v, output %v, want completed with dco.signed true for the sha256 commit %s", got.status, got.out, name)
	}
}

// dcoInput runs the check program for the task check-dco with the head commit
// in its input, and in no workspace, which the task does not read.
func dcoInput(t *testing.T, head *harnessv1alpha1.Commit) outcome {
	t.Helper()
	in := &harnessv1alpha1.Input{Repo: "r", Tree: "tree-1", Task: "check-dco", HeadCommit: head}
	return check(t, invocation(t, "", in))
}

// Verifies: MRG-003
func TestTheDcoCheckDoesNotCountASignOffOfAListedAgent(t *testing.T) {
	t.Parallel()
	text := shared.HeadCommitText("tree-1", "base-1", "1700000000 +0000", "Plan p1", "p1", "a", "Claude <NoReply@Anthropic.com>")
	name := hashCommit(t, "sha1", text)
	in := &harnessv1alpha1.Input{
		Repo: "r", Tree: "tree-1", Task: "check-dco", HeadCommit: &harnessv1alpha1.Commit{Name: name, Text: text},
		ProjectChecks: &harnessv1alpha1.ProjectChecks{AgentEmails: []string{"noreply@anthropic.com"}},
	}
	got := check(t, invocation(t, "", in))
	signed := got.out.GetDcoSigned()
	if got.status != harnessv1alpha1.Result_STATUS_COMPLETED || signed.GetValue() || signed.GetHeadCommit() != name {
		t.Fatalf("status %v, output %v, want completed with dco.signed false for %s", got.status, got.out, name)
	}
	if len(got.out.GetFindings()) != 1 || !strings.Contains(got.out.GetFindings()[0], "NoReply@Anthropic.com") {
		t.Errorf("the findings are %q, want one that names the agent email NoReply@Anthropic.com", got.out.GetFindings())
	}
}

// Verifies: MRG-003
func TestTheDcoCheckReportsAHeadCommitSignedOffByAPersonAsSigned(t *testing.T) {
	t.Parallel()
	got, name := dcoOf(t, "Ann <ann@example.com>")
	signed := got.out.GetDcoSigned()
	if got.status != harnessv1alpha1.Result_STATUS_COMPLETED || !signed.GetValue() || signed.GetHeadCommit() != name || len(got.out.GetFindings()) != 0 {
		t.Errorf("status %v, output %v, want completed with dco.signed true for %s and no finding", got.status, got.out, name)
	}
}

// Verifies: MRG-003
func TestTheDcoCheckReportsNoSignOffAsNotSignedWithAFinding(t *testing.T) {
	t.Parallel()
	got, name := dcoOf(t, "")
	signed := got.out.GetDcoSigned()
	if got.status != harnessv1alpha1.Result_STATUS_COMPLETED || signed.GetValue() || signed.GetHeadCommit() != name {
		t.Fatalf("status %v, output %v, want completed with dco.signed false for %s", got.status, got.out, name)
	}
	if len(got.out.GetFindings()) != 1 || !strings.Contains(got.out.GetFindings()[0], "no Signed-off-by line is from a person") {
		t.Errorf("the findings are %q, want one that says that no Signed-off-by line is from a person", got.out.GetFindings())
	}
}

// Verifies: MRG-003
func TestTheDcoCheckDoesNotCountASignOffOfTheAuthorOnly(t *testing.T) {
	t.Parallel()
	got, name := dcoOf(t, shared.Form31Identity)
	signed := got.out.GetDcoSigned()
	if got.status != harnessv1alpha1.Result_STATUS_COMPLETED || signed.GetValue() || signed.GetHeadCommit() != name || len(got.out.GetFindings()) == 0 {
		t.Errorf("status %v, output %v, want completed with dco.signed false for %s and a finding", got.status, got.out, name)
	}
}

// Verifies: MRG-003
func TestTheDcoCheckFailsOnATextThatIsNotTheCommit(t *testing.T) {
	t.Parallel()
	text := shared.HeadCommitText("tree-1", "base-1", "1700000000 +0000", "Plan p1", "p1", "a", "Ann <ann@example.com>")
	name := hashCommit(t, "sha1", text+"changed")
	got := dcoInput(t, &harnessv1alpha1.Commit{Name: name, Text: text})
	if got.status != harnessv1alpha1.Result_STATUS_FAILED || !strings.Contains(got.stderr, "does not have the name "+name) {
		t.Errorf("status %v, log %q, want failed with a log that says the text does not have the name", got.status, got.stderr)
	}
	if got := dcoInput(t, &harnessv1alpha1.Commit{Name: "abc", Text: text}); got.status != harnessv1alpha1.Result_STATUS_FAILED {
		t.Errorf("status %v for a name that is not a commit name, want failed", got.status)
	}
}

// Verifies: MRG-003
func TestTheDcoCheckFailsWithNoHeadCommitInTheInput(t *testing.T) {
	t.Parallel()
	got := dcoInput(t, nil)
	if got.status != harnessv1alpha1.Result_STATUS_FAILED || !strings.Contains(got.stderr, "the input has no head commit") {
		t.Errorf("status %v, log %q, want failed with a log that says the input has no head commit", got.status, got.stderr)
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
	t.Parallel()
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
	t.Parallel()
	got := protectedOf(t, files{".github/workflows/ci.yml": "a", "z.txt": "z"}, files{"z.txt": "z", ".github/new.yml": "n", "AGENTS.md": "x"},
		[]string{".github/**", "AGENTS.md"}, "")
	want := []string{".github/new.yml", ".github/workflows/ci.yml", "AGENTS.md"}
	if v := got.out.GetPathsProtected().GetValue(); !slices.Equal(v, want) {
		t.Errorf("paths.protected = %q, want %q", v, want)
	}
}

// Verifies: BAS-002
func TestNoProtectedFileChanges(t *testing.T) {
	t.Parallel()
	got := protectedOf(t, files{"AGENTS.md": "a", "internal/kernel/run.go": "a"}, files{"AGENTS.md": "a", "internal/kernel/run.go": "b"},
		[]string{"AGENTS.md", ".github/**"}, "")
	if p := got.out.GetPathsProtected(); p == nil || len(p.GetValue()) != 0 || p.GetHeadTree() == "" {
		t.Errorf("paths.protected = %v, want a fact with no paths", p)
	}
	if len(got.out.GetFindings()) != 0 {
		t.Errorf("findings = %q, want none", got.out.GetFindings())
	}
}

// archiveBase is the base tree of a plan c with its change and two living specs.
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
	t.Parallel()
	got := protectedOf(t, archiveBase, archiveHead(nil), archiveProtected, "c")
	if p := got.out.GetPathsProtected(); p == nil || len(p.GetValue()) != 0 {
		t.Errorf("paths.protected = %v, want it empty", p)
	}
}

// Verifies: BAS-003
func TestAnotherLivingSpecIsProtected(t *testing.T) {
	t.Parallel()
	got := protectedOf(t, archiveBase, archiveHead(files{"openspec/specs/other/spec.md": "changed"}), archiveProtected, "c")
	if v := got.out.GetPathsProtected().GetValue(); !slices.Equal(v, []string{"openspec/specs/other/spec.md"}) {
		t.Errorf("paths.protected = %q, want only openspec/specs/other/spec.md", v)
	}
}

// Verifies: BAS-003
func TestAProposalEditedBeforeTheArchiveIsProtected(t *testing.T) {
	t.Parallel()
	got := protectedOf(t, archiveBase, archiveHead(files{"openspec/changes/archive/2026-12-02-c/proposal.md": "edited"}), archiveProtected, "c")
	if v := got.out.GetPathsProtected().GetValue(); !slices.Equal(v, []string{"openspec/changes/c/proposal.md"}) {
		t.Errorf("paths.protected = %q, want openspec/changes/c/proposal.md", v)
	}
}

// Verifies: BAS-003
func TestNoArchivedChangeNamedLeavesNothingOut(t *testing.T) {
	t.Parallel()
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

// moveArchive returns the archive step's tree with the archived folder of c
// renamed to folder.
func moveArchive(folder string) files {
	head := archiveHead(nil)
	for p, text := range head {
		if rest, ok := strings.CutPrefix(p, "openspec/changes/archive/2026-12-02-c/"); ok {
			delete(head, p)
			head["openspec/changes/archive/"+folder+"/"+rest] = text
		}
	}
	return head
}

// Verifies: BAS-003
func TestWhatTheArchiveOfTheChangeDoesNotLeaveOut(t *testing.T) {
	t.Parallel()
	// Every protected change of the archive step's tree when nothing is
	// left out.
	all := []string{"openspec/changes/c/proposal.md", "openspec/specs/basic-checks/spec.md"}
	withBase := func(extra files) files {
		base := files{}
		for p, text := range archiveBase {
			base[p] = text
		}
		for p, text := range extra {
			base[p] = text
		}
		return base
	}
	for _, c := range []struct {
		name       string
		base, head files
		want       []string
	}{
		{"the folder of a change with a longer name", archiveBase, moveArchive("2026-12-02-cc"), all},
		{"the folder of another change with a name as long", archiveBase, moveArchive("2026-12-02-d"), all},
		{"a folder with no date", archiveBase, moveArchive("2026-1x-02-c"), all},
		{"a folder with no dash after the date", archiveBase, moveArchive("2026-12-02_c"), all},
		{
			"a delta that is not at specs/<capability>/spec.md",
			archiveBase,
			archiveHead(files{
				"openspec/changes/archive/2026-12-02-c/notes/other/spec.md": "not a delta",
				"openspec/specs/other/spec.md":                              "changed",
			}),
			[]string{"openspec/specs/other/spec.md"},
		},
		{
			"a delta that the archived folder held before",
			withBase(files{"openspec/changes/archive/2026-12-02-c/specs/other/spec.md": "delta"}),
			archiveHead(files{
				"openspec/changes/archive/2026-12-02-c/specs/other/spec.md": "edited delta",
				"openspec/specs/other/spec.md":                              "changed",
			}),
			[]string{"openspec/specs/other/spec.md"},
		},
		{
			"a file of the change that is edited, not removed",
			archiveBase,
			archiveHead(files{"openspec/changes/c/proposal.md": "edited"}),
			[]string{"openspec/changes/c/proposal.md"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := protectedOf(t, c.base, c.head, archiveProtected, "c")
			if v := got.out.GetPathsProtected().GetValue(); !slices.Equal(v, c.want) {
				t.Errorf("paths.protected = %q, want %q", v, c.want)
			}
		})
	}
}

// runForNothing runs the check program, with a command that creates the file
// ran, on the workspace of base and head with the plan's change and its archived
// change, and returns what it reported and whether the command ran.
func runForNothing(t *testing.T, base, head files, change, archived string) (outcome, bool) {
	t.Helper()
	dir, baseTree, headTree := workspace(t, base, head)
	pc := &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"touch ran"}, Change: change, ArchivedChange: archived}
	got := check(t, invocation(t, dir, inputOf(baseTree, headTree, pc)))
	_, err := os.Stat(filepath.Join(dir, "ran"))
	return got, err == nil
}

// nothingWords is what the finding of an implementation that changes nothing
// says.
const nothingWords = "changes nothing outside the plan's change"

// Verifies: JDG-011
func TestAnImplementationThatOnlyTicksTheChangesTasksDoesNotPass(t *testing.T) {
	t.Parallel()
	got, ran := runForNothing(t,
		files{"openspec/changes/c/tasks.md": "- [ ] 1.1", "internal/a.go": "a"},
		files{"openspec/changes/c/tasks.md": "- [x] 1.1", "internal/a.go": "a"}, "c", "")
	if v := got.out.GetVerifyPassed(); v.GetValue() || v.GetTree() == "" {
		t.Errorf("verify.passed = %v, want false for the input tree", v)
	}
	if findings := strings.Join(got.out.GetFindings(), "\n"); !strings.Contains(findings, nothingWords) {
		t.Errorf("the findings %q do not say that the implementation %s", findings, nothingWords)
	}
	if ran {
		t.Error("a check command ran, want none")
	}
	if got.status != harnessv1alpha1.Result_STATUS_COMPLETED {
		t.Errorf("the status is %v, want completed", got.status)
	}
}

// Verifies: JDG-011
func TestTheTasksOfAChangeNamedArchiveDoNotPass(t *testing.T) {
	t.Parallel()
	got, ran := runForNothing(t,
		files{"openspec/changes/archive/tasks.md": "- [ ] 1.1", "openspec/changes/archive/specs/a/spec.md": "a"},
		files{"openspec/changes/archive/tasks.md": "- [x] 1.1", "openspec/changes/archive/specs/a/spec.md": "b"}, "archive", "")
	if v := got.out.GetVerifyPassed(); v.GetValue() || ran {
		t.Errorf("verify.passed = %v and a command ran: %v, want false and none", v, ran)
	}
}

// Verifies: JDG-011
func TestTheArchiveStepsWorkAloneDoesNotPass(t *testing.T) {
	t.Parallel()
	got, ran := runForNothing(t, archiveBase, archiveHead(nil), "c", "c")
	if v := got.out.GetVerifyPassed(); v.GetValue() {
		t.Errorf("verify.passed = %v, want false", v)
	}
	if findings := strings.Join(got.out.GetFindings(), "\n"); !strings.Contains(findings, nothingWords) {
		t.Errorf("the findings %q do not say that the implementation %s", findings, nothingWords)
	}
	if ran {
		t.Error("a check command ran, want none")
	}
}

// Verifies: JDG-011
func TestNoChangeAtAllDoesNotPass(t *testing.T) {
	t.Parallel()
	same := files{"internal/a.go": "a"}
	got, ran := runForNothing(t, same, same, "", "")
	if v := got.out.GetVerifyPassed(); v.GetValue() {
		t.Errorf("verify.passed = %v, want false", v)
	}
	if findings := strings.Join(got.out.GetFindings(), "\n"); !strings.Contains(findings, nothingWords) {
		t.Errorf("the findings %q do not say that the implementation %s", findings, nothingWords)
	}
	if ran {
		t.Error("a check command ran, want none")
	}
}

// Verifies: JDG-011
func TestACodeChangeBesideTheChangesTasksPasses(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name       string
		base, head files
		change     string
		archived   string
	}{
		{
			"the tasks and code",
			files{"openspec/changes/c/tasks.md": "- [ ] 1.1", "internal/kernel/run.go": "a"},
			files{"openspec/changes/c/tasks.md": "- [x] 1.1", "internal/kernel/run.go": "b"}, "c", "",
		},
		{
			"another change's folder",
			files{"openspec/changes/d/tasks.md": "- [ ] 1.1"},
			files{"openspec/changes/d/tasks.md": "- [x] 1.1"}, "c", "",
		},
		{"no change named", files{"openspec/changes/c/tasks.md": "- [ ] 1.1"}, files{"openspec/changes/c/tasks.md": "- [x] 1.1"}, "", ""},
		{"the archive step and code", archiveBase, archiveHead(files{"internal/a.go": "b"}), "c", "c"},
		{"the archive step's tree with no archived change named", archiveBase, archiveHead(nil), "c", ""},
		{
			// OpenSpec 2.2.0 makes a change named archive in a project that has
			// no archived change yet, and validates it.
			"another change's archived folder, with the change named archive",
			files{"openspec/changes/archive/2026-12-01-d/tasks.md": "- [ ] 1.1"},
			files{"openspec/changes/archive/2026-12-01-d/tasks.md": "- [x] 1.1"}, "archive", "",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, ran := runForNothing(t, c.base, c.head, c.change, c.archived)
			if v := got.out.GetVerifyPassed(); !v.GetValue() {
				t.Errorf("verify.passed = %v, want true; findings %q", v, got.out.GetFindings())
			}
			if !ran {
				t.Error("no check command ran, want it to")
			}
		})
	}
}

func TestTheProgramRefusesALineThatDoesNotParse(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	if err := run(t.Context(), waitDelay, nil, strings.NewReader("{not json\n"), &stdout, &stderr); err == nil {
		t.Error("run() with a line that does not parse gives no error")
	}
	if err := run(t.Context(), waitDelay, nil, strings.NewReader(""), &stdout, &stderr); err == nil {
		t.Error("run() with no line gives no error")
	}
	if stdout.Len() != 0 {
		t.Errorf("run() wrote %q to standard output, want nothing", stdout.String())
	}
}

// Verifies: BAS-002
func TestAWorkspaceThatIsNotTheInputIsRefused(t *testing.T) {
	t.Parallel()
	dir, base, head := workspace(t, files{"a.txt": "a"}, files{"a.txt": "b"})
	pc := &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"echo ok"}}
	// Each input names real trees of the workspace, so that only the
	// comparison with the workspace refuses them.
	for _, c := range []struct {
		name       string
		base, head string
		log        string
	}{
		{"a base tree that is not the workspace's", head, head,
			"the base tree of the workspace is " + base + ", not the input's base tree " + head},
		{"a tree that is not the workspace's HEAD", base, base,
			"the tree of the workspace's HEAD is " + head + ", not the input tree " + base},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := check(t, invocation(t, dir, inputOf(c.base, c.head, pc)))
			if want := "form31-checks: " + c.log + "\n"; got.status != harnessv1alpha1.Result_STATUS_FAILED || got.stderr != want {
				t.Errorf("status %v, log %q, want failed with the log %q", got.status, got.stderr, want)
			}
		})
	}
}

// Verifies: BAS-001, BAS-002
func TestAnInputThatLacksWhatTheTaskNeedsIsRefused(t *testing.T) {
	t.Parallel()
	dir, base, head := workspace(t, files{"a.txt": "a"}, files{"a.txt": "b"})
	pc := &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"touch ran"}}
	for _, c := range []struct {
		name string
		dir  string
		in   *harnessv1alpha1.Input
		log  string
	}{
		{"no base tree", dir, inputOf("", head, pc), "the input has no base tree, which the protected paths are compared with"},
		{"no tree", dir, inputOf(base, "", pc), "the input has no tree"},
		{"no workspace", "", inputOf(base, head, pc), "the invocation has no workspace"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := check(t, invocation(t, c.dir, c.in))
			if want := "form31-checks: " + c.log + "\n"; got.status != harnessv1alpha1.Result_STATUS_FAILED || got.stderr != want {
				t.Errorf("status %v, log %q, want failed with the log %q", got.status, got.stderr, want)
			}
			if _, err := os.Stat(filepath.Join(dir, "ran")); err == nil {
				t.Error("a check command ran")
			}
		})
	}
}

// Verifies: BAS-001
func TestACommandKilledByASignalIsStopped(t *testing.T) {
	t.Parallel()
	dir, base, head := workspace(t, files{"a.txt": "a"}, files{"a.txt": "b"})
	pc := &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"kill -9 $$"}}
	got := check(t, invocation(t, dir, inputOf(base, head, pc)))
	want := []string{"The check command `kill -9 $$` was stopped: signal: killed and printed nothing."}
	if f := got.out.GetFindings(); !slices.Equal(f, want) {
		t.Errorf("findings = %q, want %q", f, want)
	}
}

// Verifies: BAS-001
func TestAFindingHoldsWhatTheCommandWroteToStandardError(t *testing.T) {
	t.Parallel()
	dir, base, head := workspace(t, files{"a.txt": "a"}, files{"a.txt": "b"})
	pc := &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"echo out; echo err >&2; exit 1"}}
	got := check(t, invocation(t, dir, inputOf(base, head, pc)))
	want := []string{"The check command `echo out; echo err >&2; exit 1` exited with status 1; the last lines of its output:\nout\nerr"}
	if f := got.out.GetFindings(); !slices.Equal(f, want) {
		t.Errorf("findings = %q, want %q", f, want)
	}
}

func TestTheTailKeepsOnlyTheEndOfTheOutput(t *testing.T) {
	t.Parallel()
	var tail tailWriter
	if _, err := tail.Write([]byte(strings.Repeat("a", tailBytes))); err != nil {
		t.Fatal(err)
	}
	if _, err := tail.Write([]byte("bcd")); err != nil {
		t.Fatal(err)
	}
	if want := strings.Repeat("a", tailBytes-3) + "bcd"; string(tail.data) != want {
		t.Errorf("the tail holds %d bytes ending in %q, want the last %d bytes", len(tail.data), tail.data[max(0, len(tail.data)-5):], tailBytes)
	}
}

// killOnCleanup kills, when the test ends, the process whose id the file
// pidFile in dir holds, if the file is there.
func killOnCleanup(t *testing.T, dir, pidFile string) {
	t.Helper()
	t.Cleanup(func() {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return
		}
		defer func() { _ = root.Close() }()
		text, err := root.ReadFile(pidFile)
		if err != nil {
			return
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(text)))
		if err != nil {
			return
		}
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
	})
}

// holdingCommand is a check command that starts a process that holds its
// output open for a minute, with its id in the file bg.pid, creates the file
// started and waits.
const holdingCommand = "sleep 60 & echo $! > bg.pid; touch started; wait"

// shortWait is the wait for the output of a cancelled command in the tests
// that cancel one, so that they do not wait out the program's own
// (decision 0583).
const shortWait = 100 * time.Millisecond

// waitForFile waits until the file name exists in dir.
func waitForFile(t *testing.T, dir, name string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s did not appear in %s", name, dir)
}

// Verifies: BAS-001
func TestACancelledCommandEndsWhileItsProcessesHoldTheOutput(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	killOnCleanup(t, dir, "bg.pid")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	out := report(&harnessv1alpha1.Input{Tree: "t", BaseTree: "b"}, nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		verify(ctx, dir, []string{holdingCommand}, shortWait, io.Discard, out)
	}()
	waitForFile(t, dir, "started")
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("verify did not return within 10 s of the cancel, while a process of the command held its output")
	}
	if f := out.GetFindings(); len(f) != 1 || !strings.HasPrefix(f[0], "The check command `"+holdingCommand+"` was stopped: signal: killed") {
		t.Errorf("findings = %q, want one that says the command was stopped", f)
	}
}

// Verifies: BAS-001
func TestClosingStandardInputStopsTheChecks(t *testing.T) {
	t.Parallel()
	dir, base, head := workspace(t, files{"a.txt": "a"}, files{"a.txt": "b"})
	killOnCleanup(t, dir, "bg.pid")
	pc := &harnessv1alpha1.ProjectChecks{CheckCommands: []string{holdingCommand, "touch ran-second"}}
	r, w := io.Pipe()
	go func() { _, _ = w.Write([]byte(invocation(t, dir, inputOf(base, head, pc)))) }()
	t.Cleanup(func() { _ = w.Close() })
	var stdout, stderr bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- run(context.Background(), shortWait, nil, r, &stdout, &stderr) }()
	waitForFile(t, dir, "started")
	_ = w.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run() = %v; stderr: %s", err, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the program did not stop within 10 s of standard input closing")
	}
	got := outcomeOf(t, &stdout, &stderr)
	if got.status != harnessv1alpha1.Result_STATUS_STOPPED {
		t.Errorf("the status is %v, want stopped", got.status)
	}
	if v := got.out.GetVerifyPassed(); v.GetValue() || v.GetTree() != head {
		t.Errorf("verify.passed = %v, want false for %s", v, head)
	}
	if f := got.out.GetFindings(); len(f) != 1 || !strings.Contains(f[0], "was stopped") {
		t.Errorf("findings = %q, want one that says the command was stopped", f)
	}
	if _, err := os.Stat(filepath.Join(dir, "ran-second")); err == nil {
		t.Error("the command after the stopped one ran")
	}
}

// outsideOf runs the check program with the declared paths, the plan's change
// and its archived change on the workspace of base and head, with a command
// that passes, and returns what it reported with the trees of the workspace.
func outsideOf(t *testing.T, base, head files, declared []string, change, archived string) (got outcome, baseTree, headTree string) {
	t.Helper()
	dir, baseTree, headTree := workspace(t, base, head)
	pc := &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"echo ok"}, DeclaredPaths: declared, Change: change, ArchivedChange: archived}
	return check(t, invocation(t, dir, inputOf(baseTree, headTree, pc))), baseTree, headTree
}

// Verifies: SCP-001
func TestEveryChangeIsDeclared(t *testing.T) {
	t.Parallel()
	got, baseTree, headTree := outsideOf(t,
		files{"openspec/changes/c/tasks.md": "- [ ] 1.1", "internal/kernel/run.go": "a"},
		files{"openspec/changes/c/tasks.md": "- [x] 1.1", "internal/kernel/run.go": "b"},
		[]string{"internal/kernel/**", "openspec/changes/c/tasks.md"}, "c", "")
	p := got.out.GetPathsOutside()
	if p == nil || len(p.GetValue()) != 0 || p.GetPlan() != "c" || p.GetBaseTree() != baseTree || p.GetHeadTree() != headTree {
		t.Errorf("paths.outside = %v, want a fact with no paths for the plan c, %s and %s", p, baseTree, headTree)
	}
}

// Verifies: SCP-001
func TestAPathOutsideTheDeclaredPaths(t *testing.T) {
	t.Parallel()
	got, _, _ := outsideOf(t,
		files{"internal/kernel/run.go": "a", "cmd/f31/main.go": "a", "z.txt": "z"},
		files{"internal/kernel/run.go": "b", "Makefile": "m", "z.txt": "z", "b/new.go": "n"},
		[]string{"internal/kernel/**"}, "c", "")
	want := []string{"Makefile", "b/new.go", "cmd/f31/main.go"}
	if v := got.out.GetPathsOutside().GetValue(); !slices.Equal(v, want) {
		t.Errorf("paths.outside = %q, want %q", v, want)
	}
}

// Verifies: SCP-001
func TestThePlansOwnChangeFolderIsInside(t *testing.T) {
	t.Parallel()
	got, _, _ := outsideOf(t,
		files{"internal/a.go": "a"},
		files{"internal/a.go": "a", "openspec/changes/c/specs/x/spec.md": "x", "openspec/changes/c/design.md": "d"},
		[]string{"internal/**"}, "c", "")
	if p := got.out.GetPathsOutside(); p == nil || len(p.GetValue()) != 0 {
		t.Errorf("paths.outside = %v, want a fact with no paths", p)
	}
	// Another change's folder is not the plan's.
	got, _, _ = outsideOf(t,
		files{"internal/a.go": "a"},
		files{"internal/a.go": "a", "openspec/changes/c/design.md": "d"},
		[]string{"internal/**"}, "e", "")
	if v := got.out.GetPathsOutside().GetValue(); !slices.Equal(v, []string{"openspec/changes/c/design.md"}) {
		t.Errorf("paths.outside = %q, want openspec/changes/c/design.md", v)
	}
}

// Verifies: SCP-001
func TestNoDeclaredPaths(t *testing.T) {
	t.Parallel()
	got, _, _ := outsideOf(t,
		files{"internal/kernel/run.go": "a"},
		files{"internal/kernel/run.go": "b", "openspec/changes/c/tasks.md": "t"}, nil, "c", "")
	if v := got.out.GetPathsOutside().GetValue(); !slices.Equal(v, []string{"internal/kernel/run.go"}) {
		t.Errorf("paths.outside = %q, want internal/kernel/run.go", v)
	}
}

// Verifies: SCP-001
func TestADeclaredPatternThatCannotBeReadIsReported(t *testing.T) {
	t.Parallel()
	dir, base, head := workspace(t, files{"a.go": "a"}, files{"a.go": "b"})
	pc := &harnessv1alpha1.ProjectChecks{CheckCommands: []string{"touch ran"}, DeclaredPaths: []string{"internal/["}, Change: "c"}
	got := check(t, invocation(t, dir, inputOf(base, head, pc)))
	if got.status != harnessv1alpha1.Result_STATUS_COMPLETED {
		t.Fatalf("status %v, log %q, want completed", got.status, got.stderr)
	}
	if v := got.out.GetPathsOutside().GetValue(); !slices.Equal(v, []string{"a.go"}) {
		t.Errorf("paths.outside = %q, want a.go, which the pattern that cannot be read does not match", v)
	}
	if !slices.ContainsFunc(got.out.GetFindings(), func(f string) bool { return strings.Contains(f, `"internal/["`) }) {
		t.Errorf("findings %q, want one that names the pattern", got.out.GetFindings())
	}
	if _, err := os.Stat(filepath.Join(dir, "ran")); err != nil {
		t.Errorf("the check commands did not run: %v", err)
	}
	if !got.out.GetVerifyPassed().GetValue() {
		t.Errorf("verify.passed = %v, want true", got.out.GetVerifyPassed())
	}
	// Also when an earlier pattern matches every changed path: nothing is
	// outside, and the finding still names the pattern.
	pc.DeclaredPaths = []string{"**", "internal/["}
	got = check(t, invocation(t, dir, inputOf(base, head, pc)))
	if v := got.out.GetPathsOutside().GetValue(); got.status != harnessv1alpha1.Result_STATUS_COMPLETED || len(v) != 0 {
		t.Errorf("after a pattern that matches: status %v, paths.outside %q, want completed with no path", got.status, v)
	}
	if !slices.ContainsFunc(got.out.GetFindings(), func(f string) bool { return strings.Contains(f, `"internal/["`) }) {
		t.Errorf("after a pattern that matches: findings %q, want one that names the pattern", got.out.GetFindings())
	}
}

// Verifies: SCP-002
func TestTheArchiveStepsTreeIsInsideThePlan(t *testing.T) {
	t.Parallel()
	got, _, _ := outsideOf(t, archiveBase, archiveHead(nil), []string{"internal/**"}, "c", "c")
	if p := got.out.GetPathsOutside(); p == nil || len(p.GetValue()) != 0 {
		t.Errorf("paths.outside = %v, want a fact with no paths", p)
	}
}

// Verifies: SCP-002
func TestAnotherLivingSpecAfterTheArchiveIsOutside(t *testing.T) {
	t.Parallel()
	got, _, _ := outsideOf(t, archiveBase, archiveHead(files{"openspec/specs/other/spec.md": "changed"}), []string{"internal/**"}, "c", "c")
	if v := got.out.GetPathsOutside().GetValue(); !slices.Equal(v, []string{"openspec/specs/other/spec.md"}) {
		t.Errorf("paths.outside = %q, want only openspec/specs/other/spec.md", v)
	}
}

// Verifies: SCP-002
func TestNoArchivedChangeNamedLeavesTheLivingSpecsOutside(t *testing.T) {
	t.Parallel()
	got, _, _ := outsideOf(t,
		files{"openspec/specs/plan-scope/spec.md": "old", "internal/a.go": "a"},
		files{"openspec/specs/plan-scope/spec.md": "new", "internal/a.go": "a"}, []string{"internal/**"}, "c", "")
	if v := got.out.GetPathsOutside().GetValue(); !slices.Equal(v, []string{"openspec/specs/plan-scope/spec.md"}) {
		t.Errorf("paths.outside = %q, want openspec/specs/plan-scope/spec.md", v)
	}
}

// Verifies: SCP-002
func TestAChangedFileOfAnOlderArchivedFolderIsOutside(t *testing.T) {
	t.Parallel()
	base := files{"internal/a.go": "a", "openspec/changes/archive/2026-11-01-c/proposal.md": "old"}
	head := files{"internal/a.go": "b", "openspec/changes/archive/2026-11-01-c/proposal.md": "new", "openspec/changes/archive/2026-11-01-c/design.md": "added"}
	got, _, _ := outsideOf(t, base, head, []string{"internal/**"}, "c", "c")
	if v := got.out.GetPathsOutside().GetValue(); !slices.Equal(v, []string{"openspec/changes/archive/2026-11-01-c/proposal.md"}) {
		t.Errorf("paths.outside = %q, want only the changed openspec/changes/archive/2026-11-01-c/proposal.md", v)
	}
}

// Verifies: MRG-003
func TestTheDcoCheckCountsOnlyAWellFormedSignOffWhoseEmailIsNotTheAuthors(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]bool{
		"Signed-off-by: Ann <ann@example.com>":           true,
		"signed-off-by: Ann <ann@example.com>":           true,
		"Signed-off-by: Form 31 <FORM31@form31.invalid>": false,
		"Signed-off-by: <ann@example.com>":               false,
		"Signed-off-by: Ann":                             false,
		"Signed-off-by: Ann <>":                          false,
		"Signed-off-by: Ann <ann@example.com":            false,
		"Signed-off-by: Ann <ann@example.com> and Bob":   false,
		"Acked-by: Ann <ann@example.com>":                false,
	} {
		t.Run(line, func(t *testing.T) {
			t.Parallel()
			text := "tree tree-1\nparent base-1\nauthor " + shared.Form31Identity + " 1700000000 +0000\n" +
				"committer " + shared.Form31Identity + " 1700000000 +0000\n\nPlan p1\n\n" + line + "\n"
			name := hashCommit(t, "sha1", text)
			got := dcoInput(t, &harnessv1alpha1.Commit{Name: name, Text: text})
			if got.status != harnessv1alpha1.Result_STATUS_COMPLETED || got.out.GetDcoSigned().GetValue() != want {
				t.Errorf("status %v, output %v, want completed with dco.signed %v", got.status, got.out, want)
			}
		})
	}
}

// blobOf returns the name of the blob of content in the repository of dir.
func blobOf(t *testing.T, dir, content string) string {
	t.Helper()
	return gitIn(t, dir, exec.CommandContext(t.Context(), "git", "hash-object", "--stdin"), content)
}

// zeroObject is the object of a path that a tree does not have.
const zeroObject = "0000000000000000000000000000000000000000"

// Verifies: PRS-005
func TestAPersonsChangeIsNotAProtectedPathOrOutsideTheDeclaredPaths(t *testing.T) {
	t.Parallel()
	base := files{".form31/a.txtpb": "a", ".form31/gone.md": "g", "x.go": "a"}
	head := files{".form31/a.txtpb": "b", ".form31/new.md": "n", ".form31/later.md": "agent", "x.go": "b", "y.go": "c"}
	dir, baseTree, headTree := workspace(t, base, head)
	pc := &harnessv1alpha1.ProjectChecks{
		CheckCommands: []string{"echo ok"}, ProtectedPaths: []string{".form31/**"}, Change: "c", DeclaredPaths: []string{"x.go"},
		PersonChanges: []*harnessv1alpha1.PersonChange{
			{Path: ".form31/a.txtpb", Object: blobOf(t, dir, "b")},
			{Path: ".form31/new.md", Object: blobOf(t, dir, "n")},
			// The agent changed this path again after the person.
			{Path: ".form31/later.md", Object: blobOf(t, dir, "person")},
		},
	}
	got := check(t, invocation(t, dir, inputOf(baseTree, headTree, pc)))
	if v, want := got.out.GetPathsProtected().GetValue(), []string{".form31/gone.md", ".form31/later.md"}; !slices.Equal(v, want) {
		t.Errorf("paths.protected = %q, want %q: only the changes that are not the person's", v, want)
	}
	if v, want := got.out.GetPathsOutside().GetValue(), []string{".form31/gone.md", ".form31/later.md", "y.go"}; !slices.Equal(v, want) {
		t.Errorf("paths.outside = %q, want %q", v, want)
	}
}

// Verifies: PRS-005
func TestAPersonsDeletionIsNotAProtectedPath(t *testing.T) {
	t.Parallel()
	base := files{".form31/gone.md": "g", "x.go": "a"}
	dir, baseTree, headTree := workspace(t, base, files{"x.go": "b"})
	pc := &harnessv1alpha1.ProjectChecks{
		CheckCommands: []string{"echo ok"}, ProtectedPaths: []string{".form31/**"}, Change: "c", DeclaredPaths: []string{"x.go"},
		PersonChanges: []*harnessv1alpha1.PersonChange{{Path: ".form31/gone.md", Object: zeroObject}},
	}
	got := check(t, invocation(t, dir, inputOf(baseTree, headTree, pc)))
	if v := got.out.GetPathsProtected().GetValue(); len(v) != 0 {
		t.Errorf("paths.protected = %q, want none: the person deleted the file", v)
	}
	if v := got.out.GetPathsOutside().GetValue(); len(v) != 0 {
		t.Errorf("paths.outside = %q, want none", v)
	}
}
