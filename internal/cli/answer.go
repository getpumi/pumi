// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"getpumi.dev/pumi/api/events"
	controlplanev1alpha1 "getpumi.dev/pumi/api/gen/pumi/controlplane/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
)

// answerFlags are the flags of pumi answer.
type answerFlags struct {
	// tree is the commit that holds the person's tasks for a person, or
	// empty.
	tree string
	// treeChanges is the wiring's Env.TreeChanges.
	treeChanges func(ctx context.Context, from, to string) (string, []*harnessv1alpha1.PersonChange, error)
}

// define defines the flags of pumi answer.
func (f *answerFlags) define(fs *flag.FlagSet) {
	fs.StringVar(&f.tree, "tree", "", "a commit that holds the plan's tasks for a person, done on the plan's head")
}

// answer appends the person's escalation.resolved of the plan's open
// escalation, with the arguments after the plan as the answer. With
// --tree, it is the answer of a plan that waits for its tasks for a
// person, and carries the commit's tree and each path that the person
// changed from the plan's last tree (decision 0470).
func (f *answerFlags) answer(ctx context.Context, s *Session, args []string, w io.Writer) error {
	name, text := args[0], strings.Join(args[1:], " ")
	_, byName, err := readPlans(ctx, s)
	if err != nil {
		return err
	}
	p, ok := byName[name]
	switch {
	case !ok:
		return fmt.Errorf("the log has no plan %s", name)
	case p.escalation == "":
		return fmt.Errorf("the plan %s has no open escalation", name)
	}
	// A plan that waits for a person's approval of an exception is answered with
	// pumi grant, which writes the tree of the entries (requirement EXC-011).
	if err := refuseApprovalWait(ctx, s, p); err != nil {
		return err
	}
	data := &eventsv1alpha1.EscalationResolved{Escalation: p.escalation, Person: s.Person, Answer: text}
	if f.tree != "" {
		if err := f.readTree(ctx, s, name, p.state, data); err != nil {
			return err
		}
	}
	e, err := events.New(data, attributes(s, name))
	if err = appendAsPerson(ctx, s, e, err); err != nil {
		return err
	}
	if data.GetTree() != "" {
		_, err = fmt.Fprintf(w, "Answered the escalation %s of the plan %s with the tree %s, which changes %d paths.\n",
			p.escalation, name, data.GetTree(), len(data.GetTreeChanges()))
		return err
	}
	_, err = fmt.Fprintf(w, "Answered the escalation %s of the plan %s.\n", p.escalation, name)
	return err
}

// readTree puts in data the tree of the commit --tree names and the paths
// it changes from the plan's tree, and refuses a plan whose state is
// not a wait for its tasks for a person.
func (f *answerFlags) readTree(ctx context.Context, s *Session, name, state string, data *eventsv1alpha1.EscalationResolved) error {
	wf, err := s.View.GetWorkflow(ctx, &controlplanev1alpha1.GetWorkflowRequest{})
	if err != nil {
		return fmt.Errorf("cannot read the workflow: %w", err)
	}
	waits := false
	for _, st := range wf.GetWorkflow().GetStates() {
		if st.GetName() == state && st.GetWait().GetTasksForAPerson() {
			waits = true
		}
	}
	if !waits {
		return fmt.Errorf("the plan %s does not wait for its tasks for a person, so --tree has no use", name)
	}
	trees, ok, err := readTrees(ctx, s, name)
	if err != nil {
		return err
	}
	// The plan's tree is its last tree, or its base tree before any
	// invocation changed it, as the kernel starts its invocations.
	from := trees.tree
	if from == "" {
		from = trees.base
	}
	if !ok || from == "" {
		return fmt.Errorf("the log has no tree of the plan %s", name)
	}
	tree, changes, err := f.treeChanges(ctx, from, f.tree)
	if err != nil {
		return fmt.Errorf("cannot read the tree of %s: %w", f.tree, err)
	}
	data.Tree, data.TreeChanges = tree, changes
	return nil
}
