// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"

	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// mergeAction is the Cedar action of the transition that lets a plan merge.
const mergeAction = "merge"

// setAtMerge is the value that the merge message of a push has for what only
// the approval and the merge decision give (approved-merge AMG-005).
const setAtMerge = "<set at merge>"

// enforced is the Form31-Mode of a decision that was enforced.
const enforced = "enforced"

// codeWriter is a harness and a model that wrote code of a plan.
type codeWriter struct{ harness, model string }

// credit records the harness and model of the invocation, whose result's tree
// became the plan's tree, when it is an agent run that names its harness, once
// for each pair, in order (approved-merge AMG-004).
func (r *planRun) credit(invocation string) {
	res := r.k.results[invocation]
	if r.k.documents[invocation].GetComponent().GetKind() != harnessv1alpha1.Component_KIND_AGENT_RUN || res.GetHarness() == "" {
		return
	}
	w := codeWriter{harness: res.GetHarness(), model: res.GetModel()}
	if !slices.Contains(r.writers, w) {
		r.writers = append(r.writers, w)
	}
}

// approvers returns the people whose approval of the tree stands, sorted
// (shared.Rejections).
func (r *planRun) approvers(tree string) []string {
	return r.answers.Approvers(tree)
}

// published returns, for each of people and in their order, the identity that
// Form 31 publishes for the person, or the person as given when there is none
// (merge-message MSG-006).
func (r *planRun) published(people []string) []string {
	out := make([]string, len(people))
	for i, person := range people {
		out[i] = person
		if identity, ok := r.k.cfg.Identities[person]; ok {
			out[i] = identity
		}
	}
	return out
}

// attestation is what the trailers of a merge message say beside what the plan
// gives: who approved the tree and the decision that allowed the merge.
type attestation struct {
	reviewers                     []string
	decision, tree, logHead, mode string
}

// livingSpecs is the folder of the living specs, which only the archive step
// changes, and livingSpecsLead starts the line that names those it changed.
const (
	livingSpecs     = "openspec/specs/"
	livingSpecsLead = "Living specs changed by the archive step: "
)

// livingSpecsLine returns the line that names each living spec that tree changes
// against the plan's base tree, sorted, or "" when it changes none, when the
// wiring gives no ChangedPaths and when tree or the base tree is empty
// (merge-message MSG-004).
func (r *planRun) livingSpecsLine(ctx context.Context, tree string) (string, error) {
	if r.k.cfg.ChangedPaths == nil || r.tree == "" || tree == "" {
		return "", nil
	}
	paths, err := r.k.cfg.ChangedPaths(ctx, r.tree, tree)
	if err != nil {
		return "", fmt.Errorf("cannot read the paths that the tree %s of the plan %s changes: %w", tree, r.plan, err)
	}
	var specs []string
	for _, path := range paths {
		if strings.HasPrefix(path, livingSpecs) {
			specs = append(specs, path)
		}
	}
	if len(specs) == 0 {
		return "", nil
	}
	slices.Sort(specs)
	return livingSpecsLead + strings.Join(specs, ", "), nil
}

// mergeMessage returns the merge message of the plan: the title of the head
// commit, the summary of the plan's last implementation output, specsLine, the
// line on the living specs, and one block of trailers, each after a blank line
// (approved-merge AMG-003).
func (r *planRun) mergeMessage(title, specsLine string, a attestation) string {
	message := title + "\n\n"
	if summary := strings.TrimSpace(r.summary); summary != "" {
		message += summary + "\n\n"
	}
	if specsLine != "" {
		message += specsLine + "\n\n"
	}
	var trailers []string
	add := func(key, value string) { trailers = append(trailers, key+": "+oneLine(value)) }
	if r.signedOffBy != "" {
		add("Signed-off-by", r.signedOffBy)
	}
	for _, w := range r.writers {
		by := w.harness
		if w.model != "" {
			by += " (" + w.model + ")"
		}
		add("Assisted-by", by)
	}
	for _, person := range a.reviewers {
		add("Reviewed-by", person)
	}
	add("Form31-Decision", a.decision)
	add("Form31-Tree", a.tree)
	add("Form31-Log-Head", a.logHead)
	add("Form31-Mode", a.mode)
	add("Form31-Kernel", r.k.cfg.KernelVersion)
	return message + strings.Join(trailers, "\n")
}

// mergeSection returns the section of the body of a push of tree that shows the
// merge message as it stands, in a block whose fence has more backticks than
// any run of them in the message (approved-merge AMG-005).
func (r *planRun) mergeSection(title, specsLine, tree string) string {
	message := r.mergeMessage(title, specsLine, attestation{
		reviewers: []string{setAtMerge}, decision: setAtMerge, tree: tree, logHead: setAtMerge, mode: enforced,
	})
	fence := "```"
	for strings.Contains(message, fence) {
		fence += "`"
	}
	return "## Merge commit message\n\n" + fence + "\n" + message + "\n" + fence
}

// setMerge gives the forge action of a merge of tree, whose head commit has the
// title, its merge message and the decision.made that allowed the plan to
// merge, which it reads from the log (approved-merge AMG-003, AMG-004 and
// AMG-006). A workflow whose plan reached its merge with no decision of merge
// gives neither.
func (r *planRun) setMerge(ctx context.Context, action *harnessv1alpha1.ForgeAction, title, tree string) error {
	if r.mergeDecision == "" {
		return nil
	}
	specsLine, err := r.livingSpecsLine(ctx, tree)
	if err != nil {
		return err
	}
	e, err := r.k.eventOf(ctx, r.mergeDecision)
	if err != nil {
		return fmt.Errorf("cannot read the decision that allowed the merge of the plan %s: %w", r.plan, err)
	}
	var made eventsv1alpha1.DecisionMade
	if err := unpack(e, &made); err != nil {
		return fmt.Errorf("the data of the decision %s: %w", r.mergeDecision, err)
	}
	mode := enforced
	if made.GetMode() == eventsv1alpha1.DecisionMade_MODE_SHADOW {
		mode = "shadow"
	}
	action.MergeMessage = r.mergeMessage(title, specsLine, attestation{
		reviewers: r.published(r.approvers(tree)), decision: e.GetId(), tree: tree, logHead: made.GetLogHead(), mode: mode,
	})
	text, err := protojson.Marshal(e)
	if err != nil {
		return fmt.Errorf("cannot write the decision %s: %w", e.GetId(), err)
	}
	// protojson's spacing differs from build to build, so the text is
	// compacted.
	var line bytes.Buffer
	if err := json.Compact(&line, text); err != nil {
		return fmt.Errorf("cannot write the decision %s: %w", e.GetId(), err)
	}
	action.Decision = line.String()
	return nil
}

// eventOf returns the event of the log whose id the kernel has read, from its
// position.
func (k *kernel) eventOf(ctx context.Context, id string) (*cloudeventsv1.CloudEvent, error) {
	position, ok := k.positionOf[id]
	if !ok {
		return nil, fmt.Errorf("the kernel has not read the event %s", id)
	}
	res, err := k.cfg.Client.Query(ctx, &controlplanev1alpha1.QueryRequest{After: position - 1, Limit: 1})
	if err != nil {
		return nil, err
	}
	if len(res.GetEvents()) == 0 || res.GetEvents()[0].GetEvent().GetId() != id {
		return nil, fmt.Errorf("the log does not have the event %s at %d", id, position)
	}
	return res.GetEvents()[0].GetEvent(), nil
}
