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
)

// warning is a warning.raised of the log, with its id and subject.
type warning struct {
	id, subject string
	data        *eventsv1alpha1.WarningRaised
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
			raised = append(raised, warning{id: e.GetId(), subject: e.GetAttributes()["subject"].GetCeString(), data: &w})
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
		plan := r.data.GetPlan()
		if plan == "" {
			// A gate-role runner's warning names no plan (decision 0352).
			plan = "none"
		}
		fmt.Fprintf(&b, "%s  gate %s  plan %s  tree %s\n  %s\n",
			r.id, r.data.GetGate(), plan, r.data.GetTree(), oneLine(r.data.GetMessage()))
	}
	if b.Len() == 0 {
		b.WriteString("No warning is open.\n")
	}
	_, err = io.WriteString(w, b.String())
	return err
}

// reviewWarning appends the person's warning.reviewed of the warning that
// args names, with the subject of the warning's event. It refuses an id that is not a warning.raised of the log and a
// warning that was already reviewed (warn-instead-of-stop WRN-004).
func reviewWarning(ctx context.Context, s *Session, args []string, w io.Writer) error {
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
	e, err := events.New(&eventsv1alpha1.WarningReviewed{Warning: id, Person: s.Person}, attributes(s, raised[i].subject))
	if err = appendAsPerson(ctx, s, e, err); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "Reviewed the warning %s.\n", id)
	return err
}
