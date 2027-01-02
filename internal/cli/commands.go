// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/shared"
)

// waiting is the state that f31 status shows for a plan that has not
// started, because the plans it depends on have not merged or no slot is
// free (decision 0189).
const waiting = "waiting"

// plan is what the log says of one plan, for f31 status.
type plan struct {
	name, track string
	// refinement is whether a handoff document added the plan, which then
	// runs the refinement workflow (decision 0337).
	refinement bool
	// state is the state the plan's last transition.fired entered, or
	// empty.
	state string
	// waitCause is the wait cause of the plan's last transition.fired, and
	// waitSince the time of that event, when the log gives one (requirement
	// WAI-005).
	waitCause eventsv1alpha1.WaitCause
	waitSince time.Time
	// questioned is whether the plan waits on an implementer's question: a
	// transition fired on questioned, and every later one, such as the
	// escalation again after a denied answer, stayed in its state (decision
	// 0631).
	questioned bool
	// requested is whether the log requests an invocation of the plan.
	requested bool
	// archiveSteps are the invocations of the plan's archive step, whose
	// result carries the workspace's tree, each with whether it archives the
	// change when it succeeds: a round that leaves a tree, or a later round
	// that compares with an archived tree. archived is whether one of them
	// succeeded, after which the plan's change is archived (decision 0672).
	// The kernel sets its archived tree on the same rule when it reads the
	// invocation.finished (internal/kernel/run.go), and the two must agree.
	archiveSteps map[string]bool
	archived     bool
	// escalation is the id of the plan's open escalation.raised, and
	// question its question.
	escalation, question string
	// inputTree is the input tree of the plan's last invocation, which is the
	// tree that its approval is for, and planning the invocations of the plan
	// whose output is a planning output.
	inputTree string
	planning  map[string]bool
	// checks are the invocations of the plan whose output is a refinement
	// check output, and check the result of the last of them, or nil
	// (requirement NCK-005).
	checks map[string]bool
	check  *checkResult
	// writings are the invocations of the plan that write a refinement
	// plan's changes, with their input trees, and proposal the result of
	// the last of them, or nil (requirement PLN-006).
	writings map[string]string
	proposal *proposal
	// changes are the changes of the plan's last planning output to its
	// rough definition of done and its background (decision 0326).
	changes []change
	// withdrawn are the changes that an earlier planning output made and the
	// last left out or worded otherwise (decision 0457).
	withdrawn []change
	// grants are the plan's grant requests, in order, and grant the last that
	// no answer names, its open request, or nil (requirement PGR-006).
	grants []*requestOfGrant
	grant  *requestOfGrant
	// exceptions are the plan's exception requests, in order, granted the
	// exceptions granted for the plan, and approving the exception with entries
	// that an arbitration ruled for and a person has yet to answer, with the id of
	// the escalation that asks for the answer (requirements EXC-009 to EXC-012).
	exceptions         []*requestOfException
	granted            []grantedException
	approving          *requestOfException
	approvalEscalation string
	// rulings are the plan's arbitration rulings, in order, with the person's
	// reversals of them (requirement RVS-001).
	rulings []*ruling
}

// change is one change of a planning output, as protojson writes it.
type change struct {
	ID       string `json:"id"`
	Part     string `json:"part"`
	Change   string `json:"change"`
	Reason   string `json:"reason"`
	Decision string `json:"decision"`
}

// arbitrateAction is the action of the transition on asked that takes an agent
// run's request to arbitration, whatever the workflow names its states
// (requirement PGR-005).
const arbitrateAction = "arbitrate"

// planningOutputName is the full name of the output message of planning, and
// mergeApprovalGate the gate of the state in which a plan waits for a
// person's approval, whatever the workflow names that state.
const (
	planningOutputName = "form31.workflow.v1alpha1.PlanningOutput"
	mergeApprovalGate  = "mergeApproval"
)

// readPlans returns the plans of the log, in the order they were added.
func readPlans(ctx context.Context, s *Session) ([]*plan, map[string]*plan, error) {
	res, err := s.Client.Query(ctx, &controlplanev1alpha1.QueryRequest{Filter: &controlplanev1alpha1.Filter{Types: []string{
		events.TypePlanAdded, events.TypeTransitionFired, events.TypeInvocationRequested,
		events.TypeEscalationRaised, events.TypeEscalationResolved, events.TypeInvocationResult, events.TypeInvocationFinished,
		events.TypeGrantRequested, events.TypeGrantAllowed, events.TypeGrantRefused,
		events.TypeExceptionRequested, events.TypeArbitrationRuled, events.TypeRulingReversed,
	}}})
	if err != nil {
		return nil, nil, fmt.Errorf("cannot read the log: %w", err)
	}
	var order []*plan
	byName := map[string]*plan{}
	resolved := map[string]bool{}
	byInvocation := map[string]*plan{}
	for _, entry := range res.GetEvents() {
		if err := readEvent(entry.GetEvent(), &order, byName, resolved, byInvocation); err != nil {
			return nil, nil, err
		}
	}
	for _, p := range order {
		if resolved[p.escalation] {
			p.escalation, p.question = "", ""
		}
		p.grant = openGrant(p.grants, resolved)
	}
	return order, byName, nil
}

// eventData returns the data of the event e as the message of its type.
func eventData(e *cloudeventsv1.CloudEvent) (any, error) {
	data, err := events.Data(e.GetType())
	if err != nil {
		return nil, err
	}
	if err := e.GetProtoData().UnmarshalTo(data); err != nil {
		return nil, fmt.Errorf("the data of the event %s: %w", e.GetId(), err)
	}
	return data, nil
}

// indexPlan adds the plan that build returns for d, a plan.added, to order and
// byName, unless the log added a plan of that name before: the first plan.added
// of a name wins.
func indexPlan[P any](order *[]*P, byName map[string]*P, d *eventsv1alpha1.PlanAdded, build func() *P) {
	if _, ok := byName[d.GetPlan()]; ok {
		return
	}
	p := build()
	byName[d.GetPlan()] = p
	*order = append(*order, p)
}

// readEvent adds what e says of a plan. resolved holds the ids of the
// escalations and of the grant requests that an answer names, and
// byInvocation the plan of each invocation that the log requested.
func readEvent(e *cloudeventsv1.CloudEvent, order *[]*plan, byName map[string]*plan, resolved map[string]bool, byInvocation map[string]*plan) error {
	data, err := eventData(e)
	if err != nil {
		return err
	}
	readException(e.GetId(), data, byName)
	readRuling(e.GetId(), data, byName)
	switch d := data.(type) {
	case *eventsv1alpha1.PlanAdded:
		indexPlan(order, byName, d, func() *plan {
			return &plan{name: d.GetPlan(), track: d.GetTrack(), refinement: d.GetHandoff() != nil}
		})
	case *eventsv1alpha1.TransitionFired:
		if p, ok := byName[d.GetPlan()]; ok {
			p.questioned = d.GetTrigger() == questionedTrigger || p.questioned && d.GetToState() == d.GetFromState()
			p.state = d.GetToState()
			p.waitCause = d.GetWaitCause()
			p.waitSince = timeOf(e)
			p.readArbitration(d)
		}
	case *eventsv1alpha1.InvocationRequested:
		if p, ok := byName[d.GetPlan()]; ok {
			byInvocation[d.GetInvocation()] = p
			return p.readRequest(d)
		}
	case *eventsv1alpha1.InvocationResult:
		return readInvocationResult(d, byInvocation)
	case *eventsv1alpha1.InvocationFinished:
		readInvocationFinished(d, byInvocation)
	case *eventsv1alpha1.EscalationRaised:
		if p, ok := byName[d.GetPlan()]; ok {
			p.escalation, p.question = e.GetId(), d.GetQuestion()
		}
	case *eventsv1alpha1.EscalationResolved:
		resolved[d.GetEscalation()] = true
	case *eventsv1alpha1.GrantRequested:
		if p, ok := byName[d.GetPlan()]; ok {
			p.grants = append(p.grants, &requestOfGrant{
				id: e.GetId(), commands: d.GetCommands(), invocation: d.GetInvocation(), modelRole: d.GetModelRole(), state: d.GetState(),
			})
		}
	case *eventsv1alpha1.GrantAllowed:
		resolved[d.GetRequest()] = true
	case *eventsv1alpha1.GrantRefused:
		resolved[d.GetRequest()] = true
	}
	return nil
}

// waitCauseWords names each wait cause in words (requirement WAI-005).
var waitCauseWords = map[eventsv1alpha1.WaitCause]string{
	eventsv1alpha1.WaitCause_WAIT_CAUSE_QUESTION: "question",
	eventsv1alpha1.WaitCause_WAIT_CAUSE_APPROVAL: "approval",
	eventsv1alpha1.WaitCause_WAIT_CAUSE_ATTEMPTS: "attempts used up",
	eventsv1alpha1.WaitCause_WAIT_CAUSE_CAP:      "cap reached",
	eventsv1alpha1.WaitCause_WAIT_CAUSE_FAILED:   "failed run",
	eventsv1alpha1.WaitCause_WAIT_CAUSE_IN_DOUBT: "in doubt",
}

// waitWords returns the cause of the wait that p's last transition.fired
// started, in words, and the time it started when the log gives one; it is
// empty for a plan that does not wait (requirement WAI-005).
func (p *plan) waitWords() string {
	words, ok := waitCauseWords[p.waitCause]
	if !ok {
		return ""
	}
	if p.waitSince.IsZero() {
		return words
	}
	return words + " since " + p.waitSince.UTC().Format(time.RFC3339)
}

// timeOf returns the time attribute of e, or the zero time when it has none.
func timeOf(e *cloudeventsv1.CloudEvent) time.Time {
	at, _ := events.TimeOf(e)
	return at
}

// readRequest notes that the plan has an invocation, the input tree of its
// last, and whether the invocation is a planning invocation.
func (p *plan) readRequest(d *eventsv1alpha1.InvocationRequested) error {
	p.requested = true
	doc, err := events.Document(d)
	if err != nil {
		return err
	}
	p.inputTree = doc.GetInput().GetTree()
	if doc.GetReturnsTree() {
		if p.archiveSteps == nil {
			p.archiveSteps = map[string]bool{}
		}
		p.archiveSteps[d.GetInvocation()] = doc.GetArchivedTree() != ""
	}
	if p.planning == nil {
		p.planning = map[string]bool{}
	}
	p.planning[d.GetInvocation()] = doc.GetOutputMessage() == planningOutputName
	p.readCheckRequest(d, doc.GetOutputMessage())
	p.readRefiningRequest(d, doc.GetOutputMessage(), p.inputTree)
	return nil
}

// readInvocationResult adds what the result d says of the plan of its
// invocation, which byInvocation gives.
func readInvocationResult(d *eventsv1alpha1.InvocationResult, byInvocation map[string]*plan) error {
	p, ok := byInvocation[d.GetInvocation()]
	if !ok {
		return nil
	}
	if _, archiving := p.archiveSteps[d.GetInvocation()]; archiving && d.GetTree() != "" {
		p.archiveSteps[d.GetInvocation()] = true
	}
	p.readCheckResult(d)
	p.readRefiningResult(d)
	return p.readResult(d)
}

// readInvocationFinished notes that the plan of d's invocation, which
// byInvocation gives, has its change archived when d says that an archive
// step that archives it succeeded (decision 0672).
func readInvocationFinished(d *eventsv1alpha1.InvocationFinished, byInvocation map[string]*plan) {
	if p, ok := byInvocation[d.GetInvocation()]; ok && p.archiveSteps[d.GetInvocation()] &&
		d.GetOutcome() == eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		p.archived = true
	}
}

// readResult keeps the changes of the result d of one of the plan's
// planning invocations, which replace those of an earlier one.
func (p *plan) readResult(d *eventsv1alpha1.InvocationResult) error {
	if !p.planning[d.GetInvocation()] || d.GetOutput() == "" {
		return nil
	}
	var out struct {
		Changes []change `json:"changes"`
	}
	if err := json.Unmarshal([]byte(d.GetOutput()), &out); err != nil {
		return fmt.Errorf("the planning output of %s does not parse: %w", d.GetInvocation(), err)
	}
	p.withdrawn = shared.Withdrawn(p.withdrawn, p.changes, out.Changes, func(a, b change) bool { return a == b })
	p.changes = out.Changes
	return nil
}

// stateOf returns the state that f31 status shows for p: the state its
// last transition entered, or waiting before it started, or else the
// workflow's initial state.
func stateOf(p *plan, initial string) string {
	switch {
	case p.state != "":
		return p.state
	case p.refinement:
		// A refinement plan has no dependencies and takes no slot, so it
		// starts as soon as it is added, in the initial state of the
		// refinement workflow, its check (decision 0338).
		return initial
	case !p.requested:
		return waiting
	}
	return initial
}

// status writes each plan's track, state and open escalation, one plan to
// a line in the order the plans were added, the approval request of each plan
// that awaits approval, what the last check of each refinement plan reported
// (requirement NCK-005), the open grant request of each plan that is not
// final (requirement PGR-006), the proposal of each refinement plan that waits
// for confirmation (requirement PLN-006), and then each model role that is on
// its fallback (decision 0246).
func status(ctx context.Context, s *Session, _ []string, w io.Writer) error {
	plans, _, err := readPlans(ctx, s)
	if err != nil {
		return err
	}
	wf, err := s.View.GetWorkflow(ctx, &controlplanev1alpha1.GetWorkflowRequest{})
	if err != nil {
		return fmt.Errorf("cannot read the workflow: %w", err)
	}
	initial := wf.GetWorkflow().GetInitial()
	// A refinement plan starts in the initial state of the refinement
	// workflow, which is not the workflow's (decision 0337).
	initialOf := func(p *plan) string {
		if p.refinement {
			return wf.GetRefinementWorkflow().GetInitial()
		}
		return initial
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "PLAN\tTRACK\tSTATE\tWAIT\tESCALATION")
	for _, p := range plans {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", p.name, p.track, stateOf(p, initialOf(p)), p.waitWords(), oneLine(p.question))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	writeRequestsAndChecks(w, plans, wf.GetWorkflow(), initial)
	writeGrantedExceptions(w, plans, wf.GetWorkflow(), initial)
	writeRulings(w, plans, wf.GetWorkflow(), initial)
	writeGrantRequests(w, plans, wf.GetWorkflow(), wf.GetRefinementWorkflow(), initialOf)
	confirming := confirmingStates(wf.GetRefinementWorkflow())
	for _, p := range plans {
		if p.refinement && p.proposal != nil && confirming[stateOf(p, initialOf(p))] {
			writeProposal(w, p)
		}
	}
	switched, err := switchedRoles(ctx, s)
	if err != nil {
		return err
	}
	return writeSwitchedRoles(w, switched)
}

// writeRequestsAndChecks writes the approval request of each plan that
// waits in a state of wf with the merge approval gate, and then what the
// last check of each refinement plan reported (requirement NCK-005).
func writeRequestsAndChecks(w io.Writer, plans []*plan, wf *workflowv1alpha1.Workflow, initial string) {
	approval := map[string]bool{}
	for _, st := range wf.GetStates() {
		if st.GetGate() == mergeApprovalGate {
			approval[st.GetName()] = true
		}
	}
	for _, p := range plans {
		if !p.refinement && approval[stateOf(p, initial)] {
			writeApprovalRequest(w, p)
		}
	}
	for _, p := range plans {
		if p.refinement && p.check != nil {
			writeRefinementCheck(w, p)
		}
	}
}

// writeApprovalRequest writes the approval request of a plan that waits for
// a person's approval (decisions 0321 and 0326): the tree to approve, which
// is the input tree of the plan's last invocation, and the changes that the
// plan made to its rough definition of done and its background, from its last
// planning output, each with the part it changes, what and why and the
// recorded decision it is to, or none.
func writeApprovalRequest(w io.Writer, p *plan) {
	_, _ = fmt.Fprintf(w, "\nApproval request: %s\nTree to approve: %s\nChanges to the definition of done and the background:\n", p.name, p.inputTree)
	if len(p.changes) == 0 {
		_, _ = fmt.Fprintln(w, "- none")
	}
	writeChanges(w, p.changes)
	if len(p.withdrawn) > 0 {
		_, _ = fmt.Fprintln(w, "Changes an earlier planning output made and the last one left out or worded otherwise, which the plan no longer makes:")
		writeChanges(w, p.withdrawn)
	}
}

// writeChanges writes each change of changes with the part it changes, what
// and why and the recorded decision it is to, or none.
func writeChanges(w io.Writer, changes []change) {
	for _, c := range changes {
		part, decision := "background", "none"
		if c.Part == "PART_DEFINITION_OF_DONE" {
			part = "definition of done"
		}
		if d := strings.TrimSpace(c.Decision); d != "" {
			decision = d
		}
		_, _ = fmt.Fprintf(w, "- %s: %s\n  Reason: %s\n  Decision: %s\n", part, oneLine(c.Change), oneLine(c.Reason), decision)
	}
}

// oneLine returns text with its white space, newlines included, joined to
// single spaces.
func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// attributes returns the attributes of an event of the person about the
// plan, with a new id. The control plane sets its tenant from the person's
// identity.
func attributes(s *Session, plan string) events.Attributes {
	return events.Attributes{ID: "person-" + rand.Text(), Source: "/person/" + s.Person, Subject: plan, Tenant: "person"}
}

// appendAsPerson appends e, the result of events.New, as the person.
func appendAsPerson(ctx context.Context, s *Session, e *cloudeventsv1.CloudEvent, err error) error {
	if err != nil {
		return err
	}
	_, err = s.Client.Append(ctx, &controlplanev1alpha1.AppendRequest{Events: []*cloudeventsv1.CloudEvent{e}})
	return err
}

// addFlags are the flags of f31 add.
type addFlags struct {
	track     string
	dependsOn plans
	signoff   signoffFlag
	// changeCommit is the commit of --change, whose change folder of the
	// plan the plan starts with, or "" for none (requirement PLN-016).
	changeCommit string
	changeTree   func(ctx context.Context, tree, folder string) (string, bool, error)
}

// plans is a flag that may be given more than once, each time with one
// plan or a comma-separated list.
type plans []string

func (p *plans) String() string { return strings.Join(*p, ",") }

func (p *plans) Set(v string) error {
	for name := range strings.SplitSeq(v, ",") {
		if name = strings.TrimSpace(name); name != "" {
			*p = append(*p, name)
		}
	}
	return nil
}

// define defines the flags of f31 add.
func (a *addFlags) define(fs *flag.FlagSet) {
	fs.StringVar(&a.track, "track", "", "the track the plan joins (required)")
	fs.Var(&a.dependsOn, "depends-on", "a plan of the same track that the plan depends on; may be given more than once")
	fs.StringVar(&a.changeCommit, "change", "", "a commit of the clone whose folder openspec/changes/<plan> the plan starts with")
	a.signoff.define(fs)
}

// add appends the plan.added of the plan as the person (decisions 0196 and
// 0198). The control plane refuses a plan that was added before and a
// dependency that is not an earlier plan of the same track.
func (a *addFlags) add(ctx context.Context, s *Session, args []string, w io.Writer) error {
	if a.track == "" {
		return fmt.Errorf("--track names no track")
	}
	name := args[0]
	if strings.ContainsAny(name+a.track, "\r\n") {
		return fmt.Errorf("the plan %q or the track %q holds a line break, which the message of the plan's head commit cannot hold", name, a.track)
	}
	signedOffBy, err := a.signoff.resolve(ctx)
	if err != nil {
		return err
	}
	change, err := a.changeOf(ctx, name)
	if err != nil {
		return err
	}
	e, err := events.New(&eventsv1alpha1.PlanAdded{Plan: name, Track: a.track, DependsOn: a.dependsOn, SignedOffBy: signedOffBy, ChangeTree: change}, attributes(s, name))
	if err = appendAsPerson(ctx, s, e, err); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "Added the plan %s to the track %s.\n", name, a.track)
	return err
}

// changeFolder returns the folder of the plan's change, which f31 confirm
// and f31 add --change take from a tree (requirements PLN-003, PLN-016).
func changeFolder(plan string) string { return "openspec/changes/" + plan }

// changeOf returns the tree that holds only the change folder of the plan
// name in the commit of --change, as f31 confirm records it, or "" when
// the flag is not given (requirement PLN-016). The plan's name must be a
// change name (decision 0283), as f31 confirm requires, because it names
// the folder: a name with "/" would name a folder inside another change,
// and one that ends with "/" a tree that git cannot read.
func (a *addFlags) changeOf(ctx context.Context, name string) (string, error) {
	if a.changeCommit == "" {
		return "", nil
	}
	if !changeName.MatchString(name) {
		return "", fmt.Errorf("the plan %q is not a change name of lowercase letters, digits and single hyphens, which --change needs to name its folder", name)
	}
	if a.changeTree == nil {
		return "", errors.New("f31 add --change needs the wiring to read the clone's trees")
	}
	folder := changeFolder(name)
	tree, ok, err := a.changeTree(ctx, a.changeCommit, folder)
	if err != nil {
		return "", fmt.Errorf("the change of %s in %s: %w", name, a.changeCommit, err)
	}
	if !ok {
		return "", fmt.Errorf("the clone has no commit %s, or that commit has no folder %s", a.changeCommit, folder)
	}
	return tree, nil
}

// results are the results that f31 ingest takes, by the name it is given.
var results = map[string]eventsv1alpha1.CheckIngested_Result{
	"passed":  eventsv1alpha1.CheckIngested_RESULT_PASSED,
	"failed":  eventsv1alpha1.CheckIngested_RESULT_FAILED,
	"pending": eventsv1alpha1.CheckIngested_RESULT_PENDING,
}

// isCommitName reports whether s is a commit name: 40 or 64 lower-case hex
// digits, of the sha1 and the sha256 object format.
func isCommitName(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range []byte(s) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// ingest appends the person's check.ingested of the check args[1] for the
// commit args[0] with the result args[2], until the forge adapter does
// (merge gates MRG-006). It is about the plan whose DCO check was requested
// with the commit as its head commit, so that the kernel decides the plan's
// outside checks gate again.
func ingest(ctx context.Context, s *Session, args []string, w io.Writer) error {
	commit, check, word := args[0], strings.TrimSpace(args[1]), args[2]
	result, ok := results[word]
	switch {
	case !ok:
		return fmt.Errorf("the result %q is not one that f31 takes: passed, failed or pending", word)
	case !isCommitName(commit):
		return fmt.Errorf("%q is not a commit: it is not 40 or 64 lower-case hex digits", commit)
	case check == "":
		return errors.New("the check has no name")
	}
	plan, err := planOfCommit(ctx, s, commit)
	if err != nil {
		return err
	}
	e, err := events.New(&eventsv1alpha1.CheckIngested{Check: check, Commit: commit, Result: result}, attributes(s, plan))
	if err = appendAsPerson(ctx, s, e, err); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "Recorded that the check %s %s for the commit %s of the plan %s.\n", check, word, commit, plan)
	return err
}

// planOfCommit returns the plan whose last invocation.requested gave commit as
// the plan's head commit: the plan that the commit is the head commit of. The
// kernel gives it to the DCO check of each plan (merge gates MRG-004), so the
// log names the plan once the plan has reached its DCO state.
func planOfCommit(ctx context.Context, s *Session, commit string) (string, error) {
	res, err := s.Client.Query(ctx, &controlplanev1alpha1.QueryRequest{Filter: &controlplanev1alpha1.Filter{Types: []string{events.TypeInvocationRequested}}})
	if err != nil {
		return "", fmt.Errorf("cannot read the log: %w", err)
	}
	plan := ""
	for _, entry := range res.GetEvents() {
		var d eventsv1alpha1.InvocationRequested
		if err := entry.GetEvent().GetProtoData().UnmarshalTo(&d); err != nil {
			return "", fmt.Errorf("the data of the event %s: %w", entry.GetEvent().GetId(), err)
		}
		doc, err := events.Document(&d)
		if err != nil {
			return "", fmt.Errorf("the invocation.requested %s: %w", entry.GetEvent().GetId(), err)
		}
		if doc.GetInput().GetHeadCommit().GetName() == commit {
			plan = d.GetPlan()
		}
	}
	if plan == "" {
		return "", fmt.Errorf("no plan has the head commit %s: the log has no request of a DCO check that names it; "+
			"it is the commit that f31 branch writes for a plan that has reached its DCO state", commit)
	}
	return plan, nil
}

// cancelPlan appends the person's cancel.requested of the plan, which the
// control plane decides with cancel before it appends it; the kernel then
// cancels the plan and asks its running invocation to stop (decision
// 0192).
func cancelPlan(ctx context.Context, s *Session, args []string, w io.Writer) error {
	name := args[0]
	_, byName, err := readPlans(ctx, s)
	if err != nil {
		return err
	}
	if _, ok := byName[name]; !ok {
		return fmt.Errorf("the log has no plan %s", name)
	}
	e, err := events.New(&eventsv1alpha1.CancelRequested{Plan: name, RequestedBy: s.Person}, attributes(s, name))
	if err = appendAsPerson(ctx, s, e, err); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "Asked to cancel the plan %s.\n", name)
	return err
}

// printLog writes the log of the invocation to w: its recent output while
// it runs, with a note to notes that it is not the whole log, or else its
// stored full log (decision 0232), or a line that says it has none yet.
func printLog(ctx context.Context, s *Session, invocation string, w, notes io.Writer) error {
	stream, err := s.View.ReadLog(ctx, &controlplanev1alpha1.ReadLogRequest{Invocation: invocation})
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	source, written := controlplanev1alpha1.ReadLogResponse_SOURCE_UNSPECIFIED, 0
	for {
		res, err := stream.Receive()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if len(res.GetOutput()) == 0 {
			source = res.GetSource()
			continue
		}
		if written == 0 && res.GetSource() == controlplanev1alpha1.ReadLogResponse_SOURCE_RECENT {
			_, _ = fmt.Fprintf(notes, "The invocation %s is running; this is its recent output.\n", invocation)
		}
		source = res.GetSource()
		n, err := w.Write(res.GetOutput())
		written += n
		if err != nil {
			return err
		}
	}
	switch {
	case written > 0:
		return nil
	case source == controlplanev1alpha1.ReadLogResponse_SOURCE_RECENT:
		_, err = fmt.Fprintf(w, "The invocation %s is running and has sent no output yet.\n", invocation)
	case source == controlplanev1alpha1.ReadLogResponse_SOURCE_STORED:
		_, err = fmt.Fprintf(w, "The stored log of the invocation %s is empty.\n", invocation)
	default:
		_, err = fmt.Fprintf(w, "The invocation %s has no log yet.\n", invocation)
	}
	return err
}
