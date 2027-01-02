// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"form31.dev/form31/internal/shared"
)

// repository is a git repository that holds the trees of the invocations,
// such as the user's clone in embedded mode. The runner checks a tree out
// into a workspace with an index of its own, and computes the resulting
// tree from the workspace the same way, so the repository's own working
// tree, index and refs are never changed. Only new objects are written to
// it.
//
// Every git command has constant arguments: what varies is given in the
// environment (GIT_DIR, GIT_WORK_TREE and GIT_INDEX_FILE), on standard
// input or as the working directory.
type repository struct {
	// gitDir is the absolute path of the git directory.
	gitDir string
	// hashLength is the length in hexadecimal digits of an object name of
	// the repository's object format.
	hashLength int
	// objectFormat is the repository's object format, sha1 or sha256.
	objectFormat string
	// emptyTree is the name of the empty tree.
	emptyTree string
	// env is the environment of its git commands, the runner's without the
	// variable of the forge's token (forge-adapter FRG-004), or nil for the
	// process's own.
	env []string
}

// openRepository opens the repository that the directory dir is in, whose git
// commands run in the environment env, or the process's own when env is nil.
func openRepository(ctx context.Context, dir string, env []string) (repository, error) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--absolute-git-dir", "--show-object-format")
	cmd.Dir = dir
	cmd.Env = env
	out, err := output(cmd, nil)
	if err != nil {
		return repository{}, fmt.Errorf("the directory %s is not in a git repository: %w", dir, err)
	}
	lines := strings.Fields(out)
	if len(lines) != 2 {
		return repository{}, fmt.Errorf("git rev-parse in %s printed %q", dir, out)
	}
	r := repository{gitDir: lines[0], objectFormat: lines[1], env: env}
	switch lines[1] {
	case "sha1":
		r.hashLength = 40
	case "sha256":
		r.hashLength = 64
	default:
		return repository{}, fmt.Errorf("the repository %s has the object format %q", r.gitDir, lines[1])
	}
	// git mktree with no entries writes the empty tree and prints its name.
	empty, err := r.run(exec.CommandContext(ctx, "git", "mktree"), "", "", nil)
	if err != nil {
		return repository{}, err
	}
	r.emptyTree = strings.TrimSpace(empty)
	return r, nil
}

// run runs the git command cmd on the repository, with the work tree work
// and the index file index when they are not empty, the working directory
// work or else the git directory, and stdin on standard input. It returns
// the output without its last newline.
func (r repository) run(cmd *exec.Cmd, work, index string, stdin []byte) (string, error) {
	r.command(cmd)
	if work != "" {
		cmd.Env = append(cmd.Env, "GIT_WORK_TREE="+work)
		cmd.Dir = work
	}
	if index != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
	}
	return output(cmd, stdin)
}

// command sets up cmd to run on the repository, in its git directory, without
// the token's variable (forge-adapter FRG-004), and returns it.
func (r repository) command(cmd *exec.Cmd) *exec.Cmd {
	cmd.Env = append(environOr(r.env), "GIT_DIR="+r.gitDir)
	cmd.Dir = r.gitDir
	return cmd
}

// copyObjects runs pack, a git pack-objects --stdout, into index, a git
// index-pack --stdin, which copies the objects that pack names from pack's
// repository to index's. The two programs share a pipe that only they hold
// once both have started, so that when either ends the other ends too: a
// pack-objects whose reader is gone gets a broken pipe. It starts index-pack
// only after pack-objects started, so that a pack-objects that cannot start
// leaves nothing of index-pack's, such as a tmp_pack_* file, in its repository.
// Its error joins, for pack-objects and then index-pack, the error of each
// program that failed or could not start, with its name and, once it ran, its
// standard error, so that the cause, which is the program that ended first,
// comes first.
//
// Both commands must be made with exec.CommandContext, so that their context
// kills them; copyObjects sets their standard streams, and sets their WaitDelay
// to DefaultGrace, so that it does not wait for a process that inherited a
// standard error pipe, as a grandchild of pack-objects in the workspace's .git
// can, after the program itself ended.
func copyObjects(pack, index *exec.Cmd) error {
	reader, writer, err := os.Pipe()
	if err != nil {
		return err
	}
	var packErr, indexOut, indexErr bytes.Buffer
	pack.Stdout, pack.Stderr, pack.WaitDelay = writer, &packErr, DefaultGrace
	index.Stdin, index.Stdout, index.Stderr, index.WaitDelay = reader, &indexOut, &indexErr, DefaultGrace
	var startErr error
	if err := pack.Start(); err != nil {
		startErr = fmt.Errorf("git pack-objects: %w", err)
	} else if err := index.Start(); err != nil {
		startErr = fmt.Errorf("git index-pack: %w", err)
	}
	// The runner's ends of the pipe are closed whether or not both started, so
	// that no program waits on a pipe that the runner keeps open.
	_ = writer.Close()
	_ = reader.Close()
	if startErr != nil {
		// A pack-objects that started would block on the pipe's other end,
		// which nothing serves, or run to its end; kill it so that Wait returns.
		if pack.Process != nil {
			_ = pack.Process.Kill()
			_ = pack.Wait()
		}
		return startErr
	}
	indexRunErr := index.Wait()
	packRunErr := pack.Wait()
	var errs []error
	if packRunErr != nil {
		errs = append(errs, fmt.Errorf("git pack-objects: %w: %s", packRunErr, strings.TrimSpace(packErr.String())))
	}
	if indexRunErr != nil {
		errs = append(errs, fmt.Errorf("git index-pack: %w: %s", indexRunErr, strings.TrimSpace(indexErr.String())))
	}
	return errors.Join(errs...)
}

// output runs cmd with stdin on its standard input and returns its
// standard output, or an error that holds its standard error.
func output(cmd *exec.Cmd, stdin []byte) (string, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(stdin), &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s: %w: %s", strings.Join(cmd.Args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// isObjectName reports whether s is the full name of an object of the
// repository's object format, so that no revision or option can stand for it.
func (r repository) isObjectName(s string) bool {
	return regexp.MustCompile(fmt.Sprintf("^[0-9a-f]{%d}$", r.hashLength)).MatchString(s)
}

// checkTree refuses a tree that is not the full name of a tree object in
// the repository, so that a name such as HEAD cannot stand for a tree.
func (r repository) checkTree(ctx context.Context, tree string) error {
	if !r.isObjectName(tree) {
		return fmt.Errorf("%q is not the name of a tree", tree)
	}
	kind, err := r.objectType(ctx, tree)
	if err != nil {
		return err
	}
	if kind != "tree" {
		return fmt.Errorf("the repository has no tree %s", tree)
	}
	return nil
}

// objectType returns the type of the object that name is in the repository,
// such as commit or tree, or "" when the repository holds no such object. It
// gives git the name on standard input, so that its arguments stay constant.
func (r repository) objectType(ctx context.Context, name string) (string, error) {
	out, err := r.run(exec.CommandContext(ctx, "git", "cat-file", "--batch-check=%(objecttype)"), "", "", []byte(name+"\n"))
	if err != nil {
		return "", err
	}
	kind := strings.TrimSpace(out)
	if strings.HasSuffix(kind, " missing") {
		return "", nil
	}
	return kind, nil
}

// batchEntry is an entry of the output of git cat-file --batch.
type batchEntry struct {
	// missing is true when the repository holds no object of the name asked.
	missing bool
	// kind is the object's type, and content its content, when it is not
	// missing.
	kind    string
	content []byte
}

// readBatchEntry reads the entry of git cat-file --batch at the start of out
// and returns it with the rest of out. A header that ends with " missing" is a
// missing object, whatever name it holds, even one with spaces; any other
// header is "<object> <type> <size>", followed by the content and a newline,
// or else an error that quotes it.
func readBatchEntry(out []byte) (batchEntry, []byte, error) {
	header, after, ok := bytes.Cut(out, []byte("\n"))
	if !ok {
		return batchEntry{}, nil, fmt.Errorf("git cat-file printed the header %q with no newline", header)
	}
	if bytes.HasSuffix(header, []byte(" missing")) {
		return batchEntry{missing: true}, after, nil
	}
	fields := strings.Fields(string(header))
	if len(fields) != 3 {
		return batchEntry{}, nil, fmt.Errorf("git cat-file printed the header %q", header)
	}
	size, err := strconv.Atoi(fields[2])
	// size > len(after)-1 and not size+1 > len(after), which wraps for the
	// largest int; the content is followed by a newline.
	if err != nil || size < 0 || size > len(after)-1 || after[size] != '\n' {
		return batchEntry{}, nil, fmt.Errorf("git cat-file printed the header %q with no content of that size", header)
	}
	return batchEntry{kind: fields[1], content: after[:size]}, after[size+1:], nil
}

// workspaceTrees are the trees of a workspace: the input tree, which is
// checked out, and the trees that a check program reads from the
// workspace's .git, each at a ref of its own, when they are not empty.
type workspaceTrees struct {
	// Input is the tree that the workspace holds.
	Input string
	// Base is the plan's base tree, at refs/form31/base (decision 0285).
	Base string
	// Archived is the tree that the plan's last archive step left, at
	// refs/form31/archived (decision 0443).
	Archived string
}

// workspaceRef is a tree that the workspace's .git holds at a ref.
type workspaceRef struct {
	name, ref, tree string
}

// refs returns the trees of t that the workspace's .git holds at a ref,
// leaving out the empty ones.
func (t workspaceTrees) refs() []workspaceRef {
	var refs []workspaceRef
	for _, w := range []workspaceRef{
		{name: "base", ref: "refs/form31/base", tree: t.Base},
		{name: "archived", ref: "refs/form31/archived", tree: t.Archived},
	} {
		if w.tree != "" {
			refs = append(refs, w)
		}
	}
	return refs
}

// checkout checks the input tree out into the new directory work, with the
// index file index, which must be outside work, and gives the workspace a
// .git of its own with one commit of the tree (decision 0247). The
// workspace's .git also holds the objects of each other tree of trees that
// is not empty, with its ref pointing at it.
func (r repository) checkout(ctx context.Context, trees workspaceTrees, work, index string) error {
	tree := trees.Input
	if err := r.checkTree(ctx, tree); err != nil {
		return err
	}
	for _, w := range trees.refs() {
		if err := r.checkTree(ctx, w.tree); err != nil {
			return fmt.Errorf("the %s tree: %w", w.name, err)
		}
	}
	// The raw diff from the empty tree lists every file of the tree, with
	// its mode and object, which git update-index takes on standard input.
	raw, err := r.run(exec.CommandContext(ctx, "git", "diff-tree", "--stdin", "-r", "-z", "--no-renames"),
		"", "", []byte(r.emptyTree+" "+tree+"\n"))
	if err != nil {
		return err
	}
	text, err := shared.IndexInfo(raw)
	if err != nil {
		return err
	}
	info := []byte(text)
	if err := os.Mkdir(work, 0o750); err != nil {
		return err
	}
	if _, err := r.run(exec.CommandContext(ctx, "git", "update-index", "-z", "--index-info"), work, index, info); err != nil {
		return err
	}
	if _, err := r.run(exec.CommandContext(ctx, "git", "checkout-index", "--all", "--quiet"), work, index, nil); err != nil {
		return err
	}
	if err := r.workspaceGit(ctx, trees, work, info); err != nil {
		return fmt.Errorf("the workspace's .git could not be made: %w", err)
	}
	return nil
}

// The author and committer of the workspace's one commit, and its
// message.
const (
	workspaceCommitName    = shared.Form31Name
	workspaceCommitEmail   = shared.Form31Email
	workspaceCommitMessage = "The input tree of the invocation\n"
)

// workspaceGit makes the .git of the workspace work, which holds the
// files of tree, already checked out, with the index lines info: a new
// repository of the same object format with the objects of tree, an
// index of those files and one commit of tree on the branch main, so that
// git status in the workspace shows no changes (decision 0247).
//
// The repository has no hooks, and its git commands read no configuration
// of the user's or of the system's, so that nothing outside the workspace
// runs. The runner runs no git command on it afterwards, so nothing the
// agent does in it, such as a commit or a hook, reaches the resulting tree
// or the project's repository, except for the update, an external action:
// after the forge adapter ran, fetchFromWorkspace copies the trunk's commits
// out of it with git pack-objects, and checkTrunk checks them in the
// project's repository (trunk-update UPD-003).
func (r repository) workspaceGit(ctx context.Context, trees workspaceTrees, work string, info []byte) error {
	ws := workspaceRepository{work: work, gitDir: filepath.Join(work, ".git"), objectFormat: r.objectFormat, env: r.env}
	if _, err := ws.run(exec.CommandContext(ctx, "git", "init", "--quiet", "--template=", "--initial-branch=main"), false, nil); err != nil {
		return err
	}
	// The pack of every object of the input tree, and of the trees at
	// refs, goes from the project's repository to the workspace's, which
	// keeps the pack.
	revs := trees.Input + "\n"
	refs := ""
	for _, w := range trees.refs() {
		revs += w.tree + "\n"
		refs += "update " + w.ref + " " + w.tree + "\n"
	}
	pack := r.command(exec.CommandContext(ctx, "git", "pack-objects", "--revs", "--stdout", "--quiet"))
	pack.Stdin = strings.NewReader(revs)
	if err := copyObjects(pack, ws.command(exec.CommandContext(ctx, "git", "index-pack", "--stdin"), true)); err != nil {
		return err
	}
	if _, err := ws.run(exec.CommandContext(ctx, "git", "update-index", "-z", "--index-info"), true, info); err != nil {
		return err
	}
	// The index lines have no file times, which git status would take as
	// changes; the refresh reads them from the checked out files.
	if _, err := ws.run(exec.CommandContext(ctx, "git", "update-index", "-q", "--refresh"), true, nil); err != nil {
		return err
	}
	if _, err := ws.run(exec.CommandContext(ctx, "git", "commit", "--quiet", "--no-verify", "--allow-empty", "--file=-"),
		true, []byte(workspaceCommitMessage)); err != nil {
		return err
	}
	if refs == "" {
		return nil
	}
	// git update-ref reads its commands from standard input, so that its
	// arguments stay constant.
	_, err := ws.run(exec.CommandContext(ctx, "git", "update-ref", "--stdin"), false, []byte(refs))
	return err
}

// workspaceRepository is the .git of a workspace, on which the runner
// runs git only while it makes it.
type workspaceRepository struct {
	work, gitDir, objectFormat string
	// env is the environment of its git commands, the runner's without the
	// variable of the forge's token (forge-adapter FRG-004), or nil for the
	// process's own.
	env []string
}

// command sets up cmd to run on the workspace's repository, with its work
// tree and index when worktree is true, and with no configuration of the
// user's or of the system's.
func (w workspaceRepository) command(cmd *exec.Cmd, worktree bool) *exec.Cmd {
	cmd.Dir = w.work
	cmd.Env = append(environOr(w.env),
		"GIT_DIR="+w.gitDir,
		"GIT_DEFAULT_HASH="+w.objectFormat,
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME="+workspaceCommitName,
		"GIT_AUTHOR_EMAIL="+workspaceCommitEmail,
		"GIT_COMMITTER_NAME="+workspaceCommitName,
		"GIT_COMMITTER_EMAIL="+workspaceCommitEmail,
	)
	if worktree {
		cmd.Env = append(cmd.Env, "GIT_WORK_TREE="+w.work, "GIT_INDEX_FILE="+filepath.Join(w.gitDir, "index"))
	}
	return cmd
}

// run runs cmd on the workspace's repository with stdin on its standard
// input and returns its standard output.
func (w workspaceRepository) run(cmd *exec.Cmd, worktree bool, stdin []byte) (string, error) {
	return output(w.command(cmd, worktree), stdin)
}

// writeTree records every file of the workspace work in the index file
// index, as git add --all does, which leaves out the files that the
// .gitignore files ignore, writes the tree and returns its name. The
// index holds the input tree, from the checkout.
//
// The tree leaves out every .git (decision 0247). git add --all never
// records a .git, but it records a directory that holds a repository with
// a commit as a gitlink, a pointer to that commit. writeTree records the
// files of such a directory instead, leaving out its .git, and keeps each
// gitlink of the input tree as it was, because the agent's commits never
// leave the workspace.
func (r repository) writeTree(ctx context.Context, work, index string) (string, error) {
	inputLinks, err := r.gitlinks(ctx, work, index)
	if err != nil {
		return "", err
	}
	if _, err := r.run(exec.CommandContext(ctx, "git", "add", "--all"), work, index, nil); err != nil {
		return "", err
	}
	links, err := r.gitlinks(ctx, work, index)
	if err != nil {
		return "", err
	}
	nested, restore := compareGitlinks(inputLinks, links)
	if len(nested) > 0 {
		if _, err := r.run(exec.CommandContext(ctx, "git", "update-index", "-z", "--force-remove", "--stdin"),
			work, index, []byte(strings.Join(nested, "\x00")+"\x00")); err != nil {
			return "", err
		}
	}
	if len(restore) > 0 {
		if _, err := r.run(exec.CommandContext(ctx, "git", "update-index", "-z", "--index-info"), work, index, restore); err != nil {
			return "", err
		}
	}
	if err := r.addNested(ctx, work, index, nested); err != nil {
		return "", err
	}
	tree, err := r.run(exec.CommandContext(ctx, "git", "write-tree"), work, index, nil)
	return strings.TrimSpace(tree), err
}

// compareGitlinks compares the gitlinks links of the index after git add
// --all with the gitlinks inputLinks of the input tree. It returns the
// paths of the new gitlinks, each a directory with a repository of its
// own, sorted, and the index lines, for git update-index -z --index-info,
// that set each gitlink of the input tree back to what it was.
func compareGitlinks(inputLinks, links map[string]string) ([]string, []byte) {
	var restore bytes.Buffer
	var nested []string
	for p, entry := range links {
		if old, ok := inputLinks[p]; !ok {
			nested = append(nested, p)
		} else if old != entry {
			restore.WriteString(old + "\x00")
		}
	}
	for p, old := range inputLinks {
		if _, ok := links[p]; !ok {
			restore.WriteString(old + "\x00")
		}
	}
	slices.Sort(nested)
	return nested, restore.Bytes()
}

// gitlinks returns the gitlinks of the index file index by path, each as
// a line of git update-index -z --index-info without its NUL.
func (r repository) gitlinks(ctx context.Context, work, index string) (map[string]string, error) {
	out, err := r.run(exec.CommandContext(ctx, "git", "ls-files", "-z", "--stage"), work, index, nil)
	if err != nil {
		return nil, err
	}
	links := map[string]string{}
	for entry := range strings.SplitSeq(strings.TrimSuffix(out, "\x00"), "\x00") {
		// An entry is "<mode> <object> <stage>\t<path>".
		if !strings.HasPrefix(entry, "160000 ") {
			continue
		}
		meta, p, ok := strings.Cut(entry, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 {
			return nil, fmt.Errorf("git ls-files printed %q", entry)
		}
		links[p] = fields[0] + " " + fields[1] + "\t" + p
	}
	return links, nil
}

// addNested records in the index file index the files below the
// directories dirs of the workspace work, which hold repositories of
// their own, leaving out every .git and the files that the .gitignore
// files ignore.
func (r repository) addNested(ctx context.Context, work, index string, dirs []string) error {
	files, err := nestedFiles(work, dirs)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return nil
	}
	ignored, err := r.ignored(ctx, work, index, files)
	if err != nil {
		return err
	}
	var add bytes.Buffer
	for _, f := range files {
		if !ignored[f] {
			add.WriteString(f + "\x00")
		}
	}
	if add.Len() == 0 {
		return nil
	}
	_, err = r.run(exec.CommandContext(ctx, "git", "update-index", "-z", "--add", "--replace", "--stdin"), work, index, add.Bytes())
	return err
}

// nestedFiles returns the paths of the regular files and symbolic links
// below the directories dirs of the workspace work, leaving out every
// .git.
func nestedFiles(work string, dirs []string) ([]string, error) {
	var files []string
	for _, dir := range dirs {
		err := fs.WalkDir(os.DirFS(work), dir, func(p string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case strings.EqualFold(d.Name(), ".git") && d.IsDir():
				return fs.SkipDir
			case strings.EqualFold(d.Name(), ".git"):
				return nil
			case d.Type().IsRegular() || d.Type()&fs.ModeSymlink != 0:
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

// ignored returns which of the paths files of the workspace work the
// .gitignore files ignore.
func (r repository) ignored(ctx context.Context, work, index string, files []string) (map[string]bool, error) {
	out, err := r.run(exec.CommandContext(ctx, "git", "check-ignore", "-z", "--no-index", "--stdin"),
		work, index, []byte(strings.Join(files, "\x00")+"\x00"))
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && exit.ExitCode() == 1 {
		// git check-ignore exits with status 1 when it ignores no path.
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, err
	}
	ignored := map[string]bool{}
	for p := range strings.SplitSeq(strings.TrimSuffix(out, "\x00"), "\x00") {
		ignored[p] = true
	}
	return ignored, nil
}

// changed returns the paths of the files that differ between the trees
// from and to, added, changed or deleted, in git's order.
func (r repository) changed(ctx context.Context, from, to string) ([]string, error) {
	out, err := r.run(exec.CommandContext(ctx, "git", "diff-tree", "--stdin", "-r", "-z", "--name-only", "--no-renames"),
		"", "", []byte(from+" "+to+"\n"))
	if err != nil {
		return nil, err
	}
	_, rest, ok := strings.Cut(out, "\n")
	if !ok {
		return nil, fmt.Errorf("git diff-tree printed %q", out)
	}
	if rest == "" {
		return []string{}, nil
	}
	return strings.Split(strings.TrimSuffix(rest, "\x00"), "\x00"), nil
}

// file returns the content of the file at path in the commit, or nil when
// the commit does not hold a file there. It fails, with an error that names
// the commit, when the name is not that of a commit that the repository holds,
// so that a missing commit is never read as a commit without the file, and when
// the path holds a newline, which git cat-file --batch would read as two
// requests. It gives git the name on standard input, so that its arguments stay
// constant.
func (r repository) file(ctx context.Context, commit, path string) ([]byte, error) {
	if !r.isObjectName(commit) {
		return nil, fmt.Errorf("%q is not the name of a commit", commit)
	}
	if strings.Contains(path, "\n") {
		return nil, fmt.Errorf("the path %q of the commit %s holds a newline", path, commit)
	}
	kind, err := r.objectType(ctx, commit)
	if err != nil {
		return nil, err
	}
	if kind != "commit" {
		return nil, fmt.Errorf("%s is not a commit of the repository", commit)
	}
	out, err := r.run(exec.CommandContext(ctx, "git", "cat-file", "--batch"), "", "", []byte(commit+":"+path+"\n"))
	if err != nil {
		return nil, err
	}
	entry, _, err := readBatchEntry([]byte(out))
	if err != nil {
		return nil, fmt.Errorf("%w for %s:%s", err, commit, path)
	}
	if entry.kind != "blob" {
		return nil, nil
	}
	return entry.content, nil
}

// blob returns the git blob of the file at path in the tree.
func (r repository) blob(ctx context.Context, tree, path string) (string, error) {
	out, err := r.run(exec.CommandContext(ctx, "git", "cat-file", "--batch-check"), "", "", []byte(tree+":"+path+"\n"))
	if err != nil {
		return "", err
	}
	fields := strings.Fields(out)
	if len(fields) != 3 || fields[1] != "blob" {
		return "", fmt.Errorf("the tree %s holds no file at %s", tree, path)
	}
	return fields[0], nil
}
