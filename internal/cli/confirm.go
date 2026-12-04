// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	controlplanev1alpha1 "getpumi.dev/pumi/api/gen/pumi/controlplane/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
)

// refiningOutputName is the full name of the output message of the writing
// of a refinement plan's changes, and confirmationGate the gate of the state
// in which a refinement plan waits for a person's confirmation (decisions
// 0342, 0344 and 0345).
const (
	refiningOutputName = "pumi.workflow.v1alpha1.RefiningOutput"
	confirmationGate   = "confirmation"
)

// whyMin and whyMax bound the characters of the ## Why section of a proposal,
// as OpenSpec 2.2.0's strict validation does (decisions 0275 and 0350,
// requirement PLN-015).
const (
	whyMin = 50
	whyMax = 1000
)

// changeName is the form of an OpenSpec change's name, which is its plan's
// name (decision 0283): lowercase letters and digits in words joined by
// single hyphens (requirement PLN-010).
var changeName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// refiningOutput is the output of the writing of a refinement plan's
// changes, pumi.workflow.v1alpha1.RefiningOutput, as protojson writes it.
// The CLI reads it with encoding/json, as it reads a refinement check
// (decision 0064).
type refiningOutput struct {
	Plans  []proposedPlan `json:"plans"`
	Reason string         `json:"reason"`
}

// proposedPlan is one plan of a refining output.
type proposedPlan struct {
	Plan      string   `json:"plan"`
	Title     string   `json:"title"`
	DependsOn []string `json:"dependsOn"`
	Reason    string   `json:"reason"`
}

// proposal is the result of the last writing of a refinement plan's
// changes: its invocation, the input tree on which it ran, which is the tree
// that the plan's decisions are keyed to, its result tree, and its output,
// or nil when it does not parse; err says why.
type proposal struct {
	invocation  string
	input, tree string
	out         *refiningOutput
	err         error
}

// readRefiningRequest notes that the invocation d of the plan, on the input
// tree input, writes the plan's changes when its document says so. A new
// writing replaces the result of the one before it.
func (p *plan) readRefiningRequest(d *eventsv1alpha1.InvocationRequested, output, input string) {
	if output != refiningOutputName {
		return
	}
	if p.writings == nil {
		p.writings = map[string]string{}
	}
	p.writings[d.GetInvocation()] = input
	p.proposal = nil
}

// readRefiningResult keeps the output of the result d of one of the plan's
// writings, and its tree, which replace those of an earlier one.
func (p *plan) readRefiningResult(d *eventsv1alpha1.InvocationResult) {
	input, ok := p.writings[d.GetInvocation()]
	if !ok {
		return
	}
	res := &proposal{invocation: d.GetInvocation(), input: input, tree: d.GetTree()}
	out := &refiningOutput{}
	if err := json.Unmarshal([]byte(d.GetOutput()), out); err != nil {
		res.err = err
	} else {
		res.out = out
	}
	p.proposal = res
}

// confirmingStates returns the states of the refinement workflow wf that
// have the confirmation gate.
func confirmingStates(wf *workflowv1alpha1.Workflow) map[string]bool {
	out := map[string]bool{}
	for _, st := range wf.GetStates() {
		if st.GetGate() == confirmationGate {
			out[st.GetName()] = true
		}
	}
	return out
}

// writeProposal writes, after an empty line, the proposal of a refinement
// plan that waits for a person's confirmation (requirement PLN-006): each
// proposed plan with the title of its sub-narrative, the plans it depends
// on and its reason, and the command that confirms them.
func writeProposal(w io.Writer, p *plan) {
	res := p.proposal
	_, _ = fmt.Fprintf(w, "\nProposed plans: %s (invocation %s)\n", p.name, res.invocation)
	if res.out == nil {
		_, _ = fmt.Fprintf(w, "The output of the writing does not parse: %s\n", oneLine(res.err.Error()))
		return
	}
	_, _ = fmt.Fprintf(w, "Reason: %s\n", orNone(oneLine(res.out.Reason)))
	if len(res.out.Plans) == 0 {
		_, _ = fmt.Fprintln(w, "- none")
	}
	for _, pp := range res.out.Plans {
		deps := "none"
		if len(pp.DependsOn) > 0 {
			deps = strings.Join(pp.DependsOn, ", ")
		}
		_, _ = fmt.Fprintf(w, "- %s: %s\n  Depends on: %s\n  Reason: %s\n", pp.Plan, oneLine(pp.Title), deps, orNone(oneLine(pp.Reason)))
	}
	_, _ = fmt.Fprintf(w, "Confirm them with: pumi confirm %s\n", p.name)
}

// dependsOn is the flag --depends-on of pumi confirm, which may be given
// more than once: <plan>=<plan>,... replaces the dependencies of one
// proposed plan, and <plan>= removes them all.
type dependsOn map[string][]string

func (d dependsOn) String() string {
	var parts []string
	for _, name := range slices.Sorted(maps.Keys(d)) {
		parts = append(parts, name+"="+strings.Join(d[name], ","))
	}
	return strings.Join(parts, " ")
}

func (d dependsOn) Set(v string) error {
	name, list, ok := strings.Cut(v, "=")
	name = strings.TrimSpace(name)
	if !ok || name == "" {
		return fmt.Errorf("%q is not <plan>=[<plan>,...]", v)
	}
	if _, twice := d[name]; twice {
		return fmt.Errorf("the dependencies of %s are given twice", name)
	}
	deps := []string{}
	for dep := range strings.SplitSeq(list, ",") {
		if dep = strings.TrimSpace(dep); dep != "" {
			deps = append(deps, dep)
		}
	}
	d[name] = deps
	return nil
}

// confirmFlags are the flags of pumi confirm, and the wiring's reads of
// trees.
type confirmFlags struct {
	dependsOn  dependsOn
	readFile   func(ctx context.Context, tree, path string) ([]byte, bool, error)
	changeTree func(ctx context.Context, tree, folder string) (string, bool, error)
	signoff    signoffFlag
}

// define defines the flags of pumi confirm.
func (f *confirmFlags) define(fs *flag.FlagSet) {
	f.signoff.define(fs)
	fs.Var(f.dependsOn, "depends-on",
		"<plan>=[<plan>,...]: the dependencies of one proposed plan in place of the proposed ones; <plan>= removes them; may be given more than once")
}

// refinementRead is what pumi confirm reads of the log about a refinement
// plan.
type refinementRead struct {
	// p is the plan, as pumi status reads it, and names the plans of the
	// log.
	p     *plan
	names map[string]*plan
	// handoff is the handoff document of its plan.added, and person the
	// person whom that event's source names (decision 0342).
	handoff *eventsv1alpha1.PlanAdded_Handoff
	person  string
	// version is the version of the plan's subject, which the append
	// expects (decision 0153).
	version uint64
}

// readRefinement reads what the log says of the refinement plan name.
func readRefinement(ctx context.Context, s *Session, name string) (*refinementRead, error) {
	_, byName, err := readPlans(ctx, s)
	if err != nil {
		return nil, err
	}
	p, ok := byName[name]
	if !ok {
		return nil, fmt.Errorf("the log has no plan %s", name)
	}
	res, err := s.Client.Query(ctx, &controlplanev1alpha1.QueryRequest{Filter: &controlplanev1alpha1.Filter{Subject: name}})
	if err != nil {
		return nil, fmt.Errorf("cannot read the log: %w", err)
	}
	r := &refinementRead{p: p, names: byName, version: uint64(len(res.GetEvents()))}
	for _, entry := range res.GetEvents() {
		e := entry.GetEvent()
		if e.GetType() != events.TypePlanAdded || r.handoff != nil {
			continue
		}
		var a eventsv1alpha1.PlanAdded
		if err := e.GetProtoData().UnmarshalTo(&a); err != nil {
			return nil, fmt.Errorf("the data of the event %s: %w", e.GetId(), err)
		}
		if a.GetPlan() == name && a.GetHandoff() != nil {
			r.handoff = a.GetHandoff()
			r.person, _ = strings.CutPrefix(e.GetSource(), "/person/")
		}
	}
	return r, nil
}

// confirm confirms the plans that the refinement plan args[0] wrote, in the
// order it proposed as the flags change it: it refuses, with the reason and
// appending nothing, a plan that is not a refinement plan that waits for
// confirmation, a proposal that does not give one plan for each
// sub-narrative, a name that is not a change name or that the log has, an
// order with a dependency that is not a plan of the proposal or with a
// cycle, and a written change without the parts of PLN-008 or without a
// ## Why of 50 to 1,000 characters and a ## What Changes (PLN-014 and
// PLN-015). Otherwise it
// appends, in one append that holds only while the refinement plan is where
// it read it, the person's approval of the tree that the plan's decisions are
// keyed to and a plan.added for each plan, with its change tree, in
// dependency order (requirements PLN-002, PLN-003, PLN-007 and PLN-010 to
// PLN-012).
func (f *confirmFlags) confirm(ctx context.Context, s *Session, args []string, w io.Writer) error {
	name := args[0]
	if f.readFile == nil || f.changeTree == nil {
		return errors.New("the wiring reads no tree")
	}
	r, err := readRefinement(ctx, s, name)
	if err != nil {
		return err
	}
	wf, err := s.View.GetWorkflow(ctx, &controlplanev1alpha1.GetWorkflowRequest{})
	if err != nil {
		return fmt.Errorf("cannot read the workflow: %w", err)
	}
	if !r.p.refinement || r.handoff == nil {
		return fmt.Errorf("the plan %s is not a refinement plan: no handoff document added it", name)
	}
	if state := stateOf(r.p, wf.GetRefinementWorkflow().GetInitial()); !confirmingStates(wf.GetRefinementWorkflow())[state] || r.p.proposal == nil {
		return fmt.Errorf("the refinement plan %s does not wait for confirmation: it is in %s", name, state)
	}
	if r.p.proposal.out == nil {
		return fmt.Errorf("the output of the writing %s does not parse: %w", r.p.proposal.invocation, r.p.proposal.err)
	}
	order, err := f.order(r)
	if err != nil {
		return err
	}
	signedOffBy, err := f.signoff.resolve(ctx)
	if err != nil {
		return err
	}
	evs, err := f.events(ctx, s, r, order, signedOffBy)
	if err != nil {
		return err
	}
	if _, err := s.Client.Append(ctx, &controlplanev1alpha1.AppendRequest{
		Events: evs,
		Conditions: []*controlplanev1alpha1.Condition{{
			Subject: name, Expected: &controlplanev1alpha1.Condition_Version{Version: r.version},
		}},
	}); err != nil {
		return fmt.Errorf("cannot confirm the plans of %s: %w", name, err)
	}
	names := make([]string, len(order))
	for i, pp := range order {
		names[i] = pp.Plan
	}
	_, err = fmt.Fprintf(w, "Confirmed the plans of %s and added them to the track %s: %s.\n", name, r.p.track, strings.Join(names, ", "))
	return err
}

// order returns the plans of r's proposal, with the dependencies that the
// flags give in place of the proposed ones, in dependency order and, among
// plans that do not depend on each other, in the proposal's order. It
// refuses a proposal that does not give exactly one plan for each
// sub-narrative, a name that is not a change name or that the log has, a
// dependency that is not another plan of the proposal, and a cycle.
func (f *confirmFlags) order(r *refinementRead) ([]proposedPlan, error) {
	plans := slices.Clone(r.p.proposal.out.Plans)
	byName, err := checkProposed(r, plans)
	if err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(f.dependsOn)) {
		if !byName[name] {
			return nil, fmt.Errorf("--depends-on names %s, which is not a plan of the proposal", name)
		}
	}
	for i, pp := range plans {
		if deps, ok := f.dependsOn[pp.Plan]; ok {
			plans[i].DependsOn = deps
		}
		for _, d := range plans[i].DependsOn {
			if d == pp.Plan || !byName[d] {
				return nil, fmt.Errorf("the plan %s depends on %s, which is not another plan of the proposal", pp.Plan, d)
			}
		}
	}
	return dependencyOrder(plans)
}

// checkProposed refuses plans, r's proposal, when it does not give exactly
// one plan for each sub-narrative of r's handoff document, or names a plan
// that is not a change name, that the log has, or twice. It returns the
// names of the plans.
func checkProposed(r *refinementRead, plans []proposedPlan) (map[string]bool, error) {
	titles := map[string]bool{}
	for _, sub := range r.handoff.GetSubNarratives() {
		titles[oneLine(sub.GetTitle())] = true
	}
	byTitle := map[string]string{}
	byName := map[string]bool{}
	for _, pp := range plans {
		title := oneLine(pp.Title)
		switch {
		case !changeName.MatchString(pp.Plan):
			return nil, fmt.Errorf("the proposed plan %q is not a change name of lowercase letters, digits and single hyphens", pp.Plan)
		case r.names[pp.Plan] != nil:
			return nil, fmt.Errorf("the proposed plan %s is a plan that the log already has", pp.Plan)
		case byName[pp.Plan]:
			return nil, fmt.Errorf("the proposal names the plan %s twice", pp.Plan)
		case !titles[title]:
			return nil, fmt.Errorf("the proposed plan %s is for %q, which is not a sub-narrative of the handoff document", pp.Plan, title)
		case byTitle[title] != "":
			return nil, fmt.Errorf("the proposal gives two plans, %s and %s, for the sub-narrative %q", byTitle[title], pp.Plan, title)
		}
		byTitle[title], byName[pp.Plan] = pp.Plan, true
	}
	for _, sub := range r.handoff.GetSubNarratives() {
		if title := oneLine(sub.GetTitle()); byTitle[title] == "" {
			return nil, fmt.Errorf("the proposal gives no plan for the sub-narrative %q", title)
		}
	}
	return byName, nil
}

// dependencyOrder returns plans with each plan after the plans it depends
// on and, among the plans that can come next, in the order of plans. It
// refuses an order with a cycle, which it names.
func dependencyOrder(plans []proposedPlan) ([]proposedPlan, error) {
	var out []proposedPlan
	added := map[string]bool{}
	for len(out) < len(plans) {
		next := -1
		for i, pp := range plans {
			if !added[pp.Plan] && !slices.ContainsFunc(pp.DependsOn, func(d string) bool { return !added[d] }) {
				next = i
				break
			}
		}
		if next < 0 {
			return nil, fmt.Errorf("the order has a cycle: %s", cycleOf(plans, added))
		}
		out = append(out, plans[next])
		added[plans[next].Plan] = true
	}
	return out, nil
}

// cycleOf returns a cycle among the plans that added does not hold, as
// a -> b -> a.
func cycleOf(plans []proposedPlan, added map[string]bool) string {
	deps := map[string][]string{}
	for _, pp := range plans {
		deps[pp.Plan] = pp.DependsOn
	}
	var path []string
	at := map[string]int{}
	cur := ""
	for _, pp := range plans {
		if !added[pp.Plan] {
			cur = pp.Plan
			break
		}
	}
	for {
		if i, seen := at[cur]; seen {
			return strings.Join(append(path[i:], cur), " -> ")
		}
		at[cur] = len(path)
		path = append(path, cur)
		for _, d := range deps[cur] {
			if !added[d] {
				cur = d
				break
			}
		}
	}
}

// events returns the events of the append of pumi confirm: the person's
// approval of the input tree of the writing, which is the tree that the
// refinement plan's decisions are keyed to, and then the plan.added of each
// plan of order, in the refinement plan's track, with the tree of its change
// folder in the writing's result tree, each signed off by signedOffBy when it
// is not empty. It refuses a plan whose change does not hold the parts of
// PLN-008, or the ## Why and ## What Changes of PLN-014 and PLN-015.
func (f *confirmFlags) events(ctx context.Context, s *Session, r *refinementRead, order []proposedPlan, signedOffBy string) ([]*cloudeventsv1.CloudEvent, error) {
	subs := map[string]*eventsv1alpha1.PlanAdded_SubNarrative{}
	for _, sub := range r.handoff.GetSubNarratives() {
		subs[oneLine(sub.GetTitle())] = sub
	}
	line := agreementLine(r.person, r.handoff.GetHandedOverOn())
	approval, err := events.New(&eventsv1alpha1.ApprovalRecorded{
		Person: s.Person, Tree: r.p.proposal.input, Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED,
	}, attributes(s, r.p.name))
	if err != nil {
		return nil, err
	}
	evs := []*cloudeventsv1.CloudEvent{approval}
	for _, pp := range order {
		folder := "openspec/changes/" + pp.Plan
		if err := f.checkChange(ctx, r, pp.Plan, folder, subs[oneLine(pp.Title)], line); err != nil {
			return nil, err
		}
		tree, ok, err := f.changeTree(ctx, r.p.proposal.tree, folder)
		switch {
		case err != nil:
			return nil, fmt.Errorf("cannot read the change folder of the plan %s: %w", pp.Plan, err)
		case !ok:
			return nil, fmt.Errorf("the result tree of the writing has no change folder %s/ for the plan %s", folder, pp.Plan)
		}
		e, err := events.New(&eventsv1alpha1.PlanAdded{
			Plan: pp.Plan, Track: r.p.track, DependsOn: pp.DependsOn, ChangeTree: tree, SignedOffBy: signedOffBy,
		}, attributes(s, pp.Plan))
		if err != nil {
			return nil, err
		}
		evs = append(evs, e)
	}
	return evs, nil
}

// checkChange refuses the change of the plan in folder of the writing's
// result tree unless its proposal.md has a ## Narrative that holds the
// sub-narrative sub word for word, followed by line, and holds the epic
// narrative and sub's intended difference, if any, and its design.md holds
// the background and sub's rough definition of done (requirements PLN-008
// and PLN-012). It also refuses a proposal with no ## Why or no ## What
// Changes, an empty ## What Changes, or a ## Why of fewer than whyMin or more
// than whyMax characters (requirements PLN-014 and PLN-015). White space may
// differ.
func (f *confirmFlags) checkChange(ctx context.Context, r *refinementRead, plan, folder string,
	sub *eventsv1alpha1.PlanAdded_SubNarrative, line string,
) error {
	proposalText, err := f.file(ctx, r, plan, folder+"/proposal.md")
	if err != nil {
		return err
	}
	designText, err := f.file(ctx, r, plan, folder+"/design.md")
	if err != nil {
		return err
	}
	narrative, last := narrativeOf(proposalText)
	switch {
	case oneLine(narrative) != oneLine(sub.GetNarrative()):
		return fmt.Errorf("the ## Narrative of the proposal of the plan %s does not hold its sub-narrative %q word for word", plan, oneLine(sub.GetTitle()))
	case last != line:
		return fmt.Errorf("the ## Narrative of the proposal of the plan %s ends with %q, not the agreement line %q", plan, last, line)
	case !holds(proposalText, r.handoff.GetEpicNarrative()):
		return fmt.Errorf("the proposal of the plan %s does not hold the epic narrative", plan)
	case sub.GetIntendedDifference() != "" && !holds(proposalText, sub.GetIntendedDifference()):
		return fmt.Errorf("the proposal of the plan %s does not hold the Intended difference: paragraph of its sub-narrative", plan)
	case !holds(designText, r.handoff.GetBackground()):
		return fmt.Errorf("the design of the plan %s does not hold the background", plan)
	case !holds(designText, sub.GetDoneWhen()):
		return fmt.Errorf("the design of the plan %s does not hold the rough definition of done of its sub-narrative", plan)
	}
	why, hasWhy := sectionOf(proposalText, "Why")
	changes, hasChanges := sectionOf(proposalText, "What Changes")
	switch n := utf8.RuneCountInString(why); {
	case !hasWhy:
		return fmt.Errorf("the proposal of the plan %s has no ## Why section", plan)
	case n < whyMin || n > whyMax:
		return fmt.Errorf("the ## Why section of the proposal of the plan %s holds %d characters, not 50 to 1,000", plan, n)
	case !hasChanges:
		return fmt.Errorf("the proposal of the plan %s has no ## What Changes section", plan)
	case changes == "":
		return fmt.Errorf("the ## What Changes section of the proposal of the plan %s is empty", plan)
	}
	return nil
}

// sectionOf returns the trimmed body of the first ## title section of text,
// outside code blocks, and whether there is one.
func sectionOf(text, title string) (string, bool) {
	for _, b := range blocksOf(text) {
		if b.section == title && b.sub == "" {
			return b.body, true
		}
	}
	return "", false
}

// file returns the file at path of the writing's result tree, or refuses
// the plan when the tree does not have it.
func (f *confirmFlags) file(ctx context.Context, r *refinementRead, plan, path string) (string, error) {
	data, ok, err := f.readFile(ctx, r.p.proposal.tree, path)
	switch {
	case err != nil:
		return "", fmt.Errorf("cannot read %s of the plan %s: %w", path, plan, err)
	case !ok:
		return "", fmt.Errorf("the result tree of the writing has no %s for the plan %s", path, plan)
	}
	return string(data), nil
}

// narrativeOf returns the text of the ## Narrative section of a proposal
// without its last line that is not empty, and that line.
func narrativeOf(text string) (string, string) {
	for _, b := range blocksOf(text) {
		if b.section != "Narrative" || b.sub != "" {
			continue
		}
		lines := strings.Split(b.body, "\n")
		last := len(lines) - 1
		return strings.Join(lines[:last], "\n"), strings.TrimSpace(lines[last])
	}
	return "", ""
}

// holds reports whether text holds part, with any white space.
func holds(text, part string) bool {
	return strings.Contains(oneLine(text), oneLine(part))
}

// agreementLine returns the agreement line of the changes that a refinement
// plan writes: the person who handed the document over and the UTC date of
// the hand-over, as the kernel gives it in the task of the writing
// (decision 0342).
func agreementLine(person, date string) string {
	return "Agreed by " + person + " on " + date + "."
}
