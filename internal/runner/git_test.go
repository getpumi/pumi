// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"crypto/sha256"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"form31.dev/form31/internal/shared"
)

// bigFile returns 4 MiB of seeded random bytes, more than a pipe holds, which
// git cannot pack into less than a pipe holds.
func bigFile() string {
	data := make([]byte, 0, 4<<20)
	for i := uint64(0); len(data) < 4<<20; i++ {
		sum := sha256.Sum256(binary.BigEndian.AppendUint64(nil, i))
		data = append(data, sum[:]...)
	}
	return string(data)
}

// A name that is a commit name of a SHA-1 repository and that no test
// repository holds.
const absentCommit = "0123456789abcdef0123456789abcdef01234567"

// copyBound is how long a test waits for a copy, which takes under a second
// when it works. A copy that does not return within it hangs.
const copyBound = 10 * time.Second

// packFrom returns git pack-objects of the objects that revs names, in the
// repository in dir.
func packFrom(t *testing.T, dir, revs string) *exec.Cmd {
	t.Helper()
	g, err := openRepository(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	pack := g.command(exec.CommandContext(t.Context(), "git", "pack-objects", "--revs", "--stdout", "--quiet"))
	pack.Stdin = strings.NewReader(revs)
	return pack
}

// indexInto returns git index-pack of a pack on standard input into the git
// directory gitDir.
func indexInto(t *testing.T, gitDir string) *exec.Cmd {
	t.Helper()
	index := exec.CommandContext(t.Context(), "git", "index-pack", "--stdin")
	index.Dir = filepath.Dir(gitDir)
	index.Env = append(os.Environ(), "GIT_DIR="+gitDir)
	return index
}

// runCopy runs copyObjects of pack into index and returns its error, failing
// the test when the copy has not returned within copyBound.
func runCopy(t *testing.T, pack, index *exec.Cmd) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- copyObjects(pack, index) }()
	select {
	case err := <-done:
		return err
	case <-time.After(copyBound):
		t.Fatalf("the copy did not return within %v", copyBound)
		return nil
	}
}

// copyBetween copies the objects that revs names from the repository in
// the directory from into the new repository in the directory to.
func copyBetween(t *testing.T, from, revs, to string) error {
	t.Helper()
	return runCopy(t, packFrom(t, from, revs), indexInto(t, filepath.Join(to, ".git")))
}

// Verifies: RGT-001
func TestACopyWhoseReceiverEndsEarlyFails(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	r.write("big.bin", bigFile())
	r.commit(t)
	err := runCopy(t, packFrom(t, r.dir, r.head(t)+"\n"), indexInto(t, filepath.Join(t.TempDir(), "absent")))
	if err == nil || !strings.Contains(err.Error(), "git index-pack") || !strings.Contains(err.Error(), "requires a git repository") {
		t.Errorf("the copy returned %v, want an error that names git index-pack and holds its standard error", err)
	}
}

// Verifies: RGT-001
func TestACopyWhoseSenderFailsNamesItBeforeTheReceiver(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	dest := t.TempDir()
	git(t, dest, "init")
	err := copyBetween(t, r.dir, absentCommit+"\n", dest)
	if err == nil {
		t.Fatal("the copy returned no error")
	}
	msg := err.Error()
	pack, index := strings.Index(msg, "git pack-objects"), strings.Index(msg, "git index-pack")
	if pack < 0 || !strings.Contains(msg, absentCommit) {
		t.Errorf("the copy returned %v, want an error that names git pack-objects and holds its standard error", err)
	}
	// index-pack ends with an early EOF because of pack-objects: the cause is first.
	if index >= 0 && index < pack {
		t.Errorf("the copy returned %v, want git pack-objects, the cause, before git index-pack", err)
	}
}

// Verifies: RGT-001
func TestACopyWhoseProgramCannotStartReturnsAtOnceAndNamesIt(t *testing.T) {
	t.Parallel()
	absentDir := filepath.Join(t.TempDir(), "absent")
	t.Run("a sender that cannot start leaves the receiver unstarted", func(t *testing.T) {
		t.Parallel()
		r := newTestRepo(t)
		dest := t.TempDir()
		git(t, dest, "init")
		pack := packFrom(t, r.dir, r.head(t)+"\n")
		pack.Dir = absentDir
		index := indexInto(t, filepath.Join(dest, ".git"))
		err := runCopy(t, pack, index)
		if err == nil || !strings.Contains(err.Error(), "git pack-objects") {
			t.Errorf("the copy returned %v, want an error that names git pack-objects", err)
		}
		if index.Process != nil {
			t.Error("git index-pack was started although git pack-objects could not start")
		}
	})
	t.Run("a receiver that cannot start ends the sender that started", func(t *testing.T) {
		t.Parallel()
		dest := t.TempDir()
		git(t, dest, "init")
		// sleep runs for a minute unless it is killed, and holds the pipe.
		pack := exec.CommandContext(t.Context(), "sleep", "60")
		index := indexInto(t, filepath.Join(dest, ".git"))
		index.Dir = absentDir
		err := runCopy(t, pack, index)
		if err == nil || !strings.Contains(err.Error(), "git index-pack") {
			t.Errorf("the copy returned %v, want an error that names git index-pack", err)
		}
		if pack.ProcessState == nil {
			t.Error("the sender that started was not waited for")
		}
	})
}

// Verifies: RGT-001
func TestACheckoutOfAFileLargerThanAPipeHoldsTheTree(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	r.write("big.bin", bigFile())
	r.commit(t)
	_, work, _ := checkedOut(t, r)
	check := exec.CommandContext(t.Context(), "git", "cat-file", "--batch-check=%(objecttype)")
	check.Stdin = strings.NewReader(r.tree + "\n")
	got := strings.TrimSpace(inWorkspace(t, work, check))
	if got != "tree" {
		t.Errorf("the workspace's .git holds the tree %s as %q, want a tree", r.tree, got)
	}
}

// TestCheckTreeRefusesWhatIsNoTree: checkTree refuses a name that is not an
// object name, such as HEAD, and the object name of a commit, each with an
// error that names it, and takes the name of a tree.
//
// Verifies: GRD-009
func TestCheckTreeRefusesWhatIsNoTree(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	g, err := openRepository(t.Context(), r.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	commit := r.head(t)
	for _, tc := range []struct{ name, tree, why string }{
		{"HEAD", "HEAD", "is not the name of a tree"},
		{"a commit", commit, "has no tree " + commit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if err := g.checkTree(t.Context(), tc.tree); err == nil || !strings.Contains(err.Error(), tc.tree) || !strings.Contains(err.Error(), tc.why) {
				t.Errorf("checkTree(%q) = %v, want an error that names it and says %q", tc.tree, err, tc.why)
			}
		})
	}
	if err := g.checkTree(t.Context(), r.tree); err != nil {
		t.Errorf("checkTree of the tree %s = %v, want none", r.tree, err)
	}
}

// TestReadingAFileOfACommitNamedByABranchIsRefused: the name of a branch is not
// an object name, so reading a file of the commit `main` is an error that names
// it.
//
// Verifies: GRD-009
func TestReadingAFileOfACommitNamedByABranchIsRefused(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	g, err := openRepository(t.Context(), r.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := g.file(t.Context(), "main", "README.md")
	if err == nil || !strings.Contains(err.Error(), `"main"`) {
		t.Errorf("file gives %q, %v; want an error that names \"main\"", got, err)
	}
}

// Verifies: RGT-002
func TestReadingAFileOfACommit(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	r.write(".form31/my parser.wasm", "module\n")
	r.commit(t)
	g, err := openRepository(t.Context(), r.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	commit := r.head(t)
	t.Run("a commit the repository lacks is an error", func(t *testing.T) {
		t.Parallel()
		got, err := g.file(t.Context(), absentCommit, ".form31/mod.wasm")
		if err == nil || !strings.Contains(err.Error(), absentCommit) {
			t.Errorf("file gives %q, %v; want an error that names %s", got, err, absentCommit)
		}
	})
	t.Run("a commit without the path gives no file and no error", func(t *testing.T) {
		t.Parallel()
		if got, err := g.file(t.Context(), commit, ".form31/mod.wasm"); got != nil || err != nil {
			t.Errorf("file gives %q, %v; want no file and no error", got, err)
		}
	})
	t.Run("the name of a tree is an error that says it is not a commit", func(t *testing.T) {
		t.Parallel()
		got, err := g.file(t.Context(), r.tree, "README.md")
		if err == nil || !strings.Contains(err.Error(), r.tree) || !strings.Contains(err.Error(), "is not a commit") {
			t.Errorf("file gives %q, %v; want an error that names %s and says it is not a commit", got, err, r.tree)
		}
	})
	t.Run("a path with a space gives the file's content", func(t *testing.T) {
		t.Parallel()
		got, err := g.file(t.Context(), commit, ".form31/my parser.wasm")
		if err != nil || string(got) != "module\n" {
			t.Errorf("file gives %q, %v; want the content", got, err)
		}
	})
	t.Run("a path with a newline is an error", func(t *testing.T) {
		t.Parallel()
		// git cat-file --batch would read it as two requests.
		got, err := g.file(t.Context(), commit, "README.md\n.form31/mod.wasm")
		if err == nil {
			t.Errorf("file gives %q and no error, want an error", got)
		}
	})
}

// Verifies: RGT-002
func TestTheTypeOfAnObject(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	g, err := openRepository(t.Context(), r.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, object, want string }{
		{"a commit is a commit", r.head(t), "commit"},
		{"a tree is a tree", r.tree, "tree"},
		{"an object the repository lacks has no type", absentCommit, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got, err := g.objectType(t.Context(), tc.object); err != nil || got != tc.want {
				t.Errorf("the type of %s is %q, %v; want %q", tc.object, got, err, tc.want)
			}
		})
	}
}

// Verifies: RGT-003
func TestAnEntryOfGitCatFileBatch(t *testing.T) {
	t.Parallel()
	maxInt := strconv.Itoa(math.MaxInt)
	for _, tc := range []struct {
		name, out string
		want      batchEntry
		rest      string
		wantErr   bool
	}{
		{"a blob is read with its content and the rest", "abc blob 2\nab\nnext", batchEntry{kind: "blob", content: []byte("ab")}, "next", false},
		{"an empty blob ends with its newline", "abc blob 0\n\n", batchEntry{kind: "blob"}, "", false},
		{"a missing object with spaces in its name", "abc:a b.txt missing\nnext", batchEntry{missing: true}, "next", false},
		{"a header with no newline is an error", "abc blob 2", batchEntry{}, "", true},
		{"a header with two fields is an error", "abc blob\n", batchEntry{}, "", true},
		{"a header with four fields is an error", "abc blob 2 x\nab\n", batchEntry{}, "", true},
		{"a size that is no number is an error", "abc blob x\nab\n", batchEntry{}, "", true},
		{"a negative size is an error", "abc blob -1\nab\n", batchEntry{}, "", true},
		{"a size larger than the rest is an error", "abc blob 5\nab\n", batchEntry{}, "", true},
		{"the largest size is an error and no overflow", "abc blob " + maxInt + "\nab\n", batchEntry{}, "", true},
		{"a content with no newline after it is an error", "abc blob 2\nab", batchEntry{}, "", true},
		{"a content followed by another byte is an error", "abc blob 2\nabX", batchEntry{}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, rest, err := readBatchEntry([]byte(tc.out))
			if (err != nil) != tc.wantErr {
				t.Fatalf("readBatchEntry(%q) gives the error %v, want an error: %v", tc.out, err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if got.missing != tc.want.missing || got.kind != tc.want.kind || string(got.content) != string(tc.want.content) || string(rest) != tc.rest {
				t.Errorf("readBatchEntry(%q) = %+v, %q; want %+v, %q", tc.out, got, rest, tc.want, tc.rest)
			}
		})
	}
}

// testRepo is a repository made for a test, with one commit.
type testRepo struct {
	t    *testing.T
	dir  string
	tree string
}

// newTestRepo makes a repository whose one commit holds a regular file,
// an executable, a symbolic link, a file in a directory and a .gitignore.
func newTestRepo(t *testing.T) *testRepo {
	t.Helper()
	r := &testRepo{t: t, dir: t.TempDir()}
	r.run(exec.CommandContext(t.Context(), "git", "init", "--quiet", "--initial-branch=main"))
	files := map[string]string{
		"README.md":            "read me\n",
		"internal/runner/a.go": "package runner\n",
		".gitignore":           "/bin/\n",
	}
	for name, content := range files {
		r.write(name, content)
	}
	r.write("run.sh", "#!/bin/sh\n")
	root := openRoot(t, r.dir)
	if err := root.Chmod("run.sh", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := root.Symlink("README.md", "link"); err != nil {
		t.Fatal(err)
	}
	r.run(exec.CommandContext(t.Context(), "git", "add", "--all"))
	r.run(exec.CommandContext(t.Context(), "git", "-c", "user.name=Test", "-c", "user.email=test@example.com",
		"commit", "--quiet", "--message=first"))
	r.tree = strings.TrimSpace(r.run(exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD^{tree}")))
	return r
}

// write writes content to the file name of the repository's working tree.
func (r *testRepo) write(name, content string) {
	r.t.Helper()
	writeFile(r.t, r.dir, name, content)
}

// commit commits every file of the working tree and makes its tree the
// repository's tree.
func (r *testRepo) commit(t *testing.T) {
	t.Helper()
	r.run(exec.CommandContext(t.Context(), "git", "add", "--all"))
	r.run(exec.CommandContext(t.Context(), "git", "-c", "user.name=Test", "-c", "user.email=test@example.com",
		"commit", "--quiet", "--message=next"))
	r.tree = strings.TrimSpace(r.run(exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD^{tree}")))
}

// head returns the name of the repository's last commit.
func (r *testRepo) head(t *testing.T) string {
	t.Helper()
	return strings.TrimSpace(r.run(exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD")))
}

// run runs cmd in the repository and returns its output.
func (r *testRepo) run(cmd *exec.Cmd) string {
	r.t.Helper()
	cmd.Dir = r.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("%v: %v\n%s", cmd.Args, err, out)
	}
	return string(out)
}

// openRoot opens the directory dir as a root, through which the tests
// reach the files below it, and closes it when the test ends.
func openRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

// writeFile writes content to the file name below the directory dir,
// making its directories.
func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	root := openRoot(t, dir)
	if err := root.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(name, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// checkedOut returns the repository's git and a workspace and index in a
// new directory, with the repository's tree checked out in the workspace.
func checkedOut(t *testing.T, r *testRepo) (repository, string, string) {
	t.Helper()
	g, err := openRepository(t.Context(), r.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	work, index := filepath.Join(dir, "workspace"), filepath.Join(dir, "index")
	if err := g.checkout(t.Context(), workspaceTrees{Input: r.tree}, work, index); err != nil {
		t.Fatal(err)
	}
	return g, work, index
}

func TestACheckoutHoldsTheTree(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	_, work, _ := checkedOut(t, r)
	root := openRoot(t, work)
	for name, want := range map[string]string{"README.md": "read me\n", "internal/runner/a.go": "package runner\n"} {
		got, err := root.ReadFile(name)
		if err != nil || string(got) != want {
			t.Errorf("%s holds %q, %v; want %q", name, got, err, want)
		}
	}
	if info, err := root.Stat("run.sh"); err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("run.sh is %v, %v; want an executable", info, err)
	}
	if target, err := root.Readlink("link"); err != nil || target != "README.md" {
		t.Errorf("link points to %q, %v; want README.md", target, err)
	}
	if info, err := root.Stat(".git"); err != nil || !info.IsDir() {
		t.Errorf("the workspace's .git is %v, %v; want a directory (decision 0247)", info, err)
	}
}

func TestACheckoutLeavesTheRepositoryAlone(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	r.write("README.md", "changed but not committed\n")
	before := r.run(exec.CommandContext(t.Context(), "git", "status", "--porcelain"))
	checkedOut(t, r)
	if after := r.run(exec.CommandContext(t.Context(), "git", "status", "--porcelain")); after != before {
		t.Errorf("git status was\n%s\nand is now\n%s", before, after)
	}
}

func TestAnUnchangedWorkspaceHasTheInputTree(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	g, work, index := checkedOut(t, r)
	got, err := g.writeTree(t.Context(), work, index)
	if err != nil {
		t.Fatal(err)
	}
	if got != r.tree {
		t.Errorf("the tree of the unchanged workspace is %s, want the input tree %s", got, r.tree)
	}
}

func TestTheChangedPaths(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	g, work, index := checkedOut(t, r)
	writeFile(t, work, "internal/runner/b.go", "package runner\n")
	writeFile(t, work, "README.md", "changed\n")
	if err := openRoot(t, work).Remove("run.sh"); err != nil {
		t.Fatal(err)
	}
	// An ignored file is not part of the tree.
	writeFile(t, work, "bin/f31", "binary\n")
	tree, err := g.writeTree(t.Context(), work, index)
	if err != nil {
		t.Fatal(err)
	}
	got, err := g.changed(t.Context(), r.tree, tree)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"README.md", "internal/runner/b.go", "run.sh"}; !slices.Equal(got, want) {
		t.Errorf("the changed paths are %q, want %q", got, want)
	}
}

func TestACheckoutOfAMissingTreeFails(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	g, err := openRepository(t.Context(), r.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, tree := range []string{absentCommit, "not a tree", "HEAD", ""} {
		if err := g.checkout(t.Context(), workspaceTrees{Input: tree}, filepath.Join(dir, "w"), filepath.Join(dir, "i")); err == nil {
			t.Errorf("the checkout of %q gives no error", tree)
		}
	}
}

// TestTheWorkspaceGitHoldsTheBaseTree: the workspace's .git holds the
// objects of the base tree, with the ref refs/form31/base pointing at it,
// while its files and its one commit stay those of the input tree
// (decision 0285).
func TestTheWorkspaceGitHoldsTheBaseTree(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	base := r.tree
	r.write("README.md", "read me again\n")
	r.run(exec.CommandContext(t.Context(), "git", "-c", "user.name=Test", "-c", "user.email=test@example.com",
		"commit", "--quiet", "--all", "--message=second"))
	r.tree = strings.TrimSpace(r.run(exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD^{tree}")))
	g, err := openRepository(t.Context(), r.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	work := filepath.Join(dir, "workspace")
	if err := g.checkout(t.Context(), workspaceTrees{Input: r.tree, Base: base}, work, filepath.Join(dir, "index")); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "rev-parse", "refs/form31/base"))); got != base {
		t.Errorf("refs/form31/base is %s, want the base tree %s", got, base)
	}
	if got := inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "show", "refs/form31/base:README.md")); got != "read me\n" {
		t.Errorf("README.md of the base tree is %q, want %q", got, "read me\n")
	}
	if got := strings.TrimSpace(inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD^{tree}"))); got != r.tree {
		t.Errorf("the workspace's commit holds the tree %s, want the input tree %s", got, r.tree)
	}
	if got := inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "status", "--porcelain", "--untracked-files=all")); got != "" {
		t.Errorf("git status in the workspace shows\n%s\nwant no changes", got)
	}
	if got, err := openRoot(t, work).ReadFile("README.md"); err != nil || string(got) != "read me again\n" {
		t.Errorf("the workspace's README.md holds %q, %v; want the input tree's", got, err)
	}
}

// TestTheWorkspaceGitHoldsTheArchivedTree: the workspace's .git holds the
// objects of the archived tree, with the ref refs/form31/archived pointing at
// it, beside the base tree, while its files and its one commit stay those
// of the input tree (decision 0443).
func TestTheWorkspaceGitHoldsTheArchivedTree(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	base := r.tree
	r.write("README.md", "archived\n")
	r.run(exec.CommandContext(t.Context(), "git", "-c", "user.name=Test", "-c", "user.email=test@example.com",
		"commit", "--quiet", "--all", "--message=archived"))
	archived := strings.TrimSpace(r.run(exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD^{tree}")))
	r.write("README.md", "fixed\n")
	r.run(exec.CommandContext(t.Context(), "git", "-c", "user.name=Test", "-c", "user.email=test@example.com",
		"commit", "--quiet", "--all", "--message=fixed"))
	r.tree = strings.TrimSpace(r.run(exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD^{tree}")))
	g, err := openRepository(t.Context(), r.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	work := filepath.Join(dir, "workspace")
	if err := g.checkout(t.Context(), workspaceTrees{Input: r.tree, Base: base, Archived: archived}, work, filepath.Join(dir, "index")); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "rev-parse", "refs/form31/archived"))); got != archived {
		t.Errorf("refs/form31/archived is %s, want the archived tree %s", got, archived)
	}
	if got := strings.TrimSpace(inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "rev-parse", "refs/form31/base"))); got != base {
		t.Errorf("refs/form31/base is %s, want the base tree %s", got, base)
	}
	if got := inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "show", "refs/form31/archived:README.md")); got != "archived\n" {
		t.Errorf("README.md of the archived tree is %q, want %q", got, "archived\n")
	}
	if got := strings.TrimSpace(inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD^{tree}"))); got != r.tree {
		t.Errorf("the workspace's commit holds the tree %s, want the input tree %s", got, r.tree)
	}
	if got := inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "status", "--porcelain", "--untracked-files=all")); got != "" {
		t.Errorf("git status in the workspace shows\n%s\nwant no changes", got)
	}
}

// TestACheckoutWithAMissingArchivedTreeFails: an archived tree that the
// repository does not have, or a name that is not a tree's, fails the
// checkout, as a missing base tree does.
func TestACheckoutWithAMissingArchivedTreeFails(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	g, err := openRepository(t.Context(), r.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, archived := range []string{absentCommit, "HEAD"} {
		trees := workspaceTrees{Input: r.tree, Base: r.tree, Archived: archived}
		if err := g.checkout(t.Context(), trees, filepath.Join(dir, archived[:4]), filepath.Join(dir, archived[:4]+"-index")); err == nil {
			t.Errorf("the checkout with the archived tree %q gives no error", archived)
		}
	}
}

// TestAWorkspaceWithNoBaseTreeHasNoBaseRef: an invocation with no base
// tree gets no refs/form31/base (decision 0285).
func TestAWorkspaceWithNoBaseTreeHasNoBaseRef(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	_, work, _ := checkedOut(t, r)
	if got := inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "for-each-ref", "refs/form31/")); got != "" {
		t.Errorf("the workspace has the refs\n%s\nwant none", got)
	}
}

// TestACheckoutWithAMissingBaseTreeFails: a base tree that the repository
// does not have fails the checkout, as a missing input tree does.
func TestACheckoutWithAMissingBaseTreeFails(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	g, err := openRepository(t.Context(), r.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, base := range []string{absentCommit, "HEAD"} {
		if err := g.checkout(t.Context(), workspaceTrees{Input: r.tree, Base: base}, filepath.Join(dir, base[:4]), filepath.Join(dir, base[:4]+"-index")); err == nil {
			t.Errorf("the checkout with the base %q gives no error", base)
		}
	}
}

func TestOpeningWhatIsNotARepositoryFails(t *testing.T) {
	t.Parallel()
	if _, err := openRepository(t.Context(), t.TempDir(), nil); err == nil {
		t.Error("openRepository of an empty directory gives no error")
	}
}

// inWorkspace runs the git command cmd in the directory dir of a
// workspace as an agent would, with the workspace's own .git and no
// configuration of the user's, and returns its output.
func inWorkspace(t *testing.T, dir string, cmd *exec.Cmd) string {
	t.Helper()
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Agent", "GIT_AUTHOR_EMAIL=agent@example.com",
		"GIT_COMMITTER_NAME=Agent", "GIT_COMMITTER_EMAIL=agent@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%q in the workspace: %v\n%s", cmd.Args, err, out)
	}
	return string(out)
}

func TestTheWorkspaceGitHasOneCommitOfTheInputTree(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	_, work, _ := checkedOut(t, r)
	if got := inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "status", "--porcelain", "--untracked-files=all")); got != "" {
		t.Errorf("git status in the workspace before the agent runs shows\n%s\nwant no changes", got)
	}
	if got := strings.TrimSpace(inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "rev-list", "--count", "HEAD"))); got != "1" {
		t.Errorf("the workspace's HEAD has %s commits, want 1", got)
	}
	if got := strings.TrimSpace(inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD^{tree}"))); got != r.tree {
		t.Errorf("the workspace's commit holds the tree %s, want the input tree %s", got, r.tree)
	}
}

func TestTheWorkspaceGitShowsTheAgentsChanges(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	_, work, _ := checkedOut(t, r)
	writeFile(t, work, "README.md", "changed\n")
	writeFile(t, work, "internal/runner/b.go", "package runner\n")
	if got := inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "diff", "--name-only")); got != "README.md\n" {
		t.Errorf("git diff --name-only in the workspace shows %q, want README.md", got)
	}
	if got := inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "status", "--porcelain", "--untracked-files=all")); got != " M README.md\n?? internal/runner/b.go\n" {
		t.Errorf("git status in the workspace shows %q", got)
	}
}

func TestTheWorkspaceGitStartsWithNoHooks(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	_, work, _ := checkedOut(t, r)
	if entries, err := os.ReadDir(filepath.Join(work, ".git", "hooks")); err == nil && len(entries) > 0 {
		t.Errorf("the workspace's .git has the hooks %v, want none", entries)
	}
}

func TestAnAgentCommitLeavesTheResultingTreeTheSameAsTheFiles(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	g, work, index := checkedOut(t, r)
	writeFile(t, work, "internal/runner/b.go", "package runner\n")
	writeFile(t, work, "README.md", "changed\n")
	inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "add", "--all"))
	inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "commit", "--quiet", "--message=agent"))
	inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "branch", "agent-branch"))
	// A file changed after the commit is part of the resulting tree, which
	// comes from the files and not from the agent's commit.
	writeFile(t, work, "README.md", "changed again\n")
	agentCommit := strings.TrimSpace(inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD")))
	tree, err := g.writeTree(t.Context(), work, index)
	if err != nil {
		t.Fatal(err)
	}
	got, err := g.changed(t.Context(), r.tree, tree)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"README.md", "internal/runner/b.go"}; !slices.Equal(got, want) {
		t.Errorf("the changed paths are %q, want %q", got, want)
	}
	cat := exec.CommandContext(t.Context(), "git", "cat-file", "--batch")
	cat.Stdin = strings.NewReader(tree + ":README.md\n")
	readme := r.run(cat)
	if _, content, _ := strings.Cut(readme, "\n"); content != "changed again\n\n" {
		t.Errorf("README.md in the resulting tree holds %q, want the file's content", readme)
	}
	checkNoGit(t, g, tree)
	// The agent's commit and branch never reach the project's repository.
	check := exec.CommandContext(t.Context(), "git", "cat-file", "--batch-check")
	check.Stdin = strings.NewReader(agentCommit + "\n")
	if got := r.run(check); got != agentCommit+" missing\n" {
		t.Errorf("the project's repository has the agent's commit %s", agentCommit)
	}
	if refs := r.run(exec.CommandContext(t.Context(), "git", "for-each-ref", "--format=%(refname)")); refs != "refs/heads/main\n" {
		t.Errorf("the project's repository has the refs %q, want only refs/heads/main", refs)
	}
}

// checkNoGit fails the test when the tree of the repository g has a path
// with a .git in it or a gitlink.
func checkNoGit(t *testing.T, g repository, tree string) {
	t.Helper()
	raw, err := g.run(exec.CommandContext(t.Context(), "git", "diff-tree", "--stdin", "-r", "-z", "--no-renames"),
		"", "", []byte(g.emptyTree+" "+tree+"\n"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := shared.IndexInfo(raw)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(string(info), "\x00"), "\x00") {
		mode, path, _ := strings.Cut(line, "\t")
		if strings.HasPrefix(mode, "160000") || slices.Contains(strings.Split(path, "/"), ".git") {
			t.Errorf("the resulting tree has %q", line)
		}
	}
}

func TestANestedGitIsLeftOutOfTheResultingTree(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	g, work, index := checkedOut(t, r)
	// A nested repository with a commit, which git add would record as a
	// gitlink, and a directory of the input tree that becomes one.
	writeFile(t, work, "vendor/lib/x.go", "package lib\n")
	inWorkspace(t, filepath.Join(work, "vendor", "lib"), exec.CommandContext(t.Context(), "git", "init", "--quiet"))
	inWorkspace(t, filepath.Join(work, "vendor", "lib"), exec.CommandContext(t.Context(), "git", "add", "--all"))
	inWorkspace(t, filepath.Join(work, "vendor", "lib"), exec.CommandContext(t.Context(), "git", "commit", "--quiet", "--message=nested"))
	inWorkspace(t, filepath.Join(work, "internal"), exec.CommandContext(t.Context(), "git", "init", "--quiet"))
	writeFile(t, work, "internal/runner/b.go", "package runner\n")
	inWorkspace(t, filepath.Join(work, "internal"), exec.CommandContext(t.Context(), "git", "add", "--all"))
	inWorkspace(t, filepath.Join(work, "internal"), exec.CommandContext(t.Context(), "git", "commit", "--quiet", "--message=nested"))
	// An ignored file in a nested repository stays out.
	writeFile(t, work, "vendor/lib/bin/x", "binary\n")
	writeFile(t, work, ".gitignore", "/bin/\nbin/\n")
	// A .git file, as a linked work tree has.
	writeFile(t, work, "docs/.git", "gitdir: /nowhere\n")
	writeFile(t, work, "docs/a.md", "a\n")
	tree, err := g.writeTree(t.Context(), work, index)
	if err != nil {
		t.Fatal(err)
	}
	got, err := g.changed(t.Context(), r.tree, tree)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{".gitignore", "docs/a.md", "internal/runner/b.go", "vendor/lib/x.go"}; !slices.Equal(got, want) {
		t.Errorf("the changed paths are %q, want %q", got, want)
	}
	checkNoGit(t, g, tree)
}

func TestTheResultingTreeKeepsTheIgnoreRules(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	// A file that the .gitignore ignores but the input tree tracks stays,
	// and its change is recorded.
	r.write("bin/kept", "kept\n")
	r.run(exec.CommandContext(t.Context(), "git", "add", "--force", "bin/kept"))
	r.tree = strings.TrimSpace(r.run(exec.CommandContext(t.Context(), "git", "write-tree")))
	g, work, index := checkedOut(t, r)
	if got := inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "status", "--porcelain", "--untracked-files=all")); got != "" {
		t.Errorf("git status in the workspace shows\n%s\nwant no changes", got)
	}
	writeFile(t, work, "bin/kept", "changed\n")
	writeFile(t, work, "bin/f31", "binary\n")
	writeFile(t, work, "internal/.gitignore", "*.tmp\n")
	writeFile(t, work, "internal/runner/x.tmp", "temporary\n")
	// A file replaced by a directory, and a directory replaced by a file.
	if err := openRoot(t, work).Remove("README.md"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, work, "README.md/inside", "inside\n")
	if err := openRoot(t, work).RemoveAll("internal/runner"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, work, "internal/runner", "now a file\n")
	tree, err := g.writeTree(t.Context(), work, index)
	if err != nil {
		t.Fatal(err)
	}
	got, err := g.changed(t.Context(), r.tree, tree)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"README.md", "README.md/inside", "bin/kept", "internal/.gitignore", "internal/runner", "internal/runner/a.go"}
	if !slices.Equal(got, want) {
		t.Errorf("the changed paths are %q, want %q", got, want)
	}
}

func TestAHookTheAgentWritesNeverRunsOutsideTheWorkspace(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	g, work, index := checkedOut(t, r)
	// Each hook leaves a mark in the test's own directory, wherever it runs.
	marks := t.TempDir()
	hooks := filepath.Join(work, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o750); err != nil {
		t.Fatal(err)
	}
	names := []string{"pre-commit", "post-commit", "post-checkout", "post-index-change", "pre-auto-gc", "reference-transaction"}
	for _, name := range names {
		script := "#!/bin/sh\ntouch '" + filepath.Join(marks, name) + "'\n"
		writeFile(t, hooks, name, script)
		if err := openRoot(t, hooks).Chmod(name, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// The agent also points git at an fsmonitor command and its hooks.
	inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "config", "core.fsmonitor", ".git/hooks/pre-commit"))
	inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "config", "core.hooksPath", ".git/hooks"))
	writeFile(t, work, "internal/runner/b.go", "package runner\n")
	tree, err := g.writeTree(t.Context(), work, index)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.changed(t.Context(), r.tree, tree); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(marks); err != nil || len(entries) > 0 {
		t.Errorf("hooks the agent wrote ran when the runner computed the tree: %v, %v", entries, err)
	}
	// The hooks work in the workspace itself, so the check above is not
	// empty.
	inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "add", "--all"))
	if _, err := os.Stat(filepath.Join(marks, "post-index-change")); err != nil {
		t.Errorf("the agent's hook did not run in the workspace either: %v", err)
	}
	if _, err := os.Stat(filepath.Join(r.dir, ".git", "hooks", "pre-commit")); !os.IsNotExist(err) {
		t.Errorf("the project's repository has a pre-commit hook: %v", err)
	}
}

func TestAGitlinkOfTheInputTreeStays(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	sub := newTestRepo(t)
	commit := strings.TrimSpace(sub.run(exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD")))
	link := exec.CommandContext(t.Context(), "git", "update-index", "--index-info")
	link.Stdin = strings.NewReader("160000 " + commit + "\tthird_party/sub\n")
	r.run(link)
	r.tree = strings.TrimSpace(r.run(exec.CommandContext(t.Context(), "git", "write-tree")))
	g, work, index := checkedOut(t, r)
	if got := inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "status", "--porcelain", "--untracked-files=all")); got != "" {
		t.Errorf("git status in the workspace shows\n%s\nwant no changes", got)
	}
	// The agent makes a repository with a commit of its own where the
	// gitlink is.
	writeFile(t, work, "third_party/sub/x.go", "package sub\n")
	inWorkspace(t, filepath.Join(work, "third_party", "sub"), exec.CommandContext(t.Context(), "git", "init", "--quiet"))
	inWorkspace(t, filepath.Join(work, "third_party", "sub"), exec.CommandContext(t.Context(), "git", "add", "--all"))
	inWorkspace(t, filepath.Join(work, "third_party", "sub"), exec.CommandContext(t.Context(), "git", "commit", "--quiet", "--message=agent"))
	tree, err := g.writeTree(t.Context(), work, index)
	if err != nil {
		t.Fatal(err)
	}
	if tree != r.tree {
		got, _ := g.changed(t.Context(), r.tree, tree)
		t.Errorf("the resulting tree changes %q, want the gitlink as it was", got)
	}
}

func TestAWorkspaceOfASHA256Repository(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := &testRepo{t: t, dir: dir}
	r.run(exec.CommandContext(t.Context(), "git", "init", "--quiet", "--object-format=sha256"))
	r.write("README.md", "read me\n")
	r.run(exec.CommandContext(t.Context(), "git", "add", "--all"))
	r.tree = strings.TrimSpace(r.run(exec.CommandContext(t.Context(), "git", "write-tree")))
	_, work, _ := checkedOut(t, r)
	if got := strings.TrimSpace(inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD^{tree}"))); got != r.tree {
		t.Errorf("the workspace's commit holds the tree %s, want %s", got, r.tree)
	}
	if got := inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "status", "--porcelain", "--untracked-files=all")); got != "" {
		t.Errorf("git status in the workspace shows\n%s\nwant no changes", got)
	}
}

func TestAnEmptyInputTree(t *testing.T) {
	t.Parallel()
	r := newTestRepo(t)
	g, err := openRepository(t.Context(), r.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	work, index := filepath.Join(dir, "workspace"), filepath.Join(dir, "index")
	if err := g.checkout(t.Context(), workspaceTrees{Input: g.emptyTree}, work, index); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(inWorkspace(t, work, exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD^{tree}"))); got != g.emptyTree {
		t.Errorf("the workspace's commit holds the tree %s, want the empty tree", got)
	}
}
