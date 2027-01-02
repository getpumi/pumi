// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/internal/shared"
)

// This file holds what a person sees and does of the rulings of a plan at final
// approval: the list that f31 status writes, and f31 reverse, which reverses a
// ruling with a reason (requirements RVS-001, RVS-002 and RVS-007, decision
// 0429).

// ruling is an arbitration.ruled of a plan: its event id, matter, which is a gate
// or the id of the event that records a request, whether it is for the work and
// from other makers, its reason, and the person's reversal of it, if any.
type ruling struct {
	id, matter  string
	forWork     bool
	otherMakers bool
	reason      string
	// reversed is whether a person reversed the ruling, with the person, the
	// reason and the tree of the last reversal.
	reversed       bool
	reversedBy     string
	reversalReason string
	reversedOn     string
}

// readRuling adds what the event of the data d, whose id is id, says of the
// rulings of the plans: an arbitration's ruling, and a person's reversal of it
// (requirement RVS-001).
func readRuling(id string, d any, byName map[string]*plan) {
	switch d := d.(type) {
	case *eventsv1alpha1.ArbitrationRuled:
		if p, ok := byName[d.GetPlan()]; ok {
			p.rulings = append(p.rulings, &ruling{
				id: id, matter: d.GetMatter(), forWork: d.GetForWork(), otherMakers: d.GetOtherMakers(), reason: oneLine(d.GetReason()),
			})
		}
	case *eventsv1alpha1.RulingReversed:
		if p, ok := byName[d.GetPlan()]; ok {
			if r := p.rulingByID(d.GetRuling()); r != nil {
				r.reversed, r.reversedBy, r.reversalReason, r.reversedOn = true, d.GetPerson(), oneLine(d.GetReason()), d.GetTree()
			}
		}
	}
}

// rulingByID returns the plan's ruling whose event id is id, or nil.
func (p *plan) rulingByID(id string) *ruling {
	for _, r := range p.rulings {
		if r.id == id {
			return r
		}
	}
	return nil
}

// matterWords returns the matter of a ruling in words: the disputed gate, or the
// request that the id names, with what it asked for.
func (p *plan) matterWords(matter string) string {
	for _, x := range p.exceptions {
		if x.id == matter {
			return shared.ExceptionRequestWords(x.request)
		}
	}
	for _, g := range p.grants {
		if g.id == matter {
			names := make([]string, 0, len(g.commands))
			for _, c := range g.commands {
				names = append(names, c.GetCommand())
			}
			return shared.CommandRequestWords(names)
		}
	}
	return shared.GateWords(matter)
}

// approvalStates returns the names of the states of wf that have the merge
// approval gate, whatever the workflow names them.
func approvalStates(wf *workflowv1alpha1.Workflow) map[string]bool {
	approval := map[string]bool{}
	for _, st := range wf.GetStates() {
		if st.GetGate() == mergeApprovalGate {
			approval[st.GetName()] = true
		}
	}
	return approval
}

// writeRulings writes, for each plan that waits in a state of wf with the merge
// approval gate, every ruling of the plan in log order, each with its event id,
// matter, whether it is for or against the work, whether it is from other makers,
// its reason and any reversal with its person and reason, or none for a plan with
// no ruling, and then how to reverse one (requirement RVS-001).
func writeRulings(w io.Writer, plans []*plan, wf *workflowv1alpha1.Workflow, initial string) {
	approval := approvalStates(wf)
	for _, p := range plans {
		if p.refinement || !approval[stateOf(p, initial)] {
			continue
		}
		_, _ = fmt.Fprintf(w, "\nRulings: %s\n", p.name)
		if len(p.rulings) == 0 {
			_, _ = fmt.Fprintln(w, "- none")
		}
		for _, r := range p.rulings {
			_, _ = fmt.Fprintln(w, p.rulingLine(r))
		}
		_, _ = fmt.Fprintf(w, "Reverse a ruling with `f31 reverse %s <ruling> <reason>`.\n", p.name)
	}
}

// rulingLine returns the line of the ruling r of the plan: its event id, matter,
// whether it is for or against the work and from other makers, its reason and its
// reversal, if any (requirement RVS-001).
func (p *plan) rulingLine(r *ruling) string {
	side, makers := "against the work", "not from other makers"
	if r.forWork {
		side = "for the work"
	}
	if r.otherMakers {
		makers = "from other makers"
	}
	line := fmt.Sprintf("- %s: %s, %s, %s; reason: %s", r.id, p.matterWords(r.matter), side, makers, r.reason)
	if r.reversed {
		line += fmt.Sprintf("; reversed by %s: %s", r.reversedBy, r.reversalReason)
	}
	return line
}

// reverseWiring is what f31 reverse needs of the wiring: the tree of the plan's
// tree with the entries of an exception in place (requirement RVS-007).
type reverseWiring struct {
	// entriesTree is the wiring's Env.EntriesTree.
	entriesTree func(ctx context.Context, tree string, entries []*harnessv1alpha1.ExceptionRequest_Entry) (string, []*harnessv1alpha1.PersonChange, error)
}

// reverse appends the ruling.reversed of the ruling of the plan with the reason,
// on the plan's current tree, which is the input tree of its last invocation:
// f31 reverse <plan> <ruling> <reason>... For a ruling against an exception with
// entries it carries the tree of the plan's tree with each entry's content at its
// path, and each path with its object. It refuses, and appends nothing, an empty
// reason, a plan that the log does not have or that is not in a state of the merge
// approval gate, an id that is no ruling of the plan, a ruling reversed already on that tree,
// and a ruling for an exception with entries, which a person's own answer decided
// (requirements RVS-002 and RVS-007).
func (f *reverseWiring) reverse(ctx context.Context, s *Session, args []string, w io.Writer) error {
	name, id, reason := args[0], args[1], oneLine(strings.Join(args[2:], " "))
	if reason == "" {
		return fmt.Errorf("a reversal of a ruling needs a reason, because the agent is told the reason")
	}
	_, byName, err := readPlans(ctx, s)
	if err != nil {
		return err
	}
	p, ok := byName[name]
	if !ok {
		return fmt.Errorf("the log has no plan %s", name)
	}
	wf, err := s.View.GetWorkflow(ctx, &controlplanev1alpha1.GetWorkflowRequest{})
	if err != nil {
		return fmt.Errorf("cannot read the workflow: %w", err)
	}
	if state := stateOf(p, wf.GetWorkflow().GetInitial()); p.refinement || !approvalStates(wf.GetWorkflow())[state] {
		return fmt.Errorf("a ruling is reversed at final approval, and the plan %s is in the state %s", name, state)
	}
	r := p.rulingByID(id)
	switch {
	case r == nil:
		return fmt.Errorf("the plan %s has no ruling %s", name, id)
	// A reversal on an earlier tree was denied, or the plan would not wait on
	// another tree, so only one on the tree that waits refuses another
	// (decision 0489).
	case r.reversed && r.reversedOn == p.inputTree:
		return fmt.Errorf("the ruling %s of the plan %s was reversed already on the tree %s, by %s", id, name, p.inputTree, r.reversedBy)
	case p.inputTree == "":
		return fmt.Errorf("the plan %s has no tree to bind the reversal to", name)
	}
	data := &eventsv1alpha1.RulingReversed{Plan: name, Ruling: id, Person: s.Person, Reason: reason, Tree: p.inputTree}
	if err := f.addEntries(ctx, p, r, data); err != nil {
		return err
	}
	e, err := events.New(data, attributes(s, name))
	if err = appendAsPerson(ctx, s, e, err); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "Reversed the ruling %s of the plan %s on the tree %s.\n", id, name, p.inputTree)
	return err
}

// addEntries gives the reversal data of the ruling r, which is against an
// exception request with entries, the tree of the plan's tree with each entry's
// content at its path and each path with its object, and refuses the reversal of
// a ruling for such a request, which a person's own answer decided (requirements
// RVS-002 and RVS-007, EXC-010).
func (f *reverseWiring) addEntries(ctx context.Context, p *plan, r *ruling, data *eventsv1alpha1.RulingReversed) error {
	var x *requestOfException
	for _, q := range p.exceptions {
		if q.id == r.matter {
			x = q
		}
	}
	if x == nil || len(x.request.GetEntries()) == 0 {
		return nil
	}
	if r.forWork {
		return fmt.Errorf("the ruling %s is for an exception with entries, which your own answer decided (requirement EXC-010), so it is not reversed here", r.id)
	}
	if f.entriesTree == nil {
		return fmt.Errorf("the wiring writes no tree of the entries")
	}
	tree, changes, err := f.entriesTree(ctx, data.GetTree(), x.request.GetEntries())
	if err != nil {
		return fmt.Errorf("cannot write the tree of the entries: %w", err)
	}
	data.EntriesTree, data.TreeChanges = tree, changes
	return nil
}
