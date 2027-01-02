// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"context"
	"strings"
	"testing"

	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/kernel/workflow"
)

// transitionsOf returns the transitions of the state of the first workflow on
// the trigger.
func transitionsOf(t *testing.T, k *kernel, state string, trigger workflow.Trigger) []workflow.Transition {
	t.Helper()
	var out []workflow.Transition
	for _, tr := range k.cfg.Workflow.Transitions() {
		if tr.State == state && tr.Trigger == trigger {
			out = append(out, tr)
		}
	}
	if len(out) == 0 {
		t.Fatalf("the state %s has no transition on %s", state, trigger)
	}
	return out
}

// behindTransition returns the transition of ready-to-merge marked behind.
func behindTransition(t *testing.T, k *kernel) workflow.Transition {
	t.Helper()
	for _, tr := range transitionsOf(t, k, "ready-to-merge", workflow.Result) {
		if tr.Behind {
			return tr
		}
	}
	t.Fatal("ready-to-merge has no transition marked behind")
	return workflow.Transition{}
}

// headStateOutput is the output of a head state read of the head commit of the
// tree t1.
func headStateOutput(upToDate bool) string {
	state := `{"commit":"head-t1","tree":"t1"`
	if upToDate {
		state += `,"upToDate":true`
	}
	return `{"change":"1","value":` + state + `}}`
}

// replayed returns a kernel and plan of the first workflow that handle evs, as a
// kernel that reads the log again after a restart does.
func replayed(t *testing.T, evs []*cloudeventsv1.CloudEvent) (*kernel, *planRun) {
	t.Helper()
	k, r := pushKernel(t, &scriptClient{})
	for i, e := range evs {
		k.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(100 + i)})
	}
	for i, e := range evs {
		if err := k.handle(t.Context(), &controlplanev1alpha1.Entry{Event: e, Position: uint64(100 + i)}); err != nil {
			t.Fatal(err)
		}
	}
	return k, r
}

// settled takes the base that the plan's update reported, as the kernel does
// after it follows each event.
func settled(t *testing.T, r *planRun) {
	t.Helper()
	if err := r.settleBase(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// Verifies: UPD-001
func TestAHeadBehindTheTrunkFiresTheTransitionToTheUpdateOnlyThen(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		out  string
		skip bool
	}{
		{"behind", headStateOutput(false), false},
		{"up to date", headStateOutput(true), true},
		{"a read with no state", `{"change":"1"}`, true},
		{"a read that does not parse", `not json`, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			k, r := pushKernel(t, &scriptClient{})
			evs := succeeded(t, k, r, "ready-to-merge", tt.out, "")
			if got := r.skipsBehind(behindTransition(t, k)); got != tt.skip {
				t.Errorf("skipsBehind = %v, want %v", got, tt.skip)
			}
			again, r2 := replayed(t, evs)
			if got := r2.skipsBehind(behindTransition(t, again)); got != tt.skip {
				t.Errorf("after a restart skipsBehind = %v, want %v", got, tt.skip)
			}
		})
	}
	k, r := pushKernel(t, &scriptClient{})
	succeeded(t, k, r, "ready-to-merge", headStateOutput(false), "")
	for _, tr := range transitionsOf(t, k, "ready-to-merge", workflow.Result) {
		if !tr.Behind && r.skipsBehind(tr) {
			t.Errorf("the transition to %s, not marked behind, is skipped for a head that is behind", tr.Target)
		}
	}
}

// Verifies: UPD-002
func TestTheDocumentOfTheUpdateNamesTheHeadCommitAndTheTrunk(t *testing.T) {
	t.Parallel()
	k, r := pushKernel(t, &scriptClient{})
	doc := documentOfState(t, k, r, "updating")
	action := doc.GetForgeAction()
	if doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_EXTERNAL_ACTION || action.GetKind() != harnessv1alpha1.ForgeAction_KIND_UPDATE ||
		action.GetTrunk() != "main" || action.GetHeadCommit().GetName() != "head-"+inputTree || action.GetHeadCommit().GetText() == "" {
		t.Errorf("the document is %v, want an external action whose forge action is the update of the head commit of %s from main", doc, inputTree)
	}
	if doc.GetOutputMessage() != "form31.forge.v1alpha1.Update" {
		t.Errorf("the output message is %q, want form31.forge.v1alpha1.Update", doc.GetOutputMessage())
	}
	if want, _ := k.cfg.Workflow.Task("update"); doc.GetInput().GetTask() != want {
		t.Errorf("the task is %q, want the task update", doc.GetInput().GetTask())
	}
}

// Verifies: UPD-002
func TestAnUpdateInDoubtRunsAgainWithoutAsking(t *testing.T) {
	t.Parallel()
	k, r := pushKernel(t, &scriptClient{})
	req := mustRequest(t, r, "updating", k.states["updating"].GetInvoke())
	checkRetriedWithoutAsking(t, req, "updating", harnessv1alpha1.ForgeAction_KIND_UPDATE)
}

// updated follows an update of the plan whose output is out and whose merged
// tree is t2, and returns the events.
func updated(t *testing.T, k *kernel, r *planRun, out string) []*cloudeventsv1.CloudEvent {
	t.Helper()
	evs := succeeded(t, k, r, "updating", out, "t2")
	settled(t, r)
	return evs
}

// checkBase fails the test unless the next head commit of the plan, of the tree
// t2 that the update merged, names the trunk commit c2 as its parent and the
// document of its next invocation has c2 as its base commit and baseTree as its
// base tree.
func checkBase(t *testing.T, k *kernel, r *planRun, baseTree string) {
	t.Helper()
	if r.head != "t2" {
		t.Errorf("the plan's tree is %q, want t2", r.head)
	}
	doc := documentOfState(t, k, r, "pushing")
	if doc.GetBaseCommit() != "c2" || doc.GetInput().GetBaseTree() != baseTree {
		t.Errorf("the base is %q and %q, want c2 and %q", doc.GetBaseCommit(), doc.GetInput().GetBaseTree(), baseTree)
	}
	head := doc.GetForgeAction().GetHeadCommit()
	if head.GetName() != "head-t2" || !strings.Contains(head.GetText(), "parent c2\n") {
		t.Errorf("the head commit is %v, want that of t2 with the parent c2", head)
	}
}

// Verifies: UPD-004
func TestAnUpdateMovesThePlansBaseToTheTrunk(t *testing.T) {
	t.Parallel()
	k, r := pushKernel(t, &scriptClient{})
	evs := updated(t, k, r, `{"trunkCommit":"c2","trunkTree":"tt2"}`)
	checkBase(t, k, r, "tt2")
	again, r2 := replayed(t, evs)
	checkBase(t, again, r2, "tt2")
}

// TestAnUpdateThatKeepsTheTreeGivesAHeadCommitOnTheTrunk: an update whose merged
// tree is the plan's tree, as when the trunk changed a file and changed it
// back, still gives a head commit whose parent is the trunk commit, not the head
// commit of that tree written before the update.
//
// Verifies: UPD-004
func TestAnUpdateThatKeepsTheTreeGivesAHeadCommitOnTheTrunk(t *testing.T) {
	t.Parallel()
	k, r := pushKernel(t, &scriptClient{})
	before := documentOfState(t, k, r, "pushing").GetForgeAction().GetHeadCommit()
	if !strings.Contains(before.GetText(), "parent c0\n") {
		t.Fatalf("the head commit before the update is %v, want the parent c0", before)
	}
	succeeded(t, k, r, "updating", `{"trunkCommit":"c2","trunkTree":"tt2"}`, inputTree)
	settled(t, r)
	if after := documentOfState(t, k, r, "pushing").GetForgeAction().GetHeadCommit(); !strings.Contains(after.GetText(), "parent c2\n") {
		t.Errorf("the head commit after the update is %v, want the parent c2", after)
	}
}

// Verifies: UPD-004
func TestAnUpdateOfAPlanWithAChangeTreeAddsTheChangeFolderToTheBase(t *testing.T) {
	t.Parallel()
	setup := func() (*kernel, *planRun) {
		k, r := pushKernel(t, &scriptClient{})
		r.changeTree = "change-1"
		k.cfg.AddChange = func(_ context.Context, tree, change string) (string, error) { return tree + "+" + change, nil }
		return k, r
	}
	k, r := setup()
	evs := updated(t, k, r, `{"trunkCommit":"c2","trunkTree":"tt2"}`)
	checkBase(t, k, r, "tt2+change-1")
	again, r2 := setup()
	for _, e := range evs {
		if err := again.follow(e); err != nil {
			t.Fatal(err)
		}
	}
	settled(t, r2)
	checkBase(t, again, r2, "tt2+change-1")
}

// Verifies: UPD-004
func TestAnUpdateThatDidNotSucceedLeavesThePlansBase(t *testing.T) {
	t.Parallel()
	k, r := pushKernel(t, &scriptClient{})
	req := mustRequest(t, r, "updating", k.states["updating"].GetInvoke())
	if err := k.follow(req); err != nil {
		t.Fatal(err)
	}
	fin := runnerEvent(t, "finished-"+r.invocation, r.invocation, &eventsv1alpha1.InvocationFinished{
		Invocation: r.invocation, Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_FAILED,
	})
	if err := k.follow(fin); err != nil {
		t.Fatal(err)
	}
	settled(t, r)
	if got := documentOfState(t, k, r, "pushing"); got.GetBaseCommit() != "c0" || got.GetInput().GetBaseTree() != inputTree {
		t.Errorf("the base is %q and %q, want c0 and %s", got.GetBaseCommit(), got.GetInput().GetBaseTree(), inputTree)
	}
}

// conflictsOutput is the output of an update with the trunk commit c2 that lists
// a.txt, with conflict markers, and b.txt, with none, held by the base and the
// plan and not by the trunk.
const conflictsOutput = `{"trunkCommit":"c2","trunkTree":"tt2","conflicts":[` +
	`{"path":"a.txt","markers":true,"inBase":true,"inPlan":true,"inTrunk":true},` +
	`{"path":"b.txt","inBase":true,"inPlan":true}]}`

// Verifies: UPD-006
func TestAnUpdateWithConflictsGoesBackToImplementingWithTheirPaths(t *testing.T) {
	t.Parallel()
	k, r := pushKernel(t, &scriptClient{})
	updated(t, k, r, conflictsOutput)
	task := taskOfState(t, k, r, "implementing")
	_, section, ok := strings.Cut(task, "## The merge of the trunk's conflicts\n")
	if !ok {
		t.Fatalf("the implementing task has no section of the conflicts:\n%s", task)
	}
	section, _, _ = strings.Cut(section, "\n## ")
	for _, want := range []string{
		"`a.txt`: its file holds the merge's conflict markers",
		"`b.txt`: the plan changed it, the trunk deleted it, and its file holds the plan's side",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the section does not contain %q:\n%s", want, section)
		}
	}
	// The archived implementing run gets it as the implementing run does.
	if got := taskOfState(t, k, r, "archived-implementing"); !strings.Contains(got, "`a.txt`") {
		t.Errorf("the task of archived-implementing does not name a.txt:\n%s", got)
	}
	// An implementing run that succeeded resolved them.
	succeeded(t, k, r, "implementing", `{"summary":"Resolved."}`, "t3")
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, "conflicts") {
		t.Errorf("the task of the next implementing run still has the conflicts:\n%s", got)
	}
}

// Verifies: UPD-006
func TestAnUpdateWithNoConflictGivesNoSection(t *testing.T) {
	t.Parallel()
	k, r := pushKernel(t, &scriptClient{})
	updated(t, k, r, `{"trunkCommit":"c2","trunkTree":"tt2"}`)
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, "conflicts") {
		t.Errorf("the implementing task has a section of conflicts after an update with none:\n%s", got)
	}
}

// checkSkips fails the test unless the plan r, whose last result is an update
// with conflicts when conflicts is set, skips the transitions of updating on its
// result that the kernel skips: with conflicts, each but the one marked conflict
// and escalate; with none, the one marked conflict. Every transition of another
// trigger is kept.
func checkSkips(t *testing.T, k *kernel, r *planRun, conflicts bool) {
	t.Helper()
	for _, tr := range transitionsOf(t, k, "updating", workflow.Result) {
		want := tr.Conflict != conflicts && tr.Action != escalate
		if !conflicts {
			want = tr.Conflict
		}
		if got := r.skipsForUpdate(tr); got != want {
			t.Errorf("with conflicts %v the transition to %s by %s (conflict %v) is skipped = %v, want %v", conflicts, tr.Target, tr.Action, tr.Conflict, got, want)
		}
	}
	for _, trigger := range []workflow.Trigger{workflow.Failed, workflow.InDoubt, workflow.CapReached} {
		for _, tr := range transitionsOf(t, k, "updating", trigger) {
			if r.skipsForUpdate(tr) {
				t.Errorf("a transition on %s is skipped", trigger)
			}
		}
	}
}

// Verifies: UPD-006
func TestAConflictSkipsTheTransitionsOfTheResultButEscalate(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name      string
		out       string
		conflicts bool
	}{
		{"conflicts", conflictsOutput, true},
		{"none", `{"trunkCommit":"c2","trunkTree":"tt2"}`, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			k, r := pushKernel(t, &scriptClient{})
			evs := updated(t, k, r, tt.out)
			checkSkips(t, k, r, tt.conflicts)
			again, r2 := replayed(t, evs)
			checkSkips(t, again, r2, tt.conflicts)
		})
	}
}

// Verifies: UPD-006
func TestOnlyTheUpdatesResultSkipsAStatesTransitions(t *testing.T) {
	t.Parallel()
	k, r := pushKernel(t, &scriptClient{})
	succeeded(t, k, r, "ready-to-merge", headStateOutput(false), "")
	for _, tr := range transitionsOf(t, k, "ready-to-merge", workflow.Result) {
		if r.skipsForUpdate(tr) {
			t.Errorf("the transition of ready-to-merge to %s is skipped for an update", tr.Target)
		}
	}
}

// TestTheArchiveRoundAfterAnUpdateComparesWithTheMergedTree: a plan whose change
// was archived and that an update moved to the merged tree t2 runs its next
// archive round against t2, which holds the trunk's changes to the openspec
// folder, and not against the tree the archive step left before the update,
// which the archive step's later round would find different (decisions 0443
// and 0537).
//
// Verifies: UPD-005
func TestTheArchiveRoundAfterAnUpdateComparesWithTheMergedTree(t *testing.T) {
	t.Parallel()
	k, r := pushKernel(t, &scriptClient{})
	succeeded(t, k, r, "archiving", "", "archived-t1")
	updated(t, k, r, `{"trunkCommit":"c2","trunkTree":"tt2"}`)
	if got := documentOfState(t, k, r, "archiving").GetArchivedTree(); got != "t2" {
		t.Errorf("the archive round after the update compares with %q, want the merged tree t2", got)
	}
}
