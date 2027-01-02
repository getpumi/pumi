// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"context"
	"crypto/rand"
	"fmt"
	"maps"
	"slices"

	"form31.dev/form31/api/events"
	attestationv1alpha1 "form31.dev/form31/api/gen/form31/attestation/v1alpha1"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// form31Decision is the trailer of a merge commit that names the decision.made
// that allowed it.
const form31Decision = "Form31-Decision"

// indexTrunk records what the trunk check needs of the log: the decision that
// the Form31-Decision of each merge.performed names, by commit, and the commits
// that a trunk.unattested names (trunk-check TRK-007 and TRK-009).
func (k *kernel) indexTrunk(e *cloudeventsv1.CloudEvent) {
	var merged eventsv1alpha1.MergePerformed
	var recorded eventsv1alpha1.TrunkUnattested
	switch {
	case e.GetProtoData().MessageIs(&merged) && unpack(e, &merged) == nil:
		for _, t := range merged.GetTrailers() {
			if t.GetKey() == form31Decision {
				k.merges[merged.GetCommit()] = t.GetValue()
			}
		}
	case e.GetProtoData().MessageIs(&recorded) && unpack(e, &recorded) == nil:
		k.recorded[recorded.GetCommit()] = true
	}
}

// checkTrunk runs the trunk check, when the wiring gives one, and records each
// commit that it finds unattested and that no trunk.unattested of the log
// names, so each commit is recorded once (trunk-check TRK-006 and TRK-007). It
// gives the check the trunk commit that the last check reached, so that a later
// check covers only the commits after it (decision 0544). A check that fails
// records nothing, moves nothing and is not an error of the kernel.
func (k *kernel) checkTrunk(ctx context.Context) error {
	if k.cfg.CheckTrunk == nil {
		return nil
	}
	decisions, err := k.mergeDecisions(ctx)
	if err != nil {
		return err
	}
	report, err := k.cfg.CheckTrunk(ctx, decisions, k.reached)
	if err != nil {
		// A check that ends because the kernel stops has not failed.
		if ctx.Err() == nil && k.cfg.TrunkCheckFailed != nil {
			k.cfg.TrunkCheckFailed(err)
		}
		return nil
	}
	// The report lists the newest commit first, and the log gets the oldest
	// first.
	for _, c := range slices.Backward(report.GetCommits()) {
		if c.GetStatus() == attestationv1alpha1.TrunkReport_Commit_STATUS_UNATTESTED && !k.recorded[c.GetCommit()] {
			if err := k.recordUnattested(ctx, c); err != nil {
				return err
			}
		}
	}
	k.reached = report.GetTrunkCommit()
	return nil
}

// mergeDecisions returns, by commit, the decision.made that the log holds for
// each merge.performed.
func (k *kernel) mergeDecisions(ctx context.Context) (map[string]*cloudeventsv1.CloudEvent, error) {
	decisions := map[string]*cloudeventsv1.CloudEvent{}
	for _, commit := range slices.Sorted(maps.Keys(k.merges)) {
		id := k.merges[commit]
		if _, ok := k.positionOf[id]; !ok {
			continue
		}
		e, err := k.eventOf(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("cannot read the decision of the merge %s: %w", commit, err)
		}
		decisions[commit] = e
	}
	return decisions, nil
}

// recordUnattested appends the trunk.unattested of the commit c, whose subject
// is the commit.
func (k *kernel) recordUnattested(ctx context.Context, c *attestationv1alpha1.TrunkReport_Commit) error {
	e, err := events.New(&eventsv1alpha1.TrunkUnattested{Commit: c.GetCommit(), Reason: c.GetReason()}, events.Attributes{
		ID: "kernel-" + rand.Text(), Source: Source, Subject: c.GetCommit(), Tenant: "kernel",
	})
	if err != nil {
		return fmt.Errorf("cannot build the kernel's event: %w", err)
	}
	res, err := k.cfg.Client.Append(ctx, &controlplanev1alpha1.AppendRequest{Events: []*cloudeventsv1.CloudEvent{e}})
	if err != nil {
		return fmt.Errorf("cannot record the unattested commit %s: %w", c.GetCommit(), err)
	}
	if n := len(res.GetPositions()); n > 0 {
		k.wrote(res.GetPositions()[n-1])
	}
	k.recorded[c.GetCommit()] = true
	return nil
}
