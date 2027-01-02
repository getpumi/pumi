// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
)

// rejectTree appends the person's rejection of the current tree of a plan that
// waits for merge approval, with their comment: f31 reject <plan>
// <comment>... It refuses, and appends nothing, an empty comment, a plan that
// the log does not have and a plan that does not wait in a state with the
// merge approval gate (review-comments RVW-006).
func rejectTree(ctx context.Context, s *Session, args []string, w io.Writer) error {
	name, comment := args[0], strings.TrimSpace(strings.Join(args[1:], " "))
	if comment == "" {
		return errors.New("a rejection needs a comment, because the agent is told it")
	}
	p, err := currentTree(ctx, s, name, "reject")
	if err != nil {
		return err
	}
	wf, err := s.View.GetWorkflow(ctx, &controlplanev1alpha1.GetWorkflowRequest{})
	if err != nil {
		return fmt.Errorf("cannot read the workflow: %w", err)
	}
	state := stateOf(p, wf.GetWorkflow().GetInitial())
	if !p.refinement && escalatedApprovalStates(wf.GetWorkflow())[state] {
		return fmt.Errorf("the plan %s waits for your answer in the state %s; answer with f31 answer, whose text goes to the next agent run (decision 0549)", name, state)
	}
	if p.refinement || !approvalStates(wf.GetWorkflow())[state] {
		return fmt.Errorf("a plan is rejected while it awaits approval, and the plan %s is in the state %s", name, state)
	}
	e, err := events.New(&eventsv1alpha1.ApprovalRecorded{
		Person: s.Person, Tree: p.inputTree, Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED, Comment: comment,
	}, attributes(s, name))
	if err = appendAsPerson(ctx, s, e, err); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "Rejected the tree %s of the plan %s.\n", p.inputTree, name)
	return err
}

// readReviews tells the control plane that the reviews of a plan's pull request
// are available, so that its waiting read starts at once: f31 read-reviews
// <plan>. It appends no event (review-comments RVW-002).
func readReviews(ctx context.Context, s *Session, args []string, w io.Writer) error {
	name := args[0]
	_, byName, err := readPlans(ctx, s)
	if err != nil {
		return err
	}
	if _, ok := byName[name]; !ok {
		return fmt.Errorf("the log has no plan %s", name)
	}
	if _, err := s.View.ReviewsAvailable(ctx, &controlplanev1alpha1.ReviewsAvailableRequest{Plan: name}); err != nil {
		return fmt.Errorf("cannot say that the reviews of the plan %s are available: %w", name, err)
	}
	_, err = fmt.Fprintf(w, "The reviews of the plan %s are read now if it waits for them.\n", name)
	return err
}

// escalatedApprovalStates returns the states that a state with the merge
// approval gate escalates to, where a person answers with f31 answer.
func escalatedApprovalStates(wf *workflowv1alpha1.Workflow) map[string]bool {
	approval := approvalStates(wf)
	escalated := map[string]bool{}
	for _, st := range wf.GetStates() {
		if !approval[st.GetName()] {
			continue
		}
		for _, t := range st.GetTransitions() {
			if t.GetAction() == "escalate" {
				escalated[t.GetTarget()] = true
			}
		}
	}
	return escalated
}
