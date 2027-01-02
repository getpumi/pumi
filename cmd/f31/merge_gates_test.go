// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/kernel"
)

// TestTheWiringWritesThePlansHeadCommitInTheClone: the wiring writes the plan's
// head commit in a git clone made by the test: git prints its text, whose
// parent is the given commit and whose committer date is that commit's, with
// the sign-off of the plan when it has one, and writing it again from a new
// call gives the same name. A parent that the clone does not have is refused.
//
// Verifies: MRG-001
func TestTheWiringWritesThePlansHeadCommitInTheClone(t *testing.T) {
	t.Parallel()
	dir, parent, tree, date := cloneWithAnOldCommit(t)
	for _, tc := range []struct {
		name, signoff, wantMessage string
	}{
		{"with a sign-off", "Ann <ann@example.com>", "Adds X\n\nPlan: p\nTrack: t\n\nSigned-off-by: Ann <ann@example.com>\n"},
		{"without one", "", "Adds X\n\nPlan: p\nTrack: t\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := kernel.PlanCommit{Plan: "p", Track: "t", SignedOffBy: tc.signoff, Parent: parent, Tree: tree, Title: "Adds X"}
			name, text, err := headCommit(t.Context(), plainClone(dir), c)
			if err != nil {
				t.Fatalf("headCommit: %v", err)
			}
			if got := catCommit(t, dir, name); got != text {
				t.Errorf("git cat-file prints %q, want the text %q", got, text)
			}
			want := "tree " + tree + "\nparent " + parent + "\nauthor Form 31 <form31@form31.invalid> " + date +
				"\ncommitter Form 31 <form31@form31.invalid> " + date + "\n\n" + tc.wantMessage
			if text != want {
				t.Errorf("the text is %q, want %q", text, want)
			}
			if again, _, err := headCommit(t.Context(), plainClone(dir), c); err != nil || again != name {
				t.Errorf("writing it again gave %s, %v; want the same name %s", again, err, name)
			}
		})
	}
}

// TestTheWiringRefusesAParentThatTheCloneDoesNotHave: the wiring names the
// parent in its error and writes no commit.
//
// Verifies: MRG-001
func TestTheWiringRefusesAParentThatTheCloneDoesNotHave(t *testing.T) {
	t.Parallel()
	dir, parent, tree, _ := cloneWithAnOldCommit(t)
	missing := strings.Repeat("0", len(parent))
	_, _, err := headCommit(t.Context(), plainClone(dir), kernel.PlanCommit{Plan: "p", Track: "t", Parent: missing, Tree: tree})
	if err == nil || !strings.Contains(err.Error(), missing) {
		t.Errorf("headCommit of a parent that the clone does not have = %v, want an error that names it", err)
	}
}

// cloneWithAnOldCommit returns a git clone whose only commit, main, has a date
// that no commit of the test run has, so that a date taken from the clock
// would show, with the commit, its tree and its committer date as git prints it
// raw, "<seconds> <zone>".
func cloneWithAnOldCommit(t *testing.T) (dir, parent, tree, date string) {
	t.Helper()
	dir = newClone(t)
	git(t, dir, exec.CommandContext(t.Context(), "git", "commit", "--quiet", "--amend", "--allow-empty", "--no-edit"),
		"GIT_COMMITTER_DATE=2020-01-02T03:04:05+0200")
	parent = gitOutput(t, dir, exec.CommandContext(t.Context(), "git", "rev-parse", "main"))
	tree = gitOutput(t, dir, exec.CommandContext(t.Context(), "git", "rev-parse", "main^{tree}"))
	date = gitOutput(t, dir, exec.CommandContext(t.Context(), "git", "log", "-1", "--format=%cd", "--date=raw", "main"))
	if !strings.HasSuffix(date, " +0200") {
		t.Fatalf("the parent's committer date is %q, want the zone +0200 that the test set", date)
	}
	return dir, parent, tree, date
}

// catCommit returns the text of the commit name, as git cat-file prints it.
// git cat-file reads the name on its standard input, so its arguments are
// constant (gosec G204).
func catCommit(t *testing.T, dir, name string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(name + "\n")
	_, text, _ := strings.Cut(gitOutput(t, dir, cmd), "\n")
	return text
}

// TestTheWiringReadsTheClonesGitUser: the wiring returns the git user.name and
// user.email of the clone, and empty for one that is not set.
//
// Verifies: MRG-002
func TestTheWiringReadsTheClonesGitUser(t *testing.T) {
	t.Parallel()
	// No global configuration may give the clone a user.
	dir := newClone(t)
	ctx := t.Context()
	if name, email, err := gitUser(ctx, plainClone(dir)); err != nil || name != "" || email != "" {
		t.Fatalf("gitUser of a clone with no user = %q, %q, %v; want both empty with no error", name, email, err)
	}
	git(t, dir, exec.CommandContext(ctx, "git", "config", "user.email", "ann@example.com"))
	name, email, err := gitUser(ctx, plainClone(dir))
	if err != nil || email != "ann@example.com" {
		t.Fatalf("gitUser = %q, %q, %v; want the email ann@example.com", name, email, err)
	}
	git(t, dir, exec.CommandContext(ctx, "git", "config", "user.name", "Ann"))
	if name, email, err = gitUser(ctx, plainClone(dir)); err != nil || name != "Ann" || email != "ann@example.com" {
		t.Errorf("gitUser = %q, %q, %v; want Ann and ann@example.com", name, email, err)
	}
	git(t, dir, exec.CommandContext(ctx, "git", "config", "--unset", "user.email"))
	if _, email, err = gitUser(ctx, plainClone(dir)); err != nil || email != "" {
		t.Errorf("gitUser without an email = %q, %v; want it empty with no error", email, err)
	}
}

// TestAPlanAddedWithASignOffIsSignedOffInItsBranch: a plan that f31 add
// --signoff adds, as the clone's git user, runs and merges, and f31 branch
// writes its head commit with the Signed-off-by line of that user; a plan
// added without the flag has none. A git user with no name is refused and
// adds nothing.
//
// Verifies: MRG-001, MRG-002, MRG-011
func TestAPlanAddedWithASignOffIsSignedOffInItsBranch(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterWritesAFile).withWritePaths()
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "config", "user.name", ""))
	if out, err := c.form31("add", "--config", c.config, "--track", "a", "--signoff", "a0"); err == nil || !strings.Contains(err.Error(), "no name") {
		t.Fatalf("f31 add --signoff with no git user name = %q, %v; want an error that says it has no name", out, err)
	}
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "config", "user.name", "Person"))
	r := c.start()
	c.must("add", "--track", "a", "--signoff", "a1")
	c.waitState(r, "a1", "merged")
	r.stop(t)
	c.must("branch", "--config", c.config, "a1", "form31/a1")
	message := gitOutput(t, c.dir, exec.CommandContext(t.Context(), "git", "log", "-1", "--format=%B", "form31/a1"))
	if want := "Plan a1\n\nPlan: a1\nTrack: a\n\nSigned-off-by: Person <" + testPerson + ">"; strings.TrimSpace(message) != want {
		t.Errorf("the commit of a1 has the message %q, want %q", message, want)
	}
	for _, e := range ofType(c.log(), events.TypePlanAdded) {
		var a eventsv1alpha1.PlanAdded
		if err := e.GetProtoData().UnmarshalTo(&a); err != nil {
			t.Fatal(err)
		}
		if a.GetPlan() == "a0" {
			t.Errorf("the refused f31 add --signoff added the plan a0")
		}
	}
}

// dcoOutput is the output of a DCO check of plan-a's tree tree-1 for the
// head commit commit-1 that reports signed.
func dcoOutput(signed bool) string {
	return fmt.Sprintf(`{"dcoSigned":{"headCommit":"commit-1","value":%t}}`, signed)
}

// atLevel returns an f31 at level, whose plan has a head commit that the DCO
// check reports signed when signed is true.
func atLevel(t *testing.T, level controlplane.Config, signed bool) *form31 {
	t.Helper()
	p := newForm31(t, nil, caseSettings{}, nil, 0)
	p.level = &level
	p.startPlane()
	p.checked(dcoOutput(signed), underCaps)
	return p
}

// outsideChecksOf returns the outside checks that level enforces or warns.
func outsideChecksOf(level controlplane.Config) []string {
	return slices.Concat(level.Settings.OutsideChecksEnforced, level.Settings.OutsideChecksWarned)
}

// expectMergeGates fails the test unless, at level, with a DCO check that
// reports signed for the head commit and the person's answer for the tree, the
// dco gate is allowed by gate.dco when signed is true and the mergeApproval gate
// by gate.mergeApproval when the answer approves, each denied otherwise, and the
// outsideChecks gate is allowed by gate.outsideChecks, since each outside check
// that the level enforces or warns is brought in passed, so none is missing.
func expectMergeGates(t *testing.T, level controlplane.Config, signed bool, answer eventsv1alpha1.ApprovalRecorded_Answer) {
	t.Helper()
	p := atLevel(t, level, signed)
	e, err := events.New(&eventsv1alpha1.ApprovalRecorded{Person: "person", Tree: "tree-1", Answer: answer},
		events.Attributes{ID: "approval-1", Source: personSource, Subject: casePlan, Tenant: embeddedlog.Tenant})
	if err != nil {
		t.Fatal(err)
	}
	p.appendAsPerson(e)
	for _, check := range outsideChecksOf(level) {
		ingestStep(check, eventsv1alpha1.CheckIngested_RESULT_PASSED)(p)
	}
	for _, g := range []struct {
		gate, policy string
		allow        bool
	}{
		{"dco", "gate.dco", signed},
		{"outsideChecks", "gate.outsideChecks", true},
		{"mergeApproval", "gate.mergeApproval", answer == eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED},
	} {
		got := p.decide(g.gate)
		if allowed := got.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW; allowed != g.allow {
			t.Errorf("%s: outcome %v by %q, want allow %v", g.gate, got.GetOutcome(), got.GetDeterminingPolicies(), g.allow)
		}
		if g.allow && !slices.Contains(got.GetDeterminingPolicies(), g.policy) {
			t.Errorf("%s decided by %q, want %s among them", g.gate, got.GetDeterminingPolicies(), g.policy)
		}
	}
}

// TestTheMergeGatesHoldAtTheLevelsAProjectRuns: at the level that a lock
// gives, which chooses the public set's profile default, and at the level of
// the repository's own .form31/form31.txtpb, with a DCO check that reports
// dco.signed true and then false for the plan's head commit, no required
// outside check missing, and a person who approved and then rejected the tree,
// the dco gate passes and is denied, the outsideChecks gate passes, and the
// mergeApproval gate passes and is denied (merge gates MRG-012).
//
// Verifies: MRG-012
func TestTheMergeGatesHoldAtTheLevelsAProjectRuns(t *testing.T) {
	t.Parallel()
	levels := map[string]func(*testing.T) controlplane.Config{
		"the public default profile": publicDefaultLevel,
		"the repository's own file":  ownLevel,
	}
	for name, load := range levels {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			level := load(t)
			t.Run("signed and approved", func(t *testing.T) {
				t.Parallel()
				expectMergeGates(t, level, true, eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED)
			})
			t.Run("not signed and rejected", func(t *testing.T) {
				t.Parallel()
				expectMergeGates(t, level, false, eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED)
			})
		})
	}
}
