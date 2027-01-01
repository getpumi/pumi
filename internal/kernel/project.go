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

	configv1alpha1 "getpumi.dev/pumi/api/gen/pumi/config/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	forgev1alpha1 "getpumi.dev/pumi/api/gen/pumi/forge/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	metricsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/metrics/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/shared"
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
	// AgentEmails are the emails of the project's agent identities, which
	// the DCO check does not count as a person's sign-off (decision 0405).
	AgentEmails []string
	// JudgingRules are the project's own judging rules, one line each, which
	// every judge's task lists after Pumi's judging rules (decision 0446).
	JudgingRules []string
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
	// checkingOutput is the output of the checking states, whose findings the
	// next implementing task lists, and implementationOutput the output of
	// the implementing state, whose task lists them (decision 0375).
	checkingOutput       = (&workflowv1alpha1.CheckingOutput{}).ProtoReflect().Descriptor().FullName()
	implementationOutput = (&workflowv1alpha1.ImplementationOutput{}).ProtoReflect().Descriptor().FullName()
	// secondOpinionOutput is the output of the second opinion, whose task lists
	// the open questions and whose answers the next planning task lists, and
	// verdictOutput the output of the conformance audit, whose failing reasons
	// the next implementing task lists (requirements JDG-003, JDG-004 and
	// JDG-007).
	secondOpinionOutput = (&workflowv1alpha1.SecondOpinion{}).ProtoReflect().Descriptor().FullName()
	verdictOutput       = (&eventsv1alpha1.VerdictRecorded{}).ProtoReflect().Descriptor().FullName()
	// answerComparisonOutput is the output of the compare run, whose task lists
	// the answers to compare and whose comparisons the next planning task lists
	// (requirements BSO-004, BSO-005 and JDG-007, decision 0432).
	answerComparisonOutput = (&workflowv1alpha1.AnswerComparison{}).ProtoReflect().Descriptor().FullName()
	// planReviewOutput is the output of plan review, whose reasons the next
	// planning task lists after a review failed the plan or did not agree
	// with one of its changes (decision 0388).
	planReviewOutput = (&workflowv1alpha1.PlanReviewOutput{}).ProtoReflect().Descriptor().FullName()
	// updateOutput is the output of the update, whose trunk commit and tree
	// the plan takes as its base and whose conflicts the next implementing task
	// lists (trunk-update UPD-004 and UPD-006).
	updateOutput = (&forgev1alpha1.Update{}).ProtoReflect().Descriptor().FullName()
)

// personSource is the start of the source of an event that a person
// appended, followed by the person (decision 0208).
const personSource = "/person/"

// planReviewAction is the Cedar action of the transitions that a plan fires
// when plan review lets it go on to implementing (decision 0328).
const planReviewAction = "planReview"

// conformanceAction is the Cedar action of the conformance gate, whose last
// decision for a plan says whether the next implementing task gets the
// audit's findings (requirement JDG-003).
const conformanceAction = "conformance"

// scopeAction is the Cedar action of the scope gate, whose last decision for a
// plan says whether the next implementing task gets the paths outside the plan
// (requirement SCP-006).
const scopeAction = "scope"

// dcoAction and outsideChecksAction are the Cedar actions of the gates whose
// facts are keyed by the plan's head commit (merge gates MRG-004).
const (
	dcoAction           = "dco"
	outsideChecksAction = "outsideChecks"
)

// budgetsAction is the Cedar action of the budgets gate, whose last decision for
// a plan says whether the next implementing task gets the units over their
// thresholds (requirement MTR-009).
const budgetsAction = "budgets"

// metricsReport is the output of the metrics program, whose units over the
// level's thresholds the next implementing task lists after the budgets gate
// denied the tree (requirement MTR-009).
var metricsReport = (&metricsv1alpha1.Report{}).ProtoReflect().Descriptor().FullName()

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

// followMove records that the plan fired a planReview transition or one for a
// replan answer, which the kernel finds by the transition's from-state, trigger
// and to-state in the workflow, so that it also finds one fired before a restart
// (decisions 0328 and 0768).
func (k *kernel) followMove(tf *eventsv1alpha1.TransitionFired) {
	r, ok := k.plans[tf.GetPlan()]
	if !ok || r.refinement {
		return
	}
	for _, t := range k.cfg.Workflow.Transitions() {
		if (t.Action == planReviewAction || t.Replan) && t.Target == tf.GetToState() && string(t.Trigger) == tf.GetTrigger() && k.inState(tf.GetFromState(), t.State) {
			r.followPlanMove(t)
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
// which a person's change to a narrative runs again (decision 0279), the
// coverage report (decision 0294), and the summary and follow-ups of the
// implementation output (pull-request PUL-003), which a later implementing
// run also gets (decision 0682).
func (k *kernel) followOutput(res *eventsv1alpha1.InvocationResult) error {
	r, ok := k.invocations[res.GetInvocation()]
	doc := k.documents[res.GetInvocation()]
	if !ok || doc == nil {
		return nil
	}
	k.results[res.GetInvocation()] = res
	if res.GetOutput() == "" || k.followStop(res, doc) || k.followAsk(res, doc) || k.followNoVerdict(r, res.GetInvocation()) {
		return nil
	}
	r.useAnswer(doc)
	parse := func(m proto.Message, what string) error { return parseOutput(res, m, what) }
	switch protoreflect.FullName(doc.GetOutputMessage()) {
	case planningOutput, planReviewOutput:
		return r.followPlanning(res, protoreflect.FullName(doc.GetOutputMessage()))
	case secondOpinionOutput, answerComparisonOutput, verdictOutput:
		return r.followJudgment(res, protoreflect.FullName(doc.GetOutputMessage()))
	case specCheckOutput:
		var out workflowv1alpha1.SpecCheckOutput
		if err := parse(&out, "spec check's output"); err != nil {
			return err
		}
		r.narratives = &out
		r.followSpec(&out, doc.GetInput().GetTree())
	case checkingOutput:
		var out workflowv1alpha1.CheckingOutput
		if err := parse(&out, "checking output"); err != nil {
			return err
		}
		r.followChecks(&out, doc.GetInput().GetTree())
	case implementationOutput:
		return r.followImplementation(res)
	case updateOutput:
		return k.keepUpdate(res)
	case metricsReport:
		var out metricsv1alpha1.Report
		if err := parse(&out, "metrics report"); err != nil {
			return err
		}
		r.breaches = shared.MetricBreaches(&out, doc.GetMetricThresholds())
		r.breachesHead = r.head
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

// keepUpdate keeps the output of the update whose result is res, which the
// plan takes as its new base if the update succeeds (trunk-update UPD-004).
func (k *kernel) keepUpdate(res *eventsv1alpha1.InvocationResult) error {
	var out forgev1alpha1.Update
	if err := parseOutput(res, &out, "update"); err != nil {
		return err
	}
	k.updates[res.GetInvocation()] = &out
	return nil
}

// followImplementation keeps the summary and the follow-ups of the
// implementation output of res, in place of the last ones. An output that asks
// for commands or an exception does not come here, so it replaces neither
// (pull-request PUL-003).
func (r *planRun) followImplementation(res *eventsv1alpha1.InvocationResult) error {
	var out workflowv1alpha1.ImplementationOutput
	if err := parseOutput(res, &out, "implementation output"); err != nil {
		return err
	}
	r.summary, r.followUps = out.GetSummary(), out.GetFollowUps()
	return nil
}

// useAnswer drops the person's answer, the ruling against the work and a
// person's reversal of a ruling (requirement RVS-006) when
// the run of doc, which reported an output, is an agent run, which used them. A
// run that stopped with no output or to ask for commands, or whose verdict was
// not counted, leaves them for the run that continues its work (decision 0170,
// arbitration ARB-011).
func (r *planRun) useAnswer(doc *runnerv1alpha1.Invocation) {
	if doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_AGENT_RUN {
		r.answer, r.rework, r.reversed, r.stopQuestion = "", nil, nil, ""
	}
}

// followNoVerdict reports whether the result of the invocation of r is no
// verdict, which is left out, as for a run in doubt, and keeps its problems
// for the next run of its state (requirements EVD-004 and EVD-005).
func (k *kernel) followNoVerdict(r *planRun, invocation string) bool {
	problems := k.noVerdict(invocation)
	if len(problems) == 0 {
		return false
	}
	r.uncounted[k.requestedIn[invocation]] = problems
	return true
}

// uncountedSection returns the section of the task of the next run of the
// state after a result that was no verdict, which lists each problem of that
// result, after a blank line, or nothing for any other run (requirement
// EVD-005).
func (r *planRun) uncountedSection(state string) string {
	problems := r.uncounted[state]
	if len(problems) == 0 {
		return ""
	}
	return "\n" + findingsList("## Why Pumi did not count your last verdict",
		"Pumi checked the evidence of your last verdict and did not count it. Judge the work again, with evidence that holds:",
		problems)
}

// followPlanning keeps the output of res, the result of a planning run or of
// a plan review run, as output names. A planning output replaces the plan's
// declared paths, changes, commands and open questions, and starts the plan's
// reviews again; a plan review's output is added to them, so that the next
// planning task lists their reasons (decision 0388).
func (r *planRun) followPlanning(res *eventsv1alpha1.InvocationResult, output protoreflect.FullName) error {
	if output == planReviewOutput {
		var out workflowv1alpha1.PlanReviewOutput
		if err := parseOutput(res, &out, "plan review's output"); err != nil {
			return err
		}
		r.reviews = append(r.reviews, &out)
		return nil
	}
	var out workflowv1alpha1.PlanningOutput
	if err := parseOutput(res, &out, "planning output"); err != nil {
		return err
	}
	r.title = out.GetTitle()
	r.declared, r.noTest, r.planned = out.GetDeclaredPaths(), out.GetNoTest(), true
	// The scope gate's findings name paths outside the declared paths that
	// the output replaces, such as after a replan answer (decision 0632), so
	// they go until the next check decides the scope again.
	r.declaredSinceCheck = true
	r.tasksForAPerson = out.GetTasksForAPerson()
	// The output replaces the plan whole; an earlier change it leaves out is
	// listed as withdrawn (decision 0457).
	r.withdrawn = shared.Withdrawn(r.withdrawn, r.changes, out.GetChanges(), func(a, b *workflowv1alpha1.PlanningOutput_Change) bool {
		return proto.Equal(a, b)
	})
	r.planText, r.changes = out.GetPlan(), out.GetChanges()
	r.commands, r.commandsBy = out.GetCommands(), res.GetInvocation()
	// A new planning output starts the second opinion and the comparison again
	// (requirements BSO-004 and JDG-007).
	r.questions, r.opinion, r.comparison, r.comparisonFresh = shared.NewQuestions(out.GetQuestions(), r.asked), nil, nil, false
	r.reviews = nil
	return nil
}

// followJudgment keeps the output of res, the result of a second opinion, of a
// compare run or of a conformance audit run, as output names: the second
// opinion's answers, which the compare run's task lists, the compare run's
// comparisons, which the next planning task lists with the answers, or the
// audit's verdict with its reason, which the next implementing task lists after
// the conformance gate denied the tree (requirements BSO-004, JDG-003 and
// JDG-007). A second opinion also marks the plan's open questions as already
// asked, so that a later planning output that restates one does not ask it
// again (decision 0601).
func (r *planRun) followJudgment(res *eventsv1alpha1.InvocationResult, output protoreflect.FullName) error {
	switch output {
	case secondOpinionOutput:
		var out workflowv1alpha1.SecondOpinion
		if err := parseOutput(res, &out, "second opinion"); err != nil {
			return err
		}
		r.opinion = &out
		if r.asked == nil {
			r.asked = map[string]bool{}
		}
		shared.AddAsked(r.asked, r.questions)
		return nil
	case answerComparisonOutput:
		var out workflowv1alpha1.AnswerComparison
		if err := parseOutput(res, &out, "compare run's output"); err != nil {
			return err
		}
		r.comparison, r.comparisonFresh = &out, true
		return nil
	}
	var out eventsv1alpha1.VerdictRecorded
	if err := parseOutput(res, &out, "audit's verdict"); err != nil {
		return err
	}
	r.audit = append(r.audit, &out)
	return nil
}

// PlanningTitle returns the title that res, the result of the invocation whose
// document is doc, gives its plan, and whether it gives one: only a planning
// output that asks for nothing does. The wiring gives it to pumi branch, so
// that it reads the title that the kernel keeps (merge-message MSG-002).
func PlanningTitle(doc *runnerv1alpha1.Invocation, res *eventsv1alpha1.InvocationResult) (string, bool, error) {
	if protoreflect.FullName(doc.GetOutputMessage()) != planningOutput || res.GetOutput() == "" {
		return "", false, nil
	}
	if asked, excepted := askedBy(res, doc); len(asked) > 0 || excepted != nil {
		return "", false, nil
	}
	var out workflowv1alpha1.PlanningOutput
	if err := parseOutput(res, &out, "planning output"); err != nil {
		return "", false, err
	}
	return out.GetTitle(), true, nil
}

// UpdatedBase returns the base commit that res, the result of the invocation
// whose document is doc, gives its plan once that invocation succeeds, and
// whether it gives one: only a trunk update's does. The wiring gives it to
// pumi branch, so that its parent is that of the head commit the kernel checked
// (merge gates MRG-011, trunk-update UPD-004).
func UpdatedBase(doc *runnerv1alpha1.Invocation, res *eventsv1alpha1.InvocationResult) (string, bool, error) {
	if protoreflect.FullName(doc.GetOutputMessage()) != updateOutput || res.GetOutput() == "" {
		return "", false, nil
	}
	var out forgev1alpha1.Update
	if err := parseOutput(res, &out, "update"); err != nil {
		return "", false, err
	}
	return out.GetTrunkCommit(), true, nil
}

// parseOutput reads the output of res into m, which is what, such as the
// planning output, in the error.
func parseOutput(res *eventsv1alpha1.InvocationResult, m proto.Message, what string) error {
	if err := protojson.Unmarshal([]byte(res.GetOutput()), m); err != nil {
		return fmt.Errorf("the %s of %s does not parse: %w", what, res.GetInvocation(), err)
	}
	return nil
}

// followSpec keeps the findings of the spec check whose output is out, which
// checked the tree tree, and whether it failed the tree. The gate denies a
// spec.valid that is false, missing or for another tree than the check's
// (decision 0300), so the next planning task gets the findings in each case.
func (r *planRun) followSpec(out *workflowv1alpha1.SpecCheckOutput, tree string) {
	v := out.GetSpecValid()
	r.specFailed = !v.GetValue() || v.GetTree() != tree
	r.findings = out.GetFindings()
}

// followChecks keeps the findings of the check whose output is out, which
// checked the tree tree, and whether it failed the tree. The checks gate
// denies a verify.passed that is false or missing or for another tree than
// the check's, and a paths.protected that holds a path or is missing or for
// another tree, so the next implementing task gets the findings in each case
// (decision 0375). It also keeps the paths of the output's paths.outside, which
// the next implementing task lists after the scope gate denied the tree
// (requirement SCP-006).
func (r *planRun) followChecks(out *workflowv1alpha1.CheckingOutput, tree string) {
	v, p := out.GetVerifyPassed(), out.GetPathsProtected()
	r.checksFailed = !v.GetValue() || v.GetTree() != tree || p == nil || p.GetHeadTree() != tree || len(p.GetValue()) > 0
	r.checkFindings = out.GetFindings()
	r.outside = out.GetPathsOutside().GetValue()
	r.declaredSinceCheck = false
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

// implementersPathsSection returns the section of a planning task that
// lists the paths that the run that implements the plan may write (decision
// 0381): the write paths of the capabilities of the model role of each agent
// state of the plan's workflow that sets plan_grants, each once. A model role
// with no grant is an error that names the role, as for its own run.
func (r *planRun) implementersPathsSection() (string, error) {
	var paths []string
	for _, s := range r.wf.Definition().GetStates() {
		inv := s.GetInvoke()
		if inv == nil || !inv.GetPlanGrants() {
			continue
		}
		caps, err := r.capabilitiesOf(inv.GetModelRole())
		if err != nil {
			return "", err
		}
		for _, p := range caps.GetWritePaths() {
			if !slices.Contains(paths, p) {
				paths = append(paths, p)
			}
		}
	}
	var b strings.Builder
	b.WriteString("## The implementer's paths\n")
	list(&b, "The paths that the run that implements the plan may write; a task that changes a path outside them is for a person:", quoted(paths))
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
	// A judge that took a narrative here for a part of a handoff document
	// quoted it as one and gave no verdict (decision 0471).
	b.WriteString("Each narrative below is in a file of the tree: the change's in the change's `proposal.md`, " +
		"and a capability's in its `spec.md` under `openspec/specs/`. Quote a narrative from that file, " +
		"as a quote of a file of the judged tree; it is not a part of a handoff document.\n")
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
	return findingsList("## The spec gate's findings",
		"The spec gate failed the change as the last planning left it. Fix each finding in the change, then report the plan again:",
		r.findings)
}

// projectChecks returns what a check that asks for the project's checks is
// given: the project's check commands and protected paths, and the plan's name
// as the archived change only when the check's input tree is the tree that
// the plan's last archive step that succeeded left, and the project archives
// at all (decisions 0377 and 0378).
func (r *planRun) projectChecks(tree string) *harnessv1alpha1.ProjectChecks {
	p := r.k.cfg.Project
	pc := &harnessv1alpha1.ProjectChecks{
		CheckCommands:  slices.Clone(p.Commands),
		ProtectedPaths: slices.Clone(p.ProtectedPaths),
		// The check leaves this change's folder out when it decides whether the
		// implementation changes anything (requirement JDG-011).
		Change: r.plan,
		// The check reports the changed paths outside them as paths.outside
		// (requirement SCP-003). A plan with no planning output declares none.
		DeclaredPaths: slices.Clone(r.declared),
		// The DCO check does not count their sign-offs as a person's
		// (decision 0405).
		AgentEmails: slices.Clone(p.AgentEmails),
		// The check leaves the paths that a person's tree changed out of the
		// protected paths and of the paths outside (requirement PRS-004).
		PersonChanges: r.personChanges,
	}
	if r.isArchivedTree(tree) {
		pc.ArchivedChange = r.plan
	}
	return pc
}

// isArchivedTree reports whether tree is the tree that the plan's last
// archive step that succeeded left, and the project archives at all
// (decisions 0377 and 0378).
func (r *planRun) isArchivedTree(tree string) bool {
	return r.k.cfg.Project.ArchiveStep != configv1alpha1.Project_ARCHIVE_STEP_OFF && r.archived != "" && tree == r.archived
}

// archivedSection returns the section of the task of an agent run with the
// input tree tree that says what Pumi put in the tree, and true, when the
// tree is the one that Pumi's archive step left (SEE-003, decision 0441).
func (r *planRun) archivedSection(tree string) (string, bool) {
	if !r.isArchivedTree(tree) {
		return "", false
	}
	return "## What Pumi put in the tree\n\n" +
		"Pumi's archive step archived this plan's change in the tree before this run, with OpenSpec. " +
		"The change's folder " + code("openspec/changes/"+r.plan+"/") + " is now " +
		code("openspec/changes/archive/<date>-"+r.plan+"/") + ", with the date as YYYY-MM-DD, " +
		"and its spec deltas are applied to the living specs in " + code("openspec/specs/") + ". " +
		"Pumi did this, not the work's author: read the change in the archive folder, " +
		"do not count the archive step's output against the work, and do not undo it.\n", true
}

// reviewReasonsSection returns the section of the task of a planning run after
// plan review, and true, when a plan review since the plan's last planning
// output failed the plan or did not agree with one of its listed changes: the
// reason of each failing review, with the points that failed it (requirement
// EVD-008), and each listed change that a review did not agree with, with the
// review's reason, or none given (decision 0388). A pass whose points do not
// hold, and a review with a gaming point, count as failing (requirements
// EVD-006 and EVD-007), and an agreement with no evidence does not agree.
func (r *planRun) reviewReasonsSection() (string, bool) {
	var reasons []string
	objected := false
	for _, review := range r.reviews {
		if shared.VerdictFails(review.GetVerdict() == workflowv1alpha1.PlanReviewOutput_VERDICT_FAIL,
			review.GetVerdict() == workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, review.GetPoints()) {
			objected = true
			reasons = append(reasons, review.GetReason())
			reasons = append(reasons, shared.FailedPoints(review.GetPoints())...)
		}
		answers := map[string]*workflowv1alpha1.PlanReviewOutput_Agreement{}
		for _, a := range review.GetAgreements() {
			answers[a.GetChangeId()] = a
		}
		for _, c := range r.changes {
			a, ok := answers[c.GetId()]
			switch {
			case !ok:
				objected = true
				reasons = append(reasons, "the change "+code(c.GetId())+": plan review gave no answer")
			case !a.GetAgrees():
				objected = true
				reason := oneLine(a.GetReason())
				if reason == "" {
					reason = "no reason given"
				}
				reasons = append(reasons, "the change "+code(c.GetId())+": "+reason)
			case !shared.Agrees(a.GetAgrees(), a.GetEvidence()):
				objected = true
				reasons = append(reasons, "the change "+code(c.GetId())+": plan review agreed with no evidence, so it does not agree")
			}
		}
	}
	if !objected {
		return "", false
	}
	return findingsList("## Plan review's reasons",
		"Plan review did not agree with the plan as the last planning reported it. Address each reason in the change, then report the plan again:",
		reasons), true
}

// answerSection returns the section of the task of an agent run of the plan
// after a person answered its escalation, until an agent run reports an
// output: the person's answer (decision 0170).
func (r *planRun) answerSection() string {
	var b strings.Builder
	b.WriteString("## A person's answer\n")
	quoteAnswer(&b, r.stopQuestion, r.answer)
	return b.String()
}

// quoteAnswer writes a person's answer, after the question of the implementing
// run that it answers, unless that is empty.
func quoteAnswer(b *strings.Builder, question, answer string) {
	if question != "" {
		quote(b, "An implementing run of the plan stopped with this question for a person (decision 0631):", question)
	}
	quote(b, "The plan stopped and waited for a person, who answered as follows. Follow the answer in this run:", answer)
}

// checksFindingsSection returns the section of the task of an implementing
// run after the checks gate denied the plan's tree: each finding of the last
// checking result, or none given, as the spec gate's findings go to planning
// (decisions 0331 and 0375).
func (r *planRun) checksFindingsSection() string {
	return findingsList("## The checks' findings",
		"The checks failed the tree as the last implementing run left it. Fix each finding, then report the change again:",
		r.checkFindings)
}

// scopeFindingsSection returns the section of the task of an implementing run
// after the scope gate denied the plan's tree: each path of the last checking
// result's paths.outside, or none given (requirement SCP-006).
func (r *planRun) scopeFindingsSection() string {
	return findingsList("## The scope gate's findings",
		"The scope gate failed the tree as the last implementing run left it: it changed paths outside the plan's declared paths. Undo each change to a path outside them, then report the change again; if the plan needs one of these changes, stop with the question in the output's `stop.question` instead (decision 0631):",
		quoted(r.outside))
}

// conflictsSection returns the section of the task of an implementing run
// after an update that listed conflicting paths: each path, with what the merge
// left in its file (trunk-update UPD-006).
func (r *planRun) conflictsSection() string {
	items := make([]string, 0, len(r.conflicts))
	for _, c := range r.conflicts {
		items = append(items, code(c.GetPath())+": "+conflictLeft(c))
	}
	var b strings.Builder
	b.WriteString("## The merge of the trunk's conflicts\n")
	list(&b, "The trunk moved on, and Pumi merged it into the plan's tree. These paths conflict. Resolve each one with both sides' changes, then report the change again:", items)
	return b.String()
}

// conflictLeft says what the merge left in the file of the conflict c.
func conflictLeft(c *forgev1alpha1.Update_Conflict) string {
	if c.GetMarkers() {
		return "its file holds the merge's conflict markers, which are to be resolved with both sides' changes"
	}
	var what string
	switch {
	case c.GetInBase() && c.GetInPlan() && !c.GetInTrunk():
		what = "the plan changed it, the trunk deleted it, and its file holds the plan's side"
	case c.GetInBase() && !c.GetInPlan() && c.GetInTrunk():
		what = "the plan deleted it, the trunk changed it, and its file holds the trunk's side"
	case !c.GetInBase() && c.GetInPlan() && c.GetInTrunk():
		what = "the plan and the trunk both added it, with different content"
	default:
		what = "the plan and the trunk both changed it, in ways that do not merge"
	}
	return what + "; the merged tree holds what the merge left at the path, to be resolved with both sides' changes"
}

// budgetsFindingsSection returns the section of the task of an implementing run
// after the budgets gate denied the plan's tree: each unit of the last
// measurement with a value over a threshold, with its file, line and name, the
// metric, the value and the threshold, and each checked metric that no unit
// gives, or none given (requirement MTR-009).
func (r *planRun) budgetsFindingsSection() string {
	breaches := r.breaches
	if r.breachesHead != r.head {
		breaches = nil
	}
	items := make([]string, 0, len(breaches))
	for _, b := range breaches {
		if b.NoValue {
			items = append(items, fmt.Sprintf("%s: the report gave no value, and its threshold is %d", code(b.Metric), b.Threshold))
			continue
		}
		items = append(items, fmt.Sprintf("%s %s: %s is %d, over the threshold %d",
			code(fmt.Sprintf("%s:%d", b.File, b.Line)), code(b.Name), code(b.Metric), b.Value, b.Threshold))
	}
	if len(items) == 0 {
		return findingsList("## The budgets gate's findings",
			"The budgets gate failed the tree as the last implementing run left it, with no measurement of it to report: the metrics adapter did not measure the tree. Report the change again:",
			items)
	}
	return findingsList("## The budgets gate's findings",
		"The budgets gate failed the tree as the last implementing run left it: the metrics below are over their thresholds. Bring each value to its threshold or under, then report the change again:",
		items)
}

// auditFindingsSection returns the section of the task of an implementing run
// after the conformance gate denied the plan's tree: the reason of each failing
// verdict of the last audit round, with the points that failed it, or none
// given, as the checks' findings go to the same run (requirements JDG-003 and
// EVD-008). A pass whose points do not hold, and a verdict with a gaming
// point, count as failing (requirements EVD-006 and EVD-007).
func (r *planRun) auditFindingsSection() string {
	var reasons []string
	for _, v := range r.audit {
		if shared.VerdictFails(v.GetVerdict() == eventsv1alpha1.VerdictRecorded_VERDICT_FAIL,
			v.GetVerdict() == eventsv1alpha1.VerdictRecorded_VERDICT_PASS, v.GetPoints()) {
			reasons = append(reasons, v.GetReason())
			reasons = append(reasons, shared.FailedPoints(v.GetPoints())...)
		}
	}
	return findingsList("## The conformance audit's findings",
		"The conformance audit failed the tree as the last implementing run left it. Fix each finding, then report the change again:",
		reasons)
}

// openQuestionsSection returns the section of the task of the second opinion:
// each open question of the plan's last planning output with its id and its
// text, and the planning agent's own answer only when the level shows the
// answers (requirements JDG-004, BSO-001 and BSO-002, decision 0432). The
// second opinion is blind by default, so that its answer is its own.
func (r *planRun) openQuestionsSection() string {
	items := make([]string, 0, len(r.questions))
	for _, q := range r.questions {
		if r.k.cfg.AnswersShown {
			items = append(items, questionItem(q))
		} else {
			items = append(items, code(q.GetId())+": "+oneLine(q.GetText()))
		}
	}
	var b strings.Builder
	b.WriteString("## The open questions\n")
	list(&b, "Answer each question by its id, on your own, with your answer and the evidence for it:", items)
	return b.String()
}

// answersToCompareSection returns the section of the task of the compare run:
// each open question of the plan's last planning output with the planning
// agent's answer and the second opinion's answer with its evidence, or that the
// second opinion gave none (requirement BSO-004). The second opinion is the
// plan's last after the planning output whose result was a verdict, as no
// verdict is left out when it is followed.
func (r *planRun) answersToCompareSection() string {
	answers := r.opinionAnswers()
	items := make([]string, 0, len(r.questions))
	for _, q := range r.questions {
		item := questionItem(q)
		if a, ok := answers[q.GetId()]; ok {
			item += "; the second opinion's answer: " + oneLine(a.GetAnswer())
			for _, e := range a.GetEvidence() {
				item += "; " + evidenceLine(e)
			}
		} else {
			item += "; the second opinion gave no answer"
		}
		items = append(items, item)
	}
	var b strings.Builder
	b.WriteString("## The answers to compare\n")
	list(&b, "Say for each question, by its id, whether the two answers say the same in substance:", items)
	return b.String()
}

// secondOpinionSection returns the section of the task of a planning run after
// a compare run: each question with the planning agent's answer, the second
// opinion's answer, and whether the compare run found them to agree, as
// shared.DisagreedQuestions decides for the gate (requirements JDG-005,
// JDG-007, BSO-005, EVD-006 and EVD-007).
func (r *planRun) secondOpinionSection() string {
	answers := r.opinionAnswers()
	disagreed := shared.DisagreedQuestions(r.questions, r.opinion, r.comparison)
	items := make([]string, 0, len(r.questions))
	for _, q := range r.questions {
		item := questionItem(q)
		a, answered := answers[q.GetId()]
		if !answered {
			items = append(items, item+"; the second opinion gave no answer; they do not agree")
			continue
		}
		item += "; the second opinion's answer: " + oneLine(a.GetAnswer()) + "; they "
		if slices.Contains(disagreed, q.GetId()) {
			item += "do not "
		}
		items = append(items, item+"agree")
	}
	var b strings.Builder
	b.WriteString("## The second opinion\n")
	list(&b, "The second opinion answered each open question of your last plan, and a compare run said whether the two answers agree. Take its answers into account and plan again:", items)
	return b.String()
}

// opinionAnswers returns the answers of the plan's last second opinion by the
// id of their question; the last answer to a question is the one kept.
func (r *planRun) opinionAnswers() map[string]*workflowv1alpha1.SecondOpinion_Answer {
	answers := map[string]*workflowv1alpha1.SecondOpinion_Answer{}
	for _, a := range r.opinion.GetAnswers() {
		answers[a.GetQuestionId()] = a
	}
	return answers
}

// questionItem returns one line about the open question q: its id, its text
// and the planning agent's answer.
func questionItem(q *workflowv1alpha1.PlanningOutput_Question) string {
	return code(q.GetId()) + ": " + oneLine(q.GetText()) + "; the planning agent's answer: " + oneLine(q.GetAgentAnswer())
}

// oneLine returns text on one line, with its white space collapsed.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// findingIndent is the indent of the lines of a finding after its first: two
// spaces put them under the list item, and four more make them a block that
// Markdown shows as written.
const findingIndent = "      "

// findingsList returns a section of a task with the heading, the lead and a
// list of the findings (see findingItem), or none given when no finding has
// text.
func findingsList(heading, lead string, findings []string) string {
	items := make([]string, 0, len(findings))
	for _, f := range findings {
		if item, ok := findingItem(f); ok {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		items = []string{"none given"}
	}
	var b strings.Builder
	b.WriteString(heading + "\n")
	list(&b, lead, items)
	return b.String()
}

// findingItem returns the list item of the finding f, which keeps its line
// breaks: its first line is the item, and the lines after it, such as the
// output of a check command, are an indented block under the item. Blank
// lines at the start and end of f are left out, and a finding with no text
// gives no item.
func findingItem(f string) (string, bool) {
	lines := strings.Split(f, "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return "", false
	}
	var item strings.Builder
	item.WriteString(strings.TrimSpace(lines[0]))
	if len(lines) > 1 {
		item.WriteString("\n")
	}
	for _, line := range lines[1:] {
		item.WriteString("\n")
		if line = strings.TrimRight(line, " \t"); line != "" {
			item.WriteString(findingIndent + line)
		}
	}
	return item.String(), true
}

// earlierWorkSection returns the section that ends the task of an agent run
// that starts from a stopped invocation's tree: it names the invocation,
// says how it ended and tells the agent to continue its work (decision 0348).
func earlierWorkSection(s *stoppedRun) string {
	how := "failed"
	switch {
	case s.asked:
		how = "stopped to ask for commands"
	case s.questioned:
		how = "stopped with a question, which a person answered," + leftToDo(s.stop)
	case s.stop.GetQuestion() != "":
		how = "stopped with a question that its state cannot ask: " + s.stop.GetQuestion() + "," + leftToDo(s.stop)
	case s.stop.GetLeft() != "":
		how = "stopped with this left to do: " + s.stop.GetLeft() + ","
	case s.outcome == eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED:
		how = "reached a cap of its budget"
	}
	var b strings.Builder
	b.WriteString("## Earlier work\n")
	b.WriteString("\nThe invocation " + s.invocation + " of this state " + how + " and left its work in your workspace. Continue that work rather than start over.\n")
	return b.String()
}

// leftToDo returns the words of the earlier work section that say what the
// stop s said is left beside its question, or "" when it said nothing.
func leftToDo(s *workflowv1alpha1.Stop) string {
	if s.GetLeft() == "" {
		return ""
	}
	return " with this left to do: " + s.GetLeft() + ","
}

// planningOutputSection returns the section of the task of an agent run that
// asks for the planning output (decisions 0326 and 0332): the title as
// shared.PlanTitle gives it to the plan's head commit, saying so when that is
// not the output's title (merge-message MSG-001 and MSG-002), the plan, the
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
	r.writePlan(&b, "The plan's changes to its rough definition of done and to its background, each to be answered by its id:")
	return b.String()
}

// writePlan writes the plan's last planning output for planningOutputSection and
// for a later planning run: the title, the plan, the declared paths, each
// change under the lead changesLead, the withdrawn changes and the commands.
func (r *planRun) writePlan(b *strings.Builder, changesLead string) {
	title := shared.PlanTitle(r.title, r.plan)
	quote(b, "The title:", title)
	if title != strings.Join(strings.Fields(r.title), " ") {
		quote(b, "Pumi publishes the title above, because the planning output's title is empty or starts like a trailer. The planning output gave:", r.title)
	}
	quote(b, "The plan:", r.planText)
	list(b, "The declared paths:", quoted(r.declared))
	items := make([]string, 0, len(r.changes))
	for _, c := range r.changes {
		items = append(items, describeChange(c))
	}
	list(b, changesLead, items)
	if len(r.withdrawn) > 0 {
		withdrawn := make([]string, 0, len(r.withdrawn))
		for _, c := range r.withdrawn {
			withdrawn = append(withdrawn, describeChange(c))
		}
		list(b, "The changes that an earlier planning output made and the last one left out or worded otherwise, which the plan no longer makes:", withdrawn)
	}
	commands := make([]string, 0, len(r.commands))
	for _, c := range r.commands {
		commands = append(commands, describeCommand(c))
	}
	if len(commands) == 0 {
		commands = []string{"none: the plan lists no commands beyond the project's checks"}
	}
	list(b, "The commands the plan's work needs beyond the project's checks, each with its reason and the task that uses it (decision 0356):", commands)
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
