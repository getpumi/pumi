// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package api

import (
	"slices"
	"strings"
	"testing"

	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// oneofOf returns the oneof name of md, failing the test when there is none.
func oneofOf(t *testing.T, md protoreflect.MessageDescriptor, name string) protoreflect.OneofDescriptor {
	t.Helper()
	o := md.Oneofs().ByName(protoreflect.Name(name))
	if o == nil {
		t.Fatalf("%s has no oneof %s", md.FullName(), name)
	}
	return o
}

// oneofFieldNames returns the sorted names of the fields of o.
func oneofFieldNames(o protoreflect.OneofDescriptor) []string {
	names := []string{}
	for i := range o.Fields().Len() {
		names = append(names, string(o.Fields().Get(i).Name()))
	}
	slices.Sort(names)
	return names
}

func TestWorkflowHasANameAVersionAnInitialStateAndStates(t *testing.T) {
	t.Parallel()
	wf := (&workflowv1alpha1.Workflow{}).ProtoReflect().Descriptor()
	if got, want := string(wf.FullName()), "form31.workflow.v1alpha1.Workflow"; got != want {
		t.Errorf("the workflow message is %s, want %s (decision 0167)", got, want)
	}
	if got, want := fieldNames(wf), []string{"initial", "name", "states", "version"}; !slices.Equal(got, want) {
		t.Errorf("Workflow has %q, want %q (decision 0168)", got, want)
	}
	if states := fieldOf(t, wf, "states"); !states.IsList() || states.Message().FullName() != "form31.workflow.v1alpha1.State" {
		t.Errorf("Workflow.states is not a list of State")
	}
	for _, name := range []string{"name", "version", "initial"} {
		if f := fieldOf(t, wf, name); f.Kind() != protoreflect.StringKind || f.IsList() {
			t.Errorf("Workflow.%s is not a string", name)
		}
	}
}

func TestAStateHasANameAParentAGateAnEntryAndOrderedTransitions(t *testing.T) {
	t.Parallel()
	st := (&workflowv1alpha1.State{}).ProtoReflect().Descriptor()
	want := []string{"final", "gate", "invoke", "name", "parent", "transitions", "wait"}
	if got := fieldNames(st); !slices.Equal(got, want) {
		t.Errorf("State has %q, want %q (decision 0168)", got, want)
	}
	for _, name := range []string{"name", "parent", "gate"} {
		if f := fieldOf(t, st, name); f.Kind() != protoreflect.StringKind || f.IsList() {
			t.Errorf("State.%s is not a string", name)
		}
	}
	entry := oneofOf(t, st, "entry")
	if got, want := oneofFieldNames(entry), []string{"final", "invoke", "wait"}; !slices.Equal(got, want) || entry.IsSynthetic() {
		t.Errorf("State's entry is one of %q, want exactly one of %q (decision 0168)", got, want)
	}
	if tr := fieldOf(t, st, "transitions"); !tr.IsList() || tr.Message().FullName() != "form31.workflow.v1alpha1.Transition" {
		t.Errorf("State.transitions is not a list of Transition, which keeps the file's order (decision 0169)")
	}
}

func TestAnInvokeEntryNamesTheRoleTheKindTheTaskTheOutputMessageTheModelRoleTheComponentReturnsTreeAndItsInputs(t *testing.T) {
	t.Parallel()
	inv := (&workflowv1alpha1.Invoke{}).ProtoReflect().Descriptor()
	if got, want := fieldNames(inv), []string{"component", "coverage", "forge_action", "handoff", "head_commit", "kind", "metric_thresholds", "model_role", "narratives", "output_message", "plan_grants", "planning_output", "project_checks", "returns_tree", "review_comments", "role", "task"}; !slices.Equal(got, want) {
		t.Fatalf("Invoke has %q, want %q (decisions 0168, 0233, 0272, 0282, 0298, 0317, 0332, 0356, 0377, 0400 and 0402)", got, want)
	}
	if f := fieldOf(t, inv, "project_checks"); f.Number() != 13 {
		t.Errorf("Invoke.project_checks is field %d, want 13 (decision 0377)", f.Number())
	}
	if f := fieldOf(t, inv, "planning_output"); f.Number() != 10 {
		t.Errorf("Invoke.planning_output is field %d, want 10 (decision 0332)", f.Number())
	}
	if f := fieldOf(t, inv, "handoff"); f.Number() != 11 {
		t.Errorf("Invoke.handoff is field %d, want 11 (decision 0317)", f.Number())
	}
	for _, name := range []string{"narratives", "coverage", "planning_output", "handoff", "plan_grants", "project_checks"} {
		if f := fieldOf(t, inv, name); f.Kind() != protoreflect.BoolKind || f.IsList() {
			t.Errorf("Invoke.%s is not a bool", name)
		}
	}
	if got, want := valueNames(fieldOf(t, inv, "role").Enum()), []string{"ROLE_UNSPECIFIED", "ROLE_AGENT", "ROLE_GATE"}; !slices.Equal(got, want) {
		t.Errorf("Invoke.Role is %q, want %q", got, want)
	}
	if got, want := valueNames(fieldOf(t, inv, "kind").Enum()), []string{"KIND_UNSPECIFIED", "KIND_HARNESS", "KIND_CHECK", "KIND_EXTERNAL_ACTION"}; !slices.Equal(got, want) {
		t.Errorf("Invoke.Kind is %q, want %q", got, want)
	}
	for _, name := range []string{"task", "output_message"} {
		if f := fieldOf(t, inv, name); f.Kind() != protoreflect.StringKind || f.IsList() {
			t.Errorf("Invoke.%s is not a string", name)
		}
	}
}

// Verifies: FRG-001
func TestAnInvokeEntryNamesTheForgeAction(t *testing.T) {
	t.Parallel()
	inv := (&workflowv1alpha1.Invoke{}).ProtoReflect().Descriptor()
	if f := fieldOf(t, inv, "forge_action"); f.Number() != 16 || f.Enum() == nil || f.Enum().FullName() != "form31.harness.v1alpha1.ForgeAction.Kind" {
		t.Error("Invoke.forge_action is not a form31.harness.v1alpha1.ForgeAction.Kind with the number 16")
	}
}

// Verifies: PRS-001, RVW-001
// TestWaitCarriesOnlyTasksForAPerson: a wait says only whether the plan waits
// there for its tasks for a person (decision 0470), for an exception's
// approval, and whether the reviews are read there.
func TestWaitCarriesOnlyTasksForAPerson(t *testing.T) {
	t.Parallel()
	md := (&workflowv1alpha1.Wait{}).ProtoReflect().Descriptor()
	if got, want := fieldNames(md), []string{"exception_approval", "read_reviews", "tasks_for_a_person"}; !slices.Equal(got, want) {
		t.Fatalf("%s has %q, want %q", md.FullName(), got, want)
	}
	if f := fieldOf(t, md, "tasks_for_a_person"); f.Kind() != protoreflect.BoolKind || f.IsList() {
		t.Errorf("Wait.tasks_for_a_person is not a bool")
	}
}

// TestFinalCarriesMerged: a final state says only whether the plan has
// merged in it (decision 0197).
func TestFinalCarriesMerged(t *testing.T) {
	t.Parallel()
	md := (&workflowv1alpha1.Final{}).ProtoReflect().Descriptor()
	if got, want := fieldNames(md), []string{"merged"}; !slices.Equal(got, want) {
		t.Fatalf("Final has %q, want %q", got, want)
	}
	if f := fieldOf(t, md, "merged"); f.Kind() != protoreflect.BoolKind || f.IsList() {
		t.Errorf("Final.merged is not a bool")
	}
}

func TestATransitionHasATriggerATargetAnActionAndTheArchiveStepsItHoldsUnder(t *testing.T) {
	t.Parallel()
	tr := (&workflowv1alpha1.Transition{}).ProtoReflect().Descriptor()
	if got, want := fieldNames(tr), []string{"action", "archive_steps", "behind", "checks_pending", "conflict", "replan", "requester", "reversal", "target", "triage", "trigger"}; !slices.Equal(got, want) {
		t.Fatalf("Transition has %q, want %q (decisions 0168, 0296 and 0632)", got, want)
	}
	if f := fieldOf(t, tr, "archive_steps"); !f.IsList() || f.Enum() == nil || f.Enum().FullName() != "form31.config.v1alpha1.Project.ArchiveStep" {
		t.Errorf("Transition.archive_steps is not a list of the project's archive steps (decision 0296)")
	}
	if f := fieldOf(t, tr, "trigger"); f.Message() == nil || f.Message().FullName() != "form31.workflow.v1alpha1.Trigger" {
		t.Errorf("Transition.trigger is not a Trigger")
	}
	for _, name := range []string{"target", "action"} {
		if f := fieldOf(t, tr, name); f.Kind() != protoreflect.StringKind || f.IsList() {
			t.Errorf("Transition.%s is not a string", name)
		}
	}
}

func TestATriggerIsExactlyOneOfResultEnteredInDoubtCapReachedFailedAskedQuestionedOrAnEventType(t *testing.T) {
	t.Parallel()
	trig := (&workflowv1alpha1.Trigger{}).ProtoReflect().Descriptor()
	kind := oneofOf(t, trig, "kind")
	if got, want := oneofFieldNames(kind), []string{"asked", "cap_reached", "entered", "event", "failed", "in_doubt", "questioned", "result"}; !slices.Equal(got, want) || kind.IsSynthetic() {
		t.Fatalf("Trigger is one of %q, want exactly one of %q (decisions 0170, 0200, 0203, 0235, 0357 and 0631)", got, want)
	}
	if got, want := fieldNames(trig), oneofFieldNames(kind); !slices.Equal(got, want) {
		t.Errorf("Trigger has %q outside its oneof", got)
	}
	if f := fieldOf(t, trig, "event"); f.Kind() != protoreflect.StringKind {
		t.Errorf("Trigger.event is not a string")
	}
	for _, name := range []string{"result", "entered", "in_doubt", "cap_reached", "failed", "asked"} {
		if f := fieldOf(t, trig, name); f.Message() == nil || f.Message().Fields().Len() != 0 {
			t.Errorf("Trigger.%s is not a message with no fields", name)
		}
	}
}

// sampleWorkflow is a small workflow in protobuf text format, with comments,
// as the workflow file is written (decision 0167).
const sampleWorkflow = `
# A sample.
name: "sample"
version: "1"
initial: "planning"
states {
  name: "active"
}
states {
  name: "planning"
  parent: "active"  # Inside the superstate.
  invoke {
    role: ROLE_AGENT
    kind: KIND_HARNESS
    task: "plan"
    output_message: "form31.workflow.v1alpha1.PlanningOutput"
  }
  transitions {
    trigger { result {} }
    target: "plan review"
    action: "advance"
  }
}
states {
  name: "plan review"
  parent: "active"
  gate: "planReview"
  wait {}
  transitions {
    trigger { entered {} }
    target: "merged"
    action: "planReview"
  }
  transitions {
    trigger { event: "dev.form31.approval.recorded" }
    target: "merged"
    action: "mergeApproval"
  }
}
states {
  name: "merged"
  final {}
}
`

func TestTheSampleWorkflowParsesFromTextFormat(t *testing.T) {
	t.Parallel()
	var wf workflowv1alpha1.Workflow
	if err := prototext.Unmarshal([]byte(sampleWorkflow), &wf); err != nil {
		t.Fatal(err)
	}
	if got := len(wf.GetStates()); got != 4 {
		t.Fatalf("the sample has %d states, want 4", got)
	}
	planning := wf.GetStates()[1]
	if planning.GetInvoke().GetOutputMessage() != "form31.workflow.v1alpha1.PlanningOutput" || planning.GetParent() != "active" {
		t.Errorf("planning parsed as %v", planning)
	}
	review := wf.GetStates()[2]
	if review.GetWait() == nil || review.GetGate() != "planReview" {
		t.Errorf("plan review parsed as %v", review)
	}
	triggers := []string{}
	for _, tr := range review.GetTransitions() {
		switch k := tr.GetTrigger().GetKind().(type) {
		case *workflowv1alpha1.Trigger_Entered:
			triggers = append(triggers, "entered")
		case *workflowv1alpha1.Trigger_Event:
			triggers = append(triggers, k.Event)
		default:
			triggers = append(triggers, "other")
		}
	}
	if want := []string{"entered", "dev.form31.approval.recorded"}; !slices.Equal(triggers, want) {
		t.Errorf("plan review's triggers are %q, want %q in the file's order", triggers, want)
	}
	if wf.GetStates()[3].GetFinal() == nil {
		t.Errorf("merged is not final")
	}
}

func TestTextFormatRefusesTwoEntriesOrTwoTriggerKinds(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"entry":   `states { name: "s" wait {} final {} }`,
		"trigger": `states { name: "s" wait {} transitions { trigger { result {} entered {} } target: "s" action: "advance" } }`,
	} {
		var wf workflowv1alpha1.Workflow
		err := prototext.Unmarshal([]byte(text), &wf)
		if err == nil || !strings.Contains(err.Error(), "oneof") {
			t.Errorf("two kinds of %s: got error %v, want one about the oneof", name, err)
		}
	}
}

func TestThePlanningOutputHasDeclaredPathsAndOpenQuestionsWithAnswers(t *testing.T) {
	t.Parallel()
	out := (&workflowv1alpha1.PlanningOutput{}).ProtoReflect().Descriptor()
	if got, want := fieldNames(out), []string{"changes", "command_requests", "commands", "declared_paths", "exception_request", "no_test", "plan", "questions", "tasks_for_a_person", "title"}; !slices.Equal(got, want) {
		t.Fatalf("PlanningOutput has %q, want %q (decisions 0171, 0295, 0326, 0356 and 0470)", got, want)
	}
	c := fieldOf(t, out, "changes")
	if !c.IsList() || c.Message() == nil {
		t.Fatalf("PlanningOutput.changes is not a list of messages")
	}
	if got, want := fieldNames(c.Message()), []string{"change", "decision", "id", "part", "reason"}; !slices.Equal(got, want) {
		t.Errorf("a change has %q, want %q: its id, the part it changes, what and why, and the recorded decision it is to (decision 0326)", got, want)
	}
	if got, want := valueNames(fieldOf(t, c.Message(), "part").Enum()), []string{"PART_UNSPECIFIED", "PART_DEFINITION_OF_DONE", "PART_BACKGROUND"}; !slices.Equal(got, want) {
		t.Errorf("Change.Part is %q, want %q", got, want)
	}
	n := fieldOf(t, out, "no_test")
	if !n.IsList() || n.Message() == nil {
		t.Fatalf("PlanningOutput.no_test is not a list of messages")
	}
	if got, want := fieldNames(n.Message()), []string{"reason", "requirement_id"}; !slices.Equal(got, want) {
		t.Errorf("a requirement with no test has %q, want %q: the requirement's ID and the reason (decision 0295)", got, want)
	}
	if f := fieldOf(t, out, "declared_paths"); !f.IsList() || f.Kind() != protoreflect.StringKind {
		t.Errorf("PlanningOutput.declared_paths is not a list of strings")
	}
	q := fieldOf(t, out, "questions")
	if !q.IsList() || q.Message() == nil {
		t.Fatalf("PlanningOutput.questions is not a list of messages")
	}
	if got, want := fieldNames(q.Message()), []string{"agent_answer", "id", "text"}; !slices.Equal(got, want) {
		t.Errorf("a question has %q, want %q: each with the agent's own answer (decision 0171)", got, want)
	}
}

// Verifies: MSG-001
func TestThePlanningOutputHasATitle(t *testing.T) {
	t.Parallel()
	out := (&workflowv1alpha1.PlanningOutput{}).ProtoReflect().Descriptor()
	if f := fieldOf(t, out, "title"); f.Kind() != protoreflect.StringKind || f.IsList() || f.Number() != 10 {
		t.Errorf("PlanningOutput.title is not a string with the number 10")
	}
}

// Verifies: PRS-001
func TestThePlanningOutputListsTheTasksForAPerson(t *testing.T) {
	t.Parallel()
	out := (&workflowv1alpha1.PlanningOutput{}).ProtoReflect().Descriptor()
	p := fieldOf(t, out, "tasks_for_a_person")
	if !p.IsList() || p.Message() == nil {
		t.Fatalf("PlanningOutput.tasks_for_a_person is not a list of messages")
	}
	if got, want := fieldNames(p.Message()), []string{"task", "text"}; !slices.Equal(got, want) {
		t.Errorf("a task for a person has %q, want %q (decision 0470)", got, want)
	}
}

func TestTheSecondOpinionAnswersEachQuestion(t *testing.T) {
	t.Parallel()
	out := (&workflowv1alpha1.SecondOpinion{}).ProtoReflect().Descriptor()
	if got, want := fieldNames(out), []string{"answers", "command_requests", "exception_request", "points"}; !slices.Equal(got, want) {
		t.Fatalf("SecondOpinion has %q, want %q (decision 0171)", got, want)
	}
	a := fieldOf(t, out, "answers")
	if !a.IsList() || a.Message() == nil {
		t.Fatalf("SecondOpinion.answers is not a list of messages")
	}
	if got, want := fieldNames(a.Message()), []string{"agrees", "answer", "evidence", "question_id"}; !slices.Equal(got, want) {
		t.Errorf("an answer has %q, want %q: whether it agrees with the planning agent's answer (decision 0385)", got, want)
	}
	if f := fieldOf(t, a.Message(), "agrees"); f.Kind() != protoreflect.BoolKind || f.Number() != 3 {
		t.Errorf("SecondOpinion.Answer.agrees is not a bool with the number 3")
	}
}

// Verifies: BSO-005
func TestTheAnswerComparison(t *testing.T) {
	t.Parallel()
	const name = "form31.workflow.v1alpha1.AnswerComparison"
	mt, schema, err := Output(name)
	if err != nil {
		t.Fatalf("Output(%q): %v", name, err)
	}
	out := mt.Descriptor()
	if got, want := fieldNames(out), []string{"command_requests", "comparisons", "exception_request", "points"}; !slices.Equal(got, want) {
		t.Fatalf("AnswerComparison has %q, want %q (decision 0432)", got, want)
	}
	c := fieldOf(t, out, "comparisons")
	if !c.IsList() || c.Message() == nil {
		t.Fatalf("AnswerComparison.comparisons is not a list of messages")
	}
	if got, want := fieldNames(c.Message()), []string{"agree", "evidence", "question_id", "reason"}; !slices.Equal(got, want) {
		t.Errorf("a comparison has %q, want %q", got, want)
	}
	if f := fieldOf(t, c.Message(), "agree"); f.Kind() != protoreflect.BoolKind {
		t.Errorf("AnswerComparison.Comparison.agree is not a bool")
	}
	e := fieldOf(t, c.Message(), "evidence")
	if !e.IsList() || e.Message() == nil || e.Message().FullName() != "form31.harness.v1alpha1.Evidence" {
		t.Errorf("AnswerComparison.Comparison.evidence is not a list of form31.harness.v1alpha1.Evidence")
	}
	p := fieldOf(t, out, "points")
	if !p.IsList() || p.Message() == nil || p.Message().FullName() != "form31.harness.v1alpha1.Point" {
		t.Errorf("AnswerComparison.points is not a list of form31.harness.v1alpha1.Point")
	}
	if !bundleHasProperty(t, name, schema, "points") {
		t.Errorf("the JSON Schema of %s has no property points", name)
	}
}

// Verifies: EXC-007, EXC-010
func TestTheWorkflowSchemaHasRequestersAndApprovals(t *testing.T) {
	t.Parallel()
	tr := (&workflowv1alpha1.Transition{}).ProtoReflect().Descriptor()
	if f := fieldOf(t, tr, "requester"); f.Kind() != protoreflect.BoolKind || f.IsList() {
		t.Errorf("Transition.requester is not a bool (decision 0434)")
	}
	w := (&workflowv1alpha1.Wait{}).ProtoReflect().Descriptor()
	if f := fieldOf(t, w, "exception_approval"); f.Kind() != protoreflect.BoolKind || f.IsList() {
		t.Errorf("Wait.exception_approval is not a bool (decision 0434)")
	}
}

// Verifies: CIR-004
func TestTheWorkflowSchemaHasChecksPending(t *testing.T) {
	t.Parallel()
	tr := (&workflowv1alpha1.Transition{}).ProtoReflect().Descriptor()
	if f := fieldOf(t, tr, "checks_pending"); f.Kind() != protoreflect.BoolKind || f.IsList() || f.Number() != 7 {
		t.Errorf("Transition.checks_pending is not a bool with the number 7")
	}
}

// Verifies: UPD-008
func TestTheWorkflowSchemaHasBehindAndConflict(t *testing.T) {
	t.Parallel()
	tr := (&workflowv1alpha1.Transition{}).ProtoReflect().Descriptor()
	for name, number := range map[string]protoreflect.FieldNumber{"behind": 8, "conflict": 9} {
		if f := fieldOf(t, tr, name); f.Kind() != protoreflect.BoolKind || f.IsList() || f.Number() != number {
			t.Errorf("Transition.%s is not a bool with the number %d", name, number)
		}
	}
}

// Verifies: UPD-002, UPD-003
func TestTheUpdateOutputHasTheTrunkCommitTreeAndConflicts(t *testing.T) {
	t.Parallel()
	mt, schema, err := Output("form31.forge.v1alpha1.Update")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := fieldNames(mt.Descriptor()), []string{"conflicts", "trunk_commit", "trunk_tree"}; !slices.Equal(got, want) {
		t.Errorf("Update has %q, want %q", got, want)
	}
	conflict := fieldOf(t, mt.Descriptor(), "conflicts").Message()
	if got, want := fieldNames(conflict), []string{"in_base", "in_plan", "in_trunk", "markers", "path"}; !slices.Equal(got, want) {
		t.Errorf("Update.Conflict has %q, want %q", got, want)
	}
	if !bundleHasProperty(t, "form31.forge.v1alpha1.Update", schema, "trunkCommit") {
		t.Errorf("the JSON Schema of Update has no property trunkCommit")
	}
}

// Verifies: CIR-005
func TestTheForgeSectionHasACheckInterval(t *testing.T) {
	t.Parallel()
	forge := (&configv1alpha1.Forge{}).ProtoReflect().Descriptor()
	f := fieldOf(t, forge, "check_interval")
	if f.Number() != 6 || f.Message() == nil || f.Message().FullName() != "google.protobuf.Duration" {
		t.Errorf("Forge.check_interval is not a google.protobuf.Duration with the number 6")
	}
}

// Verifies: RVW-008, RVW-009, RVW-010, MSG-005
func TestTheReviewSchema(t *testing.T) {
	t.Parallel()
	forge := (&configv1alpha1.Forge{}).ProtoReflect().Descriptor()
	if f := fieldOf(t, forge, "reviewers"); !f.IsMap() || f.Number() != 7 {
		t.Error("Forge.reviewers is not a map with the number 7")
	}
	if f := fieldOf(t, forge, "identities"); !f.IsMap() || f.Number() != 8 ||
		f.MapKey().Kind() != protoreflect.StringKind || f.MapValue().Kind() != protoreflect.StringKind {
		t.Error("Forge.identities is not a map from string to string with the number 8")
	}
	approval := (&eventsv1alpha1.ApprovalRecorded{}).ProtoReflect().Descriptor()
	if got, want := fieldNames(approval), []string{"answer", "comment", "invocation", "line_comments", "person", "review", "tree"}; !slices.Equal(got, want) {
		t.Errorf("ApprovalRecorded has %q, want %q", got, want)
	}
	if got, want := fieldNames(fieldOf(t, approval, "line_comments").Message()), []string{"author", "body", "id", "line", "lines", "path", "start_line"}; !slices.Equal(got, want) {
		t.Errorf("LineComment has %q, want %q", got, want)
	}
	for name, fields := range map[string][]string{
		"form31.forge.v1alpha1.Reviews":              {"head_commit", "pull_request", "reviews"},
		"form31.forge.v1alpha1.CommentPosted":        {"id", "url"},
		"form31.workflow.v1alpha1.FollowUpProposals": {"proposals"},
	} {
		mt, _, err := Output(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := fieldNames(mt.Descriptor()); !slices.Equal(got, fields) {
			t.Errorf("%s has %q, want %q", name, got, fields)
		}
	}
}

// Verifies: RVS-005
func TestTheWorkflowSchemaHasReversals(t *testing.T) {
	t.Parallel()
	tr := (&workflowv1alpha1.Transition{}).ProtoReflect().Descriptor()
	if f := fieldOf(t, tr, "reversal"); f.Kind() != protoreflect.BoolKind || f.IsList() {
		t.Errorf("Transition.reversal is not a bool (decision 0429)")
	}
}

// Verifies: ARB-002
func TestTheArbitrationOutputs(t *testing.T) {
	t.Parallel()
	for name, fields := range map[string][]string{
		"form31.workflow.v1alpha1.ArbitrationCase":      {"claim", "points"},
		"form31.workflow.v1alpha1.ArbitrationChallenge": {"points", "summary"},
		"form31.workflow.v1alpha1.ArbitrationRuling":    {"points", "reason", "ruling"},
	} {
		mt, schema, err := Output(name)
		if err != nil {
			t.Errorf("Output(%q): %v", name, err)
			continue
		}
		if got := fieldNames(mt.Descriptor()); !slices.Equal(got, fields) {
			t.Errorf("%s has %q, want %q", name, got, fields)
		}
		f := fieldOf(t, mt.Descriptor(), "points")
		if !f.IsList() || f.Message() == nil || f.Message().FullName() != "form31.harness.v1alpha1.Point" {
			t.Errorf("%s.points is not a list of form31.harness.v1alpha1.Point", name)
		}
		if !bundleHasProperty(t, name, schema, "points") {
			t.Errorf("the JSON Schema of %s has no property points", name)
		}
	}
	ruling := fieldOf(t, (&workflowv1alpha1.ArbitrationRuling{}).ProtoReflect().Descriptor(), "ruling")
	want := []string{"RULING_UNSPECIFIED", "RULING_FOR_THE_WORK", "RULING_AGAINST_THE_WORK"}
	if got := valueNames(ruling.Enum()); !slices.Equal(got, want) {
		t.Errorf("ArbitrationRuling.Ruling is %q, want %q", got, want)
	}
}

func TestTheOutputMessagesRoundTripThroughProtojson(t *testing.T) {
	t.Parallel()
	for _, m := range []proto.Message{
		&workflowv1alpha1.PlanningOutput{
			Plan:          "Add the loader.",
			DeclaredPaths: []string{"internal/kernel/workflow/**"},
			Questions:     []*workflowv1alpha1.PlanningOutput_Question{{Id: "q1", Text: "Which order?", AgentAnswer: "File order."}},
			NoTest:        []*workflowv1alpha1.PlanningOutput_NoTest{{RequirementId: "WFL-001", Reason: "The golden cases show it."}},
			Changes: []*workflowv1alpha1.PlanningOutput_Change{
				{Id: "c1", Part: workflowv1alpha1.PlanningOutput_Change_PART_BACKGROUND, Change: "Name the loader.", Reason: "It is unclear.", Decision: "0277"},
			},
		},
		&workflowv1alpha1.SecondOpinion{Answers: []*workflowv1alpha1.SecondOpinion_Answer{{QuestionId: "q1", Answer: "File order."}}},
		&workflowv1alpha1.AnswerComparison{Comparisons: []*workflowv1alpha1.AnswerComparison_Comparison{{QuestionId: "q1", Agree: true, Reason: "Both say file order."}}},
		&workflowv1alpha1.PlanReviewOutput{
			Verdict: workflowv1alpha1.PlanReviewOutput_VERDICT_PASS,
			Reason:  "The requirements serve the narrative.",
			Agreements: []*workflowv1alpha1.PlanReviewOutput_Agreement{
				{ChangeId: "c1", Agrees: true, Reason: "It follows the narrative."},
			},
		},
		&workflowv1alpha1.NarrativesCheckOutput{
			NarrativesValid:      &factsv1alpha1.NarrativesValid{Tree: "t1", SpecAdapterVersion: "1", Value: true},
			ChangeNarrative:      "A plan starts from a story.",
			CapabilityNarratives: map[string]string{"plan-requirements": "A plan writes its requirements."},
		},
		&workflowv1alpha1.RefinementCheckOutput{
			Verdict: workflowv1alpha1.RefinementCheckOutput_VERDICT_SEND_BACK,
			Reason:  "A sub-narrative contradicts the epic narrative.",
			Findings: []*workflowv1alpha1.RefinementCheckOutput_Finding{{
				Kind: workflowv1alpha1.RefinementCheckOutput_Finding_KIND_CONTRADICTION,
				Quotes: []*workflowv1alpha1.RefinementCheckOutput_Quote{
					{Part: workflowv1alpha1.RefinementCheckOutput_Quote_PART_EPIC_NARRATIVE, Text: "A person confirms the order."},
					{Part: workflowv1alpha1.RefinementCheckOutput_Quote_PART_SUB_NARRATIVE, SubNarrative: "Start plans", Text: "Plans start at once."},
				},
				PlanCouldNot: "Decide whether a plan waits for a person.",
			}},
			Notes: []string{"The term track is not defined."},
		},
		&workflowv1alpha1.RefiningOutput{
			Plans: []*workflowv1alpha1.RefiningOutput_Plan{
				{Plan: "start-plans", Title: "Start plans", Reason: "It comes first."},
				{Plan: "confirm-order", Title: "Confirm the order", DependsOn: []string{"start-plans"}, Reason: "It needs the plans."},
			},
			Reason: "Each sub-narrative is one change.",
		},
	} {
		roundTrip(t, m)
	}
}

// roundTrip writes m as protojson, reads it back into a new message of its
// type, and fails the test when the two differ, as the runner parses an
// invocation's output (decision 0160).
func roundTrip(t *testing.T, m proto.Message) {
	t.Helper()
	data, err := protojson.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	back := m.ProtoReflect().New().Interface()
	if err := (protojson.UnmarshalOptions{}).Unmarshal(data, back); err != nil {
		t.Fatalf("%s: %v", m.ProtoReflect().Descriptor().FullName(), err)
	}
	if !proto.Equal(m, back) {
		t.Errorf("%s did not round-trip: %s", m.ProtoReflect().Descriptor().FullName(), data)
	}
}
