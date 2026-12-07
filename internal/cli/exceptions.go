// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"getpumi.dev/pumi/api/events"
	controlplanev1alpha1 "getpumi.dev/pumi/api/gen/pumi/controlplane/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
)

// This file holds what a person sees and does of an agent's request for an
// exception: the yes or no to a granted exception whose entries change protected
// files, and the list of the exceptions granted for a plan (requirements EXC-009
// to EXC-012, decisions 0434 to 0437).

// requestOfException is an exception.requested of a plan: its event id, the
// request and its tree.
type requestOfException struct {
	id, tree string
	request  *harnessv1alpha1.ExceptionRequest
	// reason is the reason of the ruling for the request, once there is one.
	reason string
}

// grantedException is an exception that is granted for the plan: a deferral that
// an arbitration ruled for, or an exception with entries that a person said yes
// to (requirement EXC-009).
type grantedException struct {
	request *harnessv1alpha1.ExceptionRequest
	reason  string
}

// readException adds what the event of the data d, whose id is id, says of the
// exceptions of the plans: an exception request, the arbitration's ruling for it,
// which grants a deferral and leaves an exception with entries for a person's
// yes, and the person's answer to that, which is a yes when it has a tree
// (requirements EXC-009 to EXC-012).
func readException(id string, d any, byName map[string]*plan) {
	switch d := d.(type) {
	case *eventsv1alpha1.ExceptionRequested:
		if p, ok := byName[d.GetPlan()]; ok {
			p.exceptions = append(p.exceptions, &requestOfException{id: id, tree: d.GetTree(), request: d.GetRequest()})
		}
	case *eventsv1alpha1.ArbitrationRuled:
		if p, ok := byName[d.GetPlan()]; ok && d.GetForWork() {
			p.readRuling(d)
		}
	case *eventsv1alpha1.EscalationRaised:
		if p, ok := byName[d.GetPlan()]; ok && p.approving != nil && p.approvalEscalation == "" {
			p.approvalEscalation = id
		}
	case *eventsv1alpha1.EscalationResolved:
		for _, p := range byName {
			p.readApproval(d)
		}
	case *eventsv1alpha1.TransitionFired:
		// A person's answer that moves the plan out of the wait ends it; a denied
		// resume keeps the plan in the wait, with a new escalation.
		if p, ok := byName[d.GetPlan()]; ok && d.GetTrigger() == events.TypeEscalationResolved && d.GetFromState() != d.GetToState() {
			p.approving = nil
		}
	}
}

// readRuling takes the ruling d for the work: a deferral is granted, and an
// exception with entries waits for a person's yes.
func (p *plan) readRuling(d *eventsv1alpha1.ArbitrationRuled) {
	for _, x := range p.exceptions {
		if x.id != d.GetMatter() {
			continue
		}
		x.reason = oneLine(d.GetReason())
		if len(x.request.GetEntries()) == 0 {
			p.granted = append(p.granted, grantedException{request: x.request, reason: x.reason})
			continue
		}
		p.approving, p.approvalEscalation = x, ""
	}
}

// readApproval takes the answer d to the escalation of the plan's wait for the
// approval of an exception: a yes, an answer with a tree, grants the exception.
func (p *plan) readApproval(d *eventsv1alpha1.EscalationResolved) {
	if p.approving == nil || p.approvalEscalation == "" || p.approvalEscalation != d.GetEscalation() {
		return
	}
	if d.GetTree() != "" && !slices.ContainsFunc(p.granted, func(g grantedException) bool { return g.request == p.approving.request }) {
		p.granted = append(p.granted, grantedException{request: p.approving.request, reason: p.approving.reason})
	}
	p.approvalEscalation = ""
}

// readArbitration notes that the transition fired d took the plan's last grant
// request to arbitration, which a person does not answer (requirement PGR-005).
func (p *plan) readArbitration(d *eventsv1alpha1.TransitionFired) {
	if d.GetTrigger() == "asked" && d.GetToState() == requestAdvocating && len(p.grants) > 0 {
		p.grants[len(p.grants)-1].arbitrated = true
	}
}

// waitsForApproval reports whether the plan waits in a state of wf that waits for
// a person's approval of an exception.
func waitsForApproval(wf *workflowv1alpha1.Workflow, p *plan) bool {
	for _, st := range wf.GetStates() {
		if st.GetName() == p.state && st.GetWait().GetExceptionApproval() {
			return true
		}
	}
	return false
}

// refuseApprovalWait returns the error of pumi answer for a plan that waits for
// a person's approval of an exception, which is answered with pumi grant, or nil
// for any other plan (requirement EXC-011).
func refuseApprovalWait(ctx context.Context, s *Session, p *plan) error {
	wf, err := s.View.GetWorkflow(ctx, &controlplanev1alpha1.GetWorkflowRequest{})
	if err != nil {
		return fmt.Errorf("cannot read the workflow: %w", err)
	}
	if waitsForApproval(wf.GetWorkflow(), p) {
		return fmt.Errorf("the plan %s waits for your approval of an exception: answer with `pumi grant %s yes` or `pumi grant %s no <reason>`, not with pumi answer",
			p.name, p.name, p.name)
	}
	return nil
}

// approvalAnswer appends the person's answer to the approval of an exception,
// an escalation.resolved of the plan's open escalation: for a yes, the tree of
// the request's tree with each entry's content at its path, and each entry's
// path with its object, which the wiring gives; for a no, the reason and no tree
// (requirements EXC-011 and EXC-012).
func (f *grantWiring) approvalAnswer(ctx context.Context, s *Session, p *plan, yes bool, reason string, w io.Writer) error {
	x := p.approving
	switch {
	case x == nil:
		return fmt.Errorf("the plan %s waits for the approval of an exception, and the log has no ruling for its request", p.name)
	case p.escalation == "":
		return fmt.Errorf("the plan %s has no open escalation", p.name)
	}
	data := &eventsv1alpha1.EscalationResolved{Escalation: p.escalation, Person: s.Person, Answer: reason}
	verb := "Refused"
	if yes {
		if f.entriesTree == nil {
			return fmt.Errorf("the wiring writes no tree of the entries")
		}
		tree, changes, err := f.entriesTree(ctx, x.tree, x.request.GetEntries())
		if err != nil {
			return fmt.Errorf("cannot write the tree of the entries: %w", err)
		}
		data.Tree, data.TreeChanges = tree, changes
		verb = "Approved"
	}
	e, err := events.New(data, attributes(s, p.name))
	if err = appendAsPerson(ctx, s, e, err); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s the exception of the plan %s, whose request is the event %s.\n", verb, p.name, x.id)
	return err
}

// writeGrantedExceptions writes the exceptions granted for each plan that waits
// for its final approval, each with its kind, rule, deferred work or entries and
// the ruling's reason (requirement EXC-009).
func writeGrantedExceptions(w io.Writer, plans []*plan, wf *workflowv1alpha1.Workflow, initial string) {
	approval := map[string]bool{}
	for _, st := range wf.GetStates() {
		if st.GetGate() == mergeApprovalGate {
			approval[st.GetName()] = true
		}
	}
	for _, p := range plans {
		if p.refinement || !approval[stateOf(p, initial)] || len(p.granted) == 0 {
			continue
		}
		_, _ = fmt.Fprintf(w, "\nGranted exceptions: %s\n", p.name)
		for _, g := range p.granted {
			_, _ = fmt.Fprintf(w, "%s; the ruling's reason: %s\n", g.describe(), g.reason)
		}
	}
}

// describe returns the exception in words: its kind, rule, deferred work and
// the paths of its entries.
func (g grantedException) describe() string {
	item := "- " + exceptionKind(g.request.GetKind()) + ", rule `" + g.request.GetRule() + "`"
	if g.request.GetDeferred() != "" {
		item += ", deferred work: " + oneLine(g.request.GetDeferred())
	}
	var paths []string
	for _, e := range g.request.GetEntries() {
		paths = append(paths, "`"+e.GetPath()+"`")
	}
	if len(paths) > 0 {
		item += ", entries: " + strings.Join(paths, ", ")
	}
	return item
}

// exceptionKind returns the kind of an exception in words.
func exceptionKind(k harnessv1alpha1.ExceptionRequest_Kind) string {
	switch k {
	case harnessv1alpha1.ExceptionRequest_KIND_DEFERRAL:
		return "deferral"
	case harnessv1alpha1.ExceptionRequest_KIND_LICENSE_EXCEPTION:
		return "license exception"
	case harnessv1alpha1.ExceptionRequest_KIND_ALLOWLIST_ADDITION:
		return "allowlist addition"
	case harnessv1alpha1.ExceptionRequest_KIND_AGENT_IDENTITY:
		return "agent identity"
	case harnessv1alpha1.ExceptionRequest_KIND_LOOSENING:
		return "loosening of a gate"
	case harnessv1alpha1.ExceptionRequest_KIND_UNSPECIFIED:
	}
	return "exception"
}
