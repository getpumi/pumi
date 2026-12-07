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
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	"getpumi.dev/pumi/internal/kernel/workflow"
	"getpumi.dev/pumi/internal/shared"
)

// This file holds the kernel's part of an agent's request for an exception
// (requirements EXC-001 to EXC-014, decisions 0434 to 0437): the request that
// the kernel follows from a run's output, how it goes to arbitration as a
// dispute does, how the plan goes back to the state that asked, and what a
// ruling or a person's answer leaves for the next tasks. The kernel keeps
// nothing of it that it cannot rebuild from the log.

// excAsk is the request of an agent run whose output asks for an exception: the
// request, whether the output also lists command requests, the model role,
// state and tree of the run, and why the request cannot be argued, or "" when it
// can (requirement EXC-003).
type excAsk struct {
	request      *harnessv1alpha1.ExceptionRequest
	withCommands bool
	role, state  string
	tree         string
	why          string
}

// openRequest is the plan's last request: the event that records it, the run
// that asked, its model role, state and tree, and the request itself, a grant
// request of an agent run or an exception request. The plan goes back to the
// state that asked after the request's arbitration (requirements EXC-005 to
// EXC-007).
type openRequest struct {
	id, invocation, role, state, tree string
	grant                             *eventsv1alpha1.GrantRequested
	exception                         *eventsv1alpha1.ExceptionRequested
}

// refusedException is an exception that was refused for the plan, with the
// reason: a ruling's, a person's or why it could not be argued. A request that
// an arbitration or a person refused is not argued again (requirement EXC-003).
type refusedException struct {
	request *harnessv1alpha1.ExceptionRequest
	reason  string
	// refused is whether an arbitration or a person refused it, and not only
	// that it could not be argued.
	refused bool
}

// grantedException is an exception that an arbitration or a person granted for
// the plan, with the ruling's reason (requirement EXC-009).
type grantedException struct {
	request *harnessv1alpha1.ExceptionRequest
	reason  string
}

// exceptionRequestOf returns the exception request that the output out, of the
// message named message, holds, or nil when the message has none, the output has
// none or it does not parse.
func exceptionRequestOf(message, out string) *harnessv1alpha1.ExceptionRequest {
	mt, err := protoregistry.GlobalTypes.FindMessageByName(protoreflect.FullName(message))
	if err != nil {
		return nil
	}
	fd := mt.Descriptor().Fields().ByName("exception_request")
	if fd == nil {
		return nil
	}
	m := mt.New().Interface()
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal([]byte(out), m); err != nil || !m.ProtoReflect().Has(fd) {
		return nil
	}
	req, _ := m.ProtoReflect().Get(fd).Message().Interface().(*harnessv1alpha1.ExceptionRequest)
	return req
}

// canTry reports whether the workflow has a transition of action on trigger, or
// of any action when action is "", that holds under the project's archive step,
// declared by state or by one of its superstates.
func (r *planRun) canTry(state string, trigger workflow.Trigger, action string) bool {
	for _, t := range r.wf.Transitions() {
		if t.Trigger != trigger || (action != "" && t.Action != action) || !t.Holds(r.k.cfg.Project.ArchiveStep) {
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

// canArbitrate reports whether the state tries arbitrate on asked, so that a
// request of its run can be argued (requirement EXC-005).
func (r *planRun) canArbitrate(state string) bool {
	return r.canTry(state, workflow.Asked, arbitrateAction)
}

// unarguable returns why the request of x, which the run of state made, cannot
// be argued, or "" when it can (requirement EXC-003).
func (r *planRun) unarguable(x *excAsk, state string) string {
	req := x.request
	switch {
	case x.withCommands:
		return "the output lists command requests as well; ask for commands and for an exception in separate runs"
	case !r.canArbitrate(state):
		return "the state " + state + " cannot stop to ask for an exception: it does not try arbitrate on asked"
	case req.GetKind() == harnessv1alpha1.ExceptionRequest_KIND_UNSPECIFIED:
		return "the request names no kind of exception"
	case strings.TrimSpace(req.GetReason()) == "":
		return "the request gives no reason"
	case req.GetKind() == harnessv1alpha1.ExceptionRequest_KIND_DEFERRAL && len(req.GetEntries()) > 0:
		return "a deferral has no entries; name the deferred work in deferred"
	case req.GetKind() != harnessv1alpha1.ExceptionRequest_KIND_DEFERRAL && len(req.GetEntries()) == 0:
		return "a " + shared.ExceptionKindWords(req.GetKind()) + " needs entries: each a path at a protected path and the file's whole new content"
	}
	for _, e := range req.GetEntries() {
		if err := shared.CheckWorkspacePath(e.GetPath()); err != nil {
			return "an entry must name one file of the workspace, and " + code(e.GetPath()) + " does not"
		}
		ok, err := shared.MatchesAny(e.GetPath(), r.k.cfg.Project.ProtectedPaths)
		if err != nil || !ok {
			return "an entry must be at a protected path, and " + code(e.GetPath()) + " is not at one"
		}
	}
	if f := r.refusedForThePlan(req); f != nil {
		return "agents cannot appeal: a " + shared.ExceptionKindWords(req.GetKind()) + " of the rule " + code(req.GetRule()) + " was refused for this plan: " + f.reason
	}
	if g := r.grantedByReversal(req); g != nil {
		return "a person reversed the arbitration's ruling on a " + shared.ExceptionKindWords(req.GetKind()) + " of the rule " + code(req.GetRule()) + " and granted it for this plan, which agents cannot ask about again: " + g.reason
	}
	return ""
}

// refusedForThePlan returns the refusal by an arbitration or a person of an
// exception of the kind and rule of req, whichever role's request it refused, or
// nil: a refusal holds for the plan (requirement EXC-003, decision 0481).
func (r *planRun) refusedForThePlan(req *harnessv1alpha1.ExceptionRequest) *refusedException {
	for _, role := range slices.Sorted(maps.Keys(r.excRefused)) {
		for _, f := range r.excRefused[role] {
			if f.refused && f.request.GetKind() == req.GetKind() && f.request.GetRule() == req.GetRule() {
				return &f
			}
		}
	}
	return nil
}

// grantedByReversal returns the exception of the kind and rule of req that a
// person's reversal of a ruling granted for the plan, or nil: the agent cannot
// ask for it again (requirement RVS-003).
func (r *planRun) grantedByReversal(req *harnessv1alpha1.ExceptionRequest) *grantedException {
	for _, g := range r.reversedExc {
		if g.request.GetKind() == req.GetKind() && g.request.GetRule() == req.GetRule() {
			return &g
		}
	}
	return nil
}

// markAsked records, when the agent run invocation succeeded and stopped to ask,
// what its request needs: the run's model role, state and tree, why an
// exception request cannot be argued, and the commands that cannot be granted,
// which are refused to the role. It reports whether the run asked. The record is
// made as the kernel follows the run's invocation.finished, so that a restart
// makes it again (requirements ASK-010 and EXC-003).
func (r *planRun) markAsked(invocation, state, tree string, haveTree bool) bool {
	a, x := r.k.asks[invocation], r.k.excs[invocation]
	if a == nil && x == nil {
		return false
	}
	doc := r.k.documents[invocation]
	role := doc.GetModelRole()
	if !haveTree {
		tree = doc.GetInput().GetTree()
	}
	if a != nil {
		a.role, a.state, a.tree = role, state, tree
		a.refused = r.unaskable(a, state)
		for _, c := range a.refused {
			r.refuseRole(role, c)
		}
	}
	if x != nil {
		x.role, x.state, x.tree = role, state, tree
		if x.why = r.unarguable(x, state); x.why != "" {
			r.refuseException(role, refusedException{request: x.request, reason: x.why})
		}
	}
	return true
}

// refuseException records that the exception was refused to the runs of the
// model role, unless it is already recorded with the same reason.
func (r *planRun) refuseException(role string, f refusedException) {
	if !slices.ContainsFunc(r.excRefused[role], func(g refusedException) bool {
		return g.request.GetKind() == f.request.GetKind() && g.request.GetRule() == f.request.GetRule() && g.reason == f.reason
	}) {
		r.excRefused[role] = append(r.excRefused[role], f)
	}
}

// checkException checks the exception request x of the run whose result is e,
// and returns the trigger to fire: failed when it cannot be argued, which
// appends nothing, and otherwise asked, after it appended exception.requested,
// caused by e, once for the invocation (requirements EXC-003 and EXC-004).
func (r *planRun) checkException(ctx context.Context, e *cloudeventsv1.CloudEvent, x *excAsk) (workflow.Trigger, error) {
	if x.why != "" {
		return workflow.Failed, nil
	}
	if r.k.exceptionAsked[r.invocation] {
		r.takeRequestOfRun(r.invocation)
		return workflow.Asked, nil
	}
	req := &eventsv1alpha1.ExceptionRequested{
		Plan: r.plan, Invocation: r.invocation, ModelRole: x.role, State: x.state, Request: x.request, Tree: x.tree,
	}
	ev, err := r.event(req, e.GetId())
	if err != nil {
		return "", err
	}
	if err := r.append(ctx, []*cloudeventsv1.CloudEvent{ev}); err != nil {
		return "", err
	}
	r.k.exceptionAsked[r.invocation] = true
	r.k.exceptionRequests[ev.GetId()] = req
	r.open = &openRequest{id: ev.GetId(), invocation: r.invocation, role: x.role, state: x.state, tree: x.tree, exception: req}
	return workflow.Asked, nil
}

// takeRequestOfRun makes the request that the log records for the run invocation
// the plan's open request. A kernel that starts again after it appended the
// request finds it in the log it indexed, before the event that it follows has
// been handled (requirements EXC-004 and EXC-006).
func (r *planRun) takeRequestOfRun(invocation string) {
	q := r.k.requestOfRun[invocation]
	switch {
	case q == nil:
	case q.exception != nil:
		r.openException(q.id, q.exception)
	default:
		r.openGrant(q.id, q.grant)
	}
}

// openGrant records the grant request g, which the event id records, as the
// plan's open request when an agent run made it.
func (r *planRun) openGrant(id string, g *eventsv1alpha1.GrantRequested) {
	if g.GetModelRole() == "" {
		return
	}
	tree := r.k.documents[g.GetInvocation()].GetInput().GetTree()
	if a := r.k.asks[g.GetInvocation()]; a != nil && a.tree != "" {
		tree = a.tree
	}
	r.open = &openRequest{id: id, invocation: g.GetInvocation(), role: g.GetModelRole(), state: g.GetState(), tree: tree, grant: g}
}

// openException records the exception request x, which the event id records, as
// the plan's open request.
func (r *planRun) openException(id string, x *eventsv1alpha1.ExceptionRequested) {
	r.open = &openRequest{id: id, invocation: x.GetInvocation(), role: x.GetModelRole(), state: x.GetState(), tree: x.GetTree(), exception: x}
}

// noRequestArbitration returns why the plan's open request cannot be argued, or
// "" when it can: a grant request whose every command is within the ceiling and
// not refused by an arbitration, and some model role may challenge and rule it
// (requirements EXC-005, EXC-008 and ARB-006, decisions 0355 and 0428).
func (r *planRun) noRequestArbitration() string {
	q := r.open
	if q == nil {
		return "arbitrate not asked, as the plan has no request"
	}
	if q.grant != nil {
		ceiling := r.k.cfg.Base.GetCapabilities().GetCommands()
		for _, c := range q.grant.GetCommands() {
			switch {
			case r.rulingReversed[c.GetCommand()]:
				return "arbitrate not asked, as a person reversed the arbitration's ruling on the command " + code(c.GetCommand()) + " for the plan, so a person decides (decision 0429)"
			case r.rulingRefused[c.GetCommand()]:
				return "arbitrate not asked, as an arbitration refused the command " + code(c.GetCommand()) + " for the plan, so a person decides (decision 0435)"
			case !CommandWithin(c.GetCommand(), ceiling):
				return "arbitrate not asked, as the command " + code(c.GetCommand()) + " is beyond the project's ceiling, so a person decides (decision 0355)"
			}
		}
	}
	if r.arbiterRole("", r.ranOf(q.invocation)) == "" {
		return noArbiter
	}
	return ""
}

// noArbitrationFor returns why the kernel does not ask for arbitrate for the
// trigger of the plan's state: for a request, why it cannot be argued, and for
// any other trigger why the dispute of the state's gate cannot (requirements
// EXC-005 and ARB-001).
func (r *planRun) noArbitrationFor(trigger string) string {
	if trigger == string(workflow.Asked) {
		return r.noRequestArbitration()
	}
	return r.noArbitration()
}

// openRequestDispute records the dispute that a transition on arbitrate on asked
// opens: the plan's open request, argued on the request's tree, with the run
// that asked as the disputed run (requirement EXC-006). The kernel calls it as it
// fires the transition and again as it reads it from the log, with the same
// result.
func (r *planRun) openRequestDispute() {
	q := r.open
	if q == nil {
		return
	}
	r.dispute = &dispute{
		matter: q.id, invocation: q.invocation, tree: q.tree, judges: []string{q.invocation},
		ran: r.ranOf(q.invocation), request: q,
	}
}

// requestSection returns the section that says what is asked for: the request,
// its proof, each entry, and that a ruling for the work grants it (requirement
// EXC-006).
func (r *planRun) requestSection() string {
	q := r.dispute.request
	var b strings.Builder
	fmt.Fprintf(&b, "## The request\n\nThe run %s of the state %s asked, on the tree `%s`. A ruling for the work grants the request, and a ruling against it refuses it.\n",
		q.invocation, q.state, r.dispute.tree)
	if q.grant != nil {
		b.WriteString("\nThe commands it asks for:\n\n")
		for _, c := range q.grant.GetCommands() {
			b.WriteString("- " + code(c.GetCommand()) + ": reason: " + oneLine(c.GetReason()) + "; task: " + code(c.GetTask()) + "\n")
		}
		return b.String()
	}
	b.WriteString(requestLines(q.exception.GetRequest()))
	return b.String()
}

// requestLines returns the request in words, as a list, with its proof and each
// entry.
func requestLines(req *harnessv1alpha1.ExceptionRequest) string {
	var b strings.Builder
	b.WriteString("\n- kind: " + shared.ExceptionKindWords(req.GetKind()) + "\n")
	b.WriteString("- rule: " + code(req.GetRule()) + "\n")
	b.WriteString("- reason: " + oneLine(req.GetReason()) + "\n")
	b.WriteString("- task: " + code(req.GetTask()) + "\n")
	if req.GetDeferred() != "" {
		b.WriteString("- deferred work: " + oneLine(req.GetDeferred()) + "\n")
	}
	for _, line := range pointLines(req.GetPoints()) {
		b.WriteString("- " + line + "\n")
	}
	for _, e := range req.GetEntries() {
		b.WriteString("- the entry " + code(e.GetPath()) + ", whose whole new content is:\n\n```\n" + e.GetContent() + "\n```\n")
	}
	return b.String()
}

// reasonWords returns the reason and points of a ruling in words, on one line
// each, for the tasks that name a refused request.
func reasonWords(reason string, points []*harnessv1alpha1.Point) string {
	s := oneLine(reason)
	if lines := pointLines(points); len(lines) > 0 {
		s += " (" + strings.Join(lines, "; ") + ")"
	}
	return s
}

// applyRuling takes the ruling a, the arbitration.ruled that the kernel appended
// or that it reads from the log, of a request: a grant request's commands are
// allowed or refused to the model role of the run that asked, an exception that
// is granted with no entries is recorded as granted, and one that is refused as
// refused (requirements EXC-008, EXC-009 and EXC-012). An exception with entries
// that is granted waits for a person's yes. It does nothing for the ruling of a
// dispute, and applies a ruling once.
func (r *planRun) applyRuling(a *eventsv1alpha1.ArbitrationRuled) {
	if r.k.appliedRulings[a.GetRulingInvocation()] {
		return
	}
	r.k.appliedRulings[a.GetRulingInvocation()] = true
	r.rulings[a.GetMatter()] = a
	reason := reasonWords(a.GetReason(), a.GetPoints())
	if g, ok := r.k.grantRequests[a.GetMatter()]; ok && g.GetPlan() == r.plan && g.GetModelRole() != "" {
		if a.GetForWork() {
			r.allowRole(g.GetModelRole(), g.GetCommands())
			return
		}
		for _, c := range g.GetCommands() {
			r.refuseRole(g.GetModelRole(), refusedCommand{command: c.GetCommand(), reason: reason})
			r.rulingRefused[c.GetCommand()] = true
		}
		return
	}
	x, ok := r.k.exceptionRequests[a.GetMatter()]
	if !ok || x.GetPlan() != r.plan {
		return
	}
	switch {
	case !a.GetForWork():
		r.refuseException(x.GetModelRole(), refusedException{request: x.GetRequest(), reason: reason, refused: true})
	case shared.GrantedByRuling(x.GetRequest(), a.GetForWork()):
		r.granted = append(r.granted, grantedException{request: x.GetRequest(), reason: reason})
	}
}

// rulingGrantsEntries reports whether the plan's last ruling is for the open
// request and the request is an exception that has entries, which a person must
// say yes to (requirement EXC-010).
func (r *planRun) rulingGrantsEntries() bool {
	q := r.open
	if q == nil || q.exception == nil {
		return false
	}
	return shared.WaitsForAPersonsYes(q.exception.GetRequest(), r.rulings[q.id].GetForWork())
}

// waitsForApproval reports whether the state name is a wait for a person's yes
// or no to a granted exception.
func (r *planRun) waitsForApproval(name string) bool {
	return r.states[name].GetWait().GetExceptionApproval()
}

// skipsRequestMove reports whether the kernel skips the transition t: one for
// the requester only whose target is not the state whose run made the plan's open
// request, and one into the wait for a person's approval of an exception unless
// the plan's last ruling is for an exception request with entries. The wait's
// transition to itself after a denied resume is not skipped, so that the plan
// waits with a new question (requirements EXC-007 and EXC-010). It reads only
// what the log gives, so a replay skips the same transitions.
func (r *planRun) skipsRequestMove(t workflow.Transition) bool {
	// A transition for a reversal only is skipped in the same way, unless its
	// target is the reversed ruling's return state (requirement RVS-005).
	if t.Reversal {
		return r.skipsReversal(t)
	}
	if t.Requester {
		return r.open == nil || t.Target != r.open.state
	}
	return r.waitsForApproval(t.Target) && !r.rulingGrantsEntries()
}

// followApprovalAnswer takes the person's answer a, given while the plan waits
// for the approval of an exception: with a tree, it is the plan's head and its
// changes are a person's changes, and the exception is granted; with none, the
// exception is refused with the answer as the reason (requirements EXC-011 and
// EXC-012). An answer given while the plan is elsewhere is to another escalation.
func (r *planRun) followApprovalAnswer(a *eventsv1alpha1.EscalationResolved) {
	if !r.waitingApproval || r.open == nil || r.open.exception == nil {
		return
	}
	x := r.open.exception
	if a.GetTree() == "" {
		r.refuseException(x.GetModelRole(), refusedException{request: x.GetRequest(), reason: oneLine(a.GetAnswer()), refused: true})
		return
	}
	r.takeTree(a)
	// A yes given again after a denied resume grants the exception once.
	if slices.ContainsFunc(r.granted, func(g grantedException) bool { return g.request == x.GetRequest() }) {
		return
	}
	reason := reasonWords(r.rulings[r.open.id].GetReason(), r.rulings[r.open.id].GetPoints())
	r.granted = append(r.granted, grantedException{request: x.GetRequest(), reason: reason})
}

// approvalQuestion returns the question of the wait for a person's approval of
// an exception: the request, each entry's path and content, the ruling's reason
// and points with Pumi's checks of their evidence, and how to answer
// (requirement EXC-010).
func (r *planRun) approvalQuestion() string {
	q := r.open
	var b strings.Builder
	b.WriteString("An arbitration granted an exception that changes protected files, which only a person may approve (decisions 0142 and 0436). The request:\n")
	b.WriteString(requestLines(q.exception.GetRequest()))
	a := r.rulings[q.id]
	b.WriteString("\nThe ruling for it: " + oneLine(a.GetReason()) + "\n")
	check := r.k.results[a.GetRulingInvocation()].GetEvidenceCheck()
	s := &shown{problems: check.GetProblems(), reruns: slices.Clone(check.GetReruns())}
	for _, p := range a.GetPoints() {
		b.WriteString("- the point " + oneLine(p.GetPoint()) + " (" + p.GetOutcome().String() + ")\n")
		for _, e := range p.GetEvidence() {
			b.WriteString("  - " + s.line(e) + "\n")
		}
	}
	if len(check.GetProblems()) > 0 {
		list(&b, "What did not hold when Pumi checked the evidence:", check.GetProblems())
	}
	fmt.Fprintf(&b, "\nAnswer with `pumi grant %s yes`, which puts exactly the entries in the plan's tree, or with `pumi grant %s no <reason>`, which returns the work to the agent with your reason.", r.plan, r.plan)
	return b.String()
}

// exceptionQuestion returns the sentence that the question of an escalation on
// trigger adds when the plan's last invocation asked for an exception: that it
// cannot be argued, or what it asked for, or nothing (requirements EXC-003 and
// EXC-005).
func (r *planRun) exceptionQuestion(trigger string) string {
	x := r.k.excs[r.invocation]
	switch {
	case x == nil:
		return ""
	case trigger == string(workflow.Failed) && x.why != "":
		return " The run asked for an exception that cannot be argued: " + x.why + " (decision 0434)."
	case trigger == string(workflow.Asked):
		return " The run asked for the " + shared.ExceptionKindWords(x.request.GetKind()) + " of the rule " + code(x.request.GetRule()) + ": " +
			oneLine(x.request.GetReason()) + " (decision 0434)."
	}
	return ""
}

// grantedSection returns the section of an agent task that lists each exception
// granted for the plan, after a blank line, or nothing when none is (requirement
// EXC-009).
func (r *planRun) grantedSection() string {
	if len(r.granted) == 0 {
		return ""
	}
	items := make([]string, 0, len(r.granted))
	for _, g := range r.granted {
		items = append(items, shared.DescribeException(g.request)+"; the ruling's reason: "+g.reason)
	}
	return findingsList("\n## Granted exceptions",
		"These exceptions were granted for this plan only. Do not fail or redo the work for them:", items)
}

// refusedExceptionsSection returns the section of the task of an agent run of
// the model role that lists each exception refused to it, after a blank line, or
// nothing when none is (requirement EXC-012).
func (r *planRun) refusedExceptionsSection(role string) string {
	if len(r.excRefused[role]) == 0 {
		return ""
	}
	items := make([]string, 0, len(r.excRefused[role]))
	for _, f := range r.excRefused[role] {
		items = append(items, shared.ExceptionKindWords(f.request.GetKind())+", rule "+code(f.request.GetRule())+", task "+code(f.request.GetTask())+": "+f.reason)
	}
	return findingsList("\n## Refused exceptions",
		"These exceptions were refused. Work without them and do not ask for them again:", items)
}
