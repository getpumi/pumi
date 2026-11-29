// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors
// The policies of the settable gates that are built before epic E10, which
// moves them into the public set with the policy sets and the profiles
// (decision 0299). The control plane loads them after the core invariants
// and the core policies, so the invariants still forbid what they forbid.
// The door gate: the kernel may pass it when the spec adapter reports the
// narratives of the plan's change valid for the tree, or when a person
// overrode the door gate for the tree (decisions 0318, 0327 and 0139).
@id("gate.door")
permit (
  principal is Pumi::Kernel,
  action == Pumi::Action::"door",
  resource
)
when { context.narrativesValid || context.overrides.contains("door") };

// The spec gate: the kernel may pass it when the spec adapter reports the
// plan's spec valid for the tree, or when a person overrode the spec gate
// for the tree (decisions 0139, 0277 and 0300).
@id("gate.spec")
permit (
  principal is Pumi::Kernel,
  action == Pumi::Action::"spec",
  resource
)
when { context.specValid || context.overrides.contains("spec") };

// The plan review gate: the kernel may pass it when plan review passed the
// plan, with at least as many passing reviews as the reviewers setting and
// none failing, agreed with every change that the planning output lists, and
// no listed change is to a recorded decision (decisions 0137, 0138 and
// 0326). The profile settings and the other policies of the gate are
// epic E10's.
@id("gate.planReview")
permit (
  principal is Pumi::Kernel,
  action == Pumi::Action::"planReview",
  resource
)
when
{
  context.planReview.pass > 0 &&
  context.planReview.pass >= context.reviewers &&
  context.planReview.fail == 0 &&
  context.planChanges.disagreed.isEmpty() &&
  context.planChanges.decisions.isEmpty()
};

// A person overrode the plan review gate for the tree (decision 0139), as
// when plan review disagreed with a change, or a change is to a recorded
// decision, and a person decided.
@id("gate.planReview.override")
permit (
  principal is Pumi::Kernel,
  action == Pumi::Action::"planReview",
  resource
)
when { context.overrides.contains("planReview") };

// A plan whose plan review did not fail it is not retried: when the review
// passed the plan but the gate denied it, because plan review disagrees with
// a listed change, or the review gave no verdict, a person decides, so the
// plan escalates instead of going back to planning (decisions 0326 and
// 0333). The attribute is given only when the plan's last invocation is a
// plan review with a result.
@id("gate.planReview.retry")
forbid (
  principal,
  action == Pumi::Action::"retry",
  resource
)
when { context has planReview && context.planReview.fail == 0 };

// A plan that lists a change to a recorded decision is not retried either,
// also when plan review failed it: the change waits for a person (decisions
// 0326 and 0333).
@id("gate.planReview.retry-decision")
forbid (
  principal,
  action == Pumi::Action::"retry",
  resource
)
when
{
  context has planChanges && !context.planChanges.decisions.isEmpty()
};
