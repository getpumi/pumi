// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	"form31.dev/form31/api/policy"
)

// This file holds a person's say on a gate for a plan's current tree:
// f31 override and f31 approve (warn-instead-of-stop WRN-010 and
// WRN-013).

// currentTree returns the plan's current tree, the input tree of its last
// invocation, which the kernel decides its gates on. It refuses a plan
// that the log does not have and a plan with no tree, saying that there is
// nothing to do.
func currentTree(ctx context.Context, s *Session, name, do string) (*plan, error) {
	_, byName, err := readPlans(ctx, s)
	if err != nil {
		return nil, err
	}
	p, ok := byName[name]
	switch {
	case !ok:
		return nil, fmt.Errorf("the log has no plan %s", name)
	case p.inputTree == "":
		return nil, fmt.Errorf("the plan %s has no tree to %s", name, do)
	}
	return p, nil
}

// checksGate is the gate of the checking states, which the invariants guard
// and a person cannot override (basic-checks BAS-006).
const checksGate = "checks"

// overrideGate appends the person's override.recorded of the gate for the
// plan's current tree, the input tree of its last invocation, with the
// reason and the gate's last decision that denied the plan. It refuses an
// empty reason, a gate that is not settable, the confirmation gate, a plan
// that the log does not have and a gate that has not denied the plan
// (warn-instead-of-stop WRN-010).
func overrideGate(ctx context.Context, s *Session, args []string, w io.Writer) error {
	name, gate, reason := args[0], args[1], strings.Join(strings.Fields(strings.Join(args[2:], " ")), " ")
	switch {
	case reason == "":
		return fmt.Errorf("an override of the gate %s for the plan %s needs a reason", gate, name)
	case gate == confirmationGate:
		return fmt.Errorf("the gate %s cannot be overridden; a person confirms with f31 confirm", gate)
	case gate == checksGate:
		return fmt.Errorf("the gate %s cannot be overridden; the invariants guard it, so that nothing passes a plan that breaks the basics", gate)
	case !slices.Contains(policy.SettableGates(), gate):
		return fmt.Errorf("%s is not a gate that can be overridden; the gates are %s", gate, strings.Join(policy.SettableGates(), ", "))
	}
	p, err := currentTree(ctx, s, name, "override the gate "+gate+" for")
	if err != nil {
		return err
	}
	decision, err := lastDenial(ctx, s, name, gate)
	if err != nil {
		return err
	}
	e, err := events.New(&eventsv1alpha1.OverrideRecorded{
		Person: s.Person, Decision: decision, Gate: gate, Tree: p.inputTree, Reason: reason, Plan: name,
	}, attributes(s, name))
	if err = appendAsPerson(ctx, s, e, err); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "Overrode the gate %s for the plan %s on the tree %s.\n", gate, name, p.inputTree)
	return err
}

// lastDenial returns the id of the gate's last enforced decision.made that
// denied the plan, which names its action and plan (warn-instead-of-stop
// WRN-011). A shadow decision is never one (shadow-profile SHD-003).
func lastDenial(ctx context.Context, s *Session, plan, gate string) (string, error) {
	res, err := s.Client.Query(ctx, &controlplanev1alpha1.QueryRequest{Filter: &controlplanev1alpha1.Filter{Types: []string{
		events.TypeDecisionMade,
	}}})
	if err != nil {
		return "", fmt.Errorf("cannot read the log: %w", err)
	}
	last := ""
	for _, entry := range res.GetEvents() {
		var d eventsv1alpha1.DecisionMade
		if err := entry.GetEvent().GetProtoData().UnmarshalTo(&d); err != nil {
			return "", fmt.Errorf("the data of the event %s: %w", entry.GetEvent().GetId(), err)
		}
		// A shadow decision is only a record, so it is no denial of the gate
		// (shadow-profile SHD-003).
		if d.GetMode() != eventsv1alpha1.DecisionMade_MODE_SHADOW && d.GetPlan() == plan && d.GetAction() == gate &&
			d.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_DENY {
			last = entry.GetEvent().GetId()
		}
	}
	if last == "" {
		return "", fmt.Errorf("the gate %s has not denied the plan %s", gate, plan)
	}
	return last, nil
}

// approveTree appends the person's approval of the plan's current tree,
// the input tree of its last invocation. It refuses a plan that the log
// does not have, a plan with no tree, and a refinement plan: its confirming
// state moves on any approval, and only f31 confirm adds the plans that it
// wrote with the approval (warn-instead-of-stop WRN-013, decision 0345).
func approveTree(ctx context.Context, s *Session, args []string, w io.Writer) error {
	name := args[0]
	p, err := currentTree(ctx, s, name, "approve")
	if err != nil {
		return err
	}
	if p.refinement {
		return fmt.Errorf("the plan %s is a refinement plan; confirm the plans it wrote with f31 confirm", name)
	}
	e, err := events.New(&eventsv1alpha1.ApprovalRecorded{
		Person: s.Person, Tree: p.inputTree, Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED,
	}, attributes(s, name))
	if err = appendAsPerson(ctx, s, e, err); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "Approved the tree %s of the plan %s.\n", p.inputTree, name)
	return err
}
