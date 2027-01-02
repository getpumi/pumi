// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	attestationv1alpha1 "form31.dev/form31/api/gen/form31/attestation/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane"
)

// The variables of the shown run of one of Form 31's own changes through the
// merge: a clone of form31/form31 that ran it, and the plan of the clone's log.
const (
	envMergeClone = "FORM31_SHOWN_MERGE_CLONE"
	envMergePlan  = "FORM31_SHOWN_MERGE_PLAN"
)

// TestShownOwnRunMerges reads the log of a run of one of Form 31's own changes
// with .form31/form31.txtpb: the plan merged, the maintainer approved the merged
// tree, the forge reported each required check passed for the merged head
// commit, and the trunk check of the clone reports the merge commit attested.
// A person makes the run, which needs the real models and GitHub, and fetches
// refs/form31/start and refs/notes/form31, so it is skipped unless the variables
// name the clone and the plan. A person runs it on the clone and plan of the
// merge of the change merge-message-reads-well, as its tasks.md says under "The
// shown merge", as on those of any of Form 31's own changes.
//
// Verifies: OMG-003, OMG-005
func TestShownOwnRunMerges(t *testing.T) {
	t.Parallel()
	clone, plan := os.Getenv(envMergeClone), os.Getenv(envMergePlan)
	if clone == "" || plan == "" {
		t.Skipf("%s and %s are not set; a person makes the shown run of one of Form 31's own changes through the merge", envMergeClone, envMergePlan)
	}
	evs := readLog(t, shownRun{Repository: clone})
	state := lastStateOf(t, evs, plan)
	if state != "merged" {
		t.Errorf("the plan %s is in the state %q, want merged", plan, state)
	}

	commit, head, trailers := shownMerge(t, evs, plan)
	checkShownTrailers(t, trailers)
	checkShownApproval(t, evs, plan, trailers)
	path := filepath.Join(clone, ".form31", "form31.txtpb")
	checkShownChecks(t, evs, head, shownLevel(t, clone, path))

	report, err := verifyTrunk(t.Context(), environmentOf(t), clone, path)
	if err != nil {
		t.Fatalf("the trunk check: %v", err)
	}
	if !slices.ContainsFunc(report.GetCommits(), func(c *attestationv1alpha1.TrunkReport_Commit) bool {
		return c.GetCommit() == commit && c.GetStatus() == attestationv1alpha1.TrunkReport_Commit_STATUS_ATTESTED
	}) {
		t.Errorf("the trunk check does not report the merge commit %s attested", commit)
	}
	t.Logf("merge commit %s", commit)
	for _, tr := range trailers {
		t.Logf("%s: %s", tr.GetKey(), tr.GetValue())
	}
	t.Logf("the trunk report: %v", report)
}

// shownMerge returns the merge commit, the head commit and the trailers of the
// plan's merge.performed in evs, whose subject is the invocation of the merge.
func shownMerge(t *testing.T, evs []*cloudeventsv1.CloudEvent, plan string) (commit, head string, trailers []*eventsv1alpha1.MergePerformed_Trailer) {
	t.Helper()
	var invocation string
	for _, e := range ofType(evs, events.TypeMergePerformed) {
		if strings.HasPrefix(subject(e), plan+"/") {
			merged := dataOf(t, e, &eventsv1alpha1.MergePerformed{})
			invocation, commit, trailers = subject(e), merged.GetCommit(), merged.GetTrailers()
		}
	}
	if invocation == "" {
		t.Fatalf("the log has no merge.performed of the plan %s", plan)
	}
	for _, e := range ofType(evs, events.TypeInvocationRequested) {
		req := dataOf(t, e, &eventsv1alpha1.InvocationRequested{})
		if req.GetInvocation() != invocation {
			continue
		}
		doc, err := events.Document(req)
		if err != nil {
			t.Fatal(err)
		}
		head = doc.GetForgeAction().GetHeadCommit().GetName()
	}
	if head == "" {
		t.Fatalf("the log has no head commit of the merge %s", invocation)
	}
	return commit, head, trailers
}

// checkShownTrailers fails the test unless the trailers hold the maintainer's
// Reviewed-by and end with the five Form 31- trailers. The Reviewed-by is the
// maintainer's email, as a merge made with a configuration that has no
// forge.identities writes it, or the identity that forge.identities publishes
// (own-merge OMG-004).
func checkShownTrailers(t *testing.T, trailers []*eventsv1alpha1.MergePerformed_Trailer) {
	t.Helper()
	var keys []string
	reviewed := false
	for _, tr := range trailers {
		keys = append(keys, tr.GetKey())
		reviewed = reviewed || (tr.GetKey() == "Reviewed-by" && (tr.GetValue() == maintainerEmail || tr.GetValue() == maintainerIdentity))
	}
	if !reviewed {
		t.Errorf("the merge has no trailer Reviewed-by: %s or Reviewed-by: %s", maintainerEmail, maintainerIdentity)
	}
	want := []string{"Form31-Decision", "Form31-Tree", "Form31-Log-Head", "Form31-Mode", "Form31-Kernel"}
	if len(keys) < len(want) || !slices.Equal(keys[len(keys)-len(want):], want) {
		t.Errorf("the merge has the trailers %q, want them to end with %q", keys, want)
	}
}

// checkShownApproval fails the test unless the maintainer approved, for the
// plan, the tree that the trailers name.
func checkShownApproval(t *testing.T, evs []*cloudeventsv1.CloudEvent, plan string, trailers []*eventsv1alpha1.MergePerformed_Trailer) {
	t.Helper()
	tree := ""
	for _, tr := range trailers {
		if tr.GetKey() == "Form31-Tree" {
			tree = tr.GetValue()
		}
	}
	if !slices.ContainsFunc(ofType(evs, events.TypeApprovalRecorded), func(e *cloudeventsv1.CloudEvent) bool {
		a := dataOf(t, e, &eventsv1alpha1.ApprovalRecorded{})
		return subject(e) == plan && a.GetPerson() == maintainerEmail && a.GetTree() == tree &&
			a.GetAnswer() == eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED
	}) {
		t.Errorf("the log has no approval of the tree %s by %s", tree, maintainerEmail)
	}
}

// shownLevel returns the level of the configuration file at path, read from the
// trunk of the clone that made the shown run, not from this test's checkout.
func shownLevel(t *testing.T, clone, path string) controlplane.Config {
	t.Helper()
	cfg, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	level, err := cfg.plane(t.Context(), plainClone(clone))
	if err != nil {
		t.Fatalf("the level of %s in %s: %v", path, clone, err)
	}
	return level
}

// checkShownChecks fails the test unless, for the head commit head, the log has
// a passed result that no person brought in of each outside check that level
// enforces.
func checkShownChecks(t *testing.T, evs []*cloudeventsv1.CloudEvent, head string, level controlplane.Config) {
	t.Helper()
	var passed []string
	for _, e := range ofType(evs, events.TypeCheckIngested) {
		c := dataOf(t, e, &eventsv1alpha1.CheckIngested{})
		if c.GetCommit() == head && c.GetResult() == eventsv1alpha1.CheckIngested_RESULT_PASSED &&
			!strings.HasPrefix(e.GetSource(), "/person/") {
			passed = append(passed, c.GetCheck())
		}
	}
	required := level.Settings.OutsideChecksEnforced
	if len(required) == 0 {
		t.Error("the own level requires no outside check")
	}
	for _, check := range required {
		if !slices.Contains(passed, check) {
			t.Errorf("the forge reported no passed result of %s for the head commit %s", check, head)
		}
	}
}
