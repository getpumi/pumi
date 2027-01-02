// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"fmt"

	"github.com/cedar-policy/cedar-go"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"form31.dev/form31/api/facts"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane/projections"
)

// kernelID is the id of the kernel's Cedar entity.
const kernelID = "kernel"

// Reevaluate decides a published decision.made again with the level cfg, for
// tree and the facts of the decision's basis, as the control plane decided it:
// the kernel is the principal, and the settings and the hard caps come from
// cfg. It reads no log. It refuses a decision whose policy set digest is not
// that of cfg (trunk-check TRK-004).
func Reevaluate(cfg Config, decision *eventsv1alpha1.DecisionMade, tree string) (Decision, error) {
	if got := Digest(cfg); got != decision.GetPolicySetDigest() {
		return Decision{}, fmt.Errorf("the decision was made with the policy set %s, not with this level's %s", decision.GetPolicySetDigest(), got)
	}
	decider, err := NewDecider(policy.Schema, policyFiles(cfg)...)
	if err != nil {
		return Decision{}, err
	}
	catalog, err := factsByAttribute()
	if err != nil {
		return Decision{}, err
	}
	action := decision.GetAction()
	attrs, ok := decider.contextAttributes(actionUID(action))
	if !ok {
		return Decision{}, fmt.Errorf("the schema has no action %q", action)
	}
	basis := map[protoreflect.FullName]proto.Message{}
	for _, packed := range decision.GetBasis().GetFacts() {
		msg, err := packed.UnmarshalNew()
		if err != nil {
			return Decision{}, fmt.Errorf("a fact of the basis of the decision %s: %w", decision.GetPlan(), err)
		}
		basis[msg.ProtoReflect().Descriptor().FullName()] = msg
	}
	context, _, err := contextOf(attrs, catalog, cfg.Settings.values(action), cfg.HardCaps, func(f facts.Fact) (proto.Message, error) {
		return basis[f.Message.FullName()], nil
	})
	if err != nil {
		return Decision{}, err
	}
	s := &Service{cfg: cfg}
	q := question{action: action, plan: decision.GetPlan()}
	return decider.Decide(s.request(principal{caller: CallerKernel, id: kernelID}, q, projections.Keys{HeadTree: tree}, cedar.NewRecord(context))), nil
}
