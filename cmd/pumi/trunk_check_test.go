// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	"getpumi.dev/pumi/api/events"
	attestationv1alpha1 "getpumi.dev/pumi/api/gen/pumi/attestation/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
)

// startOf returns the commit that refs/pumi/start of the clone at dir names.
func startOf(t *testing.T, dir string) string {
	t.Helper()
	return gitOutput(t, dir, exec.CommandContext(t.Context(), "git", "rev-parse", "refs/pumi/start"))
}

// TestPumiRunWritesTheStartAtTheTrunksHead: on a clone with no refs/pumi/start,
// pumi run writes it at the trunk's head commit.
//
// Verifies: TRK-006, TRK-008
func TestPumiRunWritesTheStartAtTheTrunksHead(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterWritesAFile)
	head := gitOutput(t, c.dir, exec.CommandContext(t.Context(), "git", "rev-parse", "main"))
	r := c.start()
	deadline := time.Now().Add(commandWait)
	for {
		if _, err := os.Stat(filepath.Join(c.dir, ".git", "refs", "pumi", "start")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pumi run wrote no refs/pumi/start; its output:\n%s", r.out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	r.stop(t)
	if got := startOf(t, c.dir); got != head {
		t.Errorf("refs/pumi/start names %s, want the trunk's head %s", got, head)
	}
}

// TestPumiRunPrintsAFailedTrunkCheckAndGoesOn: on a clone with no trunk
// branch, pumi run prints the check's error and serves.
//
// Verifies: TRK-006
func TestPumiRunPrintsAFailedTrunkCheckAndGoesOn(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterWritesAFile)
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "branch", "--move", "main", "elsewhere"))
	r := c.start()
	deadline := time.Now().Add(commandWait)
	for !strings.Contains(r.out.String(), "the trunk check failed") {
		if time.Now().After(deadline) {
			t.Fatalf("pumi run printed no failed trunk check; its output:\n%s", r.out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	c.status("--config", c.config)
	r.stop(t)
}

// TestAMergeByHandBesideAMergeByPumiIsReportedByBoth: pumi run merges a plan
// with the test adapter as its forge adapter; the clone's trunk then gets that
// merge commit with its note, and a person adds a commit by hand. The log gets
// one trunk.unattested of the commit by hand, and pumi verify reports the
// merge attested and the commit by hand unattested.
//
// It takes several seconds, because pumi run takes a plan through the first
// workflow to merged before pumi verify reads the trunk. A merge by Pumi with
// its note is what makes a commit attested, so a smaller scope would need a
// hand-made note, which would not show that pumi run and pumi verify agree; the
// trunk check's rules are proved alone in the kernel and the command line
// (decisions 0582 and 0586).
//
// Verifies: TRK-007, TRK-008, TRK-011
func TestAMergeByHandBesideAMergeByPumiIsReportedByBoth(t *testing.T) {
	t.Parallel()
	setenv(t, testForgeVariable, "test-forge-value")
	c := newMergingClone(t, forgeSection(t))
	text, err := os.ReadFile(c.config)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, c.dir, verifyConfig, string(text))
	c.config = filepath.Join(c.dir, filepath.FromSlash(verifyConfig))
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "add", "--all"))
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "commit", "--quiet", "--message=configuration"))
	r := c.start()
	c.must("add", "--track", "a", "a1")
	c.waitState(r, "a1", "awaiting-approval")
	c.must("approve", "a1")
	c.waitState(r, "a1", "merged")
	r.stop(t)

	merge := c.mergeOfTheLog()
	if got := merge.GetForgeAction().GetStart(); got != startOf(t, c.dir) {
		t.Errorf("the merge's forge action has the start %q, want %s", got, startOf(t, c.dir))
	}
	merged := c.land(merge.GetForgeAction(), merge.GetInput().GetTree())
	writeFile(t, c.dir, "hand", "hand")
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "add", "--", "hand"))
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "commit", "--quiet", "--message=by hand"))
	hand := gitOutput(t, c.dir, exec.CommandContext(t.Context(), "git", "rev-parse", "main"))

	again := c.start()
	c.waitEvent(again, events.TypeTrunkUnattested)
	again.stop(t)
	unattested := ofType(c.log(), events.TypeTrunkUnattested)
	if len(unattested) != 1 {
		t.Fatalf("the log has %d trunk.unattested, want 1; the output:\n%s", len(unattested), again.out.String())
	}
	if got := dataOf(t, unattested[0], &eventsv1alpha1.TrunkUnattested{}); got.GetCommit() != hand || got.GetReason() == "" {
		t.Errorf("the trunk.unattested is %v, want the commit by hand %s with its reason", got, hand)
	}

	var out, stderr syncBuffer
	if err := execute(t.Context(), c.environ(), c.dir, []string{"verify", "--config", c.config}, &out, &stderr); err == nil {
		t.Error("pumi verify exits with no error with a commit by hand")
	}
	report := &attestationv1alpha1.TrunkReport{}
	if err := protojson.Unmarshal(out.buf.Bytes(), report); err != nil {
		t.Fatalf("pumi verify printed %q: %v", out.buf.String(), err)
	}
	want := []string{hand + " UNATTESTED", merged + " ATTESTED"}
	if got := statuses(report); len(got) < 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("the commits are %q, want %q first; %v", got, want, report)
	}
}

// mergeOfTheLog returns the document of the merge that the clone's log
// requests.
func (c *commandClone) mergeOfTheLog() *runnerv1alpha1.Invocation {
	c.t.Helper()
	for _, doc := range c.requestedDocuments() {
		if doc.GetForgeAction().GetKind() == harnessv1alpha1.ForgeAction_KIND_MERGE {
			return doc
		}
	}
	c.t.Fatal("the log requests no merge")
	return nil
}

// land writes the merge commit of the action, with tree, on the clone's trunk,
// with the decision as its note, and returns it.
func (c *commandClone) land(action *harnessv1alpha1.ForgeAction, tree string) string {
	c.t.Helper()
	head := gitOutput(c.t, c.dir, exec.CommandContext(c.t.Context(), "git", "rev-parse", "main"))
	writeFile(c.t, filepath.Join(c.dir, ".git"), "message", action.GetMergeMessage())
	writeFile(c.t, filepath.Join(c.dir, ".git"), "note", action.GetDecision())
	commitTree := exec.CommandContext(c.t.Context(), "git", "commit-tree", "-F", ".git/message")
	commitTree.Args = append(commitTree.Args, "-p", head, tree)
	merged := gitOutput(c.t, c.dir, commitTree)
	update := exec.CommandContext(c.t.Context(), "git", "update-ref", "--stdin")
	update.Stdin = strings.NewReader("update refs/heads/main " + merged + "\n")
	git(c.t, c.dir, update)
	note := exec.CommandContext(c.t.Context(), "git", "notes", "--ref=refs/notes/pumi", "add", "--file=.git/note")
	note.Args = append(note.Args, merged)
	git(c.t, c.dir, note)
	// The working tree and the index follow the trunk.
	git(c.t, c.dir, exec.CommandContext(c.t.Context(), "git", "reset", "--quiet", "--hard"))
	return merged
}
