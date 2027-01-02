// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package firstworkflow

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"form31.dev/form31/api/events"
	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/kernel/workflow"
	"form31.dev/form31/internal/kernel/workflow/workflowtest"
	"google.golang.org/protobuf/proto"
)

// update rewrites testdata/workflow.dot from the workflow.
var update = flag.Bool("update", false, "rewrite testdata/workflow.dot from the workflow")

// load loads the embedded workflow.
func load(t *testing.T) *workflow.Workflow {
	t.Helper()
	w, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return w
}

// stages are the states of decision 0171, in order, without the superstate
// and the escalated states.
var stages = []string{
	"door", "planning", "spec", "second-opinion", "comparing", "plan-review", "implementing", "archiving", "checking",
	"scope", "budgets", "dco", "pushing", "outside-checks", "report-coverage", "conformance-audit",
	"archived-checking", "archived-scope", "archived-budgets", "archived-dco", "archived-pushing", "archived-outside-checks",
	"awaiting-approval", "ready-to-merge", "merging", "reading-comments", "proposing-follow-ups", "posting-follow-ups",
	"merged", "cancelled",
}

// TestTheLoaderReadsTheEmbeddedWorkflow also checks that the first state is
// the door (decisions 0318 and 0327).
//
// Verifies: PRQ-001
func TestTheLoaderReadsTheEmbeddedWorkflow(t *testing.T) {
	t.Parallel()
	def := load(t).Definition()
	if def.GetName() != "spec-to-merge" || def.GetVersion() != "1" || def.GetInitial() != "door" {
		t.Errorf("the workflow is %q version %q from %q, want spec-to-merge version 1 from door", def.GetName(), def.GetVersion(), def.GetInitial())
	}
	names := []string{}
	for _, s := range def.GetStates() {
		names = append(names, s.GetName())
	}
	for _, want := range append([]string{"active"}, stages...) {
		if !slices.Contains(names, want) {
			t.Errorf("the workflow has no state %q: %q", want, names)
		}
	}
}

func TestEveryTransitionNamesACedarActionOfTheSchema(t *testing.T) {
	t.Parallel()
	// Read the actions from form31.cedarschema itself, so that the test does
	// not rely only on the list the loader checks against.
	declared := []string{}
	for _, m := range regexp.MustCompile(`(?m)^\s*action (\w+) appliesTo \{`).FindAllStringSubmatch(policy.Schema, -1) {
		declared = append(declared, m[1])
	}
	if len(declared) == 0 {
		t.Fatal("found no actions in form31.cedarschema")
	}
	ts := load(t).Transitions()
	if len(ts) == 0 {
		t.Fatal("the workflow has no transitions")
	}
	for _, tr := range ts {
		if !slices.Contains(declared, tr.Action) {
			t.Errorf("state %q, %q to %q, is guarded by %q, which form31.cedarschema does not declare", tr.State, tr.Trigger, tr.Target, tr.Action)
		}
	}
}

func TestEveryStateHasAComment(t *testing.T) {
	t.Parallel()
	src, err := fs.ReadFile(files, File)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(src), "\n")
	blocks := 0
	for i, line := range lines {
		if line != "states {" {
			continue
		}
		blocks++
		if i == 0 || !strings.HasPrefix(lines[i-1], "#") {
			t.Errorf("the state at line %d has no comment on the line above it", i+1)
		}
	}
	if want := len(load(t).Definition().GetStates()); blocks != want {
		t.Errorf("found %d lines %q, want one for each of the %d states", blocks, "states {", want)
	}
}

func TestEveryActiveStateIsInsideTheSuperstate(t *testing.T) {
	t.Parallel()
	for _, s := range load(t).Definition().GetStates() {
		_, final := s.GetEntry().(*workflowv1alpha1.State_Final)
		switch {
		case s.GetName() == "active":
			if s.GetParent() != "" {
				t.Errorf("the superstate has the parent %q", s.GetParent())
			}
		case final:
			if s.GetParent() != "" {
				t.Errorf("the final state %q is inside %q", s.GetName(), s.GetParent())
			}
		case s.GetParent() != "active":
			t.Errorf("state %q has the parent %q, want active", s.GetName(), s.GetParent())
		}
	}
}

func TestEveryGateHasAnEscalatedState(t *testing.T) {
	t.Parallel()
	def := load(t).Definition()
	byName := map[string]*workflowv1alpha1.State{}
	for _, s := range def.GetStates() {
		byName[s.GetName()] = s
	}
	gates := 0
	for _, s := range def.GetStates() {
		if s.GetGate() == "" {
			continue
		}
		gates++
		esc, ok := byName[s.GetName()+"-escalated"]
		if !ok {
			t.Errorf("the gate state %q has no escalated state", s.GetName())
			continue
		}
		if _, wait := esc.GetEntry().(*workflowv1alpha1.State_Wait); !wait {
			t.Errorf("the escalated state %q does not wait", esc.GetName())
		}
		escalates := false
		for _, tr := range s.GetTransitions() {
			escalates = escalates || (tr.GetAction() == "escalate" && tr.GetTarget() == esc.GetName())
		}
		if !escalates {
			t.Errorf("the gate state %q has no escalate transition to %q", s.GetName(), esc.GetName())
		}
	}
	if gates != 17 {
		t.Errorf("the workflow has %d gate states, want 17", gates)
	}
}

// TestEveryTaskHasItsTextFile: the task of each state that starts an agent
// run or an external action has a text file, and a check's task has none,
// because its text is its task id (decision 0297).
func TestEveryTaskHasItsTextFile(t *testing.T) {
	t.Parallel()
	w := load(t)
	tasks := tasksWithText(t, w)
	texts, err := fs.Glob(files, "*.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range texts {
		if !slices.Contains(tasks, strings.TrimSuffix(name, ".md")) {
			t.Errorf("the text file %s is embedded, but no state names its task", name)
		}
	}
	for _, task := range []string{"read-head", "update"} {
		if !slices.Contains(tasks, task) {
			t.Errorf("no state names the task %s", task)
		}
	}
	checkReviewTexts(t, w)
	if len(texts) != 18 {
		t.Errorf("%d task texts are embedded, want 18: %q", len(texts), texts)
	}
}

// tasksWithText returns the tasks of w whose text is a file, and checks that
// each has one and that a check's task is its task id.
func tasksWithText(t *testing.T, w *workflow.Workflow) []string {
	t.Helper()
	tasks := []string{}
	for _, s := range w.Definition().GetStates() {
		if s.GetWait().GetReadReviews() {
			tasks = append(tasks, workflow.ReadReviewsTask)
		}
		task := s.GetInvoke().GetTask()
		if task == "" {
			continue
		}
		if s.GetInvoke().GetKind() == workflowv1alpha1.Invoke_KIND_CHECK {
			checkTaskIsItsID(t, w, s.GetName(), task)
			continue
		}
		tasks = append(tasks, task)
		if text, ok := w.Task(task); !ok || strings.TrimSpace(text) == "" {
			t.Errorf("the task %q of state %q has no text", task, s.GetName())
		}
	}
	return tasks
}

// checkReviewTexts checks that the tasks of the reviews have a text.
//
// Verifies: RVW-001, RVW-009, RVW-010, RVW-014
func checkReviewTexts(t *testing.T, w *workflow.Workflow) {
	t.Helper()
	for _, task := range []string{"read-reviews", "read-comments", "propose-follow-ups", "post-follow-ups"} {
		if text, ok := w.Task(task); !ok || strings.TrimSpace(text) == "" {
			t.Errorf("the task %q has no text", task)
		}
	}
}

// checkTaskIsItsID checks that the task of the check state is its task id
// (decision 0297).
func checkTaskIsItsID(t *testing.T, w *workflow.Workflow, state, task string) {
	t.Helper()
	if text, ok := w.Task(task); !ok || text != task {
		t.Errorf("the task of the check %q is %q, %v, want its task id %q", state, text, ok, task)
	}
}

// storage is the state of one plan, kept outside the machine.
type storage struct{ state string }

func (s *storage) load(context.Context) (string, error) { return s.state, nil }

func (s *storage) store(_ context.Context, state string) error {
	s.state = state
	return nil
}

// step is one trigger, and the transitions the fake decider allows while
// the trigger and every entered trigger after it are decided, as
// "state:action" of the state that declares the transition. escalate and
// cancel are always allowed, as the core policies allow them (decision
// 0177).
type step struct {
	trigger workflow.Trigger
	allow   []string
}

// personTasks, in the allowed actions of a step, says that the plan's last
// planning output lists tasks for a person that it has not waited for, so the
// kernel takes the transition into the wait for them (decision 0470).
const personTasks = "tasks for a person"

// approvedException, in the allowed actions of a step, says that the plan's last
// ruling is for an exception request that has entries, so the kernel takes the
// transition into the wait for a person's approval (requirement EXC-010).
const approvedException = "exception with entries"

// requesterOf names, in the allowed actions of a step, the state whose run made
// the plan's open request, to which the kernel takes a requester transition
// (requirement EXC-007).
func requesterOf(state string) string { return "requester:" + state }

// reversalTo names, in the allowed actions of a step, the return state of the
// ruling that a person reversed, to which the kernel takes a reversal
// transition (requirement RVS-005).
func reversalTo(state string) string { return "reversal:" + state }

// checksPending, in the allowed actions of a step, says that the read's result
// holds a pending result or none, so the kernel takes the transition for pending
// checks (ci-results CIR-004).
const checksPending = "checks pending"

// behind, in the allowed actions of a step, says that the head state read
// reports the head commit not up to date, so the kernel takes the transition
// marked behind (trunk-update UPD-001); conflicting says that the update lists
// conflicting paths, so it takes the transition marked conflict and no other
// transition on the result but escalate (UPD-006).
const (
	behind      = "head behind"
	conflicting = "update conflicts"
)

// triaging, in the allowed actions of a step, says that the read of the reviews
// has a comment to triage, so the kernel takes the transition marked triage and
// no other transition on the result but escalate (review-comments RVW-009).
const triaging = "comments to triage"

// replanning is what a step allows when the person's answer sends the plan back
// to planning, as f31 answer --replan does, so the kernel takes the transition
// marked replan and no other transition on the answer but escalate (decision
// 0632).
const replanning = "replan"

// Triggers of the steps.
var (
	result    = workflow.Result
	approval  = workflow.Event(events.TypeApprovalRecorded)
	override  = workflow.Event(events.TypeOverrideRecorded)
	resolved  = workflow.Event(events.TypeEscalationResolved)
	cancel    = workflow.Event(events.TypeCancelRequested)
	ingested  = workflow.Event(events.TypeCheckIngested)
	allPassed = []string{
		"door:door", "planning:advance", "spec:spec", "plan-review:planReview", "implementing:advance",
	}
)

// The triggers of a check that reached a cap and of one that failed.
var (
	capReached = workflow.CapReached
	failed     = workflow.Failed
)

// knownSteps returns what a step may allow: the actions of the transitions of w,
// as state:action, the requesters that a request may come back to, and the
// reasons that the fake decider takes a transition into a wait.
func knownSteps(w *workflow.Workflow) map[string]bool {
	known := map[string]bool{personTasks: true, approvedException: true, checksPending: true, behind: true, conflicting: true, triaging: true, replanning: true}
	for _, tr := range w.Transitions() {
		known[tr.State+":"+tr.Action] = true
		if tr.Requester {
			known[requesterOf(tr.Target)] = true
		}
		if tr.Reversal {
			known[reversalTo(tr.Target)] = true
		}
	}
	return known
}

// walk runs the machine from the state from through steps, as the kernel
// does: for a trigger it decides the transitions in order with the fake
// decider and fires the first allowed one, and after each transition it
// decides the entered trigger of a state that only decides. It returns the
// states visited, from included.
func walk(t *testing.T, w *workflow.Workflow, archive configv1alpha1.Project_ArchiveStep, from string, steps []step) []string {
	t.Helper()
	known := knownSteps(w)
	s := &storage{state: from}
	m := w.NewMachine(archive, s.load, s.store)
	visited := []string{from}
	for i, st := range steps {
		for _, a := range st.allow {
			if !known[a] {
				t.Fatalf("step %d allows %q, which is no transition of the workflow", i+1, a)
			}
		}
		allowed := allowedBy(w, st.allow)
		if !fire(t, m, st.trigger, allowed) {
			t.Fatalf("step %d: the state %q has no transition on %q; visited %q", i+1, s.state, st.trigger, visited)
		}
		visited = append(visited, s.state)
		for range 100 {
			if !fire(t, m, workflow.Entered, allowed) {
				break
			}
			visited = append(visited, s.state)
		}
	}
	return visited
}

// allowedBy returns whether the fake decider allows a transition of w when a
// step allows allow: an action that is always allowed or one that allow
// names. Like the kernel, it takes a transition into a wait for the tasks
// for a person only when the plan has such tasks, which allow says with
// personTasks (decision 0470).
func allowedBy(w *workflow.Workflow, allow []string) func(workflow.Transition) bool {
	waitsForPerson, approves := map[string]bool{}, map[string]bool{}
	for _, st := range w.Definition().GetStates() {
		waitsForPerson[st.GetName()] = st.GetWait().GetTasksForAPerson()
		approves[st.GetName()] = st.GetWait().GetExceptionApproval()
	}
	return func(tr workflow.Transition) bool {
		if waitsForPerson[tr.Target] && !slices.Contains(allow, personTasks) {
			return false
		}
		if approves[tr.Target] && tr.Target != tr.State && !slices.Contains(allow, approvedException) {
			return false
		}
		if skippedBy(tr, allow) {
			return false
		}
		return slices.Contains(policy.AlwaysAllowed(), tr.Action) || slices.Contains(allow, tr.State+":"+tr.Action)
	}
}

// skippedBy reports whether the kernel skips tr when a step allows allow: a
// transition for the requester, for a reversal, for pending checks, for a head
// that is behind, for a conflict or for a replan that allow does not name, and,
// after an update with conflicts, every transition on the result but escalate
// and the one marked conflict, and after an answer with replan every
// transition on it but escalate and the one marked replan.
func skippedBy(tr workflow.Transition, allow []string) bool {
	if skippedForOnly(tr, allow) {
		return true
	}
	return tr.Triage && !slices.Contains(allow, triaging) ||
		tr.Replan && !slices.Contains(allow, replanning) ||
		tr.Requester && !slices.Contains(allow, requesterOf(tr.Target)) ||
		tr.Reversal && !slices.Contains(allow, reversalTo(tr.Target)) ||
		tr.ChecksPending && !slices.Contains(allow, checksPending) ||
		tr.Behind && !slices.Contains(allow, behind) ||
		tr.Conflict && !slices.Contains(allow, conflicting)
}

// skippedForOnly reports whether the kernel skips tr because a step allows a
// conflict, a comment to triage or a replan, which leaves only the transition
// marked for it and escalate on its trigger.
func skippedForOnly(tr workflow.Transition, allow []string) bool {
	if tr.Action == "escalate" {
		return false
	}
	return slices.Contains(allow, conflicting) && tr.Trigger == workflow.Result && !tr.Conflict ||
		slices.Contains(allow, triaging) && tr.Trigger == workflow.Result && !tr.Triage ||
		slices.Contains(allow, replanning) && tr.Trigger == resolved && !tr.Replan
}

// fire fires the first allowed transition on trigger, and reports whether
// the state had any transition on it.
func fire(t *testing.T, m *workflow.Machine, trigger workflow.Trigger, allowed func(workflow.Transition) bool) bool {
	t.Helper()
	ctx := context.Background()
	ts, err := m.Transitions(ctx, trigger)
	if err != nil {
		t.Fatal(err)
	}
	if len(ts) == 0 {
		return false
	}
	for _, tr := range ts {
		if allowed(tr) {
			if err := m.Fire(ctx, tr.Index); err != nil {
				t.Fatal(err)
			}
			return true
		}
	}
	t.Fatalf("no transition on %q is allowed, but the last one is always allowed: %v", trigger, ts)
	return false
}

// Verifies: WRN-013
func TestWalks(t *testing.T) {
	t.Parallel()
	// The cases of issue #66. Each names the transitions the fake decider
	// allows at each step and the states the plan visits.
	tests := []struct {
		name    string
		archive configv1alpha1.Project_ArchiveStep
		from    string
		steps   []step
		want    []string
	}{
		{
			name:    "every gate passes, archiving after implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING,
			steps: []step{
				{result, []string{"door:door"}},
				{result, []string{"planning:advance"}},
				{result, []string{"spec:spec"}},
				{result, []string{"plan-review:planReview"}},
				{result, []string{"implementing:advance"}},
				{result, []string{"archiving:advance"}},
				{result, []string{"checking:checks", "scope:scope"}},
				{result, []string{"budgets:budgets"}},
				{result, []string{"dco:dco"}},
				{result, []string{"pushing:advance"}},
				{result, []string{"outside-checks:outsideChecks"}},
				{result, []string{"report-coverage:advance"}},
				{result, []string{"conformance-audit:conformance"}},
				{approval, []string{"awaiting-approval:mergeApproval"}},
				{result, []string{"ready-to-merge:merge"}},
				{result, []string{"merging:advance"}},
				{result, []string{"reading-comments:advance"}},
			},
			want: []string{
				"door", "planning", "spec", "plan-review", "implementing", "archiving", "checking",
				"scope", "budgets", "dco", "pushing", "outside-checks", "report-coverage", "conformance-audit",
				"awaiting-approval", "ready-to-merge", "merging", "reading-comments", "merged",
			},
		},
		{
			name:    "every gate passes, archiving after the conformance audit, and the checks run again",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "implementing",
			steps: []step{
				{result, []string{"implementing:advance"}},
				{result, []string{"checking:checks", "scope:scope"}},
				{result, []string{"budgets:budgets"}},
				{result, []string{"dco:dco"}},
				{result, []string{"pushing:advance"}},
				{result, []string{"outside-checks:outsideChecks"}},
				{result, []string{"report-coverage:advance"}},
				{result, []string{"conformance-audit:conformance"}},
				{result, []string{"archiving:advance"}},
				{result, []string{"archived-checking:checks", "archived-scope:scope"}},
				{result, []string{"archived-budgets:budgets"}},
				{result, []string{"archived-dco:dco"}},
				{result, []string{"archived-pushing:advance"}},
				{result, []string{"archived-outside-checks:outsideChecks"}},
				{approval, []string{"awaiting-approval:mergeApproval"}},
				{result, []string{"ready-to-merge:merge"}},
			},
			want: []string{
				"implementing", "checking", "scope", "budgets", "dco", "pushing", "outside-checks", "report-coverage",
				"conformance-audit", "archiving", "archived-checking", "archived-scope", "archived-budgets",
				"archived-dco", "archived-pushing", "archived-outside-checks", "awaiting-approval", "ready-to-merge", "merging",
			},
		},
		{
			name:    "every gate passes with no archive step",
			archive: configv1alpha1.Project_ARCHIVE_STEP_OFF,
			from:    "implementing",
			steps: []step{
				{result, []string{"implementing:advance"}},
				{result, []string{"checking:checks", "scope:scope"}},
				{result, []string{"budgets:budgets"}},
				{result, []string{"dco:dco"}},
				{result, []string{"pushing:advance"}},
				{result, []string{"outside-checks:outsideChecks"}},
				{result, []string{"report-coverage:advance"}},
				{result, []string{"conformance-audit:conformance"}},
			},
			want: []string{
				"implementing", "checking", "scope", "budgets", "dco", "pushing", "outside-checks", "report-coverage",
				"conformance-audit", "awaiting-approval",
			},
		},
		{
			name:    "a check that fails on the archived tree goes back to implementing, and the fix goes through the archive step again",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "archived-checking",
			steps: []step{
				{result, []string{"archived-checking:retry"}},
				{result, []string{"archived-implementing:advance"}},
				{result, []string{"archiving:advance"}},
				{result, []string{"archived-checking:checks"}},
			},
			want: []string{"archived-checking", "archived-implementing", "archiving", "archived-checking", "archived-scope", "archived-scope-escalated"},
		},
		{
			name:    "a scope that fails on the archived tree goes back to archived implementing, and the fix goes through the archive step again",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "archived-checking",
			steps: []step{
				{result, []string{"archived-checking:checks", "archived-scope:retry"}},
				{result, []string{"archived-implementing:advance"}},
				{result, []string{"archiving:advance"}},
			},
			want: []string{"archived-checking", "archived-scope", "archived-implementing", "archiving", "archived-checking"},
		},
		{
			name:    "budgets that fail on the archived tree go back to archived implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "archived-checking",
			steps: []step{
				{result, []string{"archived-checking:checks", "archived-scope:scope"}},
				{result, []string{"archived-budgets:retry"}},
			},
			want: []string{"archived-checking", "archived-scope", "archived-budgets", "archived-implementing"},
		},
		{
			name:    "a DCO gate that denies the archived tree escalates, and the implementation is not run again",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "archived-checking",
			steps: []step{
				{result, []string{"archived-checking:checks", "archived-scope:scope"}},
				{result, []string{"archived-budgets:budgets"}},
				{result, nil},
			},
			want: []string{"archived-checking", "archived-scope", "archived-budgets", "archived-dco", "archived-dco-escalated"},
		},
		{
			name: "a DCO gate that denies the tree escalates",
			from: "dco",
			steps: []step{
				{result, nil},
			},
			want: []string{"dco", "dco-escalated"},
		},
		{
			name: "a DCO check that reaches a cap escalates",
			from: "dco",
			steps: []step{
				{capReached, nil},
			},
			want: []string{"dco", "dco-escalated"},
		},
		{
			name:    "an archived DCO check that reaches a cap escalates",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "archived-dco",
			steps: []step{
				{capReached, nil},
			},
			want: []string{"archived-dco", "archived-dco-escalated"},
		},
		{
			name: "a DCO check that fails runs again, and escalates when it has no attempts left",
			from: "dco",
			steps: []step{
				{failed, []string{"dco:retry"}},
				{failed, nil},
			},
			want: []string{"dco", "dco", "dco-escalated"},
		},
		{
			name:    "an archived DCO check that fails runs again, and escalates when it has no attempts left",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "archived-dco",
			steps: []step{
				{failed, []string{"archived-dco:retry"}},
				{failed, nil},
			},
			want: []string{"archived-dco", "archived-dco", "archived-dco-escalated"},
		},
		{
			name:    "the answer to an escalated archived scope goes back to archived implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "archived-scope-escalated",
			steps:   []step{{resolved, []string{"archived-scope-escalated:resume"}}},
			want:    []string{"archived-scope-escalated", "archived-implementing"},
		},
		{
			name:    "the answer to escalated archived budgets goes back to archived implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "archived-budgets-escalated",
			steps:   []step{{resolved, []string{"archived-budgets-escalated:resume"}}},
			want:    []string{"archived-budgets-escalated", "archived-implementing"},
		},
		{
			name:    "the answer to an escalated archived DCO check goes back to archived implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "archived-dco-escalated",
			steps:   []step{{resolved, []string{"archived-dco-escalated:resume"}}},
			want:    []string{"archived-dco-escalated", "archived-implementing"},
		},
		{
			name:    "the answer to escalated archived outside checks goes back to archived implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "archived-outside-checks-escalated",
			steps:   []step{{resolved, []string{"archived-outside-checks-escalated:resume"}}},
			want:    []string{"archived-outside-checks-escalated", "archived-implementing"},
		},
		{
			name:    "failing tests or a protected path send the plan back to implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_OFF,
			from:    "checking",
			steps: []step{
				{result, []string{"checking:retry"}},
				{result, []string{"implementing:advance"}},
				{result, []string{"checking:checks"}},
			},
			want: []string{"checking", "implementing", "checking", "scope", "scope-escalated"},
		},
		{
			name:    "a scope gate that denies goes back to implementing with attempts left, and escalates with none",
			archive: configv1alpha1.Project_ARCHIVE_STEP_OFF,
			from:    "checking",
			steps: []step{
				{result, []string{"checking:checks", "scope:retry"}},
				{result, []string{"implementing:advance"}},
				{result, []string{"checking:checks"}},
			},
			want: []string{"checking", "scope", "implementing", "checking", "scope", "scope-escalated"},
		},
		{
			name:    "a budgets gate that denies with attempts left goes back to implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_OFF,
			from:    "budgets",
			steps:   []step{{result, []string{"budgets:retry"}}},
			want:    []string{"budgets", "implementing"},
		},
		{
			name:    "a budgets gate that denies with no attempts left escalates",
			archive: configv1alpha1.Project_ARCHIVE_STEP_OFF,
			from:    "budgets",
			steps:   []step{{result, nil}},
			want:    []string{"budgets", "budgets-escalated"},
		},
		{
			name:    "an archived budgets gate that denies with no attempts left escalates",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "archived-budgets",
			steps:   []step{{result, nil}},
			want:    []string{"archived-budgets", "archived-budgets-escalated"},
		},
		{
			name: "a checks gate with no attempts left escalates, and the answer goes back to implementing",
			from: "checking",
			steps: []step{
				{result, nil},
				{resolved, []string{"checking-escalated:resume"}},
			},
			want: []string{"checking", "checking-escalated", "implementing"},
		},
		{
			name:    "the checks gate of the archived tree escalates, and the answer goes back to archived implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "archived-checking",
			steps: []step{
				{result, nil},
				{resolved, []string{"archived-checking-escalated:resume"}},
			},
			want: []string{"archived-checking", "archived-checking-escalated", "archived-implementing"},
		},
		{
			name:    "the fix after the answer to an escalated archived check goes through the archive step again",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "archived-checking-escalated",
			steps: []step{
				{resolved, []string{"archived-checking-escalated:resume"}},
				{result, []string{"archived-implementing:advance"}},
				{result, []string{"archiving:advance"}},
			},
			want: []string{"archived-checking-escalated", "archived-implementing", "archiving", "archived-checking"},
		},
		{
			name:    "an override of the audit goes to the archive step after the conformance audit",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "conformance-audit",
			steps: []step{
				{result, nil},
				{override, []string{"conformance-audit-escalated:conformance"}},
			},
			want: []string{"conformance-audit", "conformance-audit-escalated", "archiving"},
		},
		{
			name:    "an archive step that fails escalates, and the answer runs it again",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING,
			from:    "archiving",
			steps: []step{
				{workflow.Failed, nil},
				{resolved, []string{"archiving-escalated:resume"}},
				{result, []string{"archiving:advance"}},
			},
			want: []string{"archiving", "archiving-escalated", "archiving", "checking"},
		},
		{
			name: "plan review retries to planning",
			steps: []step{
				{result, []string{"door:door"}},
				{result, []string{"planning:advance"}},
				{result, []string{"spec:spec"}},
				{result, []string{"plan-review:retry"}},
				{result, []string{"planning:advance"}},
				{result, []string{"spec:spec"}},
				{result, []string{"plan-review:planReview"}},
			},
			want: []string{"door", "planning", "spec", "plan-review", "planning", "spec", "plan-review", "implementing"},
		},
		{
			name: "a spec that fails after planning goes back to planning",
			from: "spec",
			steps: []step{
				{result, []string{"spec:retry"}},
				{result, []string{"planning:advance"}},
				{result, []string{"spec:spec"}},
			},
			want: []string{"spec", "planning", "spec", "plan-review"},
		},
		{
			name: "a spec with no attempts left escalates, and the answer goes back to planning",
			from: "spec",
			steps: []step{
				{result, nil},
				{resolved, []string{"spec-escalated:resume"}},
			},
			want: []string{"spec", "spec-escalated", "planning"},
		},
		{
			name: "an override of the spec goes on to plan review",
			from: "spec",
			steps: []step{
				{result, nil},
				{override, []string{"spec-escalated:spec"}},
			},
			want: []string{"spec", "spec-escalated", "plan-review"},
		},
		{
			name: "a door that fails escalates, and an override goes on to planning",
			from: "door",
			steps: []step{
				{result, nil},
				{override, []string{"door-escalated:door"}},
			},
			want: []string{"door", "door-escalated", "planning"},
		},
		{
			name: "an escalation and an override that goes on",
			from: "checking",
			steps: []step{
				{result, []string{"checking:checks"}},
				{override, []string{"scope-escalated:scope"}},
				{result, []string{"budgets:budgets"}},
				{result, []string{"dco:dco"}},
				{result, []string{"pushing:advance"}},
				{result, []string{"outside-checks:outsideChecks"}},
			},
			want: []string{"checking", "scope", "scope-escalated", "budgets", "dco", "pushing", "outside-checks", "report-coverage"},
		},
		{
			name: "a plan review that waits for a person goes on once the person approves the tree",
			from: "plan-review",
			steps: []step{
				{result, nil},
				{approval, []string{"plan-review-escalated:planReview"}},
			},
			want: []string{"plan-review", "plan-review-escalated", "implementing"},
		},
		{
			name: "an approval that the gate still denies stays escalated",
			from: "spec",
			steps: []step{
				{result, nil},
				{approval, nil},
			},
			want: []string{"spec", "spec-escalated", "spec-escalated"},
		},
		{
			name: "an override that the gate still denies stays escalated",
			from: "plan-review",
			steps: []step{
				{result, nil},
				{override, nil},
			},
			want: []string{"plan-review", "plan-review-escalated", "plan-review-escalated"},
		},
		{
			name: "an escalation resolved back to work",
			from: "plan-review",
			steps: []step{
				{result, nil},
				{resolved, []string{"plan-review-escalated:resume"}},
				{result, []string{"planning:advance"}},
			},
			want: []string{"plan-review", "plan-review-escalated", "planning", "spec"},
		},
		{
			name: "the door escalates, and the person's fix is checked again",
			steps: []step{
				{result, nil},
				{resolved, []string{"door-escalated:resume"}},
				{result, []string{"door:door"}},
			},
			want: []string{"door", "door-escalated", "door", "planning"},
		},
		{
			name: "a second opinion that agrees",
			from: "planning",
			steps: []step{
				{result, []string{"planning:ask"}},
				{result, []string{"second-opinion:advance"}},
				{result, []string{"comparing:ambiguity"}},
				{result, []string{"planning:advance"}},
			},
			want: []string{"planning", "second-opinion", "comparing", "planning", "spec"},
		},
		{
			name: "a second opinion that escalates",
			from: "planning",
			steps: []step{
				{result, []string{"planning:ask"}},
				{result, nil},
				{resolved, []string{"second-opinion-escalated:resume"}},
			},
			want: []string{"planning", "second-opinion", "second-opinion-escalated", "planning"},
		},
		{
			name: "a rejected approval",
			from: "conformance-audit",
			steps: []step{
				{result, []string{"conformance-audit:conformance"}},
				{approval, []string{"awaiting-approval:resume"}},
			},
			want: []string{"conformance-audit", "awaiting-approval", "implementing"},
		},
		{
			name: "a merge denied at ready to merge",
			from: "awaiting-approval",
			steps: []step{
				{approval, []string{"awaiting-approval:mergeApproval"}},
				{result, []string{"ready-to-merge:retry"}},
			},
			want: []string{"awaiting-approval", "ready-to-merge", "implementing"},
		},
		{
			name: "a merge denied with no attempts left escalates",
			from: "awaiting-approval",
			steps: []step{
				{approval, []string{"awaiting-approval:mergeApproval"}},
				{result, nil},
				{resolved, []string{"ready-to-merge-escalated:resume"}},
			},
			want: []string{"awaiting-approval", "ready-to-merge", "ready-to-merge-escalated", "implementing"},
		},
		{
			name:    "a rejected approval after the conformance audit's archive step goes back to archived implementing, and the fix through the archive step",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "awaiting-approval",
			steps: []step{
				{approval, []string{"awaiting-approval:resume"}},
				{result, []string{"archived-implementing:advance"}},
				{result, []string{"archiving:advance"}},
			},
			want: []string{"awaiting-approval", "archived-implementing", "archiving", "archived-checking"},
		},
		{
			name:    "the answer to an escalated approval after the conformance audit's archive step goes back to archived implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "awaiting-approval",
			steps: []step{
				{approval, nil},
				{resolved, []string{"awaiting-approval-escalated:resume"}},
			},
			want: []string{"awaiting-approval", "awaiting-approval-escalated", "archived-implementing"},
		},
		{
			name:    "a merge denied at ready to merge after the conformance audit's archive step goes back to archived implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "awaiting-approval",
			steps: []step{
				{approval, []string{"awaiting-approval:mergeApproval"}},
				{result, []string{"ready-to-merge:retry"}},
			},
			want: []string{"awaiting-approval", "ready-to-merge", "archived-implementing"},
		},
		{
			name:    "the answer to an escalated ready to merge after the conformance audit's archive step goes back to archived implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "awaiting-approval",
			steps: []step{
				{approval, []string{"awaiting-approval:mergeApproval"}},
				{result, nil},
				{resolved, []string{"ready-to-merge-escalated:resume"}},
			},
			want: []string{"awaiting-approval", "ready-to-merge", "ready-to-merge-escalated", "archived-implementing"},
		},
		{
			name:    "a rejected approval with the archive step off goes back to implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_OFF,
			from:    "awaiting-approval",
			steps: []step{
				{approval, []string{"awaiting-approval:resume"}},
			},
			want: []string{"awaiting-approval", "implementing"},
		},
		{
			name:    "the answers at approval and ready to merge with the archive step off go back to implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_OFF,
			from:    "awaiting-approval",
			steps: []step{
				{approval, nil},
				{resolved, []string{"awaiting-approval-escalated:resume"}},
			},
			want: []string{"awaiting-approval", "awaiting-approval-escalated", "implementing"},
		},
		{
			name:    "a merge denied at ready to merge with the archive step off goes back to implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_OFF,
			from:    "ready-to-merge",
			steps: []step{
				{result, []string{"ready-to-merge:retry"}},
			},
			want: []string{"ready-to-merge", "implementing"},
		},
		{
			name:    "the answer to an escalated ready to merge with the archive step off goes back to implementing",
			archive: configv1alpha1.Project_ARCHIVE_STEP_OFF,
			from:    "ready-to-merge-escalated",
			steps:   []step{{resolved, []string{"ready-to-merge-escalated:resume"}}},
			want:    []string{"ready-to-merge-escalated", "implementing"},
		},
		{
			name: "a failed merge is decided again after the person answers",
			from: "merging",
			steps: []step{
				{result, nil},
				{resolved, []string{"merging-escalated:resume"}},
				{result, []string{"ready-to-merge:merge"}},
				{result, []string{"merging:advance"}},
			},
			want: []string{"merging", "merging-escalated", "ready-to-merge", "merging", "reading-comments"},
		},
		{
			name: "a merged plan with comments to triage gets its follow-ups proposed and posted",
			from: "merging",
			steps: []step{
				{result, []string{"merging:advance"}},
				{result, []string{"reading-comments:advance", triaging}},
				{result, []string{"proposing-follow-ups:advance"}},
				{result, []string{"posting-follow-ups:advance"}},
			},
			want: []string{"merging", "reading-comments", "proposing-follow-ups", "posting-follow-ups", "merged"},
		},
		{
			name: "a merged plan with no comment to triage is merged",
			from: "reading-comments",
			steps: []step{
				{result, []string{"reading-comments:advance"}},
			},
			want: []string{"reading-comments", "merged"},
		},
		{
			name: "a read of the comments that fails or is in doubt runs again, then escalates, and the answer reads again",
			from: "reading-comments",
			steps: []step{
				{failed, []string{"reading-comments:retry"}},
				{workflow.InDoubt, []string{"reading-comments:retry"}},
				{failed, nil},
				{resolved, []string{"reading-comments-escalated:resume"}},
				{capReached, nil},
			},
			want: []string{"reading-comments", "reading-comments", "reading-comments", "reading-comments-escalated", "reading-comments", "reading-comments-escalated"},
		},
		{
			name: "a proposal that fails runs again, then escalates, and the answer proposes again",
			from: "proposing-follow-ups",
			steps: []step{
				{failed, []string{"proposing-follow-ups:retry"}},
				{workflow.InDoubt, []string{"proposing-follow-ups:retry"}},
				{failed, nil},
				{resolved, []string{"proposing-follow-ups-escalated:resume"}},
				{capReached, nil},
			},
			want: []string{"proposing-follow-ups", "proposing-follow-ups", "proposing-follow-ups", "proposing-follow-ups-escalated", "proposing-follow-ups", "proposing-follow-ups-escalated"},
		},
		{
			name: "a comment that is not posted runs again, then escalates, and the answer posts again",
			from: "posting-follow-ups",
			steps: []step{
				{failed, []string{"posting-follow-ups:retry"}},
				{workflow.InDoubt, []string{"posting-follow-ups:retry"}},
				{failed, nil},
				{resolved, []string{"posting-follow-ups-escalated:resume"}},
				{capReached, nil},
			},
			want: []string{"posting-follow-ups", "posting-follow-ups", "posting-follow-ups", "posting-follow-ups-escalated", "posting-follow-ups", "posting-follow-ups-escalated"},
		},
		{
			name: "pending outside checks are read again, and the plan goes on when they pass",
			from: "dco",
			steps: []step{
				{result, []string{"dco:dco"}},
				{result, []string{"pushing:advance"}},
				{result, []string{"outside-checks:advance", checksPending}},
				{result, []string{"outside-checks:outsideChecks"}},
			},
			want: []string{"dco", "pushing", "outside-checks", "outside-checks", "report-coverage"},
		},
		{
			name: "a failed outside check escalates, and a person's result decides the gate again",
			from: "outside-checks",
			steps: []step{
				{result, []string{"outside-checks:advance"}},
				{ingested, nil},
				{ingested, []string{"outside-checks-escalated:outsideChecks"}},
			},
			want: []string{"outside-checks", "outside-checks-escalated", "outside-checks-escalated", "report-coverage"},
		},
		{
			name: "a read that fails runs again, and escalates when it has no attempts left",
			from: "outside-checks",
			steps: []step{
				{failed, []string{"outside-checks:retry"}},
				{failed, nil},
			},
			want: []string{"outside-checks", "outside-checks", "outside-checks-escalated"},
		},
		{
			name: "a read in doubt runs again, and escalates when it has no attempts left",
			from: "outside-checks",
			steps: []step{
				{workflow.InDoubt, []string{"outside-checks:retry"}},
				{workflow.InDoubt, nil},
			},
			want: []string{"outside-checks", "outside-checks", "outside-checks-escalated"},
		},
		{
			name:    "pending archived outside checks are read again, and a read that reaches a cap escalates",
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			from:    "archived-outside-checks",
			steps: []step{
				{result, []string{"archived-outside-checks:advance", checksPending}},
				{capReached, nil},
			},
			want: []string{"archived-outside-checks", "archived-outside-checks", "archived-outside-checks-escalated"},
		},
		{
			name: "a plan with tasks for a person waits for them after implementing, then goes on to the checks",
			from: "implementing",
			steps: []step{
				{result, []string{personTasks}},
				{resolved, []string{"tasks-for-a-person:resume"}},
			},
			want: []string{"implementing", "tasks-for-a-person", "archiving"},
		},
		{
			name: "the hard caps stop a plan between stages",
			from: "implementing",
			steps: []step{
				{result, nil},
				{resolved, []string{"implementing-escalated:resume"}},
			},
			want: []string{"implementing", "implementing-escalated", "implementing"},
		},
		{
			name: "an implementer's question escalates at once, and its answer resumes implementing",
			from: "implementing",
			steps: []step{
				{workflow.Questioned, nil},
				{resolved, []string{"implementing-escalated:resume"}},
			},
			want: []string{"implementing", "implementing-escalated", "implementing"},
		},
		{
			name: "an answer with replan sends the plan back to planning",
			from: "implementing",
			steps: []step{
				{workflow.Questioned, nil},
				{resolved, []string{"implementing-escalated:resume", replanning}},
			},
			want: []string{"implementing", "implementing-escalated", "planning"},
		},
		{
			name: "a denied replan keeps the plan waiting",
			from: "implementing",
			steps: []step{
				{workflow.Questioned, nil},
				{resolved, []string{replanning}},
			},
			want: []string{"implementing", "implementing-escalated", "implementing-escalated"},
		},
		{
			name: "an archived implementer's question escalates at once",
			from: "archived-implementing",
			steps: []step{
				{workflow.Questioned, nil},
			},
			want: []string{"archived-implementing", "archived-implementing-escalated"},
		},
		{
			name: "a cancel in the middle of a run",
			steps: []step{
				{result, allPassed},
				{result, allPassed},
				{cancel, nil},
			},
			want: []string{"door", "planning", "spec", "cancelled"},
		},
	}
	w := load(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			from := tt.from
			if from == "" {
				from = "door"
			}
			if got := walk(t, w, tt.archive, from, tt.steps); !slices.Equal(got, tt.want) {
				t.Errorf("visited %q, want %q", got, tt.want)
			}
		})
	}
}

// reversed is the trigger of a person's reversal of a ruling.
var reversed = workflow.Event(events.TypeRulingReversed)

// TestARulingIsReversedAtFinalApproval: awaiting approval, on a person's
// reversal of a ruling, tries reverse to each state that a ruling's work is
// done in, for the reversal that goes back there, then escalate; under the
// archive step after the conformance audit it tries reverse to archived
// implementing for any ruling, as a rejected approval does (decision 0380). No
// other state has a transition on the reversal or by reverse.
//
// Verifies: RVS-004, RVS-005
func TestARulingIsReversedAtFinalApproval(t *testing.T) {
	t.Parallel()
	w := load(t)
	for archive, want := range map[configv1alpha1.Project_ArchiveStep][]reversalMove{
		configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING: append(slices.Clone(everyReturn), escalateOnReversal),
		configv1alpha1.Project_ARCHIVE_STEP_OFF:                append(slices.Clone(everyReturn), escalateOnReversal),
		configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE:  {{"archived-implementing", false, "reverse"}, escalateOnReversal},
	} {
		var got []reversalMove
		for _, tr := range w.Transitions() {
			if tr.State == "awaiting-approval" && tr.Trigger == reversed && tr.Holds(archive) {
				got = append(got, reversalMove{tr.Target, tr.Reversal, tr.Action})
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("under %s awaiting-approval tries %v on a reversal, want %v", archive, got, want)
		}
	}
	for _, tr := range w.Transitions() {
		if (tr.Trigger == reversed || tr.Action == "reverse") && tr.State != "awaiting-approval" {
			t.Errorf("%s has a transition to %s by %s on %s, want only awaiting-approval to have one on a reversal", tr.State, tr.Target, tr.Action, tr.Trigger)
		}
	}
}

// reversalMove is a transition of awaiting approval on a reversal: its target,
// whether it is for a reversal only, and its action.
type reversalMove struct {
	target   string
	reversal bool
	action   string
}

// everyReturn are the reversal transitions of awaiting approval under the archive
// steps after implementing and off, one for each state that a ruling's work is done
// in, and escalateOnReversal the transition that ends them all.
var (
	everyReturn = []reversalMove{
		{"planning", true, "reverse"}, {"second-opinion", true, "reverse"}, {"comparing", true, "reverse"},
		{"plan-review", true, "reverse"}, {"implementing", true, "reverse"}, {"conformance-audit", true, "reverse"},
	}
	escalateOnReversal = reversalMove{"awaiting-approval-escalated", false, "escalate"}
)

// TestAReversalWalksBackToTheStateOfTheRulingsWork: a reversal that the kernel
// takes to a return state, which the fake decider allows, walks there, and one
// that is denied escalates; under the archive step after the conformance audit it
// goes to archived implementing for any ruling.
//
// Verifies: RVS-004, RVS-005
func TestAReversalWalksBackToTheStateOfTheRulingsWork(t *testing.T) {
	t.Parallel()
	w := load(t)
	for _, archive := range []configv1alpha1.Project_ArchiveStep{configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING, configv1alpha1.Project_ARCHIVE_STEP_OFF} {
		for _, back := range everyReturn {
			steps := []step{{reversed, []string{"awaiting-approval:reverse", reversalTo(back.target)}}}
			if got, want := walk(t, w, archive, "awaiting-approval", steps), []string{"awaiting-approval", back.target}; !slices.Equal(got, want) {
				t.Errorf("under %s a reversal back to %s visited %q, want %q", archive, back.target, got, want)
			}
		}
	}
	steps := []step{{reversed, []string{"awaiting-approval:reverse"}}}
	if got, want := walk(t, w, configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE, "awaiting-approval", steps), []string{"awaiting-approval", "archived-implementing"}; !slices.Equal(got, want) {
		t.Errorf("a reversal after the conformance audit's archive step visited %q, want %q", got, want)
	}
	if got, want := walk(t, w, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING, "awaiting-approval", []step{{reversed, nil}}), []string{"awaiting-approval", "awaiting-approval-escalated"}; !slices.Equal(got, want) {
		t.Errorf("a reversal that is denied visited %q, want %q", got, want)
	}
}

// TestTheChecksGateTakesNoOverrideOrApproval: each checking state goes on only
// through the checks gate, back to its implementing state on retry and to its
// escalated state on escalate, asks the kernel for the project's checks, and
// its escalated state moves only on a person's answer, because the invariants
// guard the checks gate and nothing loosens it. Checking goes back to
// implementing, and archived checking to archived implementing, whose fix
// goes through the archive step again (decision 0380).
//
// Verifies: BAS-004, BAS-005, BAS-006
func TestTheChecksGateTakesNoOverrideOrApproval(t *testing.T) {
	t.Parallel()
	w := load(t)
	for name, next := range map[string]struct{ scope, fix string }{
		"checking":          {"scope", "implementing"},
		"archived-checking": {"archived-scope", "archived-implementing"},
	} {
		state := stateOf(t, w, name)
		if state.GetGate() != "checks" || !state.GetInvoke().GetProjectChecks() {
			t.Errorf("%s has the gate %q and project_checks %v, want the gate checks and project_checks true", name, state.GetGate(), state.GetInvoke().GetProjectChecks())
		}
		if got, want := onResult(state), []string{"checks>" + next.scope, "retry>" + next.fix, "escalate>" + name + "-escalated"}; !slices.Equal(got, want) {
			t.Errorf("the transitions of %q on result are %q, want %q", name, got, want)
		}
		for _, trigger := range []workflow.Trigger{override, approval} {
			checkNoTransitions(t, w, name+"-escalated", trigger)
		}
	}
}

// TestTheBudgetsStatesRunTheMetricsProgramWithTheThresholds: the budgets
// state and the archived budgets state each start a check of the component
// metrics that gets the level's thresholds, and decide the budgets gate on its
// result: on to dco when the gate allows, back to implementing on retry and to
// the escalated state on escalate, which moves only on a person's answer, an
// override or an approval.
//
// Verifies: MTR-006
func TestTheBudgetsStatesRunTheMetricsProgramWithTheThresholds(t *testing.T) {
	t.Parallel()
	w := load(t)
	for name, next := range map[string]struct{ dco, fix string }{
		"budgets":          {"dco", "implementing"},
		"archived-budgets": {"archived-dco", "archived-implementing"},
	} {
		state := stateOf(t, w, name)
		inv := state.GetInvoke()
		if state.GetGate() != "budgets" || inv.GetComponent() != "metrics" || !inv.GetMetricThresholds() || inv.GetRole() != workflowv1alpha1.Invoke_ROLE_GATE {
			t.Errorf("%s has the gate %q and invokes %v, want the gate budgets and a gate check of metrics with metric_thresholds", name, state.GetGate(), inv)
		}
		if state.GetWait() != nil {
			t.Errorf("%s waits, want it to start a check", name)
		}
		if got, want := onResult(state), []string{"budgets>" + next.dco, "retry>" + next.fix, "escalate>" + name + "-escalated"}; !slices.Equal(got, want) {
			t.Errorf("the transitions of %q on result are %q, want %q", name, got, want)
		}
	}
}

// TestArchivedImplementingRunsAsImplementingAndGoesThroughTheArchiveStep:
// archived implementing starts the same agent run as implementing, and its
// result goes to the archive step, except under the archive step off, which
// has no archive state. The states after the archive step send a fix to it:
// the archived-* states, which only the archive step after the conformance
// audit reaches, and, under that archive step alone, awaiting approval, ready
// to merge and their escalated states, so that nothing changes under the
// other archive steps (decision 0380).
func TestArchivedImplementingRunsAsImplementingAndGoesThroughTheArchiveStep(t *testing.T) {
	t.Parallel()
	w := load(t)
	if a, i := stateOf(t, w, "archived-implementing").GetInvoke(), stateOf(t, w, "implementing").GetInvoke(); !proto.Equal(a, i) {
		t.Errorf("archived implementing starts %v, want implementing's %v", a, i)
	}
	for archive, want := range map[configv1alpha1.Project_ArchiveStep][]string{
		configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING: {"archived-implementing", "archiving", "checking"},
		configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE:  {"archived-implementing", "archiving", "archived-checking"},
		configv1alpha1.Project_ARCHIVE_STEP_OFF:                {"archived-implementing", "checking"},
	} {
		steps := []step{{result, []string{"archived-implementing:advance"}}}
		if archive != configv1alpha1.Project_ARCHIVE_STEP_OFF {
			steps = append(steps, step{result, []string{"archiving:advance"}})
		}
		if got := walk(t, w, archive, "archived-implementing", steps); !slices.Equal(got, want) {
			t.Errorf("under %s the plan visits %q, want %q", archive, got, want)
		}
	}
	var from []string
	for _, tr := range w.Transitions() {
		if tr.Target != "archived-implementing" || strings.HasPrefix(tr.State, "archived-implementing") {
			continue
		}
		from = append(from, tr.State)
		if strings.HasPrefix(tr.State, "archived-") {
			continue
		}
		if want := []configv1alpha1.Project_ArchiveStep{configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE}; !slices.Equal(tr.ArchiveSteps, want) {
			t.Errorf("%s goes to archived implementing by %s under %v, want only under %v", tr.State, tr.Action, tr.ArchiveSteps, want)
		}
	}
	// The states of a request go back to archived implementing as to every
	// other state that can ask (requirement EXC-007).
	want := []string{
		"request-ruling", "request-escalated", "exception-approving",
		"archived-checking", "archived-checking-escalated", "archived-scope", "archived-scope-escalated",
		"archived-budgets", "archived-budgets-escalated", "archived-dco-escalated",
		"archived-outside-checks-escalated", "awaiting-approval", "awaiting-approval", "awaiting-approval-escalated",
		"ready-to-merge", "ready-to-merge-escalated", "updating",
	}
	if !slices.Equal(from, want) {
		t.Errorf("the states that go to archived implementing are %q, want %q", from, want)
	}
}

// TestNoFixAfterTheArchiveStepGoesToImplementing: under the archive step
// after the conformance audit, no transition of a state that the plan can
// reach from the archive step without passing implementing goes to
// implementing, because a fix there would go to checking with a tree that is
// not the archive step's (decision 0380).
func TestNoFixAfterTheArchiveStepGoesToImplementing(t *testing.T) {
	t.Parallel()
	w := load(t)
	archive := configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE
	seen := map[string]bool{}
	for _, tr := range reachable(w, archive, "archiving", "implementing") {
		seen[tr.Target] = true
		if tr.Target == "implementing" {
			t.Errorf("%s goes to implementing on %s by %s under the archive step after the conformance audit, want archived-implementing", tr.State, tr.Trigger, tr.Action)
		}
	}
	for _, s := range []string{"archived-checking", "awaiting-approval", "ready-to-merge", "merged"} {
		if !seen[s] {
			t.Errorf("%s is not reachable from archiving under the archive step after the conformance audit", s)
		}
	}
}

// reachable returns the transitions that hold under archive of each state
// that the plan can reach from the state from, without passing the state
// stop.
func reachable(w *workflow.Workflow, archive configv1alpha1.Project_ArchiveStep, from, stop string) []workflow.Transition {
	var got []workflow.Transition
	seen := map[string]bool{from: true}
	queue := []string{from}
	for len(queue) > 0 {
		state := queue[0]
		queue = queue[1:]
		for _, tr := range w.Transitions() {
			// A request's states go back to the state that asked, which the
			// plan has reached already (requirement EXC-007).
			if tr.State != state || !tr.Holds(archive) || tr.Requester {
				continue
			}
			got = append(got, tr)
			if !seen[tr.Target] && tr.Target != stop {
				seen[tr.Target] = true
				queue = append(queue, tr.Target)
			}
		}
	}
	return got
}

// onResult returns the action and the target of each transition of s on a
// result, in order, as action>target.
func onResult(s *workflowv1alpha1.State) []string {
	got := []string{}
	for _, tr := range s.GetTransitions() {
		if tr.GetTrigger().GetResult() != nil {
			got = append(got, tr.GetAction()+">"+tr.GetTarget())
		}
	}
	return got
}

// checkNoTransitions fails the test when the state of w has a transition on
// the trigger.
func checkNoTransitions(t *testing.T, w *workflow.Workflow, state string, trigger workflow.Trigger) {
	t.Helper()
	ts, err := w.NewMachine(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING, (&storage{state: state}).load, (&storage{}).store).Transitions(context.Background(), trigger)
	if err != nil || len(ts) != 0 {
		t.Errorf("%s has the transitions %v, %v on %q, want none", state, ts, err, trigger)
	}
}

// stateOf returns the state of w named name, and fails the test when it has
// none.
func stateOf(t *testing.T, w *workflow.Workflow, name string) *workflowv1alpha1.State {
	t.Helper()
	for _, s := range w.Definition().GetStates() {
		if s.GetName() == name {
			return s
		}
	}
	t.Fatalf("the workflow has no state %q", name)
	return nil
}

func TestACancelGoesToCancelledFromEveryActiveState(t *testing.T) {
	t.Parallel()
	w := load(t)
	n := 0
	for _, s := range w.Definition().GetStates() {
		if s.GetParent() != "active" {
			continue
		}
		n++
		if got := walk(t, w, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING, s.GetName(), []step{{cancel, nil}}); !slices.Equal(got, []string{s.GetName(), "cancelled"}) {
			t.Errorf("a cancel in %q visited %q, want it to go to cancelled", s.GetName(), got)
		}
	}
	if n < 14 {
		t.Errorf("only %d states are inside active", n)
	}
	for _, final := range []string{"merged", "cancelled"} {
		ts, err := w.NewMachine(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING, (&storage{state: final}).load, (&storage{}).store).Transitions(context.Background(), cancel)
		if err != nil || len(ts) != 0 {
			t.Errorf("a cancel in %q: %v, %v, want no transition", final, ts, err)
		}
	}
}

// TestAFailedInvocationRunsAgainThenEscalates: every state that starts an
// invocation goes back to itself on failed, guarded by retry, and to its
// escalated state when retry is denied (decision 0235). An arbitration state
// escalates to the escalated state of the state it arbitrates (ARB-002).
func TestAFailedInvocationRunsAgainThenEscalates(t *testing.T) {
	t.Parallel()
	w := load(t)
	n := 0
	for _, s := range w.Definition().GetStates() {
		if s.GetInvoke() == nil {
			continue
		}
		n++
		name := s.GetName()
		ts, err := w.NewMachine(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING, (&storage{state: name}).load, (&storage{}).store).Transitions(context.Background(), workflow.Failed)
		if err != nil {
			t.Fatal(err)
		}
		got := []string{}
		for _, tr := range ts {
			got = append(got, tr.Action+">"+tr.Target)
		}
		if want := []string{"retry>" + name, "escalate>" + arbitratedBy(name) + "-escalated"}; !slices.Equal(got, want) {
			t.Errorf("the transitions of %q on failed are %q, want %q", name, got, want)
		}
	}
	if n != 39 {
		t.Errorf("%d states start an invocation, want 39", n)
	}
}

// arbitrations are the three judged states, each with the escalated state of
// its arbitration, its gate's action and next state, and where a ruling
// against the work goes.
var arbitrations = []struct {
	state, gate, rework string
	passed              []string
}{
	{"plan-review", "planReview", "planning", []string{"planReview>implementing"}},
	{"comparing", "ambiguity", "planning", []string{"ambiguity>planning"}},
	{"conformance-audit", "conformance", "implementing", []string{"conformance>awaiting-approval", "conformance>archiving"}},
}

// arbitratedBy returns the state that the arbitration state name arbitrates, or
// name itself for any other state.
func arbitratedBy(name string) string {
	for _, suffix := range []string{"-advocating", "-challenging", "-ruling"} {
		if s, ok := strings.CutSuffix(name, suffix); ok {
			return s
		}
	}
	return name
}

// declared returns, as action>target, the transitions of the state on the
// trigger, in file order, under every archive step.
func declared(w *workflow.Workflow, state string, trigger workflow.Trigger) []string {
	got := []string{}
	for _, tr := range w.Transitions() {
		if tr.State == state && tr.Trigger == trigger {
			got = append(got, tr.Action+">"+tr.Target)
		}
	}
	return got
}

// Verifies: ARB-001, ARB-002
func TestJudgedDisputesGoToArbitration(t *testing.T) {
	t.Parallel()
	w := load(t)
	for _, a := range arbitrations {
		advocating, challenging, ruling := a.state+"-advocating", a.state+"-challenging", a.state+"-ruling"
		escalated := a.state + "-escalated"
		checkDisputedState(t, w, a.state)
		checkArbitrationRun(t, w, advocating, "advocate", workflowv1alpha1.Invoke_ROLE_AGENT, "form31.workflow.v1alpha1.ArbitrationCase", "argue-case")
		checkArbitrationRun(t, w, challenging, "challenger", workflowv1alpha1.Invoke_ROLE_AGENT, "form31.workflow.v1alpha1.ArbitrationChallenge", "challenge-case")
		checkArbitrationRun(t, w, ruling, "arbitrator", workflowv1alpha1.Invoke_ROLE_GATE, "form31.workflow.v1alpha1.ArbitrationRuling", "rule-on-case")
		checkArbitrationMoves(t, w, advocating, escalated, []string{"advance>" + challenging, "escalate>" + escalated})
		checkArbitrationMoves(t, w, challenging, escalated, []string{"advance>" + ruling, "escalate>" + escalated})
		checkArbitrationMoves(t, w, ruling, escalated, append(slices.Clone(a.passed), "rework>"+a.rework, "escalate>"+escalated))
	}
	for _, tr := range w.Transitions() {
		if slices.Contains([]string{"spec", "scope", "budgets", "archived-scope", "archived-budgets"}, tr.State) && tr.Action == "arbitrate" {
			t.Errorf("%s has an arbitrate transition to %s, and a measured gate is not argued", tr.State, tr.Target)
		}
	}
	after := configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING
	walks := []struct {
		name  string
		from  string
		steps []step
		want  []string
	}{
		{"a disagreeing review ruled for", "plan-review", []step{
			{result, []string{"plan-review:arbitrate"}},
			{result, []string{"plan-review-advocating:advance"}},
			{result, []string{"plan-review-challenging:advance"}},
			{result, []string{"plan-review-ruling:planReview"}},
		}, []string{"plan-review", "plan-review-advocating", "plan-review-challenging", "plan-review-ruling", "implementing"}},
		{"a ruling against", "plan-review-ruling", []step{{result, []string{"plan-review-ruling:rework"}}}, []string{"plan-review-ruling", "planning"}},
		{"a ruling that escalates", "conformance-audit-ruling", []step{{result, nil}}, []string{"conformance-audit-ruling", "conformance-audit-escalated"}},
		{"no verdict", "comparing", []step{{workflow.InDoubt, []string{"comparing:arbitrate"}}}, []string{"comparing", "comparing-advocating"}},
	}
	for _, tt := range walks {
		if got := walk(t, w, after, tt.from, tt.steps); !slices.Equal(got, tt.want) {
			t.Errorf("%s: the plan visits %q, want %q", tt.name, got, tt.want)
		}
	}
}

// checkDisputedState fails the test unless the judged state tries arbitrate
// before escalate, on result and on in-doubt.
func checkDisputedState(t *testing.T, w *workflow.Workflow, state string) {
	t.Helper()
	argue := []string{"arbitrate>" + state + "-advocating", "escalate>" + state + "-escalated"}
	got := declared(w, state, result)
	if len(got) < 2 || !slices.Equal(got[len(got)-2:], argue) {
		t.Errorf("the transitions of %s on result are %q, want them to end with %q", state, got, argue)
	}
	want := append([]string{"retry>" + state}, argue...)
	if got := declared(w, state, workflow.InDoubt); !slices.Equal(got, want) {
		t.Errorf("the transitions of %s on in-doubt are %q, want %q", state, got, want)
	}
}

// checkArbitrationMoves fails the test unless the arbitration state moves on
// result as onResult says, runs again on failed and on in-doubt and otherwise
// escalates to escalated, as it does on cap reached.
func checkArbitrationMoves(t *testing.T, w *workflow.Workflow, state, escalated string, onResult []string) {
	t.Helper()
	again := []string{"retry>" + state, "escalate>" + escalated}
	for trigger, want := range map[workflow.Trigger][]string{
		result: onResult, failed: again, workflow.InDoubt: again, capReached: {"escalate>" + escalated},
	} {
		if got := declared(w, state, trigger); !slices.Equal(got, want) {
			t.Errorf("the transitions of %s on %s are %q, want %q", state, trigger, got, want)
		}
	}
}

// checkArbitrationRun fails the test unless the state starts an agent run of
// the model role in the role, with the output message and the task, in no gate.
func checkArbitrationRun(t *testing.T, w *workflow.Workflow, state, modelRole string, role workflowv1alpha1.Invoke_Role, output, task string) {
	t.Helper()
	s := stateOf(t, w, state)
	inv := s.GetInvoke()
	if s.GetGate() != "" || inv.GetKind() != workflowv1alpha1.Invoke_KIND_HARNESS || inv.GetRole() != role ||
		inv.GetModelRole() != modelRole || inv.GetOutputMessage() != output || inv.GetTask() != task {
		t.Errorf("the state %s is %v, want an agent run of %s in %v with %s and the task %s", state, s, modelRole, role, output, task)
	}
}

// TestTheSecondOpinionIsComparedBeforeTheGate: the second opinion has no gate
// and goes on to comparing, whose compare run decides the ambiguity gate and
// whose disputes go to arbitration (decision 0432).
//
// Verifies: BSO-003, ARB-001
func TestTheSecondOpinionIsComparedBeforeTheGate(t *testing.T) {
	t.Parallel()
	w := load(t)
	so := stateOf(t, w, "second-opinion")
	if so.GetGate() != "" {
		t.Errorf("second-opinion has the gate %q, want none", so.GetGate())
	}
	inv := so.GetInvoke()
	if inv.GetRole() != workflowv1alpha1.Invoke_ROLE_AGENT || inv.GetKind() != workflowv1alpha1.Invoke_KIND_HARNESS ||
		inv.GetModelRole() != "second-opinion" || inv.GetTask() != "answer-questions" ||
		inv.GetOutputMessage() != "form31.workflow.v1alpha1.SecondOpinion" || !inv.GetNarratives() {
		t.Errorf("the second opinion invokes %v, want an agent run of second-opinion with answer-questions, SecondOpinion and the narratives", inv)
	}
	checkMoves(t, w, "second-opinion", map[workflow.Trigger][]string{
		result:              {"advance>comparing", "escalate>second-opinion-escalated"},
		workflow.InDoubt:    {"retry>second-opinion", "escalate>second-opinion-escalated"},
		workflow.Failed:     {"retry>second-opinion", "escalate>second-opinion-escalated"},
		workflow.CapReached: {"escalate>second-opinion-escalated"},
	})
	checkMoves(t, w, "second-opinion-escalated", map[workflow.Trigger][]string{
		resolved: {"resume>planning", "escalate>second-opinion-escalated"},
	})
	checkNoTransitions(t, w, "second-opinion-escalated", override)
	checkNoTransitions(t, w, "second-opinion-escalated", approval)

	cmp := stateOf(t, w, "comparing")
	inv = cmp.GetInvoke()
	if cmp.GetGate() != "ambiguity" || inv.GetRole() != workflowv1alpha1.Invoke_ROLE_GATE || inv.GetKind() != workflowv1alpha1.Invoke_KIND_HARNESS ||
		inv.GetModelRole() != "comparer" || inv.GetTask() != "compare-answers" ||
		inv.GetOutputMessage() != "form31.workflow.v1alpha1.AnswerComparison" || inv.GetNarratives() {
		t.Errorf("comparing is %v, want the gate ambiguity and a gate run of comparer with compare-answers, AnswerComparison and no narratives", cmp)
	}
	checkMoves(t, w, "comparing", map[workflow.Trigger][]string{
		result:              {"ambiguity>planning", "arbitrate>comparing-advocating", "escalate>comparing-escalated"},
		workflow.InDoubt:    {"retry>comparing", "arbitrate>comparing-advocating", "escalate>comparing-escalated"},
		workflow.Asked:      {"arbitrate>request-advocating", "requestGrant>comparing-asking", "escalate>comparing-escalated"},
		workflow.CapReached: {"escalate>comparing-escalated"},
		workflow.Failed:     {"retry>comparing", "escalate>comparing-escalated"},
	})
	checkMoves(t, w, "comparing-escalated", map[workflow.Trigger][]string{
		override: {"ambiguity>planning", "escalate>comparing-escalated"},
		approval: {"ambiguity>planning", "escalate>comparing-escalated"},
		resolved: {"resume>planning", "escalate>comparing-escalated"},
	})
	checkComparingWalks(t, w)
}

// checkMoves fails the test unless the transitions of the state on each trigger
// are, in order, as action>target as moves says.
func checkMoves(t *testing.T, w *workflow.Workflow, state string, moves map[workflow.Trigger][]string) {
	t.Helper()
	for trigger, want := range moves {
		if got := declared(w, state, trigger); !slices.Equal(got, want) {
			t.Errorf("the transitions of %s on %s are %q, want %q", state, trigger, got, want)
		}
	}
}

// checkComparingWalks walks a plan through the second opinion and the compare
// run (blind-second-opinion BSO-003).
func checkComparingWalks(t *testing.T, w *workflow.Workflow) {
	t.Helper()
	after := configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING
	for _, tt := range []struct {
		name  string
		from  string
		steps []step
		want  []string
	}{
		{"a compared second opinion", "planning", []step{
			{result, []string{"planning:ask"}},
			{result, []string{"second-opinion:advance"}},
			{result, []string{"comparing:ambiguity"}},
		}, []string{"planning", "second-opinion", "comparing", "planning"}},
		{"answers that differ, argued out", "planning", []step{
			{result, []string{"planning:ask"}},
			{result, []string{"second-opinion:advance"}},
			{result, []string{"comparing:arbitrate"}},
			{result, []string{"comparing-advocating:advance"}},
			{result, []string{"comparing-challenging:advance"}},
			{result, []string{"comparing-ruling:ambiguity"}},
		}, []string{"planning", "second-opinion", "comparing", "comparing-advocating", "comparing-challenging", "comparing-ruling", "planning"}},
		{"a second opinion in doubt with no attempts left", "second-opinion", []step{
			{workflow.InDoubt, nil},
		}, []string{"second-opinion", "second-opinion-escalated"}},
	} {
		if got := walk(t, w, after, tt.from, tt.steps); !slices.Equal(got, tt.want) {
			t.Errorf("%s: the plan visits %q, want %q", tt.name, got, tt.want)
		}
	}
}

// pushes are the two push states of the first workflow, each with the state
// whose dco gate leads to it, the outside checks it goes on to, and the archive
// step under which the walk of it is made.
var pushes = []struct {
	push, dco, next string
	archive         configv1alpha1.Project_ArchiveStep
}{
	{"pushing", "dco", "outside-checks", configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING},
	{"archived-pushing", "archived-dco", "archived-outside-checks", configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE},
}

// TestThePushStatesStartThePush: pushing and archived pushing each start the
// forge adapter's push, whose output is PullRequest, with the task push.
//
// Verifies: PUL-001
func TestThePushStatesStartThePush(t *testing.T) {
	t.Parallel()
	w := load(t)
	for _, p := range pushes {
		s := stateOf(t, w, p.push)
		inv := s.GetInvoke()
		if s.GetGate() != "" || inv.GetKind() != workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION || inv.GetRole() != workflowv1alpha1.Invoke_ROLE_AGENT ||
			inv.GetForgeAction() != harnessv1alpha1.ForgeAction_KIND_PUSH || inv.GetTask() != "push" ||
			inv.GetOutputMessage() != "form31.forge.v1alpha1.PullRequest" {
			t.Errorf("%s is %v, want an external action with forge_action KIND_PUSH, the task push and the output PullRequest", p.push, s)
		}
		if text, ok := w.Task("push"); !ok || strings.TrimSpace(text) == "" {
			t.Error("the task push has no text")
		}
	}
}

// TestThePushIsBetweenTheDcoAndTheOutsideChecks: the dco gate leads to the
// push, by its result, an override or an approval, and the push goes on to the
// outside checks; a push that fails or is in doubt runs again, then escalates,
// and a person's answer pushes again.
//
// Verifies: PUL-001, PUL-005
func TestThePushIsBetweenTheDcoAndTheOutsideChecks(t *testing.T) {
	t.Parallel()
	w := load(t)
	for _, p := range pushes {
		escalated := p.push + "-escalated"
		if got, want := declared(w, p.dco, result), []string{"dco>" + p.push, "escalate>" + p.dco + "-escalated"}; !slices.Equal(got, want) {
			t.Errorf("the transitions of %s on result are %q, want %q", p.dco, got, want)
		}
		for _, trigger := range []workflow.Trigger{override, approval} {
			want := []string{"dco>" + p.push, "escalate>" + p.dco + "-escalated"}
			if got := declared(w, p.dco+"-escalated", trigger); !slices.Equal(got, want) {
				t.Errorf("the transitions of %s-escalated on %s are %q, want %q", p.dco, trigger, got, want)
			}
		}
		again := []string{"retry>" + p.push, "escalate>" + escalated}
		checkMoves(t, w, p.push, map[workflow.Trigger][]string{
			result:              {"advance>" + p.next, "escalate>" + escalated},
			workflow.InDoubt:    again,
			workflow.Failed:     again,
			workflow.CapReached: {"escalate>" + escalated},
		})
		checkMoves(t, w, escalated, map[workflow.Trigger][]string{
			resolved: {"resume>" + p.push, "escalate>" + escalated},
		})
		if s := stateOf(t, w, escalated); s.GetWait() == nil || s.GetParent() != "active" {
			t.Errorf("%s does not wait inside active", escalated)
		}
		steps := []step{{failed, nil}, {resolved, []string{escalated + ":resume"}}}
		if got, want := walk(t, w, p.archive, p.push, steps), []string{p.push, escalated, p.push}; !slices.Equal(got, want) {
			t.Errorf("a push that fails visits %q, want %q", got, want)
		}
	}
}

// reads are the two outside checks states, each with the state that its gate
// goes to.
var reads = []struct{ state, passed string }{
	{"outside-checks", "report-coverage"},
	{"archived-outside-checks", "awaiting-approval"},
}

// TestTheOutsideChecksStatesReadTheForgesResults: outside checks and archived
// outside checks each start the forge adapter's read of the check results, with
// the task read-checks, and decide the outsideChecks gate on its result; a
// denial reads again while the checks are pending and escalates otherwise, and
// a read that fails or is in doubt runs again, then escalates.
//
// Verifies: CIR-001, CIR-004
func TestTheOutsideChecksStatesReadTheForgesResults(t *testing.T) {
	t.Parallel()
	w := load(t)
	for _, r := range reads {
		s := stateOf(t, w, r.state)
		inv := s.GetInvoke()
		if s.GetGate() != "outsideChecks" || inv.GetKind() != workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION || inv.GetRole() != workflowv1alpha1.Invoke_ROLE_AGENT ||
			inv.GetForgeAction() != harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS || inv.GetTask() != "read-checks" ||
			inv.GetOutputMessage() != "form31.forge.v1alpha1.CheckResults" {
			t.Errorf("%s is %v, want an external action with the gate outsideChecks, forge_action KIND_CHECK_RESULTS, the task read-checks and the output CheckResults", r.state, s)
		}
		escalated := r.state + "-escalated"
		again := []string{"retry>" + r.state, "escalate>" + escalated}
		checkMoves(t, w, r.state, map[workflow.Trigger][]string{
			result:              {"outsideChecks>" + r.passed, "advance>" + r.state, "escalate>" + escalated},
			workflow.InDoubt:    again,
			workflow.Failed:     again,
			workflow.CapReached: {"escalate>" + escalated},
		})
		var pending []string
		for _, tr := range s.GetTransitions() {
			if tr.GetChecksPending() {
				pending = append(pending, tr.GetAction()+">"+tr.GetTarget())
			}
		}
		if want := []string{"advance>" + r.state}; !slices.Equal(pending, want) {
			t.Errorf("the transitions of %s for pending checks are %q, want %q", r.state, pending, want)
		}
	}
	if text, ok := w.Task("read-checks"); !ok || strings.TrimSpace(text) == "" {
		t.Error("the task read-checks has no text")
	}
}

// TestTheImplementTaskAsksForTheFollowUps:the task of an implementing run
// tells the agent to list the work outside the change's scope in followUps and
// not to defer work that the change needs (decision 0092).
//
// Verifies: PUL-004
func TestTheImplementTaskAsksForTheFollowUps(t *testing.T) {
	t.Parallel()
	task, _ := load(t).Task("implement")
	for _, want := range []string{"followUps", "outside the change's scope", "reason", "never deferred"} {
		if !strings.Contains(task, want) {
			t.Errorf("the implement task does not mention %q:\n%s", want, task)
		}
	}
}

// checkTaskSays fails the test unless the first workflow's task id holds each
// of wants.
func checkTaskSays(t *testing.T, id string, wants ...string) {
	t.Helper()
	task, _ := load(t).Task(id)
	for _, want := range wants {
		if !strings.Contains(task, want) {
			t.Errorf("the %s task does not say %q:\n%s", id, want, task)
		}
	}
}

// TestThePlanAndPlanReviewTasksAskForAndJudgeTheTitle: the planning agent
// reports the plan's title and plan review judges it.
//
// Verifies: MSG-001
func TestThePlanAndPlanReviewTasksAskForAndJudgeTheTitle(t *testing.T) {
	t.Parallel()
	checkTaskSays(t, "plan", "the title: one line that says what the change does", "Do not start it like a trailer")
	checkTaskSays(t, "review-plan", "Judge the plan's title", "Fail a plan whose title does not say in one line what the change does")
}

// Verifies: MSG-003
func TestTheImplementTaskSaysThatTheSummaryIsTheBody(t *testing.T) {
	t.Parallel()
	checkTaskSays(t, "implement", "The summary is the body of the pull request and of the merge commit",
		"in the third person", "Do not say that the living specs under")
}

// TestOnlyMergedHasMerged: a plan that depends on another starts only when
// that plan is in a final state that has merged (decision 0197), which in
// the first workflow is merged and not cancelled.
func TestOnlyMergedHasMerged(t *testing.T) {
	t.Parallel()
	merged := map[string]bool{}
	for _, s := range load(t).Definition().GetStates() {
		if f := s.GetFinal(); f != nil {
			merged[s.GetName()] = f.GetMerged()
		}
	}
	if want := map[string]bool{"merged": true, "cancelled": false}; !maps.Equal(merged, want) {
		t.Errorf("the final states and their merged flags are %v, want %v", merged, want)
	}
}

// TestReadyToMergeReadsTheHeadStateAndDecidesTheMergeOnIt: ready to merge
// starts the forge adapter's read of the head state, with the task read-head,
// and decides the merge gate on its result; a read that fails or is in doubt
// runs again, then escalates.
//
// Verifies: AMG-001
func TestReadyToMergeReadsTheHeadStateAndDecidesTheMergeOnIt(t *testing.T) {
	t.Parallel()
	w := load(t)
	s := stateOf(t, w, "ready-to-merge")
	inv := s.GetInvoke()
	if s.GetGate() != "merge" || inv.GetKind() != workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION || inv.GetRole() != workflowv1alpha1.Invoke_ROLE_AGENT ||
		inv.GetForgeAction() != harnessv1alpha1.ForgeAction_KIND_HEAD_STATE || inv.GetTask() != "read-head" ||
		inv.GetOutputMessage() != "form31.facts.v1alpha1.HeadState" {
		t.Errorf("ready-to-merge is %v, want an external action with the gate merge, forge_action KIND_HEAD_STATE, the task read-head and the output HeadState", s)
	}
	const escalated = "ready-to-merge-escalated"
	again := []string{"retry>ready-to-merge", "escalate>" + escalated}
	checkMoves(t, w, "ready-to-merge", map[workflow.Trigger][]string{
		workflow.InDoubt:    again,
		workflow.Failed:     again,
		workflow.CapReached: {"escalate>" + escalated},
	})
	checkNoTransitions(t, w, "ready-to-merge", workflow.Entered)
	for archive, back := range map[configv1alpha1.Project_ArchiveStep]string{
		configv1alpha1.Project_ARCHIVE_STEP_OFF:                "implementing",
		configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING: "implementing",
		configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE:  "archived-implementing",
	} {
		ts, err := w.NewMachine(archive, (&storage{state: "ready-to-merge"}).load, (&storage{}).store).Transitions(context.Background(), result)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, tr := range ts {
			got = append(got, tr.Action+">"+tr.Target)
		}
		if want := []string{"merge>merging", "advance>updating", "retry>" + back, "escalate>" + escalated}; !slices.Equal(got, want) {
			t.Errorf("under %v the transitions of ready-to-merge on a result are %q, want %q", archive, got, want)
		}
		for _, tr := range w.Transitions() {
			if tr.State == "ready-to-merge" && tr.Behind != (tr.Target == "updating") {
				t.Errorf("the transition of ready-to-merge to %s has behind %v", tr.Target, tr.Behind)
			}
		}
	}
}

// TestUpdatingStartsTheUpdate: updating starts the forge adapter's update in the
// agent role, with the task update and the output Update; on a result with no
// conflict it goes to archiving, or to checking under the archive step off; on
// one with conflicts to implementing, or archived implementing; a failed or
// in-doubt update runs again, then escalates, and the answer resumes it.
//
// Verifies: UPD-001, UPD-002, UPD-005, UPD-006
func TestUpdatingStartsTheUpdate(t *testing.T) {
	t.Parallel()
	w := load(t)
	inv := stateOf(t, w, "updating").GetInvoke()
	if inv.GetKind() != workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION || inv.GetRole() != workflowv1alpha1.Invoke_ROLE_AGENT ||
		inv.GetForgeAction() != harnessv1alpha1.ForgeAction_KIND_UPDATE || inv.GetTask() != "update" ||
		inv.GetOutputMessage() != "form31.forge.v1alpha1.Update" {
		t.Errorf("updating invokes %v, want an external action in the agent role with forge_action KIND_UPDATE, the task update and the output Update", inv)
	}
	again := []string{"retry>updating", "escalate>updating-escalated"}
	checkMoves(t, w, "updating", map[workflow.Trigger][]string{
		workflow.InDoubt:    again,
		workflow.Failed:     again,
		workflow.CapReached: {"escalate>updating-escalated"},
	})
	checkMoves(t, w, "updating-escalated", map[workflow.Trigger][]string{
		workflow.Event(events.TypeEscalationResolved): {"resume>updating", "escalate>updating-escalated"},
	})
	for archive, want := range map[configv1alpha1.Project_ArchiveStep][]string{
		configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING: {"advance>implementing", "advance>archiving", "escalate>updating-escalated"},
		configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE:  {"advance>archived-implementing", "advance>archiving", "escalate>updating-escalated"},
		configv1alpha1.Project_ARCHIVE_STEP_OFF:                {"advance>implementing", "advance>checking", "escalate>updating-escalated"},
	} {
		ts, err := w.NewMachine(archive, (&storage{state: "updating"}).load, (&storage{}).store).Transitions(context.Background(), result)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, tr := range ts {
			got = append(got, tr.Action+">"+tr.Target)
			if tr.Conflict != strings.HasSuffix(tr.Target, "implementing") {
				t.Errorf("under %v the transition of updating to %s has conflict %v", archive, tr.Target, tr.Conflict)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("under %v the transitions of updating on a result are %q, want %q", archive, got, want)
		}
	}
}

// TestAnApprovedPlanThatFellBehindIsUpdatedAndApprovedAgain: from ready to merge
// through updating, the checks, the push and the outside checks, back to
// awaiting approval, for each archive step, and a conflict goes back to
// implementing.
//
// Verifies: UPD-005, UPD-006
func TestAnApprovedPlanThatFellBehindIsUpdatedAndApprovedAgain(t *testing.T) {
	t.Parallel()
	w := load(t)
	checks := func() []step {
		return []step{
			{result, []string{"checking:checks", "scope:scope"}},
			{result, []string{"budgets:budgets"}},
			{result, []string{"dco:dco"}},
			{result, []string{"pushing:advance"}},
			{result, []string{"outside-checks:outsideChecks"}},
		}
	}
	begin := []step{{result, []string{"ready-to-merge:advance", behind}}, {result, []string{"updating:advance"}}}
	for name, tt := range map[string]struct {
		archive configv1alpha1.Project_ArchiveStep
		steps   []step
		want    []string
	}{
		"after implementing": {
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING,
			steps: append(append(append([]step{}, begin...), []step{{result, []string{"archiving:advance"}}}...),
				append(checks(), step{result, []string{"report-coverage:advance"}}, step{result, []string{"conformance-audit:conformance"}})...),
			want: []string{
				"ready-to-merge", "updating", "archiving", "checking", "scope", "budgets", "dco", "pushing", "outside-checks",
				"report-coverage", "conformance-audit", "awaiting-approval",
			},
		},
		"after the conformance audit": {
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			steps: append(append([]step{}, begin...), []step{
				{result, []string{"archiving:advance"}},
				{result, []string{"archived-checking:checks", "archived-scope:scope"}},
				{result, []string{"archived-budgets:budgets"}},
				{result, []string{"archived-dco:dco"}},
				{result, []string{"archived-pushing:advance"}},
				{result, []string{"archived-outside-checks:outsideChecks"}},
			}...),
			want: []string{
				"ready-to-merge", "updating", "archiving", "archived-checking", "archived-scope", "archived-budgets", "archived-dco",
				"archived-pushing", "archived-outside-checks", "awaiting-approval",
			},
		},
		"with the archive step off": {
			archive: configv1alpha1.Project_ARCHIVE_STEP_OFF,
			steps: append(append([]step{}, begin...),
				append(checks(), step{result, []string{"report-coverage:advance"}}, step{result, []string{"conformance-audit:conformance"}})...),
			want: []string{
				"ready-to-merge", "updating", "checking", "scope", "budgets", "dco", "pushing", "outside-checks",
				"report-coverage", "conformance-audit", "awaiting-approval",
			},
		},
		"a conflict after implementing": {
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING,
			steps: []step{
				{result, []string{"ready-to-merge:advance", behind}},
				{result, []string{"updating:advance", conflicting}},
			},
			want: []string{"ready-to-merge", "updating", "implementing"},
		},
		"a conflict with the archive step off": {
			archive: configv1alpha1.Project_ARCHIVE_STEP_OFF,
			steps: []step{
				{result, []string{"ready-to-merge:advance", behind}},
				{result, []string{"updating:advance", conflicting}},
			},
			want: []string{"ready-to-merge", "updating", "implementing"},
		},
		"a conflict after the conformance audit": {
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
			steps: []step{
				{result, []string{"ready-to-merge:advance", behind}},
				{result, []string{"updating:advance", conflicting}},
			},
			want: []string{"ready-to-merge", "updating", "archived-implementing"},
		},
		"a conflict with the advance denied escalates": {
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING,
			steps: []step{
				{result, []string{"ready-to-merge:advance", behind}},
				{result, []string{conflicting}},
				{resolved, []string{"updating-escalated:resume"}},
			},
			want: []string{"ready-to-merge", "updating", "updating-escalated", "updating"},
		},
		"a head that is not behind is retried as before": {
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING,
			steps:   []step{{result, []string{"ready-to-merge:advance", "ready-to-merge:retry"}}},
			want:    []string{"ready-to-merge", "implementing"},
		},
		"an update that fails runs again, then escalates": {
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING,
			steps: []step{
				{result, []string{"ready-to-merge:advance", behind}},
				{failed, []string{"updating:retry"}},
				{failed, nil},
			},
			want: []string{"ready-to-merge", "updating", "updating", "updating-escalated"},
		},
		"an update that reaches a cap escalates": {
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING,
			steps: []step{
				{result, []string{"ready-to-merge:advance", behind}},
				{capReached, nil},
			},
			want: []string{"ready-to-merge", "updating", "updating-escalated"},
		},
		"an update in doubt runs again": {
			archive: configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING,
			steps: []step{
				{result, []string{"ready-to-merge:advance", behind}},
				{workflow.InDoubt, []string{"updating:retry"}},
			},
			want: []string{"ready-to-merge", "updating", "updating"},
		},
	} {
		if got := walk(t, w, tt.archive, "ready-to-merge", tt.steps); !slices.Equal(got, tt.want) {
			t.Errorf("%s: the plan visits %q, want %q", name, got, tt.want)
		}
	}
}

// TestMergingStartsTheMerge: the merging state starts the forge adapter's
// merge, whose output is MergePerformed.
//
// Verifies: FRG-003
func TestMergingStartsTheMerge(t *testing.T) {
	t.Parallel()
	for _, s := range load(t).Definition().GetStates() {
		if s.GetName() != "merging" {
			continue
		}
		inv := s.GetInvoke()
		if inv.GetKind() != workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION || inv.GetForgeAction() != harnessv1alpha1.ForgeAction_KIND_MERGE ||
			inv.GetOutputMessage() != "form31.events.v1alpha1.MergePerformed" {
			t.Errorf("merging invokes %v, want an external action with forge_action KIND_MERGE and the output MergePerformed", inv)
		}
		return
	}
	t.Error("the first workflow has no state merging")
}

// TestTheReviewStates: awaiting approval reads the reviews, and keeps its
// transitions on approval.recorded; the states after the merge read the
// comments, have the planner propose a follow-up for each, and post them.
//
// Verifies: RVW-001, RVW-007, RVW-009, RVW-010, RVW-012, RVW-014
func TestTheReviewStates(t *testing.T) {
	t.Parallel()
	w := load(t)
	awaiting := stateOf(t, w, "awaiting-approval")
	if !awaiting.GetWait().GetReadReviews() || awaiting.GetGate() != "mergeApproval" {
		t.Errorf("awaiting-approval is %v, want a wait with read_reviews and the gate mergeApproval", awaiting)
	}
	for archive, back := range map[configv1alpha1.Project_ArchiveStep]string{
		configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING: "implementing",
		configv1alpha1.Project_ARCHIVE_STEP_OFF:                "implementing",
		configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE:  "archived-implementing",
	} {
		got := walk(t, w, archive, "awaiting-approval", []step{{approval, []string{"awaiting-approval:resume"}}})
		if want := []string{"awaiting-approval", back}; !slices.Equal(got, want) {
			t.Errorf("under %v a rejection visits %q, want %q", archive, got, want)
		}
	}
	merging := stateOf(t, w, "merging")
	if got, want := onResult(merging), []string{"advance>reading-comments", "escalate>merging-escalated"}; !slices.Equal(got, want) {
		t.Errorf("the transitions of merging on result are %q, want %q", got, want)
	}
	for name, want := range map[string]struct {
		kind    workflowv1alpha1.Invoke_Kind
		action  harnessv1alpha1.ForgeAction_Kind
		task    string
		output  string
		results []string
	}{
		"reading-comments": {
			workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION, harnessv1alpha1.ForgeAction_KIND_REVIEWS,
			"read-comments", "form31.forge.v1alpha1.Reviews",
			[]string{"advance>proposing-follow-ups", "advance>merged", "escalate>reading-comments-escalated"},
		},
		"proposing-follow-ups": {
			workflowv1alpha1.Invoke_KIND_HARNESS, harnessv1alpha1.ForgeAction_KIND_UNSPECIFIED,
			"propose-follow-ups", "form31.workflow.v1alpha1.FollowUpProposals",
			[]string{"advance>posting-follow-ups", "escalate>proposing-follow-ups-escalated"},
		},
		"posting-follow-ups": {
			workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION, harnessv1alpha1.ForgeAction_KIND_COMMENT,
			"post-follow-ups", "form31.forge.v1alpha1.CommentPosted",
			[]string{"advance>merged", "escalate>posting-follow-ups-escalated"},
		},
	} {
		state := stateOf(t, w, name)
		inv := state.GetInvoke()
		if inv.GetRole() != workflowv1alpha1.Invoke_ROLE_AGENT || inv.GetKind() != want.kind || inv.GetForgeAction() != want.action ||
			inv.GetTask() != want.task || inv.GetOutputMessage() != want.output {
			t.Errorf("%s invokes %v", name, inv)
		}
		if got := onResult(state); !slices.Equal(got, want.results) {
			t.Errorf("the transitions of %s on result are %q, want %q", name, got, want.results)
		}
	}
	proposing := stateOf(t, w, "proposing-follow-ups").GetInvoke()
	if proposing.GetModelRole() != "planner" || !proposing.GetReviewComments() {
		t.Errorf("proposing-follow-ups invokes %v, want the model role planner and review_comments", proposing)
	}
	if first := stateOf(t, w, "reading-comments").GetTransitions()[0]; !first.GetTriage() {
		t.Error("the first transition of reading-comments is not marked triage")
	}
}

// graphHeader is the SPDX header of testdata/workflow.dot (decision 0068).
const graphHeader = "// SPDX-License-Identifier: Apache-2.0\n// SPDX-FileCopyrightText: The Form 31 Authors\n\n" +
	"// The state machine of the first workflow, written by the test\n" +
	"// TestTheGraphIsCurrent with -update, so that a change to the workflow\n" +
	"// shows up as a diff of this graph.\n"

func TestTheGraphIsCurrent(t *testing.T) {
	t.Parallel()
	got := graphHeader + load(t).Graph()
	const name = "testdata/workflow.dot"
	if *update {
		if err := os.WriteFile(name, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("%v; run go test ./internal/kernel/firstworkflow -run TestTheGraphIsCurrent -update", err)
	}
	if got != string(want) {
		t.Errorf("%s is not the graph of the workflow; run go test ./internal/kernel/firstworkflow -run TestTheGraphIsCurrent -update and review the diff", name)
	}
}

// TestEachAgentStateHasAModelRoleOfItsOwn: the five states that start a
// harness invocation each name their own model role (decision 0256), and
// archived implementing, which fixes the archived tree, names the
// implementer's, as implementing does (decision 0380).
func TestEachAgentStateHasAModelRoleOfItsOwn(t *testing.T) {
	t.Parallel()
	want := map[string]string{
		"planning": "planner", "second-opinion": "second-opinion", "comparing": "comparer", "plan-review": "plan-reviewer",
		"implementing": "implementer", "conformance-audit": "auditor", "archived-implementing": "implementer",
		"proposing-follow-ups": "planner",
	}
	for _, a := range arbitrations {
		want[a.state+"-advocating"], want[a.state+"-challenging"], want[a.state+"-ruling"] = "advocate", "challenger", "arbitrator"
	}
	want["request-advocating"], want["request-challenging"], want["request-ruling"] = "advocate", "challenger", "arbitrator"
	got := map[string]string{}
	for _, s := range load(t).Definition().GetStates() {
		if r := s.GetInvoke().GetModelRole(); r != "" {
			got[s.GetName()] = r
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("the states' model roles are %v, want %v", got, want)
	}
}

// TestTheChecksNameTheirComponents: the door and the spec state run the spec
// check program, whose output holds narratives.valid or spec.valid and the
// narratives, and the checking state runs the program of the checks
// (decisions 0272, 0279 and 0327).
//
// Verifies: PRQ-001
func TestTheChecksNameTheirComponents(t *testing.T) {
	t.Parallel()
	w := load(t)
	if got := w.Checks(); !slices.Equal(got, []string{"checks", "metrics", "spec"}) {
		t.Errorf("Checks() = %q, want [checks metrics spec]", got)
	}
	want := map[string]string{
		"door": "form31.workflow.v1alpha1.NarrativesCheckOutput",
		"spec": "form31.workflow.v1alpha1.SpecCheckOutput",
	}
	for _, s := range w.Definition().GetStates() {
		out, ok := want[s.GetName()]
		if !ok {
			continue
		}
		inv := s.GetInvoke()
		if inv.GetComponent() != "spec" || inv.GetOutputMessage() != out {
			t.Errorf("the %s state runs %q with the output %q, want spec with %s", s.GetName(), inv.GetComponent(), inv.GetOutputMessage(), out)
		}
		delete(want, s.GetName())
	}
	if len(want) > 0 {
		t.Errorf("the workflow has no state %v", slices.Sorted(maps.Keys(want)))
	}
}

// TestThePlanningOutputGoesToTheSpecGateAndPlanReviewAnswersForTheChanges:
// planning advances to the spec gate, whose failure goes back to planning,
// and plan review answers with the plan review output, and asks the kernel
// for the planning output so that it can answer for each change (decisions
// 0318, 0326 and 0332).
//
// Verifies: PRQ-002
// Verifies: PRQ-003
// Verifies: PRQ-004
func TestThePlanningOutputGoesToTheSpecGateAndPlanReviewAnswersForTheChanges(t *testing.T) {
	t.Parallel()
	byName := map[string]*workflowv1alpha1.State{}
	for _, s := range load(t).Definition().GetStates() {
		byName[s.GetName()] = s
	}
	advance := ""
	for _, tr := range byName["planning"].GetTransitions() {
		if tr.GetAction() == "advance" {
			advance = tr.GetTarget()
		}
	}
	if advance != "spec" {
		t.Errorf("planning advances to %q, want the spec gate", advance)
	}
	retry := ""
	for _, tr := range byName["spec"].GetTransitions() {
		if tr.GetAction() == "retry" && tr.GetTrigger().GetResult() != nil {
			retry = tr.GetTarget()
		}
	}
	if retry != "planning" {
		t.Errorf("a spec that fails goes back to %q, want planning", retry)
	}
	review := byName["plan-review"].GetInvoke()
	if review.GetOutputMessage() != "form31.workflow.v1alpha1.PlanReviewOutput" || !review.GetPlanningOutput() || !review.GetNarratives() {
		t.Errorf("plan review's invocation is %v, want the plan review output with the planning output and the narratives", review)
	}
}

// TestTheArchiveAndCoverageStatesRunTheSpecCheckProgram: the archive step
// and the coverage report run the spec check's program with their own
// tasks (decisions 0278, 0284 and 0294); the archive step's result carries
// the workspace's tree and no output (decision 0282), and the coverage
// report's output is a CoverageReport. The checks run again on the
// archived tree with the checks program.
func TestTheArchiveAndCoverageStatesRunTheSpecCheckProgram(t *testing.T) {
	t.Parallel()
	want := map[string]string{
		"door":              "spec check-narratives form31.workflow.v1alpha1.NarrativesCheckOutput false",
		"spec":              "spec validate-spec form31.workflow.v1alpha1.SpecCheckOutput false",
		"archiving":         "spec archive-change  true",
		"checking":          "checks run-checks form31.workflow.v1alpha1.CheckingOutput false",
		"report-coverage":   "spec report-coverage form31.workflow.v1alpha1.CoverageReport false",
		"archived-checking": "checks run-checks form31.workflow.v1alpha1.CheckingOutput false",
		"budgets":           "metrics measure form31.metrics.v1alpha1.Report false",
		"archived-budgets":  "metrics measure form31.metrics.v1alpha1.Report false",
		"dco":               "checks check-dco form31.workflow.v1alpha1.CheckingOutput false",
		"archived-dco":      "checks check-dco form31.workflow.v1alpha1.CheckingOutput false",
	}
	got := map[string]string{}
	for _, s := range load(t).Definition().GetStates() {
		if inv := s.GetInvoke(); inv.GetKind() == workflowv1alpha1.Invoke_KIND_CHECK {
			got[s.GetName()] = fmt.Sprintf("%s %s %s %v", inv.GetComponent(), inv.GetTask(), inv.GetOutputMessage(), inv.GetReturnsTree())
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("the checks are %q, want %q", got, want)
	}
}

// TestTheNarrativeIsTheFinalAuthorityInTheTasksThatGetIt: the task text of
// each state that gets the narratives says that the narrative is the final
// authority when the spec can be read more than one way (decision 0271),
// and the audit's says to judge the coverage report (decision 0280).
func TestTheNarrativeIsTheFinalAuthorityInTheTasksThatGetIt(t *testing.T) {
	t.Parallel()
	w := load(t)
	n := 0
	for _, s := range w.Definition().GetStates() {
		inv := s.GetInvoke()
		if !inv.GetNarratives() {
			continue
		}
		n++
		text, _ := w.Task(inv.GetTask())
		if !strings.Contains(text, "the narrative is the final authority") {
			t.Errorf("the task %q of %q does not say that the narrative is the final authority:\n%s", inv.GetTask(), s.GetName(), text)
		}
		if inv.GetCoverage() && !strings.Contains(text, "coverage report") {
			t.Errorf("the task %q of %q gets the coverage report and does not say what to do with it:\n%s", inv.GetTask(), s.GetName(), text)
		}
	}
	if n != 3 {
		t.Errorf("%d states get the narratives, want 3", n)
	}
}

// TestAnApprovalDecidesAnEscalatedGateAsAnOverrideDoes: each escalated state
// that an override decides again also decides its gate again on a person's
// approval of the tree, toward the same state, and otherwise escalates, so
// that a gate whose profile requires a person's approval goes on once a
// person approves.
//
// Verifies: WRN-013
func TestAnApprovalDecidesAnEscalatedGateAsAnOverrideDoes(t *testing.T) {
	t.Parallel()
	overridden := 0
	for _, st := range load(t).Definition().GetStates() {
		var byOverride, byApproval []string
		for _, tr := range st.GetTransitions() {
			switch tr.GetTrigger().GetEvent() {
			case events.TypeOverrideRecorded:
				byOverride = append(byOverride, tr.GetTarget()+":"+tr.GetAction())
			case events.TypeApprovalRecorded:
				byApproval = append(byApproval, tr.GetTarget()+":"+tr.GetAction())
			}
		}
		if len(byOverride) == 0 {
			continue
		}
		overridden++
		if !slices.Equal(byApproval, byOverride) {
			t.Errorf("%s: an approval moves %q, want what an override moves, %q", st.GetName(), byApproval, byOverride)
		}
	}
	if overridden != 15 {
		t.Errorf("%d escalated states take an override, want 15", overridden)
	}
}

// transitionsOf returns, as target:action, the transitions of the state on the
// trigger, in order.
func transitionsOf(t *testing.T, state string, trigger workflow.Trigger) []string {
	t.Helper()
	var out []string
	for _, tr := range load(t).Transitions() {
		if tr.State == state && tr.Trigger == trigger {
			out = append(out, tr.Target+":"+tr.Action)
		}
	}
	return out
}

// TestThePlanAndPlanReviewTasksAskForAndJudgeTheCommands: the planning task
// asks for each command the work needs beyond the project's checks, with its
// reason and the task that uses it, one simple command each, and the plan
// review task tells the reviewer to fail a command with no reason, one that no
// task uses and one that is broader than needed (decision 0356).
//
// Verifies: PGR-001, PGR-010
func TestThePlanAndPlanReviewTasksAskForAndJudgeTheCommands(t *testing.T) {
	t.Parallel()
	w := load(t)
	plan, _ := w.Task("plan")
	for _, want := range []string{"commands", "beyond the project's checks", "reason", "task", "one simple command"} {
		if !strings.Contains(plan, want) {
			t.Errorf("the planning task does not mention %q:\n%s", want, plan)
		}
	}
	review, _ := w.Task("review-plan")
	for _, want := range []string{"no reason", "no task", "broader than"} {
		if !strings.Contains(review, want) {
			t.Errorf("the plan review task does not mention %q:\n%s", want, review)
		}
	}
}

// TestPlanningRequestsAGrantFirstAndTheGrantingStateGoesOnOrBack: planning's
// result tries requestGrant into granting before any other transition;
// granting goes on as planning's result would have, on a yes, and back to
// planning by resume on a no; implementing and archived implementing alone
// set plan_grants (decisions 0356, 0361 and 0380).
//
// Verifies: PGR-004, PGR-007, PGR-008, PGR-009
func TestPlanningRequestsAGrantFirstAndTheGrantingStateGoesOnOrBack(t *testing.T) {
	t.Parallel()
	if got, want := transitionsOf(t, "planning", result), []string{
		"granting:requestGrant", "second-opinion:ask", "spec:advance", "planning-escalated:escalate",
	}; !slices.Equal(got, want) {
		t.Errorf("planning's result moves %q, want %q", got, want)
	}
	if got, want := transitionsOf(t, "granting", workflow.Event(events.TypeGrantAllowed)), []string{
		"second-opinion:ask", "spec:advance", "granting:escalate",
	}; !slices.Equal(got, want) {
		t.Errorf("a grant.allowed moves %q, want %q", got, want)
	}
	if got, want := transitionsOf(t, "granting", workflow.Event(events.TypeGrantRefused)), []string{
		"planning:resume", "granting:escalate",
	}; !slices.Equal(got, want) {
		t.Errorf("a grant.refused moves %q, want %q", got, want)
	}
	var setting []string
	for _, s := range load(t).Definition().GetStates() {
		if s.GetInvoke().GetPlanGrants() {
			setting = append(setting, s.GetName())
		}
	}
	if want := []string{"implementing", "archived-implementing"}; !slices.Equal(setting, want) {
		t.Errorf("the states that set plan_grants are %q, want %q", setting, want)
	}
}

// TestEveryAgentStateAsksForAGrantAndWaitsForAPersonWhenItsAgentAsks: each
// state that starts an agent run tries requestGrant into its own -asking state
// first on asked, and otherwise escalates; the -asking state waits and goes back
// to its state by resume on a grant.allowed and on a grant.refused, and
// otherwise stays (decision 0357).
//
// Verifies: ASK-005
func TestEveryAgentStateAsksForAGrantAndWaitsForAPersonWhenItsAgentAsks(t *testing.T) {
	t.Parallel()
	w := load(t)
	granted := workflow.Event(events.TypeGrantAllowed)
	refused := workflow.Event(events.TypeGrantRefused)
	for _, name := range []string{"planning", "second-opinion", "comparing", "plan-review", "implementing", "archived-implementing", "conformance-audit"} {
		workflowtest.CheckAsking(t, w, name, name+"-escalated", "request-advocating:arbitrate")
	}
	walks := []struct {
		name  string
		steps []step
		want  []string
	}{
		{"a yes", []step{{workflow.Asked, []string{"implementing:requestGrant"}}, {granted, []string{"implementing-asking:resume"}}}, []string{"implementing", "implementing-asking", "implementing"}},
		{"a no", []step{{workflow.Asked, []string{"plan-review:requestGrant"}}, {refused, []string{"plan-review-asking:resume"}}}, []string{"plan-review", "plan-review-asking", "plan-review"}},
		{"a request that cannot wait", []step{{workflow.Asked, nil}}, []string{"conformance-audit", "conformance-audit-escalated"}},
		{"an answer that is denied", []step{{workflow.Asked, []string{"planning:requestGrant"}}, {granted, nil}}, []string{"planning", "planning-asking", "planning-asking"}},
		{"a cancel while the plan waits", []step{{workflow.Asked, []string{"second-opinion:requestGrant"}}, {cancel, nil}}, []string{"second-opinion", "second-opinion-asking", "cancelled"}},
	}
	for _, tt := range walks {
		if got := walk(t, w, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING, tt.want[0], tt.steps); !slices.Equal(got, tt.want) {
			t.Errorf("%s: the plan visits %q, want %q", tt.name, got, tt.want)
		}
	}
}

// askers are the states of the first workflow that can ask, which every
// request goes back to (requirement EXC-007).
var askers = []string{"planning", "second-opinion", "comparing", "plan-review", "implementing", "conformance-audit", "archived-implementing"}

// TestRequestsGoToArbitration: each state that can ask tries arbitrate into
// request-advocating first on asked; the three runs of the request's
// arbitration go on by advance and escalate to request-escalated; the ruling
// goes to the wait for an exception's approval or back to the state that
// asked, and request-escalated and the wait go back on escalation.resolved
// (decisions 0434 to 0437).
//
// Verifies: EXC-005, EXC-006, EXC-007, EXC-010, ASK-005
func TestRequestsGoToArbitration(t *testing.T) {
	t.Parallel()
	w := load(t)
	for _, name := range askers {
		got := declared(w, name, workflow.Asked)
		want := []string{"arbitrate>request-advocating", "requestGrant>" + name + "-asking", "escalate>" + name + "-escalated"}
		if !slices.Equal(got, want) {
			t.Errorf("%s on asked: %q, want %q", name, got, want)
		}
	}
	checkArbitrationRun(t, w, "request-advocating", "advocate", workflowv1alpha1.Invoke_ROLE_AGENT, "form31.workflow.v1alpha1.ArbitrationCase", "argue-case")
	checkArbitrationRun(t, w, "request-challenging", "challenger", workflowv1alpha1.Invoke_ROLE_AGENT, "form31.workflow.v1alpha1.ArbitrationChallenge", "challenge-case")
	checkArbitrationRun(t, w, "request-ruling", "arbitrator", workflowv1alpha1.Invoke_ROLE_GATE, "form31.workflow.v1alpha1.ArbitrationRuling", "rule-on-case")
	checkArbitrationMoves(t, w, "request-advocating", "request-escalated", []string{"advance>request-challenging", "escalate>request-escalated"})
	checkArbitrationMoves(t, w, "request-challenging", "request-escalated", []string{"advance>request-ruling", "escalate>request-escalated"})
	back := []string{}
	for _, name := range askers {
		back = append(back, "resume>"+name)
	}
	checkArbitrationMoves(t, w, "request-ruling", "request-escalated",
		append(append([]string{"escalate>exception-approving"}, back...), "escalate>request-escalated"))
	for _, state := range []string{"exception-approving", "request-escalated"} {
		got := declared(w, state, resolved)
		want := append(slices.Clone(back), "escalate>"+state)
		if !slices.Equal(got, want) {
			t.Errorf("%s on escalation.resolved: %q, want %q", state, got, want)
		}
		if s := stateOf(t, w, state); s.GetWait() == nil || s.GetParent() != "active" {
			t.Errorf("%s does not wait inside active", state)
		}
	}
	if !stateOf(t, w, "exception-approving").GetWait().GetExceptionApproval() {
		t.Errorf("exception-approving does not set exception_approval")
	}
	if stateOf(t, w, "request-escalated").GetWait().GetExceptionApproval() {
		t.Errorf("request-escalated sets exception_approval")
	}
}

// TestARequestIsWalkedBackToTheStateThatAsked: only the transitions from the
// request's states back to the state that asked are for the requester, only the
// seven states that can ask try arbitrate on asked, and a plan walks to the
// arbitration and back to the state that asked, through the wait for a person
// where it needs one (decisions 0434 to 0437).
//
// Verifies: EXC-005, EXC-006, EXC-007, EXC-010
func TestARequestIsWalkedBackToTheStateThatAsked(t *testing.T) {
	t.Parallel()
	w := load(t)
	for _, tr := range w.Transitions() {
		isBack := slices.Contains([]string{"request-ruling", "request-escalated", "exception-approving"}, tr.State) && tr.Action == "resume"
		if tr.Requester != isBack {
			t.Errorf("the transition of %s to %s by %s has requester %v, want %v", tr.State, tr.Target, tr.Action, tr.Requester, isBack)
		}
	}
	after := configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING
	for name, tt := range map[string]struct {
		steps []step
		want  []string
	}{
		"a request that is granted": {[]step{
			{workflow.Asked, []string{"implementing:arbitrate"}},
			{result, []string{"request-advocating:advance"}},
			{result, []string{"request-challenging:advance"}},
			{result, []string{"request-ruling:resume", requesterOf("implementing")}},
		}, []string{"implementing", "request-advocating", "request-challenging", "request-ruling", "implementing"}},
		"an entry that waits for a person": {[]step{
			{result, []string{approvedException}},
			{resolved, []string{"exception-approving:resume", requesterOf("implementing")}},
		}, []string{"request-ruling", "exception-approving", "implementing"}},
		"a run that cannot finish": {[]step{
			{failed, nil},
			{resolved, []string{"request-escalated:resume", requesterOf("plan-review")}},
		}, []string{"request-challenging", "request-escalated", "plan-review"}},
		"an approval that is denied": {[]step{
			{result, []string{approvedException}},
			{resolved, nil},
		}, []string{"request-ruling", "exception-approving", "exception-approving"}},
	} {
		from := tt.want[0]
		if got := walk(t, w, after, from, tt.steps); !slices.Equal(got, tt.want) {
			t.Errorf("%s: the plan visits %q, want %q", name, got, tt.want)
		}
	}
	// The states of a workflow with no transition into request-advocating try no
	// arbitrate on asked: no state outside the seven does.
	for _, tr := range w.Transitions() {
		if tr.Trigger == workflow.Asked && tr.Action == "arbitrate" && !slices.Contains(askers, tr.State) {
			t.Errorf("%s tries arbitrate on asked", tr.State)
		}
	}
}

// TestAPlanWaitsInGrantingForAPersonAndThenGoesOn walks a plan whose planning
// lists a command beyond the ceiling.
//
// Verifies: PGR-004, PGR-007, PGR-008
func TestAPlanWaitsInGrantingForAPersonAndThenGoesOn(t *testing.T) {
	t.Parallel()
	w := load(t)
	granted := workflow.Event(events.TypeGrantAllowed)
	refused := workflow.Event(events.TypeGrantRefused)
	for name, tt := range map[string]struct {
		steps []step
		want  []string
	}{
		"a yes with no questions": {
			steps: []step{{result, []string{"planning:requestGrant"}}, {granted, []string{"granting:advance"}}},
			want:  []string{"planning", "granting", "spec"},
		},
		"a yes with questions": {
			steps: []step{{result, []string{"planning:requestGrant"}}, {granted, []string{"granting:ask"}}},
			want:  []string{"planning", "granting", "second-opinion"},
		},
		"a no": {
			steps: []step{{result, []string{"planning:requestGrant"}}, {refused, []string{"granting:resume"}}},
			want:  []string{"planning", "granting", "planning"},
		},
		"a yes that the hard caps stop": {
			steps: []step{{result, []string{"planning:requestGrant"}}, {granted, nil}},
			want:  []string{"planning", "granting", "granting"},
		},
	} {
		got := walk(t, w, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING, "planning", tt.steps)
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s: the plan visits %q, want %q", name, got, tt.want)
		}
	}
}

// TestTheFirstWorkflowUntilMergeApproval: up to merge approval the first
// workflow has no merge states, each target ready-to-merge is the final state
// done, which does not mark the plan merged, every other state is the first
// workflow's, and an approval of the plan ends it in done (own-workflow
// OWF-002).
//
// Verifies: OWF-002
func TestTheFirstWorkflowUntilMergeApproval(t *testing.T) {
	t.Parallel()
	w, err := LoadFrom(Files(), Options{UntilMergeApproval: true})
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	// Verifies: RVW-012
	merge := []string{
		"ready-to-merge", "ready-to-merge-escalated", "updating", "updating-escalated", "merging", "merging-escalated",
		"reading-comments", "reading-comments-escalated", "proposing-follow-ups", "proposing-follow-ups-escalated",
		"posting-follow-ups", "posting-follow-ups-escalated", "merged",
	}
	got := map[string]*workflowv1alpha1.State{}
	for _, s := range w.Definition().GetStates() {
		got[s.GetName()] = s
	}
	for _, name := range merge {
		if _, ok := got[name]; ok {
			t.Errorf("the workflow has the state %s", name)
		}
	}
	checkIsDone(t, got[Done])
	delete(got, Done)
	for _, name := range []string{"pushing", "archived-pushing"} {
		if got[name] == nil {
			t.Errorf("the workflow has no state %s: the plan pushes before merge approval (PUL-006)", name)
		}
	}
	checkKeepsTheReads(t, got)
	for _, s := range load(t).Definition().GetStates() {
		if !slices.Contains(merge, s.GetName()) {
			checkSameButDone(t, got[s.GetName()], s)
			delete(got, s.GetName())
		}
	}
	for name := range got {
		t.Errorf("the workflow has the state %s, which the first workflow does not have before ready-to-merge", name)
	}
	for _, archive := range workflow.ArchiveSteps {
		visited := walk(t, w, archive, "awaiting-approval", []step{{approval, []string{"awaiting-approval:mergeApproval"}}})
		if want := []string{"awaiting-approval", Done}; !slices.Equal(visited, want) {
			t.Errorf("under %v an approval visits %q, want %q", archive, visited, want)
		}
	}
}

// checkKeepsTheReads checks that the states by name still read the check
// results in the outside checks, and the reviews while the plan awaits
// approval.
func checkKeepsTheReads(t *testing.T, states map[string]*workflowv1alpha1.State) {
	t.Helper()
	if !states["awaiting-approval"].GetWait().GetReadReviews() {
		t.Error("awaiting-approval of the workflow up to merge approval does not read the reviews")
	}
	for _, r := range reads {
		if states[r.state].GetInvoke().GetForgeAction() != harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS {
			t.Errorf("the state %s is %v: the plan reads the check results before merge approval (CIR-008)", r.state, states[r.state])
		}
	}
}

// checkIsDone checks that done is a final state that does not mark the plan
// merged.
func checkIsDone(t *testing.T, done *workflowv1alpha1.State) {
	t.Helper()
	if done.GetFinal() == nil || done.GetFinal().GetMerged() || done.GetInvoke() != nil || len(done.GetTransitions()) != 0 {
		t.Errorf("the state done is %v, want a final state that does not mark the plan merged", done)
	}
}

// checkSameButDone checks that got equals first, a state of the first
// workflow, once each target ready-to-merge is read as done.
func checkSameButDone(t *testing.T, got, first *workflowv1alpha1.State) {
	t.Helper()
	want := proto.CloneOf(first)
	for _, tr := range want.GetTransitions() {
		if tr.GetTarget() == "ready-to-merge" {
			tr.Target = Done
		}
	}
	if !proto.Equal(got, want) {
		t.Errorf("the state %s is %v, want %v", first.GetName(), got, want)
	}
}

// TestTheProjectsTaskTextsReplaceTheFirstWorkflows: a task text of the
// project's folder replaces that task's text, every other task keeps the first
// workflow's, and any other file is refused, such as the text of a check's
// task or of a task that the workflow no longer starts (own-workflow OWF-003).
//
// Verifies: OWF-003
func TestTheProjectsTaskTextsReplaceTheFirstWorkflows(t *testing.T) {
	t.Parallel()
	const own = "Plan it our way.\n"
	text := &fstest.MapFile{Data: []byte("<!--\nSPDX-License-Identifier: Apache-2.0\nSPDX-FileCopyrightText: The Form 31 Authors\n-->\n" + own)}
	w, err := LoadFrom(Files(), Options{Tasks: fstest.MapFS{"plan.md": text}})
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if got, _ := w.Task("plan"); got != own {
		t.Errorf("the task plan is %q, want %q", got, own)
	}
	got, _ := w.Task("implement")
	if want, _ := load(t).Task("implement"); got != want || want == "" {
		t.Errorf("the task implement is %q, want the first workflow's %q", got, want)
	}
	for name, tc := range map[string]struct {
		file  string
		until bool
	}{
		"a workflow file":                  {file: "workflow.txtpb"},
		"a task that the workflow has not": {file: "no-such-task.md"},
		"a check's task":                   {file: "validate-spec.md"},
		"a task of a state left out":       {file: "merge.md", until: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tasks := fstest.MapFS{"plan.md": text, tc.file: text}
			_, err := LoadFrom(Files(), Options{UntilMergeApproval: tc.until, Tasks: tasks})
			if err == nil || !strings.Contains(err.Error(), tc.file) {
				t.Errorf("LoadFrom = %v, want an error that names %s", err, tc.file)
			}
		})
	}
}

// TestOptionsOfReadsTheTasksFolderFromTheConfigurationsDirectory: the tasks
// folder of first_workflow is relative to the configuration file's directory,
// or absolute, and the options take until_merge_approval as it is.
func TestOptionsOfReadsTheTasksFolderFromTheConfigurationsDirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	own := filepath.Join(dir, "own")
	if err := os.Mkdir(own, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(own, "marker"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tasks := range map[string]string{"relative": "own", "absolute": own} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			opts := OptionsOf(&configv1alpha1.FirstWorkflow{UntilMergeApproval: true, Tasks: tasks}, dir)
			if !opts.UntilMergeApproval {
				t.Error("UntilMergeApproval is false, want true")
			}
			if _, err := fs.Stat(opts.Tasks, "marker"); err != nil {
				t.Errorf("the tasks folder of %q is not %s: %v", tasks, own, err)
			}
		})
	}
	if opts := OptionsOf(&configv1alpha1.FirstWorkflow{}, dir); opts.Tasks != nil {
		t.Errorf("Tasks = %v with no tasks folder, want nil", opts.Tasks)
	}
}

// TestAFirstWorkflowWithNoTransitionToReadyToMergeIsRefusedUpToMergeApproval:
// with every file of the first workflow but its state ready-to-merge renamed,
// the workflow is refused up to merge approval, so that a plan never reaches
// the merge states of a workflow meant to stop before them.
//
// Verifies: OWF-002
func TestAFirstWorkflowWithNoTransitionToReadyToMergeIsRefusedUpToMergeApproval(t *testing.T) {
	t.Parallel()
	base := fstest.MapFS{}
	entries, err := fs.ReadDir(Files(), ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := fs.ReadFile(Files(), e.Name())
		if err != nil {
			t.Fatal(err)
		}
		base[e.Name()] = &fstest.MapFile{Data: data}
	}
	src := string(base[File].Data)
	changed := strings.ReplaceAll(src, `"ready-to-merge"`, `"approved-to-merge"`)
	if changed == src {
		t.Fatal("the first workflow has no state ready-to-merge")
	}
	base[File] = &fstest.MapFile{Data: []byte(changed)}
	if _, err := LoadFrom(base, Options{}); err != nil {
		t.Fatalf("LoadFrom without a cut = %v, want the changed workflow to load", err)
	}
	_, err = LoadFrom(base, Options{UntilMergeApproval: true})
	if want := "no transition goes to ready-to-merge"; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("LoadFrom = %v, want an error that says %q", err, want)
	}
}
