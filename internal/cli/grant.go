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
)

// This file holds a person's answer to a plan's request for the commands
// beyond the project's limit: f31 grant (decisions 0356 and 0361,
// requirements PGR-005 and PGR-006).

// requestOfGrant is a grant.requested of a plan: its event id, its commands,
// and, for the request of an agent run that stopped to ask (decision 0357), the
// run, its model role and its state, which are empty for the commands of a
// planning output.
type requestOfGrant struct {
	id         string
	commands   []*eventsv1alpha1.GrantRequested_Command
	invocation string
	modelRole  string
	state      string
	// arbitrated is whether the plan took the request to arbitration, which a
	// person does not answer (requirement PGR-005).
	arbitrated bool
}

// openGrant returns the plan's last grant request, of grants in order, when
// no grant.allowed or grant.refused answers it and the plan did not take it to
// arbitration, or nil. An older request is never open, even when nothing
// answered it (decision 0365). answered holds the ids of the answered requests.
func openGrant(grants []*requestOfGrant, answered map[string]bool) *requestOfGrant {
	if len(grants) == 0 || answered[grants[len(grants)-1].id] || grants[len(grants)-1].arbitrated {
		return nil
	}
	return grants[len(grants)-1]
}

// grantWiring is what f31 grant needs of the wiring: the tree of a request's tree
// with the entries of an exception in place (requirement EXC-011).
type grantWiring struct {
	// entriesTree is the wiring's Env.EntriesTree.
	entriesTree func(ctx context.Context, tree string, entries []*harnessv1alpha1.ExceptionRequest_Entry) (string, []*harnessv1alpha1.PersonChange, error)
}

// grantAnswer appends the person's grant.allowed or grant.refused for the
// plan's open grant request: f31 grant <plan> yes [reason] and f31 grant
// <plan> no <reason>. For a plan that waits for the approval of an exception, it
// appends the escalation.resolved of the approval instead (requirements EXC-011
// and EXC-012). It refuses an answer that is not yes or no, a no with no
// reason, a plan that the log does not have and a plan with no open request, and
// appends nothing then.
func (f *grantWiring) grantAnswer(ctx context.Context, s *Session, args []string, w io.Writer) error {
	name, answer, reason := args[0], args[1], strings.Join(strings.Fields(strings.Join(args[2:], " ")), " ")
	if answer != "yes" && answer != "no" {
		return fmt.Errorf("the answer to a grant request is yes or no, not %q", answer)
	}
	if answer == "no" && reason == "" {
		return fmt.Errorf("a no to the grant request of the plan %s needs a reason, because the agent is told the reason", name)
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
	if waitsForApproval(wf.GetWorkflow(), p) {
		return f.approvalAnswer(ctx, s, p, answer == "yes", reason, w)
	}
	if p.grant == nil {
		return fmt.Errorf("the plan %s has no open grant request", name)
	}
	attrs := attributes(s, name)
	verb := "Allowed"
	e, err := events.New(&eventsv1alpha1.GrantAllowed{Plan: name, Request: p.grant.id, Person: s.Person, Reason: reason}, attrs)
	if answer == "no" {
		verb = "Refused"
		e, err = events.New(&eventsv1alpha1.GrantRefused{Plan: name, Request: p.grant.id, Person: s.Person, Reason: reason}, attrs)
	}
	if err = appendAsPerson(ctx, s, e, err); err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s the grant request %s of the plan %s.\n", verb, p.grant.id, name)
	return err
}

// finalStates returns the names of the final states of wf.
func finalStates(wf *workflowv1alpha1.Workflow) map[string]bool {
	final := map[string]bool{}
	for _, st := range wf.GetStates() {
		if st.GetFinal() != nil {
			final[st.GetName()] = true
		}
	}
	return final
}

// writeGrantRequests writes the open grant request of each plan that is not
// in a final state of its workflow, wf or, for a refinement plan, refinement:
// for an agent's request, the run, its model role and its state, and that the
// agent stopped to ask; each command with its reason and the task that uses it,
// and how to answer it (requirements PGR-006 and ASK-011).
func writeGrantRequests(w io.Writer, plans []*plan, wf, refinement *workflowv1alpha1.Workflow, initialOf func(*plan) string) {
	first, refined := finalStates(wf), finalStates(refinement)
	for _, p := range plans {
		final := first
		if p.refinement {
			final = refined
		}
		if p.grant == nil || final[stateOf(p, initialOf(p))] {
			continue
		}
		if g := p.grant; g.modelRole != "" {
			_, _ = fmt.Fprintf(w, "\nGrant request: %s\nThe agent run %s of the model role %s stopped to ask for commands in the state %s, each with its reason and task:\n",
				p.name, g.invocation, g.modelRole, g.state)
		} else {
			_, _ = fmt.Fprintf(w, "\nGrant request: %s\nCommands beyond the project's limit, each with its reason and task:\n", p.name)
		}
		for _, c := range p.grant.commands {
			_, _ = fmt.Fprintln(w, grantItem(c))
		}
		_, _ = fmt.Fprintf(w, "Answer with `f31 grant %[1]s yes` or `f31 grant %[1]s no <reason>`.\n", p.name)
	}
}

// grantItem is the line of a requested command with its reason and task.
func grantItem(c *eventsv1alpha1.GrantRequested_Command) string {
	item := "- `" + c.GetCommand() + "`: "
	if reason := oneLine(c.GetReason()); reason != "" {
		item += "reason: " + reason
	} else {
		item += "no reason given"
	}
	if task := strings.TrimSpace(c.GetTask()); task != "" {
		return item + "; task: `" + task + "`"
	}
	return item + "; no task named"
}
