// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	"form31.dev/form31/api/events"
	attestationv1alpha1 "form31.dev/form31/api/gen/form31/attestation/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/controlplane/policysets"
)

// verifyConfig is the path, in the repository, of the configuration file of the
// clones of the verify tests.
const verifyConfig = ".form31/form31.txtpb"

// verifyClone is a clone whose first commit after the module holds the
// configuration file and the level under .form31/, and whose refs/form31/start
// names it.
type verifyClone struct {
	t           *testing.T
	dir, config string
}

// newVerifyClone returns a verifyClone whose configuration file ends with rest,
// with the files of the level in files, by path.
func newVerifyClone(t *testing.T, rest string, files map[string]string) *verifyClone {
	t.Helper()
	c := &verifyClone{t: t, dir: newClone(t)}
	c.config = filepath.Join(c.dir, filepath.FromSlash(verifyConfig))
	writeFile(t, c.dir, verifyConfig, fmt.Sprintf(`first_workflow {}
trunk: "main"
project { name: "case" }
models { %s default_role { adapter: %q model: "m" } }
%s`, adapterEntry(t, testAdapterName, "/proc/self/exe", apiKeyMode), testAdapterName, rest))
	for path, text := range files {
		writeFile(t, c.dir, path, text)
	}
	c.commit("the configuration")
	c.git("update-ref", "refs/form31/start", "HEAD")
	return c
}

// git runs git in the clone with args and returns what it printed. The
// arguments of the commands vary in these tests, so each is its own command.
func (c *verifyClone) git(args ...string) string {
	c.t.Helper()
	cmd := exec.CommandContext(c.t.Context(), "git")
	cmd.Args = append(cmd.Args, args...)
	return gitOutput(c.t, c.dir, cmd)
}

// commit commits the working tree with message and returns the commit.
func (c *verifyClone) commit(message string) string {
	c.t.Helper()
	c.git("add", "--all")
	c.git("commit", "--quiet", "--allow-empty", "--message="+message)
	return c.git("rev-parse", "HEAD")
}

// level returns the level at the clone's trunk.
func (c *verifyClone) level() controlplane.Config {
	c.t.Helper()
	cfg, err := readConfig(c.config)
	if err != nil {
		c.t.Fatal(err)
	}
	level, err := cfg.plane(c.t.Context(), plainClone(c.dir))
	if err != nil {
		c.t.Fatal(err)
	}
	return level
}

// publishedDecision returns the protojson of a decision.made with the id id
// that allowed the merge of tree at level.
func publishedDecision(t *testing.T, level controlplane.Config, id, tree string) []byte {
	t.Helper()
	basis := &eventsv1alpha1.Basis{}
	for _, fact := range []proto.Message{
		&factsv1alpha1.VerifyPassed{Tree: tree, GateVersion: "v1", Value: true},
		&factsv1alpha1.PathsProtected{BaseTree: "base", HeadTree: tree},
		&factsv1alpha1.HeadState{Change: "1", Value: &factsv1alpha1.HeadState_State{Commit: "c", Tree: tree, UpToDate: true}},
		&factsv1alpha1.Usage{Invocation: "i", Plan: "a1", Value: &factsv1alpha1.Usage_Totals{}},
	} {
		packed, err := anypb.New(fact)
		if err != nil {
			t.Fatal(err)
		}
		basis.Facts = append(basis.Facts, packed)
	}
	e, err := events.New(&eventsv1alpha1.DecisionMade{
		PolicySetDigest: controlplane.Digest(level), Outcome: eventsv1alpha1.DecisionMade_OUTCOME_ALLOW, Basis: basis,
		LogHead: "head", Mode: eventsv1alpha1.DecisionMade_MODE_ENFORCED, Action: "merge", Plan: "a1",
	}, events.Attributes{ID: id, Source: "/controlplane", Tenant: embeddedlog.Tenant})
	if err != nil {
		t.Fatal(err)
	}
	text, err := protojson.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// merge adds a merge commit of Form 31 to the trunk, which changes the file name,
// with its note when note is set, and returns the commit.
func (c *verifyClone) merge(name string, note bool) string {
	c.t.Helper()
	level := c.level()
	writeFile(c.t, c.dir, name, name)
	c.git("add", "--all")
	tree := c.git("write-tree")
	commit := c.commit("Plan " + name + "\n\nForm31-Decision: d-" + name + "\nForm31-Tree: " + tree +
		"\nForm31-Log-Head: head\nForm31-Mode: enforced\nForm31-Kernel: v1")
	if note {
		writeFile(c.t, filepath.Join(c.dir, ".git"), "note", string(publishedDecision(c.t, level, "d-"+name, tree)))
		c.git("notes", "--ref=refs/notes/form31", "add", "--file=.git/note", commit)
	}
	return commit
}

// verify runs f31 verify in the clone and returns the report it printed, nil
// when it printed nothing, and its error.
func (c *verifyClone) verify() (*attestationv1alpha1.TrunkReport, error) {
	c.t.Helper()
	var out, stderr syncBuffer
	err := execute(c.t.Context(), environmentOf(c.t), c.dir, []string{"verify", "--config", c.config}, &out, &stderr)
	if out.buf.Len() == 0 {
		return nil, err
	}
	report := &attestationv1alpha1.TrunkReport{}
	if perr := protojson.Unmarshal(out.buf.Bytes(), report); perr != nil {
		c.t.Fatalf("f31 verify printed %q, which is not a TrunkReport: %v", out.buf.String(), perr)
	}
	return report, err
}

// statuses returns "<commit> <status>" of each commit of the report.
func statuses(report *attestationv1alpha1.TrunkReport) []string {
	var out []string
	for _, c := range report.GetCommits() {
		out = append(out, c.GetCommit()+" "+strings.TrimPrefix(c.GetStatus().String(), "STATUS_"))
	}
	return out
}

// TestVerifyReportsAMergeByForm31Attested: with no log, a merge commit with its
// note is attested, with the level and the configuration file read from the
// commit and not from the working tree.
//
// Verifies: TRK-003, TRK-004, TRK-005
func TestVerifyReportsAMergeByForm31Attested(t *testing.T) {
	t.Parallel()
	c := newVerifyClone(t, "", nil)
	start := c.git("rev-parse", "HEAD")
	merged := c.merge("a", true)
	// A lock that is not there: f31 verify reads the level from the commits.
	writeFile(t, c.dir, verifyConfig, "first_workflow {}\ntrunk: \"main\"\nproject { name: \"case\" }\npolicy_lock: \"nope.txtpb\"\n"+
		"models { "+adapterEntry(t, testAdapterName, "/proc/self/exe", apiKeyMode)+" }\n")
	report, err := c.verify()
	if err != nil {
		t.Fatalf("f31 verify: %v; the report %v", err, report)
	}
	if report.GetStart() != start || report.GetTrunk() != "main" || report.GetTrunkCommit() != merged || report.GetAttested() != 1 {
		t.Errorf("the report is %v, want %s attested after the start %s", report, merged, start)
	}
	if report.GetCommits()[0].GetDecision() != "d-a" {
		t.Errorf("the merge is %v, want attested with d-a", report.GetCommits()[0])
	}
}

// TestVerifyReportsACommitByHandAndFails: a commit added by hand is listed
// unattested, and f31 verify fails after printing.
//
// Verifies: TRK-005, TRK-011
func TestVerifyReportsACommitByHandAndFails(t *testing.T) {
	t.Parallel()
	c := newVerifyClone(t, "", nil)
	merged := c.merge("b", true)
	writeFile(t, c.dir, "hand", "hand")
	hand := c.commit("by hand")
	report, err := c.verify()
	if err == nil || report == nil {
		t.Fatalf("f31 verify = %v, %v; want a report and an error", report, err)
	}
	want := []string{hand + " UNATTESTED", merged + " ATTESTED"}
	if got := statuses(report); len(got) < 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("the commits are %q, want %q first", got, want)
	}
}

// TestVerifyWithNoStartPrintsNothing.
//
// Verifies: TRK-002, TRK-005
func TestVerifyWithNoStartPrintsNothing(t *testing.T) {
	t.Parallel()
	c := newVerifyClone(t, "", nil)
	c.git("update-ref", "-d", "refs/form31/start")
	report, err := c.verify()
	if err == nil || !strings.Contains(err.Error(), "refs/form31/start") || report != nil {
		t.Errorf("f31 verify = %v, %v; want only an error that names refs/form31/start", report, err)
	}
}

// TestVerifyFindsAMergeWhoseNoteWasNotFetchedUnattested.
//
// Verifies: TRK-005, TRK-009
func TestVerifyFindsAMergeWhoseNoteWasNotFetchedUnattested(t *testing.T) {
	t.Parallel()
	c := newVerifyClone(t, "", nil)
	c.merge("a", false)
	report, err := c.verify()
	if err == nil || report.GetUnattested() != 1 || !strings.Contains(report.GetCommits()[0].GetReason(), "no note") {
		t.Errorf("f31 verify = %v, %v; want the merge unattested for its missing note", report, err)
	}
}

// TestVerifyGivesTheProfileOfTheLock: the profile is that of the lock on the
// trunk's head commit, with its set's version.
//
// Verifies: TRK-001
func TestVerifyGivesTheProfileOfTheLock(t *testing.T) {
	t.Parallel()
	set := levelSet(t, 1, 0)
	version, digest := publicPin(t)
	lock := fmt.Sprintf(`profile: "own"
profile_set: "own"
sets { name: "public" version: %q digest: %q }
sets { name: "own" version: "0.1.0" digest: %q directory: ".form31/policy/own" }
`, version, digest, policysets.Digest([]byte(set), map[string][]byte{}))
	c := newVerifyClone(t, "policy_lock: \".form31/form31.lock.txtpb\"\n",
		map[string]string{".form31/form31.lock.txtpb": lock, ".form31/policy/own/set.txtpb": set})
	c.merge("a", true)
	report, err := c.verify()
	if err != nil || report.GetProfile() != "own@0.1.0" || report.GetAttested() != 1 {
		t.Errorf("f31 verify = %v, %v; want the profile own@0.1.0 and the merge attested", report, err)
	}
}

// TestTheHistoryReadsOnlyTheCommitsAfterTheOneReached: the clone's history
// gives the commits from the one the last check reached back by name only,
// without reading their objects or notes.
//
// Verifies: TRK-006
func TestTheHistoryReadsOnlyTheCommitsAfterTheOneReached(t *testing.T) {
	t.Parallel()
	c := newVerifyClone(t, "", nil)
	reached := c.merge("a", true)
	newer := c.merge("b", true)
	repo, err := newTrunkRepository(t.Context(), plainClone(c.dir), c.config, "main")
	if err != nil {
		t.Fatal(err)
	}
	history, err := repo.History(t.Context(), newer, reached)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) < 3 || history[0].Name != newer || history[0].Message == "" || history[0].Note == nil {
		t.Fatalf("the history is %v, want %s first with its message and note", history, newer)
	}
	for _, commit := range history[1:] {
		if commit.Message != "" || commit.Note != nil || commit.Tree != "" {
			t.Errorf("the commit %s was read: %+v", commit.Name, commit)
		}
	}
	if history[1].Name != reached {
		t.Errorf("the second commit is %s, want %s", history[1].Name, reached)
	}
}
