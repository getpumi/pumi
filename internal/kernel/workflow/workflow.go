// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package workflow loads the workflow file and builds the state machine
// that the kernel runs a plan on (decisions 0018 and 0166 to 0170).
//
// Load reads a workflow in protobuf text format into
// form31.workflow.v1alpha1.Workflow, reads the text file of each task it names and
// refuses a file that breaks a rule of decision 0168 or 0169. A Machine
// lists a state's transitions for a trigger and fires one of them by its
// index. It never decides and never calls the control plane: the kernel
// asks the control plane about each transition in order and fires the
// first one allowed (decision 0169).
package workflow

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"form31.dev/form31/api"
	"form31.dev/form31/api/events"
	attestationv1alpha1 "form31.dev/form31/api/gen/form31/attestation/v1alpha1"
	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	forgev1alpha1 "form31.dev/form31/api/gen/form31/forge/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	metricsv1alpha1 "form31.dev/form31/api/gen/form31/metrics/v1alpha1"
	policyv1alpha1 "form31.dev/form31/api/gen/form31/policy/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	servicev1alpha1 "form31.dev/form31/api/gen/form31/service/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/api/policy"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Trigger is what fires a transition (decision 0170): Result, Entered,
// InDoubt, CapReached, Failed or the CloudEvents type of an event, as Event
// gives it.
type Trigger string

const (
	// Result fires on the invocation.finished event of the invocation that
	// the state started.
	Result Trigger = "result"
	// Entered fires as the state is entered, for a state that only decides.
	Entered Trigger = "entered"
	// InDoubt fires when the invocation that the state started is in doubt:
	// its last lease ended with no result (decisions 0199 and 0200).
	InDoubt Trigger = "in-doubt"
	// CapReached fires instead of Result on the invocation.finished event
	// of the invocation that the state started when its outcome is cap
	// reached: the runner stopped it at its wall-time limit, or the model
	// gateway refused its calls at its token or cost cap (decisions 0203
	// and 0228).
	CapReached Trigger = "cap-reached"
	// Failed fires instead of Result on the invocation.finished event of
	// the invocation that the state started when its outcome is failed
	// (decision 0235).
	Failed Trigger = "failed"
	// Asked fires instead of Result on the invocation.finished event of the
	// agent run that the state started when the run succeeded and its output
	// asks for commands (decision 0357).
	Asked Trigger = "asked"
	// Questioned fires instead of Result on the invocation.finished event of
	// the agent run that the state started when the run succeeded and its
	// output stops with a question for a person (decision 0631).
	Questioned Trigger = "questioned"
)

// Event returns the trigger of the event type typ, such as
// events.TypeApprovalRecorded.
func Event(typ string) Trigger { return Trigger(typ) }

// Transition is one transition of the workflow.
type Transition struct {
	// Index is the transition's position among all the transitions of the
	// workflow, in file order. Machine.Fire takes it.
	Index int
	// State is the state that declares the transition, which is the state
	// the plan is in or one of its superstates.
	State string
	// Trigger is what fires the transition.
	Trigger Trigger
	// Target is the state the transition goes to.
	Target string
	// Action is the Cedar action that guards the transition.
	Action string
	// ArchiveSteps are the archive steps of the project under which the
	// transition holds, or none when it holds under every archive step
	// (decision 0296).
	ArchiveSteps []configv1alpha1.Project_ArchiveStep
	// Requester is whether the transition holds for the requester only: the
	// kernel skips it unless its target is the state whose run made the
	// plan's open request (requirement EXC-007, decision 0435).
	Requester bool
	// Reversal is whether the transition holds for a reversal only: the kernel
	// skips it unless its target is the reversed ruling's return state
	// (requirement RVS-005, decision 0429).
	Reversal bool
	// ChecksPending is whether the transition holds only while the checks are
	// pending: the kernel skips it unless the result of the state's read of the
	// check results holds a pending result or none (ci-results CIR-004).
	ChecksPending bool
	// Behind is whether the transition holds only when the head is behind: the
	// kernel skips it unless the result of the state's head state read reports
	// the head commit not up to date with the trunk (trunk-update UPD-001).
	Behind bool
	// Conflict is whether the transition holds only when the update conflicts:
	// the kernel skips it unless the result of the state's update lists
	// conflicting paths (trunk-update UPD-006).
	Conflict bool
	// Triage is whether the transition holds only when there is a comment to
	// triage: the kernel skips it unless the result of the state's read of the
	// reviews has one (review-comments RVW-009).
	Triage bool
	// Replan is whether the transition holds only for an answer that sends the
	// plan back to planning: the kernel skips it unless the escalation.resolved
	// that fires it has replan set (decision 0632).
	Replan bool
}

// ArchiveSteps are the archive steps of a project (decision 0278). A
// project that sets none archives after implementing.
var ArchiveSteps = []configv1alpha1.Project_ArchiveStep{
	configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING,
	configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE,
	configv1alpha1.Project_ARCHIVE_STEP_OFF,
}

// stepOf returns step, or after implementing for the unspecified step.
func stepOf(step configv1alpha1.Project_ArchiveStep) configv1alpha1.Project_ArchiveStep {
	if step == configv1alpha1.Project_ARCHIVE_STEP_UNSPECIFIED {
		return configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING
	}
	return step
}

// Holds reports whether the transition holds under the project's archive
// step step, where the unspecified step is after implementing (decision
// 0296).
func (t Transition) Holds(step configv1alpha1.Project_ArchiveStep) bool {
	return len(t.ArchiveSteps) == 0 || slices.Contains(t.ArchiveSteps, stepOf(step))
}

// Workflow is a loaded workflow.
type Workflow struct {
	def *workflowv1alpha1.Workflow
	// states are the states by name.
	states map[string]*workflowv1alpha1.State
	// transitions are every transition, in file order.
	transitions []Transition
	// own are the indexes of the transitions each state declares.
	own map[string][]int
	// tasks are the task texts, by task id.
	tasks map[string]string
}

// apiFiles are the protobuf files of the api module, in which an output
// message must be (decision 0168). A test checks that the list has every
// file of api/proto.
var apiFiles = []protoreflect.FileDescriptor{
	cloudeventsv1.File_io_cloudevents_v1_cloudevents_proto,
	attestationv1alpha1.File_form31_attestation_v1alpha1_attestation_proto,
	configv1alpha1.File_form31_config_v1alpha1_config_proto,
	controlplanev1alpha1.File_form31_controlplane_v1alpha1_controlplane_proto,
	controlplanev1alpha1.File_form31_controlplane_v1alpha1_view_proto,
	eventsv1alpha1.File_form31_events_v1alpha1_basis_proto,
	eventsv1alpha1.File_form31_events_v1alpha1_forge_proto,
	eventsv1alpha1.File_form31_events_v1alpha1_gates_proto,
	eventsv1alpha1.File_form31_events_v1alpha1_grants_proto,
	eventsv1alpha1.File_form31_events_v1alpha1_invocations_proto,
	eventsv1alpha1.File_form31_events_v1alpha1_leases_proto,
	eventsv1alpha1.File_form31_events_v1alpha1_models_proto,
	eventsv1alpha1.File_form31_events_v1alpha1_people_proto,
	eventsv1alpha1.File_form31_events_v1alpha1_plans_proto,
	factsv1alpha1.File_form31_facts_v1alpha1_code_proto,
	factsv1alpha1.File_form31_facts_v1alpha1_forge_proto,
	factsv1alpha1.File_form31_facts_v1alpha1_options_proto,
	factsv1alpha1.File_form31_facts_v1alpha1_review_proto,
	factsv1alpha1.File_form31_facts_v1alpha1_workflow_proto,
	forgev1alpha1.File_form31_forge_v1alpha1_forge_proto,
	harnessv1alpha1.File_form31_harness_v1alpha1_evidence_proto,
	harnessv1alpha1.File_form31_harness_v1alpha1_harness_proto,
	metricsv1alpha1.File_form31_metrics_v1alpha1_metrics_proto,
	policyv1alpha1.File_form31_policy_v1alpha1_policy_proto,
	runnerv1alpha1.File_form31_runner_v1alpha1_runner_proto,
	servicev1alpha1.File_form31_service_v1alpha1_service_proto,
	workflowv1alpha1.File_form31_workflow_v1alpha1_outputs_proto,
	workflowv1alpha1.File_form31_workflow_v1alpha1_workflow_proto,
}

// taskID is the form of a task id, which is also the base name of its text
// file, so that an id cannot name a file outside the workflow's directory.
var taskID = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// CoreJudgingTitle and ProjectJudgingTitle are the titles of the two sections
// on judging that the kernel adds to a judge's task (decision 0447). They are
// written here, where the loader refuses a task heading that starts with one,
// and the kernel writes its headings from them.
const (
	CoreJudgingTitle    = "Form 31's judging rules"
	ProjectJudgingTitle = "The project's judging rules"
)

// judgingTitles is the alternation of the two titles, for judgingHeading and
// JudgingTitle. It also matches the forms a reader takes for the same words:
// a typographic apostrophe and more than one space or tab between the words.
var judgingTitles = "(?:" + titlePattern(CoreJudgingTitle) + "|" + titlePattern(ProjectJudgingTitle) + ")"

// titlePattern returns the regular expression of title, with each apostrophe
// also matching a typographic one and each space any run of spaces and tabs.
func titlePattern(title string) string {
	return strings.NewReplacer("'", "['’]", " ", `[ \t]+`).Replace(regexp.QuoteMeta(title))
}

// JudgingTitle matches a text that names either title, in any case, which a
// project's judging rule may not do (decision 0447).
var JudgingTitle = regexp.MustCompile(`(?i)` + judgingTitles)

// judgingHeading matches a Markdown heading, of any level, whose text starts
// with the title of Form 31's judging rules or of the project's, in any case: an
// ATX heading, or a line with the title that an underline of = or - follows,
// with no blank line between. The kernel adds those sections to a judge's task
// itself, so a task text may not have one of its own (JRL-005, decision 0447).
var judgingHeading = regexp.MustCompile(`(?im)^ {0,3}(?:#{1,6}[ \t]+[*_]*` + judgingTitles + `|` +
	`[*_]*` + judgingTitles + `.*\n(?:.*[^ \t\r\n].*\n)*? {0,3}(?:=+|-+)[ \t\r]*$)`)

// taskHeader is the SPDX header that every task text file starts with
// (decision 0068). It is not part of the task's text.
const taskHeader = "<!--\nSPDX-License-Identifier: Apache-2.0\nSPDX-FileCopyrightText: The Form 31 Authors\n-->\n"

// Load reads the workflow file at name in fsys and the text of each task it
// names that a state other than a check starts, the file <task>.md in the
// same directory, and checks the workflow. The text of a check's task is
// its task id (decision 0297). It refuses, with an error for each problem that names the
// state or transition: a duplicate or unknown state, a parent cycle, a
// state that cannot be reached from the initial state, a state that is not
// final and has no transitions, a Cedar action that form31.cedarschema does
// not declare, an output message that the api module does not have, a
// task with no text file, an unknown trigger, and a trigger whose last
// transition in a state is not always allowed (decisions 0168 and 0169).
// A transition may list the archive steps it holds under (decision 0296);
// the loader refuses an unknown or repeated step, and checks the last
// transition of each trigger and the triggers a state must declare under
// each archive step. A check may name no output message (decision 0278);
// the narratives, the coverage report, the planning output and the handoff
// document are only for an agent run, and a task is either a check's or
// another state's (decisions 0297 and 0298).
// It also refuses what the machine could not run: a state with no entry, a
// transition with no trigger, an invocation with no role or kind, a
// harness with no model role or another kind of component with one, a
// harness or an external action that sets returns_tree (decision 0282), a
// superstate that does more than wait or that a transition or the initial
// state names, a final state with transitions, a result or in-doubt
// trigger in a state that starts no invocation, an in-doubt trigger in a
// state that starts a check, which runs again, and a state that starts an
// agent run or an external action with no transition on in-doubt
// (decision 0200). It accepts the trigger asked only in a state that starts a
// harness, and refuses it in any other state, naming the state; a state that
// starts a harness need not declare it (decision 0357). It refuses a task text
// with a Markdown heading that starts with the title of a section on judging,
// which the kernel adds itself, naming the state and the task (JRL-005,
// decision 0447).
func Load(fsys fs.FS, name string) (*Workflow, error) {
	src, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, fmt.Errorf("cannot read the workflow: %w", err)
	}
	def := &workflowv1alpha1.Workflow{}
	if err := prototext.Unmarshal(src, def); err != nil {
		return nil, fmt.Errorf("cannot parse the workflow %s: %w", name, err)
	}
	w, problems := fromDefinition(def, fsys, path.Dir(name))
	if problems != nil {
		return nil, fmt.Errorf("the workflow %s is refused: %w", name, problems)
	}
	return w, nil
}

// FromDefinition checks the workflow def, already parsed, as Load checks a
// file, and reads its task texts from the directory dir of fsys. The workflow
// keeps def, which the caller does not change afterwards.
func FromDefinition(def *workflowv1alpha1.Workflow, fsys fs.FS, dir string) (*Workflow, error) {
	w, problems := fromDefinition(def, fsys, dir)
	if problems != nil {
		return nil, fmt.Errorf("the workflow %s is refused: %w", def.GetName(), problems)
	}
	return w, nil
}

// fromDefinition is FromDefinition with the problems of the workflow not yet
// named after it.
func fromDefinition(def *workflowv1alpha1.Workflow, fsys fs.FS, dir string) (*Workflow, error) {
	l := &loader{fsys: fsys, dir: dir, def: def, checkTasks: map[string]string{}, textTasks: map[string]string{}, w: &Workflow{
		def:    def,
		states: map[string]*workflowv1alpha1.State{},
		own:    map[string][]int{},
		tasks:  map[string]string{},
	}}
	l.check()
	if err := errors.Join(l.problems...); err != nil {
		return nil, err
	}
	return l.w, nil
}

// Definition returns a copy of the workflow as the file declares it.
func (w *Workflow) Definition() *workflowv1alpha1.Workflow {
	return proto.CloneOf(w.def)
}

// Task returns the text of the task id, without its SPDX header.
func (w *Workflow) Task(id string) (string, bool) {
	text, ok := w.tasks[id]
	return text, ok
}

// Transitions returns every transition of the workflow, in file order.
func (w *Workflow) Transitions() []Transition {
	return slices.Clone(w.transitions)
}

// loader checks one workflow and collects its problems.
type loader struct {
	fsys     fs.FS
	dir      string
	def      *workflowv1alpha1.Workflow
	w        *Workflow
	problems []error
	// children are the substates of each state.
	children map[string][]string
	// checkTasks are the tasks that a check names, whose text is the task
	// id, and textTasks those that another state names, whose text is a
	// file (decision 0297), each with the first state that names it.
	checkTasks map[string]string
	textTasks  map[string]string
}

// problem records a problem.
func (l *loader) problem(format string, args ...any) {
	l.problems = append(l.problems, fmt.Errorf(format, args...))
}

// check runs every check, in an order where each can rely on the earlier
// ones: the names first, then the parents, then each state's entry and
// transitions, then reachability.
func (l *loader) check() {
	if l.def.GetName() == "" {
		l.problem("the workflow has no name")
	}
	if l.def.GetVersion() == "" {
		l.problem("the workflow has no version")
	}
	l.checkNames()
	if _, ok := l.w.states[l.def.GetInitial()]; !ok {
		l.problem("the initial state %q is unknown", l.def.GetInitial())
	}
	if !l.checkParents() {
		return
	}
	if _, ok := l.children[l.def.GetInitial()]; ok {
		l.problem("the initial state %q is a superstate; the initial state must be a state with no substates", l.def.GetInitial())
	}
	for _, s := range l.def.GetStates() {
		l.checkEntry(s)
	}
	for _, s := range l.def.GetStates() {
		l.checkTransitions(s)
	}
	if len(l.problems) == 0 {
		l.checkReachable()
	}
}

// checkNames indexes the states by name and refuses a state with no name
// or one declared more than once.
func (l *loader) checkNames() {
	for i, s := range l.def.GetStates() {
		switch _, dup := l.w.states[s.GetName()]; {
		case s.GetName() == "":
			l.problem("state %d has no name", i+1)
		case dup:
			l.problem("state %q is declared more than once", s.GetName())
		default:
			l.w.states[s.GetName()] = s
		}
	}
}

// checkParents refuses an unknown parent and a parent cycle, and records
// the substates of each state. It reports whether the parents are sound,
// since the later checks walk them.
func (l *loader) checkParents() bool {
	sound := true
	l.children = map[string][]string{}
	for _, s := range l.def.GetStates() {
		p := s.GetParent()
		if p == "" {
			continue
		}
		if _, ok := l.w.states[p]; !ok {
			l.problem("state %q has the unknown parent %q", s.GetName(), p)
			sound = false
			continue
		}
		l.children[p] = append(l.children[p], s.GetName())
	}
	if !sound {
		return false
	}
	for _, s := range l.def.GetStates() {
		seen := map[string]bool{}
		for at := s.GetName(); at != ""; at = l.w.states[at].GetParent() {
			if seen[at] {
				l.problem("state %q is in or below a parent cycle", s.GetName())
				sound = false
				break
			}
			seen[at] = true
		}
	}
	return sound
}

// checkEntry checks what s does on entry, and reads the text of the task
// of an invocation.
func (l *loader) checkEntry(s *workflowv1alpha1.State) {
	name := s.GetName()
	_, super := l.children[name]
	switch e := s.GetEntry().(type) {
	case nil:
		l.problem("state %q has no entry: it must invoke, wait or be final", name)
	case *workflowv1alpha1.State_Wait:
		l.checkReadReviews(s, e.Wait)
	case *workflowv1alpha1.State_Final:
		if super {
			l.problem("state %q is a superstate and final; a superstate only waits", name)
		}
	case *workflowv1alpha1.State_Invoke:
		if super {
			l.problem("state %q is a superstate and starts an invocation; a superstate only waits", name)
		}
		l.checkInvoke(name, e.Invoke)
	}
}

// ReadReviewsTask is the task of the reads of the reviews that a wait state
// with read_reviews starts (review-comments RVW-001).
const ReadReviewsTask = "read-reviews"

// checkReadReviews checks read_reviews on the wait w of s, and reads the text
// of the reads' task. It refuses it on a state with no gate and on a wait for
// a person's tasks or an exception's approval (review-comments RVW-012).
func (l *loader) checkReadReviews(s *workflowv1alpha1.State, w *workflowv1alpha1.Wait) {
	if !w.GetReadReviews() {
		return
	}
	name := s.GetName()
	if s.GetGate() == "" {
		l.problem("state %q sets read_reviews and has no gate (review-comments RVW-012)", name)
	}
	if w.GetTasksForAPerson() {
		l.problem("state %q sets read_reviews and tasks_for_a_person; a wait that reads the reviews waits for no person's tasks (review-comments RVW-012)", name)
	}
	if w.GetExceptionApproval() {
		l.problem("state %q sets read_reviews and exception_approval; a wait that reads the reviews waits for no exception's approval (review-comments RVW-012)", name)
	}
	l.readTask(name, ReadReviewsTask, false)
}

// checkReviewComments refuses review_comments on a state that does not start a
// harness (review-comments RVW-012).
func (l *loader) checkReviewComments(state string, inv *workflowv1alpha1.Invoke) {
	if inv.GetReviewComments() && inv.GetKind() != workflowv1alpha1.Invoke_KIND_HARNESS {
		l.problem("state %q starts a %s and sets review_comments, which only an agent run gets (review-comments RVW-012)", state, kindName(inv.GetKind()))
	}
}

// checkInvoke checks the invocation that state starts.
func (l *loader) checkInvoke(state string, inv *workflowv1alpha1.Invoke) {
	if inv.GetRole() == workflowv1alpha1.Invoke_ROLE_UNSPECIFIED {
		l.problem("state %q starts an invocation with no role", state)
	}
	if inv.GetKind() == workflowv1alpha1.Invoke_KIND_UNSPECIFIED {
		l.problem("state %q starts an invocation with no kind", state)
	}
	l.checkOutputAndInputs(state, inv)
	l.checkProjectChecks(state, inv)
	l.checkMetricThresholds(state, inv)
	l.checkHeadCommit(state, inv)
	l.checkForgeAction(state, inv)
	l.checkReviewComments(state, inv)
	switch harness := inv.GetKind() == workflowv1alpha1.Invoke_KIND_HARNESS; {
	case harness && inv.GetModelRole() == "":
		l.problem("state %q starts a harness and names no model role (decision 0233)", state)
	case !harness && inv.GetModelRole() != "":
		l.problem("state %q starts a %s and names the model role %q, which only an agent run has (decision 0233)", state, kindName(inv.GetKind()), inv.GetModelRole())
	}
	switch check := inv.GetKind() == workflowv1alpha1.Invoke_KIND_CHECK; {
	case check && inv.GetComponent() == "":
		l.problem("state %q starts a check and names no component, by which the configuration names its program (decision 0272)", state)
	case !check && inv.GetComponent() != "":
		l.problem("state %q starts a %s and names the component %q, which only a check has (decision 0272)", state, kindName(inv.GetKind()), inv.GetComponent())
	case !check && inv.GetReturnsTree():
		l.problem("state %q starts a %s and sets returns_tree, which only a check sets (decision 0282)", state, kindName(inv.GetKind()))
	}
	l.readTask(state, inv.GetTask(), inv.GetKind() == workflowv1alpha1.Invoke_KIND_CHECK)
}

// checkOutputAndInputs checks the output message of the invocation that
// state starts, which a check may leave out, as the archive step, whose
// result carries the workspace's tree and no output (decision 0278), and
// the narratives and the coverage report, which only an agent run gets
// (decision 0298).
func (l *loader) checkOutputAndInputs(state string, inv *workflowv1alpha1.Invoke) {
	check := inv.GetKind() == workflowv1alpha1.Invoke_KIND_CHECK
	if (!check || inv.GetOutputMessage() != "") && !hasMessage(inv.GetOutputMessage()) {
		l.problem("state %q expects the output message %q, which the api module does not have", state, inv.GetOutputMessage())
	}
	if inv.GetKind() == workflowv1alpha1.Invoke_KIND_HARNESS {
		return
	}
	if inv.GetNarratives() {
		l.problem("state %q starts a %s and sets narratives, which only an agent run gets (decision 0298)", state, kindName(inv.GetKind()))
	}
	if inv.GetCoverage() {
		l.problem("state %q starts a %s and sets coverage, which only an agent run gets (decision 0298)", state, kindName(inv.GetKind()))
	}
	if inv.GetPlanningOutput() {
		l.problem("state %q starts a %s and sets planning_output, which only an agent run gets (decision 0332)", state, kindName(inv.GetKind()))
	}
	if inv.GetHandoff() {
		l.problem("state %q starts a %s and sets handoff, which only an agent run gets (decision 0322)", state, kindName(inv.GetKind()))
	}
	if inv.GetPlanGrants() {
		l.problem("state %q starts a %s and sets plan_grants, which only an agent run gets (decision 0356)", state, kindName(inv.GetKind()))
	}
}

// checkProjectChecks refuses project_checks on a state that does not start a
// check (decision 0377).
func (l *loader) checkProjectChecks(state string, inv *workflowv1alpha1.Invoke) {
	if inv.GetProjectChecks() && inv.GetKind() != workflowv1alpha1.Invoke_KIND_CHECK {
		l.problem("state %q starts a %s and sets project_checks, which only a check sets (decision 0377)", state, kindName(inv.GetKind()))
	}
}

// checkMetricThresholds refuses metric_thresholds on a state that does not
// start a check (metrics MTR-006).
func (l *loader) checkMetricThresholds(state string, inv *workflowv1alpha1.Invoke) {
	if inv.GetMetricThresholds() && inv.GetKind() != workflowv1alpha1.Invoke_KIND_CHECK {
		l.problem("state %q starts a %s and sets metric_thresholds, which only a check sets (metrics MTR-006)", state, kindName(inv.GetKind()))
	}
}

// checkHeadCommit refuses head_commit on a state that does not start a check
// (merge gates MRG-004).
func (l *loader) checkHeadCommit(state string, inv *workflowv1alpha1.Invoke) {
	if inv.GetHeadCommit() && inv.GetKind() != workflowv1alpha1.Invoke_KIND_CHECK {
		l.problem("state %q starts a %s and sets head_commit, which only a check sets (merge gates MRG-004)", state, kindName(inv.GetKind()))
	}
}

// checkForgeAction refuses an external action with no forge_action, or whose
// output message is not its action's, and forge_action on any other kind
// (forge-adapter FRG-003).
func (l *loader) checkForgeAction(state string, inv *workflowv1alpha1.Invoke) {
	action := inv.GetForgeAction()
	if inv.GetKind() != workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION {
		if action != harnessv1alpha1.ForgeAction_KIND_UNSPECIFIED {
			l.problem("state %q starts a %s and sets forge_action, which only an external action sets (forge-adapter FRG-003)", state, kindName(inv.GetKind()))
		}
		return
	}
	switch want, ok := api.ForgeOutput(action); {
	case !ok:
		l.problem("state %q starts an external action with no forge_action that the forge adapter knows: it sets %v (forge-adapter FRG-003)", state, action)
	case inv.GetOutputMessage() != want:
		l.problem("state %q starts the forge action %v, whose output message is %q, and expects %q (forge-adapter FRG-003)", state, action, want, inv.GetOutputMessage())
	}
}

// kindName names a kind of component in a problem.
func kindName(k workflowv1alpha1.Invoke_Kind) string {
	switch k {
	case workflowv1alpha1.Invoke_KIND_HARNESS:
		return "harness"
	case workflowv1alpha1.Invoke_KIND_CHECK:
		return "check"
	case workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION:
		return "external action"
	case workflowv1alpha1.Invoke_KIND_UNSPECIFIED:
		return "component of no kind"
	}
	return k.String()
}

// hasMessage reports whether name is the full name of a message in a file
// of the api module.
func hasMessage(name string) bool {
	full := protoreflect.FullName(name)
	if !full.IsValid() {
		return false
	}
	for _, fd := range apiFiles {
		if findMessage(fd.Messages(), full) {
			return true
		}
	}
	return false
}

// findMessage reports whether ms or a message nested in them is named full.
func findMessage(ms protoreflect.MessageDescriptors, full protoreflect.FullName) bool {
	for i := range ms.Len() {
		m := ms.Get(i)
		if m.FullName() == full || findMessage(m.Messages(), full) {
			return true
		}
	}
	return false
}

// readTask reads the text file of task, which state names. The text of a
// check's task, when check is true, is the task id, and it has no file
// (decision 0297).
func (l *loader) readTask(state, task string, check bool) {
	if !taskID.MatchString(task) {
		l.problem("state %q names the task %q, which is not an id of lowercase letters, digits and hyphens", state, task)
		return
	}
	if check {
		if other, ok := l.textTasks[task]; ok {
			l.problem("state %q starts a check with the task %q, which state %q, that is not a check, also names; a check's task text is its task id (decision 0297)", state, task, other)
			return
		}
		if _, ok := l.checkTasks[task]; !ok {
			l.checkTasks[task] = state
		}
		l.w.tasks[task] = task
		return
	}
	if other, ok := l.checkTasks[task]; ok {
		l.problem("state %q names the task %q, which state %q starts as a check; a check's task text is its task id (decision 0297)", state, task, other)
		return
	}
	if _, ok := l.textTasks[task]; !ok {
		l.textTasks[task] = state
	}
	if _, ok := l.w.tasks[task]; ok {
		return
	}
	file := path.Join(l.dir, task+".md")
	b, err := fs.ReadFile(l.fsys, file)
	if err != nil {
		l.problem("state %q names the task %q, which has no text file %s: %w", state, task, file, err)
		return
	}
	text := string(bytes.TrimPrefix(b, []byte(taskHeader)))
	if judgingHeading.MatchString(text) {
		l.problem("state %q names the task %q, whose text has a heading of the judging rules; the kernel adds those sections itself, and a task cannot replace them (decision 0447)", state, task)
	}
	l.w.tasks[task] = text
}

// triggerOf returns the trigger of tr, or an error for one that is not
// result, entered, in doubt, cap reached, failed, asked, questioned or an event
// type.
func triggerOf(tr *workflowv1alpha1.Trigger) (Trigger, error) {
	switch k := tr.GetKind().(type) {
	case *workflowv1alpha1.Trigger_Result:
		return Result, nil
	case *workflowv1alpha1.Trigger_Entered:
		return Entered, nil
	case *workflowv1alpha1.Trigger_InDoubt:
		return InDoubt, nil
	case *workflowv1alpha1.Trigger_CapReached:
		return CapReached, nil
	case *workflowv1alpha1.Trigger_Failed:
		return Failed, nil
	case *workflowv1alpha1.Trigger_Asked:
		return Asked, nil
	case *workflowv1alpha1.Trigger_Questioned:
		return Questioned, nil
	case *workflowv1alpha1.Trigger_Event:
		if !slices.Contains(events.Types(), k.Event) {
			return "", fmt.Errorf("has the unknown trigger %q, which is not result, entered, in-doubt, cap-reached, failed, asked, questioned or an event type", k.Event)
		}
		return Event(k.Event), nil
	default:
		return "", errors.New("has no trigger")
	}
}

// checkTransitions checks the transitions of s and adds them to the
// workflow.
func (l *loader) checkTransitions(s *workflowv1alpha1.State) {
	name := s.GetName()
	_, final := s.GetEntry().(*workflowv1alpha1.State_Final)
	inv, invokes := s.GetEntry().(*workflowv1alpha1.State_Invoke)
	switch {
	case final && len(s.GetTransitions()) > 0:
		l.problem("state %q is final and has transitions", name)
	case !final && len(s.GetTransitions()) == 0:
		l.problem("state %q is not final and has no transitions", name)
	}
	var invoke *workflowv1alpha1.Invoke
	if invokes {
		invoke = inv.Invoke
	}
	check := invoke.GetKind() == workflowv1alpha1.Invoke_KIND_CHECK
	// last holds, under each archive step, the index of the last transition
	// of each trigger that holds under it (decision 0296).
	last := map[configv1alpha1.Project_ArchiveStep]map[Trigger]int{}
	for _, step := range ArchiveSteps {
		last[step] = map[Trigger]int{}
	}
	for i, t := range s.GetTransitions() {
		at := fmt.Sprintf("state %q, transition %d", name, i+1)
		trig := l.checkTransition(at, t, invoke)
		if trig == InDoubt && check {
			l.problem("%s is triggered by %q, but the state starts a check, which runs again when it is in doubt (decision 0200)", at, InDoubt)
		}
		steps := l.checkArchiveSteps(at, t)
		tr := Transition{
			Index: len(l.w.transitions), State: name, Trigger: trig, Target: t.GetTarget(), Action: t.GetAction(), ArchiveSteps: steps,
			Requester: t.GetRequester(), Reversal: t.GetReversal(), ChecksPending: t.GetChecksPending(),
			Behind: t.GetBehind(), Conflict: t.GetConflict(), Triage: t.GetTriage(), Replan: t.GetReplan(),
		}
		l.checkChecksPending(at, tr, invoke)
		l.checkBehindAndConflict(at, tr, invoke)
		l.checkTriage(at, tr, invoke)
		markLast(last, tr, i)
		l.w.own[name] = append(l.w.own[name], len(l.w.transitions))
		l.w.transitions = append(l.w.transitions, tr)
	}
	problems := &stepProblems{}
	for _, step := range ArchiveSteps {
		if invokes {
			l.checkRequired(problems, step, name, check, last[step])
		}
		checkLast(problems, step, s, last[step])
	}
	problems.report(l)
}

// checkChecksPending refuses checks_pending on the transition tr, which at
// names, unless it is on result and its state, which starts inv, starts an
// external action with the forge action check results (ci-results CIR-004).
func (l *loader) checkChecksPending(at string, tr Transition, inv *workflowv1alpha1.Invoke) {
	if !tr.ChecksPending {
		return
	}
	reads := inv.GetKind() == workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION && inv.GetForgeAction() == harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS
	if tr.Trigger != Result || !reads {
		l.problem("%s sets checks_pending, which only a transition on %q of a state that reads the check results, an external action with the forge action check results, may set (ci-results CIR-004)", at, Result)
	}
}

// checkBehindAndConflict refuses behind on the transition tr, which at names,
// unless it is on result and its state, which starts inv, starts an external
// action that reads the head state, and conflict unless it is on result and
// the state's external action is the update (trunk-update UPD-008).
func (l *loader) checkBehindAndConflict(at string, tr Transition, inv *workflowv1alpha1.Invoke) {
	external := inv.GetKind() == workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION
	if tr.Behind && (tr.Trigger != Result || !external || inv.GetForgeAction() != harnessv1alpha1.ForgeAction_KIND_HEAD_STATE) {
		l.problem("%s sets behind, which only a transition on %q of a state that reads the head state, an external action with the forge action head state, may set (trunk-update UPD-008)", at, Result)
	}
	if tr.Conflict && (tr.Trigger != Result || !external || inv.GetForgeAction() != harnessv1alpha1.ForgeAction_KIND_UPDATE) {
		l.problem("%s sets conflict, which only a transition on %q of a state whose external action is the update, the forge action update, may set (trunk-update UPD-008)", at, Result)
	}
}

// checkTriage refuses triage on the transition tr, which at names, unless it
// is on result and its state, which starts inv, starts an external action that
// reads the reviews (review-comments RVW-012).
func (l *loader) checkTriage(at string, tr Transition, inv *workflowv1alpha1.Invoke) {
	reads := inv.GetKind() == workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION && inv.GetForgeAction() == harnessv1alpha1.ForgeAction_KIND_REVIEWS
	if tr.Triage && (tr.Trigger != Result || !reads) {
		l.problem("%s sets triage, which only a transition on %q of a state that reads the reviews, an external action with the forge action reviews, may set (review-comments RVW-012)", at, Result)
	}
}

// markLast records the transition tr, at index i of its state, as the
// last of its trigger under each archive step it holds under.
func markLast(last map[configv1alpha1.Project_ArchiveStep]map[Trigger]int, tr Transition, i int) {
	if tr.Trigger == "" {
		return
	}
	for _, step := range ArchiveSteps {
		if tr.Holds(step) {
			last[step][tr.Trigger] = i
		}
	}
}

// checkLast records a problem under step for each trigger of s whose last
// transition under step, at the index that last holds, is not always
// allowed (decision 0169).
func checkLast(problems *stepProblems, step configv1alpha1.Project_ArchiveStep, s *workflowv1alpha1.State, last map[Trigger]int) {
	always := policy.AlwaysAllowed()
	for _, i := range slices.Sorted(maps.Values(last)) {
		t := s.GetTransitions()[i]
		if !slices.Contains(always, t.GetAction()) {
			trig, _ := triggerOf(t.GetTrigger())
			problems.add(step, fmt.Sprintf("state %q, transition %d is the last transition on %q and is guarded by %q, which is not always allowed; the last must be one of %q, so that the plan always has a move (decision 0169)",
				s.GetName(), i+1, trig, t.GetAction(), always))
		}
	}
}

// stepProblems collects problems by the archive steps under which each
// holds, in the order they are first found.
type stepProblems struct {
	order []string
	steps map[string][]configv1alpha1.Project_ArchiveStep
}

// add records the problem p under step.
func (p *stepProblems) add(step configv1alpha1.Project_ArchiveStep, problem string) {
	if p.steps == nil {
		p.steps = map[string][]configv1alpha1.Project_ArchiveStep{}
	}
	if _, ok := p.steps[problem]; !ok {
		p.order = append(p.order, problem)
	}
	p.steps[problem] = append(p.steps[problem], step)
}

// report reports each problem to l, once, with the archive steps under
// which it holds when it does not hold under every one (decision 0296).
func (p *stepProblems) report(l *loader) {
	for _, problem := range p.order {
		steps := p.steps[problem]
		if len(steps) == len(ArchiveSteps) {
			l.problem("%s", problem)
			continue
		}
		names := make([]string, len(steps))
		for i, step := range steps {
			names[i] = step.String()
		}
		l.problem("%s, under the archive steps %s (decision 0296)", problem, strings.Join(names, ", "))
	}
}

// checkArchiveSteps checks the archive steps that the transition t, which
// at names, lists, and returns them: each a known step other than the
// unspecified one, and each once (decision 0296).
func (l *loader) checkArchiveSteps(at string, t *workflowv1alpha1.Transition) []configv1alpha1.Project_ArchiveStep {
	steps := t.GetArchiveSteps()
	for i, step := range steps {
		switch {
		case !slices.Contains(ArchiveSteps, step):
			l.problem("%s lists the archive step %s, which is not one of %v (decision 0296)", at, step, ArchiveSteps)
		case slices.Contains(steps[:i], step):
			l.problem("%s lists the archive step %s more than once", at, step)
		}
	}
	return slices.Clone(steps)
}

// checkRequired refuses a state that starts an invocation, a check when
// check is true, and lacks a transition on a trigger it must declare:
// in_doubt for an agent run or an external action (decision 0200), and
// cap_reached and failed for any invocation (decisions 0203 and 0235). last
// holds the triggers of its transitions.
func (l *loader) checkRequired(p *stepProblems, step configv1alpha1.Project_ArchiveStep, name string, check bool, last map[Trigger]int) {
	if _, ok := last[InDoubt]; !check && !ok {
		p.add(step, fmt.Sprintf("state %q starts an agent run or an external action and has no transition on %q; its invocation may be in doubt (decision 0200)", name, InDoubt))
	}
	if _, ok := last[CapReached]; !ok {
		p.add(step, fmt.Sprintf("state %q starts an invocation and has no transition on %q; its invocation may reach a cap of its budget (decision 0203)", name, CapReached))
	}
	if _, ok := last[Failed]; !ok {
		p.add(step, fmt.Sprintf("state %q starts an invocation and has no transition on %q; its invocation may fail (decision 0235)", name, Failed))
	}
}

// checkTransition checks the transition t, which at names, of a state
// that starts the invocation inv, or none when inv is nil, and returns its
// trigger, or "" when it has none that is known. The triggers asked and
// questioned are only for a state that starts a harness (decisions 0357 and
// 0631), and replan only for a transition on escalation.resolved (decision
// 0632).
func (l *loader) checkTransition(at string, t *workflowv1alpha1.Transition, inv *workflowv1alpha1.Invoke) Trigger {
	trig, err := triggerOf(t.GetTrigger())
	if err != nil {
		l.problem("%s %w", at, err)
	}
	invokes := inv != nil
	if (trig == Result || trig == InDoubt || trig == CapReached || trig == Failed) && !invokes {
		l.problem("%s is triggered by %q, but the state starts no invocation", at, trig)
	}
	l.checkHarnessTrigger(at, trig, inv)
	if t.GetReplan() && trig != Event(events.TypeEscalationResolved) {
		l.problem("%s sets replan, but only a transition on %s may set it (decision 0632)", at, events.TypeEscalationResolved)
	}
	if _, ok := l.w.states[t.GetTarget()]; !ok {
		l.problem("%s goes to the unknown state %q", at, t.GetTarget())
	} else if _, super := l.children[t.GetTarget()]; super {
		l.problem("%s goes to the superstate %q; a transition goes to a state with no substates", at, t.GetTarget())
	}
	if !slices.Contains(policy.Actions(), t.GetAction()) {
		l.problem("%s is guarded by the Cedar action %q, which form31.cedarschema does not declare", at, t.GetAction())
	}
	return trig
}

// checkHarnessTrigger refuses the trigger trig of the transition that at names,
// of a state that starts the invocation inv, or none when inv is nil, when it is
// asked or questioned and the state starts no harness (decisions 0357 and
// 0631).
func (l *loader) checkHarnessTrigger(at string, trig Trigger, inv *workflowv1alpha1.Invoke) {
	if (trig != Asked && trig != Questioned) || inv.GetKind() == workflowv1alpha1.Invoke_KIND_HARNESS {
		return
	}
	what := "starts no harness"
	if inv != nil {
		what = "starts a " + kindName(inv.GetKind()) + ", not a harness"
	}
	decision := "0357"
	if trig == Questioned {
		decision = "0631"
	}
	l.problem("%s is triggered by %q, but the state %s, and only a state that starts a harness may have it (decision %s)", at, trig, what, decision)
}

// checkReachable refuses a state that cannot be reached from the initial
// state. A plan in a state is also in each of its superstates, so their
// transitions apply as well, and a superstate is reached when one of its
// substates is.
func (l *loader) checkReachable() {
	reached := map[string]bool{}
	queue := []string{l.def.GetInitial()}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		if reached[at] {
			continue
		}
		reached[at] = true
		for s := at; s != ""; s = l.w.states[s].GetParent() {
			reached[s] = true
			for _, i := range l.w.own[s] {
				queue = append(queue, l.w.transitions[i].Target)
			}
		}
	}
	for _, s := range l.def.GetStates() {
		if !reached[s.GetName()] {
			l.problem("state %q cannot be reached from the initial state %q", s.GetName(), l.def.GetInitial())
		}
	}
}

// Checks returns the component names of the checks that the states start,
// sorted, each once (decision 0272). The configuration must name a program
// for each of them.
func (w *Workflow) Checks() []string {
	var checks []string
	for _, s := range w.def.GetStates() {
		if c := s.GetInvoke().GetComponent(); c != "" && !slices.Contains(checks, c) {
			checks = append(checks, c)
		}
	}
	slices.Sort(checks)
	return checks
}

// MeasuringChecks returns the component names of the checks that the states
// start only with metric_thresholds set, sorted, each once. Such a check
// measures the code, and the configuration needs a program for it only when
// the level sets a metric threshold (metrics MTR-005 and MTR-006). A component
// that one state starts without the flag is not among them.
func (w *Workflow) MeasuringChecks() []string {
	var measuring, plain []string
	for _, s := range w.def.GetStates() {
		inv := s.GetInvoke()
		c := inv.GetComponent()
		switch {
		case c == "":
		case inv.GetMetricThresholds():
			if !slices.Contains(measuring, c) {
				measuring = append(measuring, c)
			}
		default:
			if !slices.Contains(plain, c) {
				plain = append(plain, c)
			}
		}
	}
	measuring = slices.DeleteFunc(measuring, func(c string) bool { return slices.Contains(plain, c) })
	slices.Sort(measuring)
	return measuring
}

// StartsExternalActions reports whether any state starts an external action,
// which needs the configuration to name a forge adapter (forge-adapter
// FRG-002).
func (w *Workflow) StartsExternalActions() bool {
	return slices.ContainsFunc(w.def.GetStates(), func(s *workflowv1alpha1.State) bool {
		return s.GetInvoke().GetKind() == workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION
	})
}

// ModelRoles returns the model roles that the states that start a harness
// name, sorted, each once (decision 0233). The configuration of the model
// gateway must map each of them.
func (w *Workflow) ModelRoles() []string {
	var roles []string
	for _, s := range w.def.GetStates() {
		if r := s.GetInvoke().GetModelRole(); r != "" && !slices.Contains(roles, r) {
			roles = append(roles, r)
		}
	}
	slices.Sort(roles)
	return roles
}
