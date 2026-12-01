// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	configv1alpha1 "getpumi.dev/pumi/api/gen/pumi/config/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/kernel/workflow"
)

// Project is the project section of the configuration (decision 0250).
type Project struct {
	// Commands are the commands that run the project's checks.
	Commands []string
	// Conventions are the files that hold the project's conventions, such
	// as AGENTS.md, relative to the root of the repository.
	Conventions []string
	// ProtectedPaths are the project's protected path patterns.
	ProtectedPaths []string
	// ArchiveStep is where the spec adapter archives the plan's change
	// (decision 0278). The plan moves only on the workflow's transitions
	// that hold under it, and ARCHIVE_STEP_UNSPECIFIED counts as after
	// implementing (decision 0296).
	ArchiveStep configv1alpha1.Project_ArchiveStep
}

// The output messages whose content the kernel keeps for the tasks: the
// planning output's declared paths and reasons for having no test, the
// spec check's narratives and the coverage report (decisions 0250, 0279,
// 0280 and 0295).
var (
	planningOutput        = (&workflowv1alpha1.PlanningOutput{}).ProtoReflect().Descriptor().FullName()
	specCheckOutput       = (&workflowv1alpha1.SpecCheckOutput{}).ProtoReflect().Descriptor().FullName()
	narrativesCheckOutput = (&workflowv1alpha1.NarrativesCheckOutput{}).ProtoReflect().Descriptor().FullName()
	coverageReport        = (&workflowv1alpha1.CoverageReport{}).ProtoReflect().Descriptor().FullName()
	// refiningOutput is the output of the writing of a refinement plan's
	// changes, whose task gets the agreement line (decision 0342).
	refiningOutput = (&workflowv1alpha1.RefiningOutput{}).ProtoReflect().Descriptor().FullName()
)

// personSource is the start of the source of an event that a person
// appended, followed by the person (decision 0208).
const personSource = "/person/"

// planReviewAction is the Cedar action of the transitions that a plan fires
// when plan review lets it go on to implementing (decision 0328).
const planReviewAction = "planReview"

// fixedPaths returns the path patterns that an agent run of the plan may not
// write once plan review has passed the plan: the requirements of the plan's
// change, in the spec deltas under openspec/changes/<plan>/specs/ (decision
// 0328). It returns none before that.
func (r *planRun) fixedPaths() []string {
	if !r.reviewed {
		return nil
	}
	return []string{"openspec/changes/" + r.plan + "/specs/**"}
}

// followReview records that the plan fired a planReview transition, which
// the kernel finds by the transition's from-state, trigger and to-state in
// the workflow, so that it also finds one fired before a restart (decision
// 0328).
func (k *kernel) followReview(tf *eventsv1alpha1.TransitionFired) {
	r, ok := k.plans[tf.GetPlan()]
	if !ok || r.refinement {
		return
	}
	for _, t := range k.cfg.Workflow.Transitions() {
		if t.Action == planReviewAction && t.Target == tf.GetToState() && string(t.Trigger) == tf.GetTrigger() && k.inState(tf.GetFromState(), t.State) {
			r.reviewed = true
			return
		}
	}
}

// inState reports whether the plan's state is declared, or one of its
// superstates is.
func (k *kernel) inState(state, declared string) bool {
	for at := state; at != ""; at = k.states[at].GetParent() {
		if at == declared {
			return true
		}
	}
	return false
}

// followOutput keeps what the tasks need of the output of res, when res is
// the result of a plan's invocation whose document names one of the output
// messages above. The latest output of each kind replaces the one before:
// the declared paths and the reasons for having no test of the planning
// output (decisions 0171 and 0295), the narratives of the spec check,
// which a person's change to a narrative runs again (decision 0279), and
// the coverage report (decision 0294).
func (k *kernel) followOutput(res *eventsv1alpha1.InvocationResult) error {
	r, ok := k.invocations[res.GetInvocation()]
	doc := k.documents[res.GetInvocation()]
	if !ok || doc == nil || res.GetOutput() == "" {
		return nil
	}
	if k.followAsk(res, doc) {
		return nil
	}
	parse := func(m proto.Message, what string) error {
		if err := protojson.Unmarshal([]byte(res.GetOutput()), m); err != nil {
			return fmt.Errorf("the %s of %s does not parse: %w", what, res.GetInvocation(), err)
		}
		return nil
	}
	switch protoreflect.FullName(doc.GetOutputMessage()) {
	case planningOutput:
		var out workflowv1alpha1.PlanningOutput
		if err := parse(&out, "planning output"); err != nil {
			return err
		}
		r.declared, r.noTest, r.planned = out.GetDeclaredPaths(), out.GetNoTest(), true
		r.planText, r.changes = out.GetPlan(), out.GetChanges()
		r.commands, r.commandsBy = out.GetCommands(), res.GetInvocation()
	case specCheckOutput:
		var out workflowv1alpha1.SpecCheckOutput
		if err := parse(&out, "spec check's output"); err != nil {
			return err
		}
		r.narratives = &out
		// The gate denies a spec.valid that is false, missing or for another
		// tree than the check's (decision 0300), so the next planning task
		// gets the findings in each case.
		v := out.GetSpecValid()
		r.specFailed = !v.GetValue() || v.GetTree() != doc.GetInput().GetTree()
		r.findings = out.GetFindings()
	case narrativesCheckOutput:
		var out workflowv1alpha1.NarrativesCheckOutput
		if err := parse(&out, "narratives check's output"); err != nil {
			return err
		}
		r.doorNarratives = &out
	case coverageReport:
		var out workflowv1alpha1.CoverageReport
		if err := parse(&out, "coverage report"); err != nil {
			return err
		}
		r.coverage = &out
	}
	return nil
}

// followAsk records the request of res, the result of the invocation whose
// document is doc, and reports true when the output of an agent run asks for
// commands. Such an output is a request, and the rest of it is only as far as
// the work got, so the plan keeps none of it (decision 0357, requirement
// ASK-004).
func (k *kernel) followAsk(res *eventsv1alpha1.InvocationResult, doc *runnerv1alpha1.Invocation) bool {
	if doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_AGENT_RUN {
		return false
	}
	asked := commandRequestsOf(doc.GetOutputMessage(), res.GetOutput())
	if len(asked) == 0 {
		return false
	}
	k.asks[res.GetInvocation()] = &ask{commands: asked}
	return true
}

// ask is the request of an agent run whose output asks for commands: the
// commands it lists, the model role and state of the run, and the commands that
// cannot be granted, with the reasons (decision 0357).
type ask struct {
	commands []*harnessv1alpha1.CommandRequest
	role     string
	state    string
	refused  []refusedCommand
}

// commandAsker is what every agent output message that can ask for commands
// has: the field command_requests (requirement ASK-001).
type commandAsker interface {
	GetCommandRequests() []*harnessv1alpha1.CommandRequest
}

// commandRequestsOf returns the command requests that the output out, of the
// message named message, lists, or none when the message has none or the output
// does not parse, which the kernel's other readers report where they need it.
func commandRequestsOf(message, out string) []*harnessv1alpha1.CommandRequest {
	mt, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName(message))
	if err != nil {
		return nil
	}
	m := mt.New().Interface()
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal([]byte(out), m); err != nil {
		return nil
	}
	if a, ok := m.(commandAsker); ok {
		return a.GetCommandRequests()
	}
	return nil
}

// canAskIn reports whether an output message has the field command_requests.
func canAskIn(message string) bool {
	mt, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName(message))
	return err == nil && mt.Descriptor().Fields().ByName("command_requests") != nil
}

// canAsk reports whether the workflow has a transition on asked that holds
// under the project's archive step, declared by state or by one of its
// superstates (requirements ASK-003 and ASK-010).
func (r *planRun) canAsk(state string) bool {
	for _, t := range r.wf.Transitions() {
		if t.Trigger != workflow.Asked || !t.Holds(r.k.cfg.Project.ArchiveStep) {
			continue
		}
		for at := state; at != ""; at = r.states[at].GetParent() {
			if at == t.State {
				return true
			}
		}
	}
	return false
}

// stopToAsk records that the agent run invocation, which ran in state and
// succeeded with an output that asks for commands, stopped: the model role and
// state of its request, the commands that cannot be granted, which are refused
// to the run's model role, and, when its result carried the tree tree (has is
// true), the stopped run whose tree the rerun of its state starts from. It
// leaves the plan's tree and an earlier stopped run as they are otherwise. The
// kernel does this when it follows the run's invocation.finished, so that it
// does it again after a restart (requirements ASK-008 and ASK-010).
func (r *planRun) stopToAsk(a *ask, invocation, state, tree string, has bool) {
	a.role, a.state = r.k.documents[invocation].GetModelRole(), state
	a.refused = r.unaskable(a, state)
	for _, f := range a.refused {
		r.refuseRole(a.role, f)
	}
	if has {
		r.stopped = &stoppedRun{
			invocation: invocation, tree: tree, outcome: eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, state: state, asked: true,
		}
	}
}

// refuseRole records that the command f was refused to the runs of the model
// role, unless it is already recorded with the same reason, and takes the
// command from the commands that a person allowed to the role, so that a
// later no wins over an earlier yes (requirement ASK-009).
func (r *planRun) refuseRole(role string, f refusedCommand) {
	r.roleAllowed[role] = slices.DeleteFunc(r.roleAllowed[role], func(c string) bool { return c == f.command })
	if !slices.Contains(r.roleRefused[role], f) {
		r.roleRefused[role] = append(r.roleRefused[role], f)
	}
}

// allowRole records that a person allowed the commands to the runs of the
// model role for the rest of the plan, each exactly as written, and drops them
// from the commands refused to the role.
func (r *planRun) allowRole(role string, commands []*eventsv1alpha1.GrantRequested_Command) {
	for _, c := range commands {
		if !slices.Contains(r.roleAllowed[role], c.GetCommand()) {
			r.roleAllowed[role] = append(r.roleAllowed[role], c.GetCommand())
		}
		r.roleRefused[role] = slices.DeleteFunc(r.roleRefused[role], func(f refusedCommand) bool { return f.command == c.GetCommand() })
	}
}

// grantRole gives the document of an agent run of the model role the commands
// that a person allowed to the role's runs, after the commands it already has,
// without repeats, and the tool for running commands when it lacks it
// (requirement ASK-007). The write paths, other tools and network stay.
func (r *planRun) grantRole(doc *runnerv1alpha1.Invocation, role string) {
	allowed := r.roleAllowed[role]
	if len(allowed) == 0 {
		return
	}
	caps := proto.CloneOf(doc.GetCapabilities())
	if caps == nil {
		caps = &harnessv1alpha1.Capabilities{}
	}
	for _, c := range allowed {
		if !slices.Contains(caps.Commands, c) {
			caps.Commands = append(caps.Commands, c)
		}
	}
	if !slices.Contains(caps.Tools, harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS) {
		caps.Tools = append(caps.Tools, harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS)
	}
	doc.Capabilities = caps
}

// unaskable returns the commands of the request a that cannot be granted, each
// with its reason: all of them when the state of the run has no transition on
// asked, and otherwise each that is not one simple command (requirement
// ASK-010).
func (r *planRun) unaskable(a *ask, state string) []refusedCommand {
	var out []refusedCommand
	seen := map[string]bool{}
	for _, c := range a.commands {
		name := c.GetCommand()
		if seen[name] {
			continue
		}
		seen[name] = true
		switch {
		case !r.canAsk(state):
			out = append(out, refusedCommand{command: name, reason: "the state " + state + " cannot stop to ask for commands: it has no transition on asked"})
		case !SimpleCommand(name):
			out = append(out, refusedCommand{command: name, reason: notSimpleRequestReason})
		}
	}
	return out
}

// projectSection returns the project section of the task of an agent run
// of the plan with the input tree tree (decision 0250): the project's
// commands, its convention files, with each that tree does not hold named
// as missing, its protected paths and the plan's declared paths.
func (r *planRun) projectSection(ctx context.Context, tree string) (string, error) {
	p := r.k.cfg.Project
	conventions := make([]string, 0, len(p.Conventions))
	for _, path := range p.Conventions {
		has, err := r.k.cfg.HasFile(ctx, tree, path)
		if err != nil {
			return "", fmt.Errorf("cannot read whether the input tree %s holds the convention file %s: %w", tree, path, err)
		}
		item := "`" + path + "`"
		if !has {
			item += ": missing, the input tree has no such file"
		}
		conventions = append(conventions, item)
	}
	declared := []string{"none yet: the plan has not declared its paths"}
	if r.planned {
		declared = quoted(r.declared)
	}
	var b strings.Builder
	b.WriteString("## The project\n")
	list(&b, "The commands that run the project's checks:", quoted(p.Commands))
	list(&b, "The files that hold the project's conventions:", conventions)
	list(&b, "The protected paths, which no change may touch:", quoted(p.ProtectedPaths))
	list(&b, "The plan's declared paths, the only paths its change may touch:", declared)
	return b.String(), nil
}

// narrativesSection returns the section of the task of an agent run that
// asks for the narratives (decisions 0271, 0279 and 0298): the narrative of
// the plan's change and those of the capabilities it touches, by name,
// each as a quotation.
//
// The narratives come from the plan's last narratives check, the door, so
// that an agent's edit of a Purpose while planning does not change what plan
// review and the audit treat as the final authority (decision 0333). A plan
// with no door check output, as on a workflow with no door state, takes them
// from the last spec check.
func (r *planRun) narrativesSection() string {
	var b strings.Builder
	b.WriteString("## The narratives\n\nThe narrative is the final authority when the spec can be read more than one way.\n")
	var change string
	var caps map[string]string
	switch {
	case r.doorNarratives != nil:
		change, caps = r.doorNarratives.GetChangeNarrative(), r.doorNarratives.GetCapabilityNarratives()
	case r.narratives != nil:
		change, caps = r.narratives.GetChangeNarrative(), r.narratives.GetCapabilityNarratives()
	default:
		b.WriteString("\n- none yet: the spec check has not given them\n")
		return b.String()
	}
	quote(&b, "The narrative of the plan's change:", change)
	for _, name := range slices.Sorted(maps.Keys(caps)) {
		quote(&b, "The narrative of the capability `"+name+"`:", caps[name])
	}
	return b.String()
}

// findingsSection returns the section of the task of a planning invocation
// after the spec gate failed the change as planning left it (decision 0318):
// each finding of the spec check's last result, or none given (decision
// 0331).
func (r *planRun) findingsSection() string {
	var b strings.Builder
	b.WriteString("## The spec gate's findings\n")
	items := make([]string, 0, len(r.findings))
	for _, f := range r.findings {
		if f = strings.Join(strings.Fields(f), " "); f != "" {
			items = append(items, f)
		}
	}
	if len(items) == 0 {
		items = []string{"none given"}
	}
	list(&b, "The spec gate failed the change as the last planning left it. Fix each finding in the change, then report the plan again:", items)
	return b.String()
}

// earlierWorkSection returns the section that ends the task of an agent run
// that starts from a stopped invocation's tree: it names the invocation,
// says how it ended and tells the agent to continue its work (decision 0348).
func earlierWorkSection(s *stoppedRun) string {
	how := "failed"
	switch {
	case s.asked:
		how = "stopped to ask for commands"
	case s.outcome == eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED:
		how = "reached a cap of its budget"
	}
	var b strings.Builder
	b.WriteString("## Earlier work\n")
	b.WriteString("\nThe invocation " + s.invocation + " of this state " + how + " and left its work in your workspace. Continue that work rather than start over.\n")
	return b.String()
}

// planningOutputSection returns the section of the task of an agent run that
// asks for the planning output (decisions 0326 and 0332): the plan, the
// declared paths and each change of the plan's last planning output, with its
// id, the part it changes, what and why, and the recorded decision it is to,
// or none.
func (r *planRun) planningOutputSection() string {
	var b strings.Builder
	b.WriteString("## The planning output\n")
	if !r.planned {
		b.WriteString("\n- none yet: the plan has no planning output\n")
		return b.String()
	}
	quote(&b, "The plan:", r.planText)
	list(&b, "The declared paths:", quoted(r.declared))
	items := make([]string, 0, len(r.changes))
	for _, c := range r.changes {
		items = append(items, describeChange(c))
	}
	list(&b, "The plan's changes to its rough definition of done and to its background, each to be answered by its id:", items)
	commands := make([]string, 0, len(r.commands))
	for _, c := range r.commands {
		commands = append(commands, describeCommand(c))
	}
	if len(commands) == 0 {
		commands = []string{"none: the plan lists no commands beyond the project's checks"}
	}
	list(&b, "The commands the plan's work needs beyond the project's checks, each with its reason and the task that uses it (decision 0356):", commands)
	return b.String()
}

// describeCommand returns one line about the command c of a planning output:
// the command, its reason and the task that uses it, with what is missing said
// as missing (decision 0356).
func describeCommand(c *workflowv1alpha1.PlanningOutput_Command) string {
	item := "`" + c.GetCommand() + "`: "
	if reason := strings.Join(strings.Fields(c.GetReason()), " "); reason != "" {
		item += "reason: " + reason
	} else {
		item += "no reason given"
	}
	if task := strings.TrimSpace(c.GetTask()); task != "" {
		return item + "; task: `" + task + "`"
	}
	return item + "; no task named"
}

// simpleCommandRule is the rule of one simple command, which a plan command
// and a requested command must follow (decisions 0361 and 0357).
const simpleCommandRule = "one simple command: a command name after any NAME=value assignments, no `;`, `&`, `|`, `<`, `>`, `(`, `)`, `$` or backquote outside quotes, no `$` or backquote inside double quotes, no newline and no unclosed quote"

// notSimpleReason is the reason that a command of a planning output that is
// not one simple command is refused with (decision 0361), and
// notSimpleRequestReason the reason for a command that an agent asks for
// (decision 0357).
const (
	notSimpleReason        = "a plan command must be " + simpleCommandRule
	notSimpleRequestReason = "a requested command must be " + simpleCommandRule
)

// notSimple returns the commands of the plan's last planning output that are
// not one simple command (decision 0361).
func (r *planRun) notSimple() []string {
	var out []string
	for _, c := range r.commands {
		if !SimpleCommand(c.GetCommand()) && !slices.Contains(out, c.GetCommand()) {
			out = append(out, c.GetCommand())
		}
	}
	return out
}

// refusedSection returns the section of the task of an agent run of the model
// role role that lists the commands refused to it, each with its reason, and
// whether there is any (decisions 0356, 0357 and 0361). A planning invocation,
// when planning is true, gets each command that a person refused for the plan
// and each command of the last planning output that is not one simple command,
// with the rule, and then the commands refused to its model role; another run
// gets only the commands refused to its model role, by a person's no or because
// they could not be granted.
func (r *planRun) refusedSection(role string, planning bool) (string, bool) {
	var items []string
	if planning {
		for _, f := range r.refused {
			items = append(items, refusedItem(f))
		}
		for _, c := range r.notSimple() {
			items = append(items, "`"+c+"`: "+notSimpleReason)
		}
	}
	for _, f := range r.roleRefused[role] {
		items = append(items, refusedItem(f))
	}
	if len(items) == 0 {
		return "", false
	}
	lead := "These commands were refused to you. Do the work without them and do not ask for them again:"
	if planning {
		lead = "These commands were refused for this plan. Plan the work without them and do not list them again:"
		if len(r.roleRefused[role]) > 0 {
			lead = "These commands were refused for this plan. Plan the work without them and do not list them or ask for them again:"
		}
	}
	var b strings.Builder
	b.WriteString("## Refused commands\n")
	list(&b, lead, items)
	return b.String(), true
}

// refusedItem returns the line of the refused command f: the command and the
// reason, which is a person's reason or the rule that the command broke.
func refusedItem(f refusedCommand) string {
	reason := strings.Join(strings.Fields(f.reason), " ")
	if reason == "" {
		reason = "no reason given"
	}
	return "`" + f.command + "`: " + reason
}

// handoffSection returns the section of the task of an agent run that asks for
// the handoff document (decisions 0317 and 0322): the epic narrative, the
// background and each sub-narrative by title, with its narrative, its rough
// definition of done and its Intended difference: paragraph, or none. It holds
// nothing else of the document, so that an extra section of the document does
// not reach the model (requirement NCK-006). The kernel gives the parts in the
// task text, so that no field of a message that the runner passes to the
// adapters carries them.
func (r *planRun) handoffSection() string {
	var b strings.Builder
	b.WriteString("## The handoff document\n")
	if r.handoff == nil {
		b.WriteString("\n- none yet: the plan has no handoff document\n")
		return b.String()
	}
	quote(&b, "The epic narrative:", r.handoff.GetEpicNarrative())
	quote(&b, "The background:", r.handoff.GetBackground())
	for _, s := range r.handoff.GetSubNarratives() {
		b.WriteString("\n### Sub-narrative: " + strings.Join(strings.Fields(s.GetTitle()), " ") + "\n")
		quote(&b, "Its narrative:", s.GetNarrative())
		quote(&b, "Its rough definition of done (its `Done when:` paragraph):", s.GetDoneWhen())
		quote(&b, "Its `Intended difference:` paragraph, or none:", s.GetIntendedDifference())
	}
	return b.String()
}

// writingSection returns the section of the task of the writing of a
// refinement plan's changes: the track, the person who handed the document
// over and the agreement line that ends the `## Narrative` of each change
// (decision 0342).
func (r *planRun) writingSection() string {
	var b strings.Builder
	b.WriteString("## The plans to write\n")
	b.WriteString("\nThe track: `" + r.track + "`\n")
	person := r.person
	if person == "" {
		person = "none"
	}
	b.WriteString("\nThe person who handed the document over: " + person + "\n")
	quote(&b, "The agreement line, the last line of each change's `## Narrative`:", agreementLine(r.person, r.handoff.GetHandedOverOn()))
	return b.String()
}

// agreementLine returns the agreement line of the changes that a refinement
// plan writes: the person who handed the document over and the UTC date of
// the hand-over (decision 0342).
func agreementLine(person, date string) string {
	return "Agreed by " + person + " on " + date + "."
}

// describeChange returns one line about the change c of a planning output:
// its id, the part it changes, what it is, why, and the recorded decision it
// is to. An unspecified part reads as the background (decision 0326).
func describeChange(c *workflowv1alpha1.PlanningOutput_Change) string {
	part := "background"
	if c.GetPart() == workflowv1alpha1.PlanningOutput_Change_PART_DEFINITION_OF_DONE {
		part = "definition of done"
	}
	decision := "not to a recorded decision"
	if d := strings.TrimSpace(c.GetDecision()); d != "" {
		decision = "to the recorded decision " + d
	}
	return "`" + c.GetId() + "`: " + part + ": " + strings.Join(strings.Fields(c.GetChange()), " ") +
		"; reason: " + strings.Join(strings.Fields(c.GetReason()), " ") + "; " + decision
}

// quote writes text as a quotation with its lead-in to b.
func quote(b *strings.Builder, lead, text string) {
	b.WriteString("\n" + lead + "\n\n")
	text = strings.TrimRight(text, "\n")
	if text == "" {
		text = "none"
	}
	for line := range strings.SplitSeq(text, "\n") {
		b.WriteString(strings.TrimRight("> "+line, " ") + "\n")
	}
}

// coverageSection returns the section of the task of an agent run that
// asks for the coverage report (decisions 0280, 0294, 0295 and 0298): each
// requirement of the last report with its test files and the reason that
// the last planning output gives for having no test, and the reasons for
// IDs that the report does not list.
func (r *planRun) coverageSection() string {
	var b strings.Builder
	b.WriteString("## The coverage report\n")
	if r.coverage == nil {
		b.WriteString("\n- none yet: the coverage report has not run\n")
		return b.String()
	}
	reasons := map[string]string{}
	var order []string
	for _, n := range r.noTest {
		if _, ok := reasons[n.GetRequirementId()]; !ok {
			order = append(order, n.GetRequirementId())
		}
		reasons[n.GetRequirementId()] = strings.Join(strings.Fields(n.GetReason()), " ")
	}
	var items []string
	listed := map[string]bool{}
	for _, req := range r.coverage.GetRequirements() {
		listed[req.GetId()] = true
		reason, has := reasons[req.GetId()]
		item := "`" + req.GetId() + "`: "
		switch {
		case len(req.GetTestFiles()) > 0 && has:
			item += "tested by " + strings.Join(quoted(req.GetTestFiles()), ", ") + "; the plan's reason for having no test: " + reason
		case len(req.GetTestFiles()) > 0:
			item += "tested by " + strings.Join(quoted(req.GetTestFiles()), ", ")
		case has:
			item += "no test; the plan's reason: " + reason
		default:
			item += "no test, and the plan gives no reason"
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		items = []string{"none: the change adds or modifies no requirement"}
	}
	list(&b, "Each requirement that the change adds or modifies, with the test files whose `Verifies:` line names its ID and the plan's reason for having no test. Judge each requirement with neither, and each reason:", items)
	var others []string
	for _, id := range order {
		if !listed[id] {
			others = append(others, "`"+id+"`: "+reasons[id])
		}
	}
	if len(others) > 0 {
		list(&b, "The plan gives a reason for having no test for these IDs, which the change does not add or modify:", others)
	}
	return b.String()
}

// code returns value as code.
func code(value string) string { return "`" + value + "`" }

// quoted returns each of values as code.
func quoted(values []string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = code(v)
	}
	return out
}

// list writes a list with its lead-in to b, with the item none when items
// is empty.
func list(b *strings.Builder, lead string, items []string) {
	if len(items) == 0 {
		items = []string{"none"}
	}
	b.WriteString("\n" + lead + "\n\n")
	for _, item := range items {
		b.WriteString("- " + item + "\n")
	}
}
