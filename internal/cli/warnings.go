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
	"getpumi.dev/pumi/api/policy"
)

// warning is a warning.raised of the log, with its id.
type warning struct {
	id   string
	data *eventsv1alpha1.WarningRaised
}

// readWarnings returns the warnings of the log in the order they were
// raised, and the ids of those that a person reviewed.
func readWarnings(ctx context.Context, s *Session) ([]warning, map[string]bool, error) {
	res, err := s.Client.Query(ctx, &controlplanev1alpha1.QueryRequest{Filter: &controlplanev1alpha1.Filter{Types: []string{
		events.TypeWarningRaised, events.TypeWarningReviewed,
	}}})
	if err != nil {
		return nil, nil, fmt.Errorf("cannot read the log: %w", err)
	}
	var raised []warning
	reviewed := map[string]bool{}
	for _, entry := range res.GetEvents() {
		e := entry.GetEvent()
		switch e.GetType() {
		case events.TypeWarningRaised:
			var w eventsv1alpha1.WarningRaised
			if err := e.GetProtoData().UnmarshalTo(&w); err != nil {
				return nil, nil, fmt.Errorf("the data of the event %s: %w", e.GetId(), err)
			}
			raised = append(raised, warning{id: e.GetId(), data: &w})
		case events.TypeWarningReviewed:
			var r eventsv1alpha1.WarningReviewed
			if err := e.GetProtoData().UnmarshalTo(&r); err != nil {
				return nil, nil, fmt.Errorf("the data of the event %s: %w", e.GetId(), err)
			}
			reviewed[r.GetWarning()] = true
		}
	}
	return raised, reviewed, nil
}

// listWarnings writes each open warning, raised and not reviewed, with its
// id, gate, plan, tree and message, or that none is open
// (warn-instead-of-stop WRN-004).
func listWarnings(ctx context.Context, s *Session, _ []string, w io.Writer) error {
	raised, reviewed, err := readWarnings(ctx, s)
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, r := range raised {
		if reviewed[r.id] {
			continue
		}
		fmt.Fprintf(&b, "%s  gate %s  plan %s  tree %s\n  %s\n",
			r.id, r.data.GetGate(), r.data.GetPlan(), r.data.GetTree(), oneLine(r.data.GetMessage()))
	}
	if b.Len() == 0 {
		b.WriteString("No warning is open.\n")
	}
	_, err = io.WriteString(w, b.String())
	return err
}

// review appends the person's warning.reviewed of the warning that args
// names. It refuses an id that is not a warning.raised of the log and a
// warning that was already reviewed (warn-instead-of-stop WRN-004).
func review(ctx context.Context, s *Session, args []string, w io.Writer) error {
	id := args[0]
	raised, reviewed, err := readWarnings(ctx, s)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(raised, func(r warning) bool { return r.id == id })
	switch {
	case i < 0:
		return fmt.Errorf("the log has no warning %s", id)
	case reviewed[id]:
		return fmt.Errorf("the warning %s was already reviewed", id)
	}
	e, err := events.New(&eventsv1alpha1.WarningReviewed{Warning: id, Person: s.Person}, attributes(s, raised[i].data.GetPlan()))
	if err = appendAsPerson(ctx, s, e, err); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "Reviewed the warning %s.\n", id)
	return err
}

// override appends the person's override.recorded of the gate for the
// plan's current tree, the input tree of its last invocation, with the
// reason and the gate's last decision that denied the plan. It refuses an
// empty reason, a gate that is not settable, the confirmation gate, a plan
// that the log does not have and a gate that has not denied the plan
// (warn-instead-of-stop WRN-010).
func override(ctx context.Context, s *Session, args []string, w io.Writer) error {
	name, gate, reason := args[0], args[1], strings.Join(strings.Fields(strings.Join(args[2:], " ")), " ")
	switch {
	case reason == "":
		return fmt.Errorf("an override of the gate %s for the plan %s needs a reason", gate, name)
	case gate == confirmationGate:
		return fmt.Errorf("the gate %s cannot be overridden; a person confirms with pumi confirm", gate)
	case !slices.Contains(policy.SettableGates(), gate):
		return fmt.Errorf("%s is not a gate that can be overridden; the gates are %s", gate, strings.Join(policy.SettableGates(), ", "))
	}
	_, byName, err := readPlans(ctx, s)
	if err != nil {
		return err
	}
	p, ok := byName[name]
	switch {
	case !ok:
		return fmt.Errorf("the log has no plan %s", name)
	case p.inputTree == "":
		return fmt.Errorf("the plan %s has no tree to override the gate %s for", name, gate)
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

// lastDenial returns the id of the gate's last decision.made that denied
// the plan, which names its action and plan (warn-instead-of-stop
// WRN-011).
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
		if d.GetPlan() == plan && d.GetAction() == gate && d.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_DENY {
			last = entry.GetEvent().GetId()
		}
	}
	if last == "" {
		return "", fmt.Errorf("the gate %s has not denied the plan %s", gate, plan)
	}
	return last, nil
}

// approve appends the person's approval of the plan's current tree, the
// input tree of its last invocation. It refuses a plan that the log does
// not have and a plan with no tree (warn-instead-of-stop WRN-013).
func approve(ctx context.Context, s *Session, args []string, w io.Writer) error {
	name := args[0]
	_, byName, err := readPlans(ctx, s)
	if err != nil {
		return err
	}
	p, ok := byName[name]
	switch {
	case !ok:
		return fmt.Errorf("the log has no plan %s", name)
	case p.inputTree == "":
		return fmt.Errorf("the plan %s has no tree to approve", name)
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
