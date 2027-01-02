// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// This file holds the kernel's part of arbitration: when judges disagree, when
// work still fails after its tries, or when a plan's reviewer does not agree
// with a change, an advocate argues that the work should pass, a fresh
// challenger looks for holes and a fresh arbitrator rules (decisions 0426 to
// 0431, requirements ARB-001 to ARB-013). The kernel keeps nothing of a dispute
// that it cannot rebuild from the log.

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

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/kernel/workflow"
	"form31.dev/form31/internal/shared"
)

// Model is the model of a model role, and its maker, as the configuration maps
// it (decision 0428).
type Model struct {
	// Model is the role's model.
	Model string
	// Maker is the maker of the model, or empty when it is not known.
	Maker string
}

// arbitrateAction and reworkAction are the Cedar actions of the transition into
// an arbitration and of the one that sends the plan back after a ruling against
// the work (requirements ARB-001 and ARB-011).
const (
	arbitrateAction = "arbitrate"
	reworkAction    = "rework"
)

// noArbiter is why the kernel does not ask for arbitrate when no model role may
// challenge and rule (requirement ARB-006, decision 0428).
const noArbiter = "arbitrate not asked, as no model role is of a model that no disputed run recorded (decision 0428)"

// The output messages of the three runs of an arbitration (requirement
// ARB-002).
var (
	caseOutput      = (&workflowv1alpha1.ArbitrationCase{}).ProtoReflect().Descriptor().FullName()
	challengeOutput = (&workflowv1alpha1.ArbitrationChallenge{}).ProtoReflect().Descriptor().FullName()
	rulingOutput    = (&workflowv1alpha1.ArbitrationRuling{}).ProtoReflect().Descriptor().FullName()
)

// disputedOutputs are, by matter, the output messages of the disputed runs: the
// judge's and those of the work that it judges (requirement ARB-007).
var disputedOutputs = map[string][]protoreflect.FullName{
	planReviewAction:  {planningOutput, planReviewOutput},
	"ambiguity":       {planningOutput, secondOpinionOutput, answerComparisonOutput},
	conformanceAction: {implementationOutput, verdictOutput},
}

// isArbitration reports whether output is the output message of a run of an
// arbitration.
func isArbitration(output string) bool {
	name := protoreflect.FullName(output)
	return name == caseOutput || name == challengeOutput || name == rulingOutput
}

// disputedRuns is what the disputed runs of a dispute ran on: their models and
// makers, and whether every one has a maker (requirement ARB-007).
type disputedRuns struct {
	models, makers map[string]bool
	makersKnown    bool
}

// dispute is the plan's last arbitration: what is in dispute, and the runs that
// argue it.
type dispute struct {
	// matter is the disputed gate.
	matter string
	// invocation is the disputed invocation, whose judgment is argued, and
	// tree its input tree.
	invocation, tree string
	// denials name the decisions that denied the gate and its retry.
	denials []string
	// judges are the runs of the round of the disputed judges.
	judges []string
	// ran is what the disputed runs ran on.
	ran disputedRuns
	// caseRun, challengeRun and rulingRun are the last invocation of each of
	// the three runs of the arbitration.
	caseRun, challengeRun, rulingRun string
	// request is the open request that the arbitration argues, in place of a
	// gate's dispute, or nil (requirement EXC-006). For a request, matter is the
	// id of the event that records it, and invocation the run that asked.
	request *openRequest
}

// argued reports whether invocation is a run of the arbitration.
func (d *dispute) argued(invocation string) bool {
	return invocation != "" && (invocation == d.caseRun || invocation == d.challengeRun || invocation == d.rulingRun)
}

// followRun records the invocation of an arbitration's run, whose output
// message is output.
func (d *dispute) followRun(invocation, output string) {
	switch protoreflect.FullName(output) {
	case caseOutput:
		d.caseRun = invocation
	case challengeOutput:
		d.challengeRun = invocation
	case rulingOutput:
		d.rulingRun = invocation
	}
}

// disputedBy returns what the plan's runs so far whose output is the judged
// gate's judge output, or the output of the work it judges, ran on: the model
// and maker that each result recorded, or those of its model role when the
// result records none (requirement ARB-007).
func (r *planRun) disputedBy(matter string) disputedRuns {
	ran := newDisputedRuns()
	for _, id := range r.runs {
		if slices.Contains(disputedOutputs[matter], protoreflect.FullName(r.k.documents[id].GetOutputMessage())) {
			r.addRan(&ran, id)
		}
	}
	return ran
}

// newDisputedRuns returns what no run ran on.
func newDisputedRuns() disputedRuns {
	return disputedRuns{models: map[string]bool{}, makers: map[string]bool{}, makersKnown: true}
}

// ranOf returns what the run id ran on: the model and maker that its result
// recorded, or those of its model role when the result records none
// (requirement ARB-007). The disputed run of a request is the run that asked
// (requirement EXC-006).
func (r *planRun) ranOf(id string) disputedRuns {
	ran := newDisputedRuns()
	r.addRan(&ran, id)
	return ran
}

// addRan adds what the run id ran on to ran.
func (r *planRun) addRan(ran *disputedRuns, id string) {
	role := r.k.cfg.Models[r.k.documents[id].GetModelRole()]
	model, maker := r.k.results[id].GetModel(), r.k.results[id].GetMaker()
	if model == "" {
		model = role.Model
	}
	if maker == "" {
		maker = role.Maker
	}
	ran.models[model] = true
	if maker == "" {
		ran.makersKnown = false
		return
	}
	ran.makers[maker] = true
}

// arbiterRole returns the model role that a challenger's or an arbitrator's run
// takes, whose own model role is own: the first of own and then the others by
// name whose model and maker no disputed run recorded, or else the first whose
// model none recorded, or "" when there is none (requirement ARB-006, decision
// 0428).
func (r *planRun) arbiterRole(own string, ran disputedRuns) string {
	models := r.k.cfg.Models
	var names []string
	if _, ok := models[own]; ok {
		names = append(names, own)
	}
	for _, name := range slices.Sorted(maps.Keys(models)) {
		if name != own {
			names = append(names, name)
		}
	}
	otherModel := func(name string) bool {
		m := models[name].Model
		return m != "" && !ran.models[m]
	}
	for _, name := range names {
		if maker := models[name].Maker; otherModel(name) && maker != "" && !ran.makers[maker] {
			return name
		}
	}
	if i := slices.IndexFunc(names, otherModel); i >= 0 {
		return names[i]
	}
	return ""
}

// notJudged is why the kernel does not ask for arbitrate for a gate whose
// verdict is not a model's judgment, such as spec, scope or budgets, whatever
// the workflow says: a failure there goes to a person (requirement ARB-001,
// the person's answer q1 in the change disputes-are-argued-out).
const notJudged = "arbitrate not asked, as the gate %s is not judged by a model, so a person decides"

// noArbitration returns why the dispute of the plan's state cannot be argued,
// or "" when it can: its gate is one that a model judges, and some model role
// may challenge and rule it (requirements ARB-001 and ARB-006).
func (r *planRun) noArbitration() string {
	matter := r.states[r.state].GetGate()
	if _, judged := disputedOutputs[matter]; !judged {
		return fmt.Sprintf(notJudged, code(matter))
	}
	if r.arbiterRole("", r.disputedBy(matter)) == "" {
		return noArbiter
	}
	return ""
}

// openDispute records the dispute that a transition on arbitrate from the state
// from, caused by cause, opens: the gate of the state, the disputed invocation,
// which is the plan's last, and its tree, and the denials of the decisions made
// for cause (requirements ARB-003 and ARB-007). The kernel calls it as it fires
// the transition and again as it reads it from the log, with the same result.
func (r *planRun) openDispute(from, cause string) {
	matter := r.states[from].GetGate()
	d := &dispute{
		matter: matter, invocation: r.invocation, tree: r.k.documents[r.invocation].GetInput().GetTree(),
		judges: slices.Clone(r.round), ran: r.disputedBy(matter),
	}
	if len(d.judges) == 0 {
		d.judges = []string{r.invocation}
	}
	for _, made := range r.k.decisions[cause] {
		if !made.allow && (made.action == matter || made.action == "retry") {
			d.denials = append(d.denials, denial(made.action, made.policies))
		}
	}
	r.dispute = d
}

// openFor records what the transition of action on trigger from the state from,
// caused by cause, opens: the dispute of the state's gate on arbitrate, or the
// arbitration of the plan's open request when the trigger is asked (requirement
// EXC-006), and the ruling that the next tasks get on rework. The kernel calls it
// as it fires the transition and again as it reads it from the log.
func (r *planRun) openFor(action, trigger, from, cause string) {
	switch {
	case action == arbitrateAction && trigger == string(workflow.Asked):
		r.openRequestDispute()
	case action == arbitrateAction:
		r.openDispute(from, cause)
	case action == reworkAction:
		r.openRework()
	case action == reverseAction:
		r.openReversal(cause)
	}
}

// actionOf returns the action of the decision id that the log has for cause.
func (k *kernel) actionOf(cause, id string) string {
	for _, d := range k.decisions[cause] {
		if d.id == id {
			return d.action
		}
	}
	return ""
}

// followArbitration records what the transition tf, whose cause is cause,
// opens: a dispute on arbitrate, and the ruling that the next tasks get on
// rework.
func (k *kernel) followArbitration(tf *eventsv1alpha1.TransitionFired, cause string) {
	r, ok := k.plans[tf.GetPlan()]
	if !ok {
		return
	}
	r.openFor(k.actionOf(cause, tf.GetDecision()), tf.GetTrigger(), tf.GetFromState(), cause)
}

// rulingOf returns the ruling of the output of the invocation's result, or nil
// when it has none that parses.
func (k *kernel) rulingOf(invocation string) *workflowv1alpha1.ArbitrationRuling {
	out := &workflowv1alpha1.ArbitrationRuling{}
	if res := k.results[invocation]; res.GetOutput() == "" || !readOutput(res.GetOutput(), out) {
		return nil
	}
	return out
}

// openRework keeps the ruling against the work, which each next agent task gets
// until one of them reports an output (requirement ARB-011).
func (r *planRun) openRework() {
	if r.dispute != nil {
		r.rework = r.k.rulingOf(r.dispute.rulingRun)
	}
}

// recordRuling appends arbitration.ruled, caused by e, when the plan's last
// invocation is the arbitrator's and its result, which is a verdict, rules for
// or against the work, unless the log has it (requirement ARB-008). A ruling
// for the work whose points do not all pass with evidence, or hold a gaming
// point, is against the work, as any judge's pass counts (decision 0425). It
// then applies the ruling of a request to the plan, once, also when a restart
// finds it in the log (applyRuling, requirements EXC-008, EXC-009 and EXC-012).
func (r *planRun) recordRuling(ctx context.Context, e *cloudeventsv1.CloudEvent) error {
	d := r.dispute
	if d == nil || protoreflect.FullName(r.k.documents[r.invocation].GetOutputMessage()) != rulingOutput {
		return nil
	}
	// A kernel that starts again after it appended the ruling finds it in the log
	// it indexed, before the event that it follows has been handled; the ruling's
	// effects are the next tasks' (requirements EXC-008, EXC-009 and EXC-012).
	if ruled := r.k.ruledBy[r.invocation]; ruled != nil {
		r.applyRuling(ruled)
	}
	if r.k.ruled[r.invocation] {
		return nil
	}
	out := r.k.rulingOf(r.invocation)
	forWork := out.GetRuling() == workflowv1alpha1.ArbitrationRuling_RULING_FOR_THE_WORK
	if !forWork && out.GetRuling() != workflowv1alpha1.ArbitrationRuling_RULING_AGAINST_THE_WORK {
		return nil
	}
	ruled := &eventsv1alpha1.ArbitrationRuled{
		Plan: r.plan, Matter: d.matter, Tree: d.tree, Disputed: d.invocation,
		CaseInvocation: d.caseRun, ChallengeInvocation: d.challengeRun, RulingInvocation: r.invocation,
		ForWork: forWork && !shared.VerdictFails(false, true, out.GetPoints()),
		Reason:  out.GetReason(), Points: out.GetPoints(),
		WorkMakers:  slices.Sorted(maps.Keys(d.ran.makers)),
		OtherMakers: d.ran.makersKnown,
	}
	for _, run := range []string{d.challengeRun, r.invocation} {
		maker := r.k.results[run].GetMaker()
		ruled.Models = append(ruled.Models, r.k.documents[run].GetModelRole())
		ruled.Makers = append(ruled.Makers, maker)
		ruled.OtherMakers = ruled.OtherMakers && maker != "" && !d.ran.makers[maker]
	}
	ev, err := r.event(ruled, e.GetId())
	if err != nil {
		return err
	}
	if err := r.append(ctx, []*cloudeventsv1.CloudEvent{ev}); err != nil {
		return err
	}
	r.k.ruled[r.invocation] = true
	// The ruling of a request takes effect as it is recorded, so that the next
	// task has it; the kernel reads the event again from the log and applies
	// it once (requirements EXC-008, EXC-009 and EXC-012).
	r.applyRuling(ruled)
	return nil
}

// decidedOn returns the invocation whose judgment a decision of action for the
// plan reads in place of the plan's last, or "". After an arbitration, the
// plan's last invocation is one of its runs, which judges nothing; a decision
// of the disputed gate in a state that waits, such as a person's override of an
// escalated plan, reads the disputed run. The arbitration's own states read
// their own run, whose ruling the arbitration fact holds (requirement
// ARB-010).
func (r *planRun) decidedOn(action string) string {
	d := r.dispute
	if d == nil || action != d.matter || r.states[r.state].GetInvoke() != nil || !d.argued(r.invocation) {
		return ""
	}
	return d.invocation
}

// disputedTree returns the input tree of a run of an arbitration, whose output
// message is output: the disputed tree, or "" for any other run (arbitration
// ARB-002).
func (r *planRun) disputedTree(output string) string {
	if r.dispute != nil && isArbitration(output) {
		return r.dispute.tree
	}
	return ""
}

// arbiterOf gives the document of a challenger's or an arbitrator's run the
// model role that the kernel chooses for it, in place of the state's own, whose
// grant it keeps (requirement ARB-006).
func (r *planRun) arbiterOf(output, own string) (string, error) {
	name := protoreflect.FullName(output)
	if r.dispute == nil || (name != challengeOutput && name != rulingOutput) {
		return own, nil
	}
	role := r.arbiterRole(own, r.dispute.ran)
	if role == "" {
		return "", fmt.Errorf("no model role is of a model that no disputed run of the plan %s recorded (decision 0428)", r.plan)
	}
	return role, nil
}

// arbitrationSections returns the sections of the task of a run of an
// arbitration, each after a blank line: the dispute, and for the challenger the
// case, and for the arbitrator the case and the challenge, with Form 31's reruns
// (requirements ARB-003 and ARB-005). It returns nothing for any other task.
func (r *planRun) arbitrationSections(inv *workflowv1alpha1.Invoke) string {
	d := r.dispute
	if d == nil || !isArbitration(inv.GetOutputMessage()) {
		return ""
	}
	sections := "\n" + r.disputeSection()
	if d.request != nil {
		sections = "\n" + r.requestSection()
	}
	switch protoreflect.FullName(inv.GetOutputMessage()) {
	case challengeOutput:
		sections += "\n" + r.sideSection("## The case", d.caseRun, false)
	case rulingOutput:
		sections += "\n" + r.sideSection("## The case", d.caseRun, true)
		sections += "\n" + r.sideSection("## The challenge", d.challengeRun, true)
	}
	return sections
}

// disputeSection returns the section that says what is in dispute: the gate,
// the tree, the denials and each disputed judge's judgment (requirement
// ARB-003).
func (r *planRun) disputeSection() string {
	d := r.dispute
	var b strings.Builder
	fmt.Fprintf(&b, "## The dispute\n\nThe gate `%s` is in dispute, on the tree `%s`.\n", d.matter, d.tree)
	if len(d.denials) > 0 {
		list(&b, "The decisions that denied it:", d.denials)
	}
	b.WriteString("\nThe disputed judges:\n")
	for _, id := range d.judges {
		b.WriteString("\n" + r.judgment(id))
	}
	return b.String()
}

// judgment returns what the disputed judge's run id came to, as a list: its
// verdict, reasons and points, or the problems of a result that was no verdict.
func (r *planRun) judgment(id string) string {
	res := r.k.results[id]
	if res.GetOutput() == "" {
		return "- the run " + id + " gave no result\n"
	}
	if problems := r.k.noVerdict(id); len(problems) > 0 {
		return "- the run " + id + " gave no verdict that holds:\n" + indented(problems)
	}
	verdict, lines := "", []string(nil)
	switch protoreflect.FullName(r.k.documents[id].GetOutputMessage()) {
	case planReviewOutput:
		verdict, lines = reviewJudgment(res.GetOutput())
	case verdictOutput:
		verdict, lines = auditJudgment(res.GetOutput())
	case secondOpinionOutput:
		lines = opinionJudgment(res.GetOutput())
	case answerComparisonOutput:
		lines = r.comparisonJudgment(res.GetOutput())
	}
	return "- the run " + id + ":" + verdict + "\n" + indented(lines)
}

// comparisonJudgment returns a line for each question that a compare run's
// output compared, with the planning agent's answer, the second opinion's
// answer, whether the compare run found them to agree and its reason, and a line
// for each point (requirement BSO-009).
func (r *planRun) comparisonJudgment(text string) []string {
	var out workflowv1alpha1.AnswerComparison
	if !readOutput(text, &out) {
		return nil
	}
	questions := map[string]*workflowv1alpha1.PlanningOutput_Question{}
	for _, q := range r.questions {
		questions[q.GetId()] = q
	}
	answers := r.opinionAnswers()
	var lines []string
	for _, c := range out.GetComparisons() {
		id := c.GetQuestionId()
		line := "the question " + code(id)
		if q, ok := questions[id]; ok {
			line += ": " + oneLine(q.GetText()) + "; the planning agent's answer: " + oneLine(q.GetAgentAnswer())
		}
		if a, ok := answers[id]; ok {
			line += "; the second opinion's answer: " + oneLine(a.GetAnswer())
		} else {
			line += "; the second opinion gave no answer"
		}
		line += "; the compare run found that they "
		if !shared.Agrees(c.GetAgree(), c.GetEvidence()) {
			line += "do not "
		}
		line += "agree"
		if c.GetAgree() && !shared.Agrees(c.GetAgree(), c.GetEvidence()) {
			line += " (it agreed with no evidence)"
		}
		line += ": " + oneLine(c.GetReason())
		lines = append(lines, line)
	}
	return append(lines, pointLines(out.GetPoints())...)
}

// readOutput reads the output text into m, and reports whether it parses.
func readOutput(text string, m proto.Message) bool {
	return protojson.Unmarshal([]byte(text), m) == nil
}

// agreement returns whether an agreement or an answer agrees, in words.
func agreement(agrees bool, evidence []*harnessv1alpha1.Evidence) string {
	if shared.Agrees(agrees, evidence) {
		return "agrees"
	}
	return "does not agree"
}

// reviewJudgment returns the verdict with its reason of a plan review's output,
// and a line for each agreement and point.
func reviewJudgment(text string) (verdict string, lines []string) {
	var out workflowv1alpha1.PlanReviewOutput
	if !readOutput(text, &out) {
		return "", nil
	}
	for _, a := range out.GetAgreements() {
		lines = append(lines, "the change "+code(a.GetChangeId())+": plan review "+agreement(a.GetAgrees(), a.GetEvidence())+": "+oneLine(a.GetReason()))
	}
	return " verdict " + out.GetVerdict().String() + "; reason: " + oneLine(out.GetReason()), append(lines, pointLines(out.GetPoints())...)
}

// auditJudgment returns the verdict with its reason of an audit's output, and a
// line for each point.
func auditJudgment(text string) (verdict string, lines []string) {
	var out eventsv1alpha1.VerdictRecorded
	if !readOutput(text, &out) {
		return "", nil
	}
	return " verdict " + out.GetVerdict().String() + "; reason: " + oneLine(out.GetReason()), pointLines(out.GetPoints())
}

// opinionJudgment returns a line for each answer and point of a second
// opinion's output. It does not read an answer's agrees: only the compare run
// decides agreement (requirement BSO-001, decision 0432).
func opinionJudgment(text string) []string {
	var out workflowv1alpha1.SecondOpinion
	if !readOutput(text, &out) {
		return nil
	}
	var lines []string
	for _, a := range out.GetAnswers() {
		lines = append(lines, "the question "+code(a.GetQuestionId())+": the second opinion's answer: "+oneLine(a.GetAnswer()))
	}
	return append(lines, pointLines(out.GetPoints())...)
}

// indented returns the lines as the items of a list inside a list item.
func indented(lines []string) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString("  - " + l + "\n")
	}
	return b.String()
}

// pointLines returns one line for each point, with its outcome and evidence.
func pointLines(points []*harnessv1alpha1.Point) []string {
	var lines []string
	for _, p := range points {
		line := "the point " + oneLine(p.GetPoint()) + " (" + p.GetOutcome().String() + ")"
		for _, e := range p.GetEvidence() {
			line += "; " + evidenceLine(e)
		}
		lines = append(lines, line)
	}
	return lines
}

// evidenceLine returns the evidence e on one line: what its author named and,
// for a quote that Form 31 resolved, what Form 31 resolved it to.
func evidenceLine(e *harnessv1alpha1.Evidence) string {
	switch {
	case e.GetQuote() != nil:
		q := e.GetQuote()
		what := "quote of " + q.GetPath() + " " + shared.QuoteUnits(q.GetUnit(), q.GetLastUnit())
		if q.GetParser() == "" {
			// Form 31 resolved nothing for the quote (judging-evidence EVD-011).
			return what
		}
		return fmt.Sprintf("%s, lines %d-%d: %q", what, q.GetFirstLine(), q.GetLastLine(), oneLine(q.GetText()))
	case e.GetCommand() != nil:
		c := e.GetCommand()
		return fmt.Sprintf("command %s, exit status %d, output %q", code(c.GetCommand()), c.GetExitStatus(), oneLine(c.GetOutput()))
	case e.GetHandoffQuote() != nil:
		q := e.GetHandoffQuote()
		what := "quote of the handoff document " + shared.QuoteUnits(q.GetUnit(), q.GetLastUnit())
		if q.GetParser() == "" {
			return what
		}
		return fmt.Sprintf("%s: %q", what, oneLine(q.GetText()))
	}
	return "an evidence with nothing in it"
}

// shown shows the evidence of a side to the arbitrator: what Form 31 found when it
// checked it (requirement ARB-005).
type shown struct {
	problems []string
	// reruns are the reruns not yet shown, in order.
	reruns []*eventsv1alpha1.InvocationResult_EvidenceCheck_Rerun
}

// line returns the evidence e with the exit status and output of Form 31's rerun
// in place of the side's, and marks a quote or command that did not hold.
func (s *shown) line(e *harnessv1alpha1.Evidence) string {
	switch {
	case e.GetCommand() != nil:
		return s.command(e.GetCommand())
	case e.GetQuote() != nil:
		if slices.ContainsFunc(s.problems, func(p string) bool { return shared.QuoteFailed(p, e.GetQuote()) }) {
			return evidenceLine(e) + " (this quote did not hold)"
		}
	case e.GetHandoffQuote() != nil:
		if slices.ContainsFunc(s.problems, func(p string) bool { return shared.HandoffQuoteFailed(p, e.GetHandoffQuote()) }) {
			return evidenceLine(e) + " (this quote did not hold)"
		}
	}
	return evidenceLine(e)
}

// command returns the command of an evidence with what Form 31's rerun of it came
// to.
func (s *shown) command(c *harnessv1alpha1.Evidence_Command) string {
	i := slices.IndexFunc(s.reruns, func(r *eventsv1alpha1.InvocationResult_EvidenceCheck_Rerun) bool {
		return r.GetCommand() == c.GetCommand() && r.GetClaimedExitStatus() == c.GetExitStatus()
	})
	if i < 0 {
		return "command " + code(c.GetCommand()) + " (Form 31 did not run it again, so it did not hold)"
	}
	rerun := s.reruns[i]
	s.reruns = slices.Delete(s.reruns, i, i+1)
	mark := "reproduced"
	if rerun.GetExitStatus() != c.GetExitStatus() {
		mark = fmt.Sprintf("did not reproduce: the side gave exit status %d", c.GetExitStatus())
	}
	return fmt.Sprintf("command %s: Form 31's rerun: exit status %d, output %q (%s)", code(c.GetCommand()), rerun.GetExitStatus(), oneLine(rerun.GetOutput()), mark)
}

// sideSection returns the section under heading of the output of the side's run
// id: as the side gave it, or, when checked is set, for the arbitrator, with
// what Form 31 found when it checked its evidence (requirements ARB-003 and
// ARB-005).
func (r *planRun) sideSection(heading, id string, checked bool) string {
	res := r.k.results[id]
	// The case and the challenge have the same shape: a text and points.
	var text string
	var points []*harnessv1alpha1.Point
	switch protoreflect.FullName(r.k.documents[id].GetOutputMessage()) {
	case caseOutput:
		var out workflowv1alpha1.ArbitrationCase
		if readOutput(res.GetOutput(), &out) {
			text, points = out.GetClaim(), out.GetPoints()
		}
	case challengeOutput:
		var out workflowv1alpha1.ArbitrationChallenge
		if readOutput(res.GetOutput(), &out) {
			text, points = out.GetSummary(), out.GetPoints()
		}
	}
	var b strings.Builder
	b.WriteString(heading + "\n\n")
	check := res.GetEvidenceCheck()
	line := evidenceLine
	if checked {
		b.WriteString("Form 31 checked each quote and ran each command again. A result that Form 31 reproduced counts for more than any argument.\n\n")
		s := &shown{problems: check.GetProblems(), reruns: slices.Clone(check.GetReruns())}
		line = s.line
	}
	if text == "" {
		text = "none given"
	}
	b.WriteString("- " + oneLine(text) + "\n")
	for _, p := range points {
		b.WriteString("- the point " + oneLine(p.GetPoint()) + " (" + p.GetOutcome().String() + ")\n")
		for _, e := range p.GetEvidence() {
			b.WriteString("  - " + line(e) + "\n")
		}
	}
	if checked && len(check.GetProblems()) > 0 {
		list(&b, "What did not hold:", check.GetProblems())
	}
	return b.String()
}

// reworkSection returns the section of an agent task after a ruling against the
// work, with the ruling's reason and points, after a blank line, or nothing
// when no ruling waits (requirement ARB-011).
func (r *planRun) reworkSection() string {
	if r.rework == nil {
		return ""
	}
	return findingsList("\n## The arbitration's ruling",
		"An arbitration ruled against the work. Address its reason and points:",
		append([]string{oneLine(r.rework.GetReason())}, pointLines(r.rework.GetPoints())...))
}
