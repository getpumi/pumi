// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/shared"
)

// planTrees is what the log says of a plan's trees, for f31 branch.
type planTrees struct {
	track string
	// signedOffBy is the sign-off of the plan's plan.added, or empty.
	signedOffBy string
	// commit is the plan's base commit: that of the plan's first
	// invocation.requested (decision 0313), and then the trunk commit of the
	// last trunk update that succeeded (trunk-update UPD-004).
	commit string
	// tree is the plan's last tree, and invocation the invocation named for
	// it: the newest tree that the result of an invocation that succeeded
	// carries, or the tree of the stopped agent run that such an invocation
	// started from and left as it was, named for the stopped run (decisions
	// 0315 and 0348).
	tree, invocation string
	// base is the input tree of the plan's first invocation, its base tree.
	base string
	// title is the title that the plan's last planning output that asks for
	// nothing gave, as it gave it, or empty (merge-message MSG-002).
	title string
}

// followUpsOutputName is the output message of a run that proposes follow-ups.
const followUpsOutputName = "form31.workflow.v1alpha1.FollowUpProposals"

// treeReader reads what the events of the log say of one plan's trees.
type treeReader struct {
	name string
	planTrees
	// added is whether the log adds the plan, and requested whether it
	// requests an invocation of it.
	added, requested bool
	// ours are the plan's invocations, and trees the trees of their
	// results until their invocation.finished.
	ours  map[string]bool
	trees map[string]string
	// inputs are the input trees of the plan's invocations, agentRuns
	// which of them are agent runs, and stoppedTree and stoppedInvocation
	// the last agent run that failed or reached a cap with a tree of its
	// result, until another does or an invocation succeeds (decisions 0348
	// and 0351).
	inputs    map[string]string
	agentRuns map[string]bool
	// documents are the documents of the plan's invocations, and titleOf the
	// wiring's reader of titles, or nil when no title is wanted.
	documents map[string]*runnerv1alpha1.Invocation
	titleOf   titleReader
	// baseOf is the wiring's reader of the base commit of a trunk update, or
	// nil when none is wanted, and moved the base commits of the plan's
	// updates until their invocation.finished.
	baseOf baseReader
	moved  map[string]string

	stoppedTree, stoppedInvocation string
}

// titleReader is the wiring's Env.PlanningTitle.
type titleReader func(doc *runnerv1alpha1.Invocation, res *eventsv1alpha1.InvocationResult) (string, bool, error)

// baseReader is the wiring's Env.UpdatedBase.
type baseReader func(doc *runnerv1alpha1.Invocation, res *eventsv1alpha1.InvocationResult) (string, bool, error)

// read reads what e says of the plan.
func (r *treeReader) read(e *cloudeventsv1.CloudEvent) error {
	data, err := events.Data(e.GetType())
	if err != nil {
		return err
	}
	if err := e.GetProtoData().UnmarshalTo(data); err != nil {
		return fmt.Errorf("the data of the event %s: %w", e.GetId(), err)
	}
	switch d := data.(type) {
	case *eventsv1alpha1.PlanAdded:
		if d.GetPlan() == r.name && !r.added {
			r.added, r.track, r.signedOffBy = true, d.GetTrack(), d.GetSignedOffBy()
		}
	case *eventsv1alpha1.InvocationRequested:
		return r.request(e, d)
	case *eventsv1alpha1.InvocationResult:
		if r.ours[d.GetInvocation()] && d.GetTree() != "" {
			r.trees[d.GetInvocation()] = d.GetTree()
		}
		if err := r.readBase(d); err != nil {
			return err
		}
		return r.readTitle(d)
	case *eventsv1alpha1.EscalationResolved:
		// A person's answer to the wait for the plan's tasks for a person
		// gives the plan its tree, which the checks start from (decision
		// 0470, requirement PRS-003). f31 answer gives a tree only in that
		// wait, and the kernel takes none from another answer.
		if d.GetTree() != "" && e.GetAttributes()["subject"].GetCeString() == r.name {
			r.tree, r.invocation = d.GetTree(), "the answer "+e.GetId()
			r.stoppedTree, r.stoppedInvocation = "", ""
		}
	case *eventsv1alpha1.InvocationFinished:
		r.finish(d)
	}
	return nil
}

// readTitle keeps the title that the result d gives the plan, when d is the
// result of an invocation of the plan and the wiring reads one from it
// (merge-message MSG-002).
func (r *treeReader) readTitle(d *eventsv1alpha1.InvocationResult) error {
	doc := r.documents[d.GetInvocation()]
	if r.titleOf == nil || doc == nil {
		return nil
	}
	title, ok, err := r.titleOf(doc, d)
	if err != nil {
		return err
	}
	if ok {
		r.title = title
	}
	return nil
}

// readBase keeps the base commit that the result d gives the plan once its
// invocation succeeds, when d is the result of an invocation of the plan and
// the wiring reads one from it (trunk-update UPD-004).
func (r *treeReader) readBase(d *eventsv1alpha1.InvocationResult) error {
	doc := r.documents[d.GetInvocation()]
	if r.baseOf == nil || doc == nil {
		return nil
	}
	commit, ok, err := r.baseOf(doc, d)
	if err != nil {
		return err
	}
	if ok {
		r.moved[d.GetInvocation()] = commit
	}
	return nil
}

// finish reads the invocation.finished d. Only an invocation that succeeded
// moves the plan's base commit, to that of its trunk update, and the plan's
// tree (decision 0315): with its result's tree, or, when its
// result has none and it started from the tree of a stopped invocation, with
// that tree, named after the stopped invocation. An agent run that failed or
// reached a cap with a tree is the stopped one until another stops with a
// tree or an invocation succeeds (decisions 0348 and 0351).
func (r *treeReader) finish(d *eventsv1alpha1.InvocationFinished) {
	name := d.GetInvocation()
	if !r.ours[name] {
		return
	}
	tree, ok := r.trees[name]
	switch d.GetOutcome() {
	case eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED:
		if commit, moved := r.moved[name]; moved {
			r.commit = commit
		}
		switch {
		case ok:
			r.tree, r.invocation = tree, name
		case r.stoppedTree != "" && r.inputs[name] == r.stoppedTree:
			r.tree, r.invocation = r.stoppedTree, r.stoppedInvocation
		}
		r.stoppedTree, r.stoppedInvocation = "", ""
	case eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED:
		if ok && r.agentRuns[name] {
			r.stoppedTree, r.stoppedInvocation = tree, name
		}
	case eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED, eventsv1alpha1.InvocationFinished_OUTCOME_RESOLVED_ON_RECOVERY,
		eventsv1alpha1.InvocationFinished_OUTCOME_UNSPECIFIED:
	}
}

// request reads the invocation.requested e, whose data is d: the plan's
// first holds its base commit (decision 0313).
func (r *treeReader) request(e *cloudeventsv1.CloudEvent, d *eventsv1alpha1.InvocationRequested) error {
	if d.GetPlan() != r.name {
		return nil
	}
	doc, err := events.Document(d)
	if err != nil {
		return fmt.Errorf("the invocation.requested %s: %w", e.GetId(), err)
	}
	// The tree of a run that proposes follow-ups is never the plan's
	// (review-comments RVW-010).
	r.ours[d.GetInvocation()] = doc.GetOutputMessage() != followUpsOutputName
	r.documents[d.GetInvocation()] = doc
	r.inputs[d.GetInvocation()] = doc.GetInput().GetTree()
	r.agentRuns[d.GetInvocation()] = doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_AGENT_RUN
	if r.requested {
		return nil
	}
	r.requested = true
	r.commit, r.base = doc.GetBaseCommit(), doc.GetInput().GetTree()
	return nil
}

// readTrees returns what the log says of the trees of the plan name, and
// whether the log adds it. It reads no title and no update's base commit.
func readTrees(ctx context.Context, s *Session, name string) (planTrees, bool, error) {
	return readPlan(ctx, s, name, nil, nil)
}

// readPlan is readTrees, with the plan's title as titleOf reads it and its
// base commit as baseOf moves it.
func readPlan(ctx context.Context, s *Session, name string, titleOf titleReader, baseOf baseReader) (planTrees, bool, error) {
	res, err := s.Client.Query(ctx, &controlplanev1alpha1.QueryRequest{Filter: &controlplanev1alpha1.Filter{Types: []string{
		events.TypePlanAdded, events.TypeInvocationRequested, events.TypeInvocationResult, events.TypeInvocationFinished,
		events.TypeEscalationResolved,
	}}})
	if err != nil {
		return planTrees{}, false, fmt.Errorf("cannot read the log: %w", err)
	}
	r := &treeReader{name: name, ours: map[string]bool{}, trees: map[string]string{}, inputs: map[string]string{}, agentRuns: map[string]bool{}, documents: map[string]*runnerv1alpha1.Invocation{}, titleOf: titleOf, baseOf: baseOf, moved: map[string]string{}}
	for _, entry := range res.GetEvents() {
		if err := r.read(entry.GetEvent()); err != nil {
			return planTrees{}, false, err
		}
	}
	return r.planTrees, r.added, nil
}

// writeBranch writes the plan's head commit of the last tree of the plan
// args[0] on the new branch args[1], with the plan's base commit as its
// parent (decisions 0289, 0313 and 0314, merge gates MRG-011).
func writeBranch(write func(ctx context.Context, b Branch) (string, error), titleOf titleReader, baseOf baseReader) func(ctx context.Context, s *Session, args []string, w io.Writer) error {
	return func(ctx context.Context, s *Session, args []string, w io.Writer) error {
		name, branch := args[0], args[1]
		if write == nil {
			return errors.New("the wiring writes no branch")
		}
		if titleOf == nil {
			return errors.New("the wiring reads no title")
		}
		if baseOf == nil {
			return errors.New("the wiring reads no base commit of an update")
		}
		p, added, err := readPlan(ctx, s, name, titleOf, baseOf)
		switch {
		case err != nil:
			return err
		case !added:
			return fmt.Errorf("the log has no plan %s", name)
		case p.tree == "":
			return fmt.Errorf("the plan %s has no result tree: no invocation of it that succeeded changed the tree", name)
		case p.commit == "":
			return fmt.Errorf("the log records no base commit for the plan %s, which started before decision 0313", name)
		}
		commit, err := write(ctx, Branch{
			Name: branch, Plan: name, Track: p.track, SignedOffBy: p.signedOffBy, Tree: p.tree, Parent: p.commit,
			Title: shared.PlanTitle(p.title, name),
		})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "Wrote the tree of %s, the last tree of the plan %s, as the commit %s on the branch %s, with the parent %s.\n",
			p.invocation, name, commit, branch, p.commit)
		return err
	}
}
