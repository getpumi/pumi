// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	forgev1alpha1 "form31.dev/form31/api/gen/form31/forge/v1alpha1"
)

// mergeTrunk finishes an update that succeeded (trunk-update UPD-003): it reads
// the adapter's output, copies the trunk commit, with its history back to the
// head commit's parent and their objects, from the workspace's repository work
// into the project's, and merges it into the head commit. It sets the result's
// tree to the merged tree and its output to the adapter's with the conflicting
// paths. It returns an error, with the result left as it was, when the output,
// the commit, its history or its tree is missing or wrong.
func (r *run) mergeTrunk(ctx context.Context, work string, result *eventsv1alpha1.InvocationResult) error {
	var out forgev1alpha1.Update
	if err := protojson.Unmarshal([]byte(result.GetOutput()), &out); err != nil {
		return fmt.Errorf("the update's output does not parse: %w", err)
	}
	g := r.repo
	head := r.doc.GetForgeAction().GetHeadCommit().GetName()
	switch {
	case out.GetTrunkCommit() == "":
		return errors.New("the update's output has no commit")
	case !g.isObjectName(out.GetTrunkCommit()):
		return fmt.Errorf("the update's commit %q is not the name of a commit", out.GetTrunkCommit())
	case !g.isObjectName(out.GetTrunkTree()):
		return fmt.Errorf("the update's tree %q is not the name of a tree", out.GetTrunkTree())
	case !g.isObjectName(head):
		return fmt.Errorf("the head commit %q is not the name of a commit", head)
	}
	base, err := g.parentOf(ctx, head)
	if err != nil {
		return err
	}
	if err := g.fetchFromWorkspace(ctx, work, out.GetTrunkCommit(), base); err != nil {
		return fmt.Errorf("the workspace's repository does not hold the trunk commit %s and its history back to the base commit %s: %w", out.GetTrunkCommit(), base, err)
	}
	if err := g.checkTrunk(ctx, out.GetTrunkCommit(), out.GetTrunkTree(), base); err != nil {
		return err
	}
	tree, conflicts, err := g.mergeTrees(ctx, head, out.GetTrunkCommit())
	if err != nil {
		return err
	}
	out.Conflicts = conflicts
	data, err := protojson.Marshal(&out)
	if err != nil {
		return fmt.Errorf("the update's output could not be written: %w", err)
	}
	result.Output, result.Tree = string(data), tree
	return nil
}

// parentOf returns the one parent of the commit of the project's repository,
// the plan's base commit.
func (r repository) parentOf(ctx context.Context, commit string) (string, error) {
	out, err := r.run(exec.CommandContext(ctx, "git", "rev-list", "--parents", "--max-count=1", "--stdin"), "", "", []byte(commit+"\n"))
	if err != nil {
		return "", fmt.Errorf("the head commit %s is not in the project's repository: %w", commit, err)
	}
	fields := strings.Fields(out)
	if len(fields) != 2 || fields[0] != commit || !r.isObjectName(fields[1]) {
		return "", fmt.Errorf("the head commit %s has no single parent, the plan's base commit: git rev-list printed %q", commit, strings.TrimSpace(out))
	}
	return fields[1], nil
}

// fetchFromWorkspace copies every commit of the workspace's repository from
// trunk back to base, with every object of their trees, into the project's
// repository: git pack-objects on the workspace's .git, into git index-pack on
// the project's, as workspaceGit copies the other way. It fails when the
// workspace lacks the trunk commit or the base commit. It does not fail when a
// commit between them is missing from a shallow workspace that holds the base:
// git pack-objects and git index-pack both end well then, so checkTrunk checks
// the history in the project's repository.
func (r repository) fetchFromWorkspace(ctx context.Context, work, trunk, base string) error {
	ws := workspaceRepository{work: work, gitDir: filepath.Join(work, ".git"), objectFormat: r.objectFormat, env: r.env}
	pack := ws.command(exec.CommandContext(ctx, "git", "pack-objects", "--revs", "--stdout", "--quiet"), false)
	pack.Stdin = strings.NewReader(trunk + "\n^" + base + "\n")
	return copyObjects(pack, r.command(exec.CommandContext(ctx, "git", "index-pack", "--stdin")))
}

// checkTrunk checks in the project's repository that the commit holds the tree,
// that every commit from it back to base is there with every object of their
// trees, and that base is its ancestor. The history is checked here and not
// left to fetchFromWorkspace: from a shallow workspace that holds the base, git
// pack-objects and git index-pack end well with a parent of the trunk commit
// missing, which only a walk of the project's repository, which is not
// shallow, finds.
func (r repository) checkTrunk(ctx context.Context, commit, tree, base string) error {
	out, err := r.run(exec.CommandContext(ctx, "git", "rev-list", "--no-walk", "--format=%T", "--stdin"), "", "", []byte(commit+"\n"))
	if err != nil {
		return fmt.Errorf("the trunk commit %s is not in the project's repository: %w", commit, err)
	}
	if lines := strings.Split(strings.TrimSpace(out), "\n"); lines[len(lines)-1] != tree {
		return fmt.Errorf("the update's tree %s is not the tree of the trunk commit %s", tree, commit)
	}
	if _, err := r.run(exec.CommandContext(ctx, "git", "rev-list", "--objects", "--stdin"), "", "", []byte(commit+"\n^"+base+"\n")); err != nil {
		return fmt.Errorf("the history of the trunk commit %s back to the base commit %s is not all in the project's repository: %w", commit, base, err)
	}
	out, err = r.run(exec.CommandContext(ctx, "git", "rev-list", "--stdin"), "", "", []byte("^"+commit+"\n"+base+"\n"))
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) != "" {
		return fmt.Errorf("the base commit %s is not an ancestor of the trunk commit %s", base, commit)
	}
	return nil
}

// mergeTrees merges the commit trunk into the commit head with git merge-tree,
// whose merge base is the commits' newest common ancestor, in the project's
// repository. It returns the merged tree, which holds the conflict markers that
// git wrote, and the paths that conflict. The tree is the one that git
// merge-tree wrote, so it is not checked to be a tree.
func (r repository) mergeTrees(ctx context.Context, head, trunk string) (string, []*forgev1alpha1.Update_Conflict, error) {
	out, err := r.run(exec.CommandContext(ctx, "git", "merge-tree", "--write-tree", "--stdin"), "", "", []byte(head+" "+trunk+"\n"))
	if err != nil {
		return "", nil, fmt.Errorf("the trunk commit %s could not be merged into the head commit %s: %w", trunk, head, err)
	}
	tree, conflicts, err := parseMergeTree(out)
	if err != nil {
		return "", nil, err
	}
	if err := r.findMarkers(ctx, tree, conflicts); err != nil {
		return "", nil, err
	}
	return tree, conflicts, nil
}

// parseMergeTree reads the output of git merge-tree --write-tree --stdin of one
// merge: the fields, each ended by NUL, are 1 for a clean merge and 0 for one
// with conflicts, the merged tree, the conflicted file info, each as "<mode>
// <object> <stage>\t<path>", and an empty field, then the messages. It returns
// the merged tree and the conflicts, which hold the stages that have each path.
func parseMergeTree(out string) (string, []*forgev1alpha1.Update_Conflict, error) {
	fields := strings.Split(out, "\x00")
	if len(fields) < 3 || (fields[0] != "0" && fields[0] != "1") {
		return "", nil, fmt.Errorf("git merge-tree printed %q", out)
	}
	tree := fields[1]
	s := conflictStages{byPath: map[string]*forgev1alpha1.Update_Conflict{}, regular: map[int]map[string]bool{2: {}, 3: {}}}
	for _, entry := range fields[2:] {
		if entry == "" {
			break
		}
		path, mode, stage, err := parseStageEntry(entry)
		if err != nil {
			return "", nil, err
		}
		s.add(path, mode, stage)
	}
	// A conflict can have markers only when both the plan and the trunk hold a
	// regular file at the path; findMarkers then reads the merged file. The
	// order of the stages in git's output does not matter.
	for _, c := range s.conflicts {
		c.Markers = s.regular[2][c.GetPath()] && s.regular[3][c.GetPath()]
	}
	return tree, s.conflicts, nil
}

// conflictStages gathers the conflicts of the conflicted file info, in the
// order of their first entry, and the paths whose stage 2 or 3 is a regular
// file, by stage.
type conflictStages struct {
	conflicts []*forgev1alpha1.Update_Conflict
	byPath    map[string]*forgev1alpha1.Update_Conflict
	regular   map[int]map[string]bool
}

// add records that the stage of path, from 1 to 3, holds a file of mode.
func (s *conflictStages) add(path, mode string, stage int) {
	c := s.byPath[path]
	if c == nil {
		c = &forgev1alpha1.Update_Conflict{Path: path}
		s.byPath[path] = c
		s.conflicts = append(s.conflicts, c)
	}
	switch stage {
	case 1:
		c.InBase = true
	case 2:
		c.InPlan = true
	case 3:
		c.InTrunk = true
	}
	if stage != 1 && isRegularMode(mode) {
		s.regular[stage][path] = true
	}
}

// parseStageEntry reads an entry of the conflicted file info, "<mode> <object>
// <stage>\t<path>", into its path, mode and stage, from 1 to 3.
func parseStageEntry(entry string) (path, mode string, stage int, err error) {
	meta, path, ok := strings.Cut(entry, "\t")
	parts := strings.Fields(meta)
	if !ok || len(parts) != 3 {
		return "", "", 0, fmt.Errorf("git merge-tree printed the conflicted file info %q", entry)
	}
	stage, err = strconv.Atoi(parts[2])
	if err != nil || stage < 1 || stage > 3 {
		return "", "", 0, fmt.Errorf("git merge-tree printed the stage %q of %q", parts[2], path)
	}
	return path, parts[0], stage, nil
}

// isRegularMode reports whether the git file mode is that of a regular file.
func isRegularMode(mode string) bool { return mode == "100644" || mode == "100755" }

// findMarkers sets markers of each conflict to whether the file of the merged
// tree at its path holds a line that begins with <<<<<<<, as git writes for the
// conflict of two regular text files that both changed. parseMergeTree left it
// set for a conflict of two regular files only, so a conflict such as
// modify/delete has it unset; a conflict of two binary files, where git writes
// no markers and keeps the plan's side, is unset here. A path with a newline,
// which git cat-file --batch cannot be asked for, is left unset. A file that
// held such a line before the merge also counts as one with markers.
func (r repository) findMarkers(ctx context.Context, tree string, conflicts []*forgev1alpha1.Update_Conflict) error {
	var asked []*forgev1alpha1.Update_Conflict
	var stdin strings.Builder
	for _, c := range conflicts {
		if c.GetMarkers() && !strings.Contains(c.GetPath(), "\n") {
			asked = append(asked, c)
			stdin.WriteString(tree + ":" + c.GetPath() + "\n")
		} else {
			c.Markers = false
		}
	}
	if len(asked) == 0 {
		return nil
	}
	out, err := r.run(exec.CommandContext(ctx, "git", "cat-file", "--batch"), "", "", []byte(stdin.String()))
	if err != nil {
		return err
	}
	rest := []byte(out)
	for _, c := range asked {
		if rest, err = readMarkers(c, rest); err != nil {
			return err
		}
	}
	return nil
}

// readMarkers reads the entry of git cat-file --batch at the start of out, the
// file of the conflict c in the merged tree, sets c's markers to whether it is a
// blob that holds a line that begins with <<<<<<<, and returns the rest of out.
// A missing file has no content and no markers, whatever its path holds, even
// spaces; any other object, such as a tree, has its content after the header,
// which is skipped so that the next header is read where it starts.
func readMarkers(c *forgev1alpha1.Update_Conflict, out []byte) ([]byte, error) {
	entry, rest, err := readBatchEntry(out)
	if err != nil {
		return nil, fmt.Errorf("%w for the file %s", err, c.GetPath())
	}
	c.Markers = entry.kind == "blob" &&
		(bytes.HasPrefix(entry.content, []byte("<<<<<<<")) || bytes.Contains(entry.content, []byte("\n<<<<<<<")))
	return rest, nil
}
