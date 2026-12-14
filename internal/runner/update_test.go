// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"

	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	forgev1alpha1 "getpumi.dev/pumi/api/gen/pumi/forge/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
)

// forgeUpdateMode is the mode of the fake forge adapter that does the update: it
// fetches the branch trunk of the repository that forgeUpdateSource names into
// the workspace's .git, as forgeUpdateFetch says, and completes with the output
// that fakeAdapterOutput holds.
const forgeUpdateMode = "forge update"

// The environment of the fake adapter's update: the repository that holds the
// trunk, and how it fetches it: with its history (the default), with depth 1, or
// not at all.
const (
	forgeUpdateSource = "PUMI_FAKE_UPDATE_SOURCE"
	forgeUpdateFetch  = "PUMI_FAKE_UPDATE_FETCH"
)

// fetchTrunk fetches the trunk into the workspace's .git, which is the current
// directory's, as forgeUpdateFetch says. The remote trunk is a setting of the
// environment, so that every git argument is constant.
func fetchTrunk() {
	how := os.Getenv(forgeUpdateFetch)
	if how == "none" {
		return
	}
	cmd := exec.CommandContext(context.Background(), "git", "fetch", "--quiet", "--no-tags", "trunk", "refs/heads/trunk")
	switch how {
	case "with the base":
		cmd = exec.CommandContext(context.Background(), "git", "fetch", "--quiet", "--no-tags", "trunk", "refs/heads/trunk", "refs/heads/base:refs/heads/base")
	case "depth 1":
		cmd = exec.CommandContext(context.Background(), "git", "fetch", "--quiet", "--no-tags", "--depth=1", "trunk", "refs/heads/trunk")
	}
	cmd.Env = append(os.Environ(), "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=remote.trunk.url", "GIT_CONFIG_VALUE_0="+os.Getenv(forgeUpdateSource))
	out, err := cmd.CombinedOutput()
	fmt.Fprintf(os.Stderr, "%sfetched the trunk: %q, %v\n", fakeAdapterPrefix, out, err)
}

// gitIn runs cmd, which has constant arguments, in the directory dir, as a
// person called Test would, and returns its output without the last newline.
func gitIn(t *testing.T, dir string, cmd *exec.Cmd) string {
	t.Helper()
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v\n%s", cmd.Args, err, out)
	}
	return strings.TrimSuffix(string(out), "\n")
}

// git is a git command in the directory dir with constant arguments.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	switch strings.Join(args, " ") {
	case "add --all":
		return gitIn(t, dir, exec.CommandContext(t.Context(), "git", "add", "--all"))
	case "commit":
		return gitIn(t, dir, exec.CommandContext(t.Context(), "git", "commit", "--quiet", "--allow-empty-message", "--message="))
	case "init":
		return gitIn(t, dir, exec.CommandContext(t.Context(), "git", "init", "--quiet", "--initial-branch=main"))
	case "checkout trunk":
		return gitIn(t, dir, exec.CommandContext(t.Context(), "git", "checkout", "--quiet", "trunk"))
	case "head":
		return gitIn(t, dir, exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD"))
	}
	t.Fatalf("git %v is not one of the commands of these tests", args)
	return ""
}

// objectOf returns the full name of the object that rev names in the repository
// in dir, or "missing", reading rev from standard input.
func objectOf(t *testing.T, dir, rev string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", "cat-file", "--batch-check=%(objectname)")
	cmd.Stdin = strings.NewReader(rev + "\n")
	out := gitIn(t, dir, cmd)
	if strings.HasSuffix(out, " missing") {
		return "missing"
	}
	return out
}

// blobOf returns the content of the file name of the tree in the repository in
// dir without its last newline.
func blobOf(t *testing.T, dir, tree, name string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(tree + ":" + name + "\n")
	out := gitIn(t, dir, cmd)
	header, content, _ := strings.Cut(out, "\n")
	if fields := strings.Fields(header); len(fields) != 3 || fields[1] != "blob" {
		t.Fatalf("%s:%s is not a blob of %s: %s", tree, name, dir, header)
	}
	return strings.TrimSuffix(content, "\n")
}

// baseA is the content of a.txt in the base commit.
const baseA = "1\n2\n3\n4\n5\n6\n7\n8\n9\n"

// edit is a change to the files of a directory that a test commits.
type edit func(t *testing.T, dir string)

// put returns the edit that writes the file name with the content.
func put(name, content string) edit {
	return func(t *testing.T, dir string) { writeFile(t, dir, name, content) }
}

// drop returns the edit that deletes the file a.txt, as git rm does.
func drop() edit {
	return func(t *testing.T, dir string) {
		t.Helper()
		gitIn(t, dir, exec.CommandContext(t.Context(), "git", "rm", "--quiet", "a.txt"))
	}
}

// updateCase is the update of a plan: the project's repository holds the base
// commit c1, with a.txt and b.txt, and the plan's head commit, whose parent is c1;
// src holds the commits of the trunk, each of which the case lists.
type updateCase struct {
	t     *testing.T
	f     *fixture
	src   string
	c1    string
	head  string
	trunk []string
}

// newUpdate returns the update of a plan whose head commit makes the edit plan
// to c1, with the trunk commits that each edit of trunk makes in turn on the
// branch trunk of a repository that the fake adapter fetches from. The adapter
// reports the last of them with its tree.
func newUpdate(t *testing.T, plan edit, trunk ...edit) *updateCase {
	t.Helper()
	return newUpdateOf(t, nil, plan, trunk...)
}

// newUpdateOf is newUpdate with the edits base also made to c1, which has
// a.txt and b.txt without them.
func newUpdateOf(t *testing.T, base []edit, plan edit, trunk ...edit) *updateCase {
	t.Helper()
	f := newFixture(t, forgeUpdateMode)
	f.withForge(t)
	f.externalAction()
	dir := f.repo.dir
	put("a.txt", baseA)(t, dir)
	put("b.txt", "b\n")(t, dir)
	for _, change := range base {
		change(t, dir)
	}
	git(t, dir, "add", "--all")
	git(t, dir, "commit")
	c := &updateCase{t: t, f: f, src: t.TempDir(), c1: git(t, dir, "head")}
	plan(t, dir)
	git(t, dir, "add", "--all")
	git(t, dir, "commit")
	c.head = git(t, dir, "head")
	c.makeTrunk(trunk)
	setFake(t, forgeUpdateSource, c.src)
	f.doc.Input.Tree = objectOf(t, dir, c.head+"^{tree}")
	f.doc.BaseCommit = c.c1
	f.doc.OutputMessage = "pumi.forge.v1alpha1.Update"
	f.doc.ForgeAction = &harnessv1alpha1.ForgeAction{
		Kind: harnessv1alpha1.ForgeAction_KIND_UPDATE, HeadCommit: &harnessv1alpha1.Commit{Name: c.head}, Trunk: "main",
	}
	last := c.trunk[len(c.trunk)-1]
	c.reports(last, objectOf(t, c.src, last+"^{tree}"))
	return c
}

// makeTrunk makes the repository src, which holds c1 and its history, on the
// branch trunk, and a commit on it for each edit.
func (c *updateCase) makeTrunk(edits []edit) {
	c.t.Helper()
	git(c.t, c.src, "init")
	// The objects of c1 go from the project's repository to src, as a pack.
	if err := copyBetween(c.t, c.f.repo.dir, c.c1+"\n", c.src); err != nil {
		c.t.Fatal(err)
	}
	update := exec.CommandContext(c.t.Context(), "git", "update-ref", "--stdin")
	update.Stdin = strings.NewReader("update refs/heads/trunk " + c.c1 + "\n")
	gitIn(c.t, c.src, update)
	git(c.t, c.src, "checkout trunk")
	for _, change := range edits {
		change(c.t, c.src)
		git(c.t, c.src, "add", "--all")
		git(c.t, c.src, "commit")
		c.trunk = append(c.trunk, git(c.t, c.src, "head"))
	}
}

// rewriteTrunk points the branch trunk of src at a commit with no parent of the
// last trunk commit's tree, as a trunk whose history was rewritten, and the
// branch base at c1, so that the workspace holds the base and a trunk that does
// not descend from it, and reports that commit.
func (c *updateCase) rewriteTrunk() {
	c.t.Helper()
	tree := objectOf(c.t, c.src, c.trunk[len(c.trunk)-1]+"^{tree}")
	write := exec.CommandContext(c.t.Context(), "git", "hash-object", "-t", "commit", "-w", "--stdin")
	write.Stdin = strings.NewReader("tree " + tree + "\nauthor Test <test@example.com> 1700000000 +0000\ncommitter Test <test@example.com> 1700000000 +0000\n\nRewritten.\n")
	rewritten := gitIn(c.t, c.src, write)
	update := exec.CommandContext(c.t.Context(), "git", "update-ref", "--stdin")
	update.Stdin = strings.NewReader("update refs/heads/trunk " + rewritten + "\nupdate refs/heads/base " + c.c1 + "\n")
	gitIn(c.t, c.src, update)
	c.reports(rewritten, tree)
}

// reports sets what the fake adapter reports: the trunk commit and its tree.
func (c *updateCase) reports(commit, tree string) {
	c.t.Helper()
	out := `{}`
	if commit != "" {
		out = `{"trunkCommit":"` + commit + `","trunkTree":"` + tree + `"}`
	}
	setFake(c.t, fakeAdapterOutput, out)
}

// run runs the update and returns its report.
func (c *updateCase) run() *runnerv1alpha1.ReportRequest {
	c.t.Helper()
	return c.f.runOne(c.t)
}

// succeeds fails the test unless the report is of an update that succeeded, and
// returns its output.
func (c *updateCase) succeeds(report *runnerv1alpha1.ReportRequest) *forgev1alpha1.Update {
	c.t.Helper()
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED || report.GetResult().GetTree() == "" {
		c.t.Fatalf("the update is %v with the tree %q, want succeeded with a tree; the log is\n%s", report.GetOutcome(), report.GetResult().GetTree(), c.f.service.log())
	}
	var out forgev1alpha1.Update
	if err := protojson.Unmarshal([]byte(report.GetResult().GetOutput()), &out); err != nil {
		c.t.Fatal(err)
	}
	return &out
}

// holds fails the test unless the project's repository holds the commit and its
// tree.
func (c *updateCase) holds(commit string) {
	c.t.Helper()
	for _, rev := range []string{commit, commit + "^{tree}"} {
		if got := objectOf(c.t, c.f.repo.dir, rev); got == "missing" {
			c.t.Errorf("the project's repository lacks %s", rev)
		}
	}
}

// Verifies: UPD-003
func TestAnUpdateWithNoConflictMergesTheTrunkIntoThePlan(t *testing.T) {
	t.Parallel()
	c := newUpdate(t, put("a.txt", "1\n2\n3\n4\n5\n6\n7\n8\nnine\n"), put("b.txt", "trunk b\n"))
	out := c.succeeds(c.run())
	tree := c.f.service.report(t).GetResult().GetTree()
	c2 := c.trunk[0]
	if out.GetTrunkCommit() != c2 || out.GetTrunkTree() != objectOf(t, c.src, c2+"^{tree}") || len(out.GetConflicts()) != 0 {
		t.Errorf("the output is %v, want the commit %s and its tree and no conflict", out, c2)
	}
	c.holds(c2)
	if got, want := blobOf(t, c.f.repo.dir, tree, "a.txt"), "1\n2\n3\n4\n5\n6\n7\n8\nnine"; got != want {
		t.Errorf("a.txt is %q, want the plan's change", got)
	}
	if got := blobOf(t, c.f.repo.dir, tree, "b.txt"); got != "trunk b" {
		t.Errorf("b.txt is %q, want the trunk's change", got)
	}
}

// Verifies: UPD-003
func TestAnUpdateOfATrunkSeveralCommitsAheadMergesFromTheBaseCommit(t *testing.T) {
	t.Parallel()
	c := newUpdate(t, put("a.txt", "1\n2\n3\n4\n5\n6\n7\n8\nnine\n"),
		put("a.txt", "one\n2\n3\n4\n5\n6\n7\n8\n9\n"), put("b.txt", "trunk b\n"))
	out := c.succeeds(c.run())
	tree := c.f.service.report(t).GetResult().GetTree()
	if len(out.GetConflicts()) != 0 {
		t.Errorf("the update lists the conflicts %v, want none", out.GetConflicts())
	}
	c.holds(c.trunk[0])
	c.holds(c.trunk[1])
	if got, want := blobOf(t, c.f.repo.dir, tree, "a.txt"), "one\n2\n3\n4\n5\n6\n7\n8\nnine"; got != want {
		t.Errorf("a.txt is %q, want both changes, %q", got, want)
	}
	if got := blobOf(t, c.f.repo.dir, tree, "b.txt"); got != "trunk b" {
		t.Errorf("b.txt is %q, want the trunk's change", got)
	}
}

// Verifies: UPD-003
func TestAnUpdateWithTheSameLinesChangedListsTheConflictWithItsMarkers(t *testing.T) {
	t.Parallel()
	sameLinesConflict(t, "a.txt")
}

// sameLinesConflict updates a plan and a trunk that change the last line of
// the file name, and checks that the update lists its conflict with its markers.
// The base commit has the file when base is given.
func sameLinesConflict(t *testing.T, name string, base ...edit) {
	t.Helper()
	c := newUpdateOf(t, base, put(name, "1\n2\n3\n4\n5\n6\n7\n8\nplan\n"), put(name, "1\n2\n3\n4\n5\n6\n7\n8\ntrunk\n"))
	out := c.succeeds(c.run())
	tree := c.f.service.report(t).GetResult().GetTree()
	want := &forgev1alpha1.Update_Conflict{Path: name, Markers: true, InBase: true, InPlan: true, InTrunk: true}
	if len(out.GetConflicts()) != 1 || out.GetConflicts()[0].String() != want.String() {
		t.Errorf("the conflicts are %v, want %v", out.GetConflicts(), want)
	}
	if got := blobOf(t, c.f.repo.dir, tree, name); !strings.Contains(got, "<<<<<<<") || !strings.Contains(got, "plan") || !strings.Contains(got, "trunk") {
		t.Errorf("%s is %q, want conflict markers around both sides", name, got)
	}
}

// The output of git cat-file --batch that this test hands to readMarkers
// mirrors what git prints for a path that a tree lacks, "<tree>:<path>
// missing", whose name holds a space, followed by the entry of a blob. Real git
// does not print it for a conflict of findMarkers: it asks only for the paths
// where the plan and the trunk both hold a regular file, and git keeps that file
// in the merged tree, with markers or, for a binary file, the plan's side.
//
// Verifies: RGT-003
func TestAMissingConflictFileWithASpaceHasNoMarkers(t *testing.T) {
	t.Parallel()
	missing := &forgev1alpha1.Update_Conflict{Path: "a b.txt", Markers: true}
	next := &forgev1alpha1.Update_Conflict{Path: "c.txt", Markers: false}
	content := "x\n<<<<<<< ours\ny\n"
	out := []byte("0123456789abcdef:a b.txt missing\n" +
		"0123456789abcdef blob " + fmt.Sprint(len(content)) + "\n" + content + "\n")
	rest, err := readMarkers(missing, out)
	if err != nil || missing.GetMarkers() {
		t.Fatalf("the missing file gives markers %v, error %v; want none", missing.GetMarkers(), err)
	}
	if _, err := readMarkers(next, rest); err != nil || !next.GetMarkers() {
		t.Errorf("the next file gives markers %v, error %v; want markers", next.GetMarkers(), err)
	}
}

// Verifies: RGT-003
func TestAnUpdateWithTheSameLinesChangedInAPathWithASpaceListsTheConflictWithItsMarkers(t *testing.T) {
	t.Parallel()
	sameLinesConflict(t, "a b.txt", put("a b.txt", baseA))
}

// Verifies: RGT-003
func TestAMalformedConflictFileEntryNamesTheFile(t *testing.T) {
	t.Parallel()
	c := &forgev1alpha1.Update_Conflict{Path: "a/b.txt", Markers: true}
	_, err := readMarkers(c, []byte("no newline"))
	if err == nil || !strings.Contains(err.Error(), "for the file a/b.txt") {
		t.Errorf("readMarkers gives %v, want an error that says it is for the file a/b.txt", err)
	}
}

// Verifies: UPD-003
func TestAConflictThatLeavesNoMarkersIsListedWithTheSidesThatHoldTheFile(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		plan, trunk edit
		want        *forgev1alpha1.Update_Conflict
		kept        string
	}{
		{
			"changed by the plan and deleted by the trunk",
			put("a.txt", "1\n2\n3\n4\n5\n6\n7\n8\nplan\n"), drop(),
			&forgev1alpha1.Update_Conflict{Path: "a.txt", InBase: true, InPlan: true}, "1\n2\n3\n4\n5\n6\n7\n8\nplan",
		},
		{
			"deleted by the plan and changed by the trunk",
			drop(), put("a.txt", "1\n2\n3\n4\n5\n6\n7\n8\ntrunk\n"),
			&forgev1alpha1.Update_Conflict{Path: "a.txt", InBase: true, InTrunk: true}, "1\n2\n3\n4\n5\n6\n7\n8\ntrunk",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newUpdate(t, tc.plan, tc.trunk)
			out := c.succeeds(c.run())
			tree := c.f.service.report(t).GetResult().GetTree()
			if len(out.GetConflicts()) != 1 || out.GetConflicts()[0].String() != tc.want.String() {
				t.Errorf("the conflicts are %v, want %v", out.GetConflicts(), tc.want)
			}
			if got := blobOf(t, c.f.repo.dir, tree, "a.txt"); got != tc.kept {
				t.Errorf("a.txt is %q, want the side that has it, %q", got, tc.kept)
			}
		})
	}
}

// Verifies: UPD-003
func TestAConflictOfTwoBinaryFilesIsListedWithNoMarkers(t *testing.T) {
	t.Parallel()
	c := newUpdate(t, put("a.txt", "plan\x00binary\n"), put("a.txt", "trunk\x00binary\n"))
	out := c.succeeds(c.run())
	want := &forgev1alpha1.Update_Conflict{Path: "a.txt", InBase: true, InPlan: true, InTrunk: true}
	if len(out.GetConflicts()) != 1 || out.GetConflicts()[0].String() != want.String() {
		t.Errorf("the conflicts are %v, want %v", out.GetConflicts(), want)
	}
}

// Verifies: UPD-003
func TestAnUpdateWhoseTrunkTheWorkspaceDoesNotHoldFailsWithNoTreeAndNoOutput(t *testing.T) {
	t.Parallel()
	one := []edit{put("b.txt", "t\n")}
	for _, tc := range []struct {
		name  string
		fetch string
		trunk []edit
		set   func(c *updateCase)
		why   string
	}{
		{name: "a commit that the workspace lacks", fetch: "none", trunk: one, why: "workspace"},
		{name: "a tree that is not the commit's", trunk: one, why: "tree", set: func(c *updateCase) { c.reports(c.trunk[0], c.f.doc.Input.Tree) }},
		{name: "no commit", trunk: one, why: "no commit", set: func(c *updateCase) { c.reports("", "") }},
		{name: "a shallow fetch", fetch: "depth 1", trunk: []edit{put("a.txt", "one\n2\n3\n4\n5\n6\n7\n8\n9\n"), put("b.txt", "t\n")}, why: "history"},
		{name: "a trunk that does not descend from the base", fetch: "with the base", trunk: one, why: "ancestor", set: (*updateCase).rewriteTrunk},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.fetch != "" {
				setFake(t, forgeUpdateFetch, tc.fetch)
			}
			c := newUpdate(t, put("a.txt", "1\n2\n3\n4\n5\n6\n7\n8\nnine\n"), tc.trunk...)
			if tc.set != nil {
				tc.set(c)
			}
			report := c.run()
			if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED || report.GetResult().GetTree() != "" || report.GetResult().GetOutput() != "" {
				t.Errorf("the update is %v with the tree %q and the output %q, want failed with neither", report.GetOutcome(), report.GetResult().GetTree(), report.GetResult().GetOutput())
			}
			if log := c.f.service.log(); !strings.Contains(log, tc.why) {
				t.Errorf("the log does not say %q; it is\n%s", tc.why, log)
			}
		})
	}
}

// TestTheConflictedFileInfoGivesEachPathsSidesAndMarkersOnlyForTwoRegularFiles:
// the conflicted file info of git merge-tree gives the sides of a path and, for
// two regular files only, the candidate for markers, whatever the order of the
// stages.
func TestTheConflictedFileInfoGivesEachPathsSidesAndMarkersOnlyForTwoRegularFiles(t *testing.T) {
	t.Parallel()
	const tree = "1111111111111111111111111111111111111111"
	out := "0\x00" + tree + "\x00" +
		"100644 aaaa 1\ta.txt\x00100644 bbbb 2\ta.txt\x00120000 cccc 3\ta.txt\x00" +
		"100644 dddd 2\tb.txt\x00" +
		"120000 eeee 3\tc.txt\x00100644 ffff 2\tc.txt\x00\x00" + "1\x00a.txt\x00CONFLICT\x00message\n\x00\x00"
	got, conflicts, err := parseMergeTree(out)
	if err != nil || got != tree || len(conflicts) != 3 {
		t.Fatalf("parseMergeTree = %q, %v, %v, want the tree and three conflicts", got, conflicts, err)
	}
	if want := (&forgev1alpha1.Update_Conflict{Path: "a.txt", InBase: true, InPlan: true, InTrunk: true}).String(); conflicts[0].String() != want {
		t.Errorf("a.txt is %v, want %s: the trunk's side is a symbolic link, so no markers", conflicts[0], want)
	}
	if want := (&forgev1alpha1.Update_Conflict{Path: "b.txt", InPlan: true}).String(); conflicts[1].String() != want {
		t.Errorf("b.txt is %v, want %s", conflicts[1], want)
	}
	if want := (&forgev1alpha1.Update_Conflict{Path: "c.txt", InPlan: true, InTrunk: true}).String(); conflicts[2].String() != want {
		t.Errorf("c.txt is %v, want %s: the trunk's side, listed first, is a symbolic link, so no markers", conflicts[2], want)
	}
	for _, bad := range []string{"", "2\x00" + tree + "\x00\x00", "0\x00" + tree + "\x00100644 aaaa x\ta.txt\x00\x00", "0\x00" + tree + "\x00junk\x00\x00"} {
		if _, _, err := parseMergeTree(bad); err == nil {
			t.Errorf("parseMergeTree(%q) = nil, want an error", bad)
		}
	}
}
