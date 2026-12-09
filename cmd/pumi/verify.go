// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/prototext"

	attestationv1alpha1 "getpumi.dev/pumi/api/gen/pumi/attestation/v1alpha1"
	configv1alpha1 "getpumi.dev/pumi/api/gen/pumi/config/v1alpha1"
	policyv1alpha1 "getpumi.dev/pumi/api/gen/pumi/policy/v1alpha1"
	"getpumi.dev/pumi/internal/controlplane"
	"getpumi.dev/pumi/internal/controlplane/attestation"
)

// startRef is the ref of the clone that holds the start of the trunk check.
const startRef = "refs/pumi/start"

// trunkRepository is the clone that dir is in as the trunk check reads it
// (trunk-check TRK-002 to TRK-004). It runs git with constant arguments and
// gives the names on standard input (gosec G204).
type trunkRepository struct {
	dir string
	// trunk is the trunk branch.
	trunk string
	// config is the path of the configuration file relative to the root of the
	// repository, with forward slashes, or "" when it is not in the
	// repository.
	config string
}

// rememberingRepository is a trunkRepository that keeps the verdicts of the
// commits checked, for the checks of one pumi run, which makes them one at a
// time.
type rememberingRepository struct {
	*trunkRepository
	verdicts map[string]*attestationv1alpha1.TrunkReport_Commit
}

// Recall returns the verdict of the commit, when a check checked it.
func (r *rememberingRepository) Recall(commit string) (*attestationv1alpha1.TrunkReport_Commit, bool) {
	v, ok := r.verdicts[commit]
	return v, ok
}

// Remember keeps the verdicts of commits.
func (r *rememberingRepository) Remember(commits []*attestationv1alpha1.TrunkReport_Commit) {
	for _, c := range commits {
		r.verdicts[c.GetCommit()] = c
	}
}

// newTrunkRepository returns the clone that dir is in, for the configuration
// file at path whose trunk is trunk.
func newTrunkRepository(ctx context.Context, dir, path, trunk string) (*trunkRepository, error) {
	r := &trunkRepository{dir: dir, trunk: trunk}
	// A clone with no working tree holds no configuration file in it.
	inside, err := gitBytes(exec.CommandContext(ctx, "git", "rev-parse", "--is-inside-work-tree"), dir, "")
	if err != nil || strings.TrimSpace(string(inside)) != "true" {
		return r, err
	}
	root, err := gitBytes(exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel"), dir, "")
	if err != nil {
		return nil, err
	}
	if r.config, err = relativeTo(strings.TrimSuffix(string(root), "\n"), path); err != nil {
		return nil, err
	}
	return r, nil
}

// relativeTo returns path relative to root, with forward slashes, or "" when it
// is not below root. It resolves the links of the directories of both.
func relativeTo(root, path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, filepath.Join(parent, filepath.Base(abs)))
	if err != nil {
		return "", err
	}
	// A file outside the repository has no path in it.
	if !filepath.IsLocal(rel) {
		return "", nil
	}
	return filepath.ToSlash(rel), nil
}

// gitBytes runs cmd, whose arguments are constant, in dir with input on its
// standard input and returns what it printed, byte for byte.
func gitBytes(cmd *exec.Cmd, dir, input string) ([]byte, error) {
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// Trunk returns the trunk branch and its head commit.
func (r *trunkRepository) Trunk(ctx context.Context) (string, string, error) {
	head, err := trunkHead(ctx, r.dir, r.trunk)
	if err != nil {
		return "", "", err
	}
	return r.trunk, head.Commit, nil
}

// Start returns the commit that refs/pumi/start names, or "".
func (r *trunkRepository) Start(ctx context.Context) (string, error) {
	return objectOf(ctx, r.dir, startRef, "commit")
}

// writeStart returns the start of the trunk check, which it writes first, at
// the trunk's head commit, when the clone has none (trunk-check TRK-008).
func (r *trunkRepository) writeStart(ctx context.Context) (string, error) {
	start, err := r.Start(ctx)
	if err != nil || start != "" {
		return start, err
	}
	_, head, err := r.Trunk(ctx)
	if err != nil {
		return "", err
	}
	_, err = gitBytes(exec.CommandContext(ctx, "git", "update-ref", "--stdin"), r.dir, "create "+startRef+" "+head+"\n")
	if err != nil {
		// Another call may have written it in between.
		if start, serr := r.Start(ctx); serr == nil && start != "" {
			return start, nil
		}
		return "", fmt.Errorf("cannot write %s: %w", startRef, err)
	}
	return head, nil
}

// History returns the trunk's first-parent history from its head, newest first,
// with each commit's note.
func (r *trunkRepository) History(ctx context.Context) ([]attestation.Commit, error) {
	_, head, err := r.Trunk(ctx)
	if err != nil {
		return nil, err
	}
	listed, err := gitBytes(exec.CommandContext(ctx, "git", "rev-list", "--stdin", "--first-parent"), r.dir, head+"\n")
	if err != nil {
		return nil, err
	}
	names := strings.Fields(string(listed))
	objects, err := r.objects(ctx, names, "commit")
	if err != nil {
		return nil, err
	}
	notes, err := r.notes(ctx, names)
	if err != nil {
		return nil, err
	}
	history := make([]attestation.Commit, 0, len(names))
	for i, name := range names {
		commit, err := parseCommit(name, objects[i])
		if err != nil {
			return nil, err
		}
		commit.Note = notes[name]
		history = append(history, commit)
	}
	return history, nil
}

// objects returns the content of each of names, which must be of the type
// kind.
func (r *trunkRepository) objects(ctx context.Context, names []string, kind string) ([][]byte, error) {
	if len(names) == 0 {
		return nil, nil
	}
	out, err := gitBytes(exec.CommandContext(ctx, "git", "cat-file", "--batch"), r.dir, strings.Join(names, "\n")+"\n")
	if err != nil {
		return nil, err
	}
	reader := bufio.NewReader(bytes.NewReader(out))
	contents := make([][]byte, 0, len(names))
	for _, name := range names {
		typ, content, err := batchObject(reader)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if typ != kind {
			return nil, fmt.Errorf("the clone has no %s %s", kind, name)
		}
		contents = append(contents, content)
	}
	return contents, nil
}

// notes returns the note in refs/notes/pumi of each of commits that has one.
func (r *trunkRepository) notes(ctx context.Context, commits []string) (map[string][]byte, error) {
	listed, err := gitBytes(exec.CommandContext(ctx, "git", "notes", "--ref=refs/notes/pumi", "list"), r.dir, "")
	if err != nil {
		return nil, err
	}
	// A line for each note, of its blob and the object it is of.
	blobOf := map[string]string{}
	for line := range strings.Lines(string(listed)) {
		if blob, object, ok := strings.Cut(strings.TrimSpace(line), " "); ok {
			blobOf[object] = blob
		}
	}
	var noted, blobs []string
	for _, c := range commits {
		if blob, ok := blobOf[c]; ok {
			noted, blobs = append(noted, c), append(blobs, blob)
		}
	}
	contents, err := r.objects(ctx, blobs, "blob")
	if err != nil {
		return nil, err
	}
	notes := map[string][]byte{}
	for i, c := range noted {
		notes[c] = contents[i]
	}
	return notes, nil
}

// parseCommit returns the commit name whose content is text.
func parseCommit(name string, text []byte) (attestation.Commit, error) {
	header, message, _ := strings.Cut(string(text), "\n\n")
	commit := attestation.Commit{Name: name, Message: message}
	for line := range strings.SplitSeq(header, "\n") {
		key, value, _ := strings.Cut(line, " ")
		switch key {
		case "tree":
			commit.Tree = value
		case "committer":
			// The name and email, the time in seconds and the time zone.
			fields := strings.Fields(value)
			if len(fields) < 2 {
				return commit, fmt.Errorf("the commit %s has the committer %q", name, value)
			}
			seconds, err := strconv.ParseInt(fields[len(fields)-2], 10, 64)
			if err != nil {
				return commit, fmt.Errorf("the commit %s has the committer %q: %w", name, value, err)
			}
			commit.Date = time.Unix(seconds, 0).UTC()
		}
	}
	return commit, nil
}

// configAt returns the configuration file that the commit holds. ok is false
// when it holds none that parses.
func (r *trunkRepository) configAt(ctx context.Context, commit string) (*configv1alpha1.Config, bool, error) {
	if r.config == "" {
		return nil, false, errors.New("the configuration file is not in the repository, so the level of a commit cannot be read")
	}
	text, ok, err := readTreeFile(ctx, r.dir, commit, r.config)
	if err != nil || !ok {
		return nil, false, err
	}
	file := &configv1alpha1.Config{}
	// A file that does not parse is no level.
	parses := prototext.Unmarshal(text, file) == nil
	return file, parses, nil
}

// Level returns the level of strictness at the commit: that of the
// configuration file of the commit, with the lock and the sets that the commit
// holds. ok is false when the commit holds no level that loads.
func (r *trunkRepository) Level(ctx context.Context, commit string) (controlplane.Config, bool, error) {
	file, ok, err := r.configAt(ctx, commit)
	if err != nil || !ok {
		return controlplane.Config{}, false, err
	}
	// A failure to read the repository is an error; a level that does not load
	// is none.
	var readErr error
	level, err := (&config{file: file}).planeFrom(func(path string) ([]byte, bool, error) {
		data, ok, err := readTreeFile(ctx, r.dir, commit, path)
		if err != nil {
			readErr = err
		}
		return data, ok, err
	})
	if readErr != nil {
		return controlplane.Config{}, false, readErr
	}
	return level, err == nil, nil
}

// Profile returns the profile of the lock on the trunk's head commit, as
// <profile>@<version>, or "" for a configuration with no lock.
func (r *trunkRepository) Profile(ctx context.Context) (string, error) {
	if r.config == "" {
		return "", nil
	}
	_, head, err := r.Trunk(ctx)
	if err != nil {
		return "", err
	}
	file, ok, err := r.configAt(ctx, head)
	if err != nil || !ok || file.GetPolicyLock() == "" {
		return "", err
	}
	text, ok, err := readTreeFile(ctx, r.dir, head, file.GetPolicyLock())
	if err != nil || !ok {
		return "", err
	}
	lock := &policyv1alpha1.Lock{}
	if err := prototext.Unmarshal(text, lock); err != nil {
		return "", fmt.Errorf("the lock %s on the trunk does not parse: %w", file.GetPolicyLock(), err)
	}
	for _, set := range lock.GetSets() {
		if set.GetName() == lock.GetProfileSet() {
			return lock.GetProfile() + "@" + set.GetVersion(), nil
		}
	}
	return "", nil
}

// verifyTrunk is the trunk check of pumi verify on the clone that dir is in,
// with the configuration file at path: it reads neither the log nor the forge
// (trunk-check TRK-005).
func verifyTrunk(ctx context.Context, dir, path string) (*attestationv1alpha1.TrunkReport, error) {
	cfg, err := readConfig(path)
	if err != nil {
		return nil, err
	}
	repo, err := newTrunkRepository(ctx, dir, path, cfg.file.GetTrunk())
	if err != nil {
		return nil, err
	}
	if repo.config == "" {
		return nil, fmt.Errorf("the configuration file %s is not in the repository, so the level of a commit cannot be read", path)
	}
	return attestation.Check(ctx, repo, nil)
}
