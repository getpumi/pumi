// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package workflow

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"form31.dev/form31/api/events"
	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
)

// load loads the fixture name from testdata.
func load(t *testing.T, name string) (*Workflow, error) {
	t.Helper()
	return Load(os.DirFS("testdata"), name+".txtpb")
}

func TestAValidWorkflowLoads(t *testing.T) {
	t.Parallel()
	w, err := load(t, "valid")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	def := w.Definition()
	if def.GetName() != "small" || def.GetVersion() != "1" || def.GetInitial() != "planning" || len(def.GetStates()) != 7 {
		t.Errorf("Definition() = %v", def)
	}
	def.Name = "changed"
	if w.Definition().GetName() != "small" {
		t.Error("Definition returns the loader's own message, which an importer can change")
	}
}

// TestFromDefinitionGivesWhatLoadGives: a definition already parsed, with the
// directory of its task texts, loads as its file does.
func TestFromDefinitionGivesWhatLoadGives(t *testing.T) {
	t.Parallel()
	want, err := load(t, "valid")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	src, err := os.ReadFile("testdata/valid.txtpb")
	if err != nil {
		t.Fatal(err)
	}
	def := &workflowv1alpha1.Workflow{}
	if err := prototext.Unmarshal(src, def); err != nil {
		t.Fatal(err)
	}
	got, err := FromDefinition(def, os.DirFS("testdata"), ".")
	if err != nil {
		t.Fatalf("FromDefinition: %v", err)
	}
	if !proto.Equal(got.Definition(), want.Definition()) {
		t.Errorf("Definition() = %v, want %v", got.Definition(), want.Definition())
	}
	if !maps.Equal(got.tasks, want.tasks) || len(want.tasks) == 0 {
		t.Errorf("the tasks are %q, want %q", got.tasks, want.tasks)
	}
}

// Verifies: ASK-003
func TestAHarnessStateMayHaveATransitionOnAsked(t *testing.T) {
	t.Parallel()
	w, err := load(t, "valid-asked")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	m := &storage{state: "planning"}
	ts, err := w.NewMachine(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING, m.load, m.store).Transitions(t.Context(), Asked)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"planning:requestGrant>planning-asking", "planning:escalate>planning-escalated"}
	if got := summary(ts); !slices.Equal(got, want) {
		t.Errorf("Transitions(asked) = %q, want %q", got, want)
	}
	// A harness state that declares no transition on asked still loads.
	if _, err := load(t, "valid"); err != nil {
		t.Errorf("Load of a workflow with no transition on asked: %v", err)
	}
	if got := string(Asked); got != "asked" {
		t.Errorf("Asked = %q, want asked", got)
	}
}

func TestAHarnessStateMayHaveATransitionOnQuestionedAndItsWaitAReplanTransition(t *testing.T) {
	t.Parallel()
	w, err := load(t, "valid-questioned")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	m := &storage{state: "planning"}
	machine := w.NewMachine(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING, m.load, m.store)
	ts, err := machine.Transitions(t.Context(), Questioned)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := summary(ts), []string{"planning:escalate>planning-escalated"}; !slices.Equal(got, want) {
		t.Errorf("Transitions(questioned) = %q, want %q", got, want)
	}
	if got := string(Questioned); got != "questioned" {
		t.Errorf("Questioned = %q, want questioned", got)
	}
	m.state = "planning-escalated"
	ts, err = machine.Transitions(t.Context(), Event("dev.form31.escalation.resolved"))
	if err != nil {
		t.Fatal(err)
	}
	var replans []bool
	for _, tr := range ts {
		replans = append(replans, tr.Replan)
	}
	if want := []bool{true, false, false}; !slices.Equal(replans, want) {
		t.Errorf("the replan of the transitions on escalation.resolved are %v, want %v", replans, want)
	}
}

func TestModelRolesListsTheRolesOfTheAgentRuns(t *testing.T) {
	t.Parallel()
	w, err := load(t, "valid")
	if err != nil {
		t.Fatal(err)
	}
	if got := w.ModelRoles(); !slices.Equal(got, []string{"frontier"}) {
		t.Errorf("ModelRoles() = %q, want [frontier]", got)
	}
}

// TestChecksListsTheComponentsOfTheChecks: the component names of the
// states that start a check, by which the configuration names their
// programs (decision 0272).
func TestChecksListsTheComponentsOfTheChecks(t *testing.T) {
	t.Parallel()
	w, err := load(t, "valid")
	if err != nil {
		t.Fatal(err)
	}
	if got := w.Checks(); len(got) != 0 {
		t.Errorf("Checks() of a workflow with no check = %q, want none", got)
	}
	w, err = Load(os.DirFS("../testdata/recovery"), "workflow.txtpb")
	if err != nil {
		t.Fatal(err)
	}
	if got := w.Checks(); !slices.Equal(got, []string{"check"}) {
		t.Errorf("Checks() = %q, want [check]", got)
	}
}

func TestTheTaskTextsAreReadWithoutTheirSPDXHeader(t *testing.T) {
	t.Parallel()
	w, err := load(t, "valid")
	if err != nil {
		t.Fatal(err)
	}
	for task, want := range map[string]string{"plan": "Write the plan for the change.\n", "review-plan": "Review the plan.\n"} {
		got, ok := w.Task(task)
		if !ok || got != want {
			t.Errorf("Task(%q) = %q, %v, want %q", task, got, ok, want)
		}
	}
	if _, ok := w.Task("missing"); ok {
		t.Error(`Task("missing") is found`)
	}
}

// oneJudge is a workflow of one harness state, with the task judge.
const oneJudge = `name: "one-judge"
version: "1"
initial: "judge"
states {
  name: "judge"
  invoke {
    role: ROLE_GATE
    kind: KIND_HARNESS
    model_role: "frontier"
    task: "judge"
    output_message: "form31.workflow.v1alpha1.PlanReviewOutput"
  }
  transitions { trigger { result {} } target: "done" action: "escalate" }
  transitions { trigger { in_doubt {} } target: "done" action: "escalate" }
  transitions { trigger { cap_reached {} } target: "done" action: "escalate" }
  transitions { trigger { failed {} } target: "done" action: "escalate" }
}
states { name: "done" final {} }
`

// Verifies: JRL-005
func TestATaskWithAJudgingRulesHeadingIsRefused(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		text    string
		refused bool
	}{
		"the core heading":                    {"Judge.\n\n## Form 31's judging rules\n", true},
		"the project's heading, lower":        {"Judge.\n\n### the project's judging rules, stricter\n", true},
		"a heading of level one, indented":    {"   # FORM 31'S JUDGING RULES\n", true},
		"a heading with a tab, and CRLF ends": {"Judge.\r\n######\tForm 31's judging rules\r\n", true},
		"an underlined heading of level one":  {"Judge.\n\nForm 31's judging rules\n====\n", true},
		"an underlined heading of two lines":  {"The project's judging rules,\nstricter\n---\n", true},
		"a break after a blank line":          {"Form 31's judging rules apply.\n\n---\n", false},
		"no space after the number sign":      {"#Form 31's judging rules\n", false},
		"a mention in a paragraph":            {"Follow Form 31's judging rules below.\n", false},
		"a code block by its indent":          {"    ## Form 31's judging rules\n", false},
		"seven number signs":                  {"####### Form 31's judging rules\n", false},
		"a typographic apostrophe":            {"## Form 31’s judging rules\n", true},
		"two spaces between words":            {"## Form 31's  judging rules\n", true},
		"emphasis around the title":           {"## **Form 31's judging rules**\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := Load(fstest.MapFS{
				"workflow.txtpb": {Data: []byte(oneJudge)},
				"judge.md":       {Data: []byte(tc.text)},
			}, "workflow.txtpb")
			switch {
			case !tc.refused && err != nil:
				t.Errorf("Load of the task %q = %v, want it to load", tc.text, err)
			case tc.refused && (err == nil || !strings.Contains(err.Error(), `state "judge"`) || !strings.Contains(err.Error(), `task "judge"`)):
				t.Errorf("Load of the task %q = %v, want an error that names the state and the task", tc.text, err)
			}
		})
	}
}

func TestTheLoaderRefuses(t *testing.T) {
	t.Parallel()
	// Each fixture is the valid one with one change, and its error names
	// the state or transition and the reason (decisions 0168 to 0170).
	tests := []struct {
		fixture string
		want    []string
	}{
		{"duplicate-state", []string{`state "review"`, "declared more than once"}},
		{"unknown-target", []string{`state "planning", transition 1`, `unknown state "nowhere"`}},
		{"unknown-parent", []string{`state "planning"`, `unknown parent "nowhere"`}},
		{"unknown-initial", []string{`initial state "nowhere"`, "unknown"}},
		{"parent-cycle", []string{`state "active"`, "parent cycle"}},
		{"unreachable-state", []string{`state "review"`, "cannot be reached from the initial state"}},
		{"no-transitions", []string{`state "planning-escalated"`, "not final and has no transitions"}},
		{"unknown-action", []string{`state "planning", transition 1`, `Cedar action "jump"`, "form31.cedarschema"}},
		{"unknown-output-message", []string{`state "planning"`, `output message "google.protobuf.Empty"`, "api module"}},
		{"missing-task-text", []string{`state "planning"`, `task "missing"`, "missing.md"}},
		{"unknown-trigger", []string{`state "planning-escalated", transition 1`, `unknown trigger "dev.form31.escalation.answered"`}},
		{"last-not-always-allowed", []string{`state "planning", transition 3`, `last transition on "result"`, `"advance"`, "always allowed"}},
		{"superstate-target", []string{`state "planning", transition 2`, `superstate "active"`}},
		{"superstate-entry", []string{`state "active"`, "superstate", "waits"}},
		{"final-with-transitions", []string{`state "done"`, "final", "has transitions"}},
		{"result-without-invoke", []string{`state "planning-escalated", transition 2`, `"result"`, "starts no invocation"}},
		{"no-entry", []string{`state "planning-escalated"`, "no entry"}},
		{"no-trigger", []string{`state "planning", transition 1`, "no trigger"}},
		{"unspecified-role", []string{`state "planning"`, "no role"}},
		{"unparsable", []string{"unparsable.txtpb"}},
		{"in-doubt-missing", []string{`state "planning"`, "agent run", `no transition on "in-doubt"`}},
		{"in-doubt-on-check", []string{`state "review", transition 4`, `"in-doubt"`, "check", "runs again"}},
		{"in-doubt-without-invoke", []string{`state "planning-escalated", transition 3`, `"in-doubt"`, "starts no invocation"}},
		{"cap-reached-missing", []string{`state "planning"`, "starts an invocation", `no transition on "cap-reached"`}},
		{"cap-reached-without-invoke", []string{`state "planning-escalated", transition 3`, `"cap-reached"`, "starts no invocation"}},
		{"failed-missing", []string{`state "planning"`, "starts an invocation", `no transition on "failed"`}},
		{"failed-without-invoke", []string{`state "planning-escalated", transition 3`, `"failed"`, "starts no invocation"}},
		{"model-role-missing", []string{`state "planning"`, "harness", "no model role"}},
		{"model-role-on-check", []string{`state "review"`, "check", `model role "frontier"`}},
		{"component-missing", []string{`state "review"`, "check", "no component", "0272"}},
		{"component-on-harness", []string{`state "planning"`, "harness", `component "planner"`, "only a check"}},
		{"returns-tree-on-harness", []string{`state "planning"`, "harness", "returns_tree", "only a check", "0282"}},
		{"archive-step-unspecified", []string{`state "planning", transition 1`, "ARCHIVE_STEP_UNSPECIFIED", "0296"}},
		{"archive-step-twice", []string{`state "planning", transition 1`, "ARCHIVE_STEP_OFF", "more than once"}},
		{"last-not-always-allowed-under-an-archive-step", []string{`state "planning", transition 1`, `last transition on "result"`, "ARCHIVE_STEP_AFTER_IMPLEMENTING", "ARCHIVE_STEP_AFTER_CONFORMANCE", "always allowed"}},
		{"cap-reached-missing-under-an-archive-step", []string{`state "planning"`, `no transition on "cap-reached"`, "ARCHIVE_STEP_AFTER_IMPLEMENTING", "ARCHIVE_STEP_AFTER_CONFORMANCE"}},
		{"narratives-on-check", []string{`state "review"`, "check", "narratives", "only an agent run", "0298"}},
		{"coverage-on-check", []string{`state "review"`, "check", "coverage", "only an agent run", "0298"}},
		{"planning-output-on-check", []string{`state "review"`, "check", "planning_output", "only an agent run", "0332"}},
		{"handoff-on-check", []string{`state "review"`, "check", "handoff", "only an agent run", "0322"}},
		{"plan-grants-on-check", []string{`state "review"`, "check", "plan_grants", "only an agent run", "0356"}},
		{"project-checks-on-harness", []string{`state "planning"`, "harness", "project_checks", "only a check", "0377"}},
		{"metric-thresholds-on-harness", []string{`state "planning"`, "harness", "metric_thresholds", "only a check", "MTR-006"}},
		{"head-commit-on-harness", []string{`state "planning"`, "harness", "head_commit", "only a check", "MRG-004"}},
		{"check-task-of-an-agent-run", []string{`state "review"`, `task "plan"`, "not a check", "0297"}},
		{"asked-on-check", []string{`state "review", transition 1`, `"asked"`, "check", "harness", "0357"}},
		{"asked-on-wait", []string{`state "planning-escalated", transition 1`, `"asked"`, "starts no harness", "0357"}},
		{"questioned-on-wait", []string{`state "planning-escalated", transition 1`, `"questioned"`, "starts no harness", "0631"}},
		{"replan-on-result", []string{`state "planning", transition 1`, "replan", "dev.form31.escalation.resolved", "0632"}},
		// Verifies: FRG-003
		{"external-action-without-forge-action", []string{`state "merging"`, "external action", "no forge_action", "FRG-003"}},
		{"external-action-with-another-output", []string{`state "merging"`, "KIND_MERGE", "form31.events.v1alpha1.MergePerformed", "form31.forge.v1alpha1.MergeStatus"}},
		{"forge-action-on-check", []string{`state "checking"`, "check", "forge_action", "only an external action"}},
		{"forge-action-on-harness", []string{`state "planning"`, "harness", "forge_action", "only an external action"}},
		// Verifies: CIR-004
		{"checks-pending-on-harness", []string{`state "planning", transition 1`, "checks_pending", "check results", "CIR-004"}},
		{"checks-pending-on-failed", []string{`state "reading", transition 4`, "checks_pending", "result", "CIR-004"}},
		{"checks-pending-on-merge", []string{`state "merging", transition 1`, "checks_pending", "check results", "CIR-004"}},
		// Verifies: UPD-008
		{"behind-on-harness", []string{`state "planning", transition 1`, "behind", "head state", "UPD-008"}},
		{"behind-on-failed", []string{`state "reading", transition 4`, "behind", "result", "UPD-008"}},
		{"behind-on-merge", []string{`state "merging", transition 1`, "behind", "head state", "UPD-008"}},
		{"conflict-on-head-state", []string{`state "reading", transition 1`, "conflict", "update", "UPD-008"}},
		{"conflict-on-in-doubt", []string{`state "updating", transition 2`, "conflict", "result", "UPD-008"}},
		// Verifies: RVW-012
		{"read-reviews-without-gate", []string{`state "waiting"`, "read_reviews", "no gate", "RVW-012"}},
		{"read-reviews-on-tasks-for-a-person", []string{`state "waiting"`, "read_reviews", "tasks_for_a_person", "RVW-012"}},
		{"read-reviews-on-exception-approval", []string{`state "waiting"`, "read_reviews", "exception_approval", "RVW-012"}},
		{"triage-on-head-state", []string{`state "reading", transition 1`, "triage", "reviews", "RVW-012"}},
		{"triage-on-failed", []string{`state "reading-comments", transition 4`, "triage", "result", "RVW-012"}},
		{"review-comments-on-check", []string{`state "checking"`, "check", "review_comments", "RVW-012"}},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			t.Parallel()
			w, err := load(t, tt.fixture)
			if err == nil {
				t.Fatalf("Load = %v, want an error", w)
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the error %q does not contain %q", err, want)
				}
			}
		})
	}
}

func TestEveryFixtureIsTested(t *testing.T) {
	t.Parallel()
	names, err := fs.Glob(os.DirFS("testdata"), "*.txtpb")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 71 {
		t.Errorf("testdata has %d workflow fixtures, want the four valid ones and 67 refusals: %q", len(names), names)
	}
}

func TestEveryProtoFileOfTheAPIModuleIsSearchedForOutputMessages(t *testing.T) {
	t.Parallel()
	var want []string
	err := fs.WalkDir(os.DirFS("../../../api/proto"), ".", func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".proto") {
			want = append(want, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, fd := range apiFiles {
		got = append(got, fd.Path())
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("apiFiles = %q, want every file of api/proto %q", got, want)
	}
}

// storage is the state of one plan, kept outside the machine.
type storage struct{ state string }

func (s *storage) load(context.Context) (string, error) { return s.state, nil }

func (s *storage) store(_ context.Context, state string) error {
	s.state = state
	return nil
}

// machine loads the valid fixture and returns a machine in state.
func machine(t *testing.T, state string) (*Machine, *storage) {
	t.Helper()
	w, err := load(t, "valid")
	if err != nil {
		t.Fatal(err)
	}
	s := &storage{state: state}
	return w.NewMachine(configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING, s.load, s.store), s
}

// summary writes transitions as "state:action>target" for comparison.
func summary(ts []Transition) []string {
	out := []string{}
	for _, tr := range ts {
		out = append(out, tr.State+":"+tr.Action+">"+tr.Target)
	}
	return out
}

func TestTransitionsAreTheStatesOwnThenItsSuperstatesInFileOrder(t *testing.T) {
	t.Parallel()
	m, _ := machine(t, "review")
	ctx := context.Background()
	tests := []struct {
		trigger Trigger
		want    []string
	}{
		{Result, []string{"review:planReview>done", "review:retry>planning", "review:escalate>review-escalated"}},
		{Event(events.TypeCancelRequested), []string{"active:cancel>cancelled"}},
		{Event(events.TypeApprovalRecorded), []string{}},
		{Entered, []string{}},
		{InDoubt, []string{"review:retry>review", "review:escalate>review-escalated"}},
		{CapReached, []string{"review:escalate>review-escalated"}},
		{Failed, []string{"review:retry>review", "review:escalate>review-escalated"}},
	}
	for _, tt := range tests {
		got, err := m.Transitions(ctx, tt.trigger)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(summary(got), tt.want) {
			t.Errorf("Transitions(%q) = %q, want %q", tt.trigger, summary(got), tt.want)
		}
		for _, tr := range got {
			if tr.Trigger != tt.trigger {
				t.Errorf("%v has the trigger %q, want %q", tr, tr.Trigger, tt.trigger)
			}
		}
	}
}

func TestEachTransitionHasItsOwnIndex(t *testing.T) {
	t.Parallel()
	w, err := load(t, "valid")
	if err != nil {
		t.Fatal(err)
	}
	ts := w.Transitions()
	if len(ts) != 22 {
		t.Fatalf("the workflow has %d transitions, want 22", len(ts))
	}
	for i, tr := range ts {
		if tr.Index != i {
			t.Errorf("transition %d has the index %d", i, tr.Index)
		}
	}
}

func TestFireTakesTheTransitionByItsIndex(t *testing.T) {
	t.Parallel()
	// The kernel decides and then fires the transition it chose; the machine
	// has no guards, so firing a later transition, such as escalate, needs no
	// decision of the earlier ones (decision 0169).
	m, s := machine(t, "review")
	ctx := context.Background()
	ts, err := m.Transitions(ctx, Result)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Fire(ctx, ts[2].Index); err != nil {
		t.Fatalf("Fire escalate: %v", err)
	}
	if s.state != "review-escalated" {
		t.Errorf("the state is %q, want review-escalated", s.state)
	}
}

func TestFireReentersAStateThatTransitionsToItself(t *testing.T) {
	t.Parallel()
	m, s := machine(t, "review-escalated")
	ctx := context.Background()
	ts, err := m.Transitions(ctx, Event(events.TypeOverrideRecorded))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Fire(ctx, ts[1].Index); err != nil {
		t.Fatalf("Fire escalate to itself: %v", err)
	}
	if s.state != "review-escalated" {
		t.Errorf("the state is %q, want review-escalated", s.state)
	}
}

func TestFireTakesASuperstatesTransitionFromASubstate(t *testing.T) {
	t.Parallel()
	m, s := machine(t, "planning")
	ctx := context.Background()
	ts, err := m.Transitions(ctx, Event(events.TypeCancelRequested))
	if err != nil || len(ts) != 1 {
		t.Fatalf("Transitions(cancel.requested) = %v, %v", ts, err)
	}
	if err := m.Fire(ctx, ts[0].Index); err != nil {
		t.Fatalf("Fire cancel: %v", err)
	}
	if s.state != "cancelled" {
		t.Errorf("the state is %q, want cancelled", s.state)
	}
}

func TestFireRefusesATransitionOfAnotherState(t *testing.T) {
	t.Parallel()
	m, s := machine(t, "planning")
	ctx := context.Background()
	planning, err := m.Transitions(ctx, Result)
	if err != nil {
		t.Fatal(err)
	}
	s.state = "review-escalated"
	err = m.Fire(ctx, planning[0].Index)
	if err == nil || !strings.Contains(err.Error(), `"review-escalated"`) {
		t.Errorf("Fire of a transition of planning in review-escalated: %v, want an error that names the state", err)
	}
	if s.state != "review-escalated" {
		t.Errorf("the state is %q, want it unchanged", s.state)
	}
	for _, i := range []int{-1, 22} {
		if err := m.Fire(ctx, i); err == nil {
			t.Errorf("Fire(%d) succeeded, want an error", i)
		}
	}
}

func TestAFinalStateHasNoTransitions(t *testing.T) {
	t.Parallel()
	m, _ := machine(t, "done")
	ctx := context.Background()
	ts, err := m.Transitions(ctx, Event(events.TypeCancelRequested))
	if err != nil || len(ts) != 0 {
		t.Errorf("Transitions in done = %v, %v, want none", ts, err)
	}
	if err := m.Fire(ctx, 0); err == nil || !strings.Contains(err.Error(), "final") {
		t.Errorf("Fire in done: %v, want an error that says the state is final", err)
	}
}

func TestAnUnknownStateIsAnError(t *testing.T) {
	t.Parallel()
	m, _ := machine(t, "elsewhere")
	if _, err := m.Transitions(context.Background(), Result); err == nil || !strings.Contains(err.Error(), `"elsewhere"`) {
		t.Errorf("Transitions in an unknown state: %v, want an error that names it", err)
	}
}

func TestGraphIsTheDOTOfTheMachineInItsInitialState(t *testing.T) {
	t.Parallel()
	// Each transition is labeled with its trigger, the event type without
	// its dev.form31. prefix, and the Cedar action that guards it, so that
	// a change to the workflow shows up as a readable diff of the graph.
	w, err := load(t, "valid")
	if err != nil {
		t.Fatal(err)
	}
	g := w.Graph()
	for _, want := range []string{
		"digraph {",
		`init -> planning;`,
		`planning -> review [label="result / advance"];`,
		`review -> planning [label="result / retry"];`,
		`"review-escalated" -> done [label="override.recorded / planReview"];`,
		`active -> cancelled [label="cancel.requested / cancel"`,
	} {
		if !strings.Contains(g, want) {
			t.Errorf("the graph has no %q:\n%s", want, g)
		}
	}
	if w.Graph() != g {
		t.Error("Graph is not the same each time")
	}
}

// TestACheckNeedsNoTaskTextFile: the task text of a check is its task id,
// so a check's task has no text file (decision 0297), and a check that
// returns the workspace's tree may name no output message, as the archive
// step does (decision 0278).
func TestACheckNeedsNoTaskTextFile(t *testing.T) {
	t.Parallel()
	w, err := load(t, "valid-archive")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got, ok := w.Task("archive-change"); !ok || got != "archive-change" {
		t.Errorf(`Task("archive-change") = %q, %v, want the task id`, got, ok)
	}
	if got, ok := w.Task("plan"); !ok || got != "Write the plan for the change.\n" {
		t.Errorf(`Task("plan") = %q, %v, want the text of plan.md`, got, ok)
	}
}

// archiveMachine returns a machine of the valid-archive fixture for the
// archive step step, in state.
func archiveMachine(t *testing.T, step configv1alpha1.Project_ArchiveStep, state string) *Machine {
	t.Helper()
	w, err := load(t, "valid-archive")
	if err != nil {
		t.Fatal(err)
	}
	s := &storage{state: state}
	return w.NewMachine(step, s.load, s.store)
}

// TestTheMachineSkipsTheTransitionsOfAnotherArchiveStep: a transition that
// lists archive steps holds only under them, one that lists none under
// every step, and the unspecified step is after implementing (decisions
// 0278 and 0296).
func TestTheMachineSkipsTheTransitionsOfAnotherArchiveStep(t *testing.T) {
	t.Parallel()
	afterImplementing := []string{"planning:advance>archiving", "planning:escalate>planning-escalated"}
	other := []string{"planning:advance>review", "planning:escalate>planning-escalated"}
	for step, want := range map[configv1alpha1.Project_ArchiveStep][]string{
		configv1alpha1.Project_ARCHIVE_STEP_UNSPECIFIED:        afterImplementing,
		configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING: afterImplementing,
		configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE:  other,
		configv1alpha1.Project_ARCHIVE_STEP_OFF:                other,
	} {
		ts, err := archiveMachine(t, step, "planning").Transitions(t.Context(), Result)
		if err != nil {
			t.Fatal(err)
		}
		if got := summary(ts); !slices.Equal(got, want) {
			t.Errorf("under %s the transitions on result = %q, want %q", step, got, want)
		}
	}
	m := archiveMachine(t, configv1alpha1.Project_ARCHIVE_STEP_OFF, "planning")
	all := archiveMachine(t, configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING, "planning")
	ts, err := all.Transitions(t.Context(), Result)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Fire(t.Context(), ts[0].Index); err == nil || !strings.Contains(err.Error(), "ARCHIVE_STEP_OFF") {
		t.Errorf("Fire of a transition of another archive step = %v, want an error that names the step", err)
	}
}
