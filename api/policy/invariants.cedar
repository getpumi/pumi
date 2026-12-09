// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors
// The core invariants of decision 0142. Each is a forbid policy, and a
// forbid overrides any permit (decision 0013), so no profile or lower policy
// set can loosen them. They read only facts from machines or people, never
// from model judgment (decision 0137), and never overrides (decision 0139).
// VERIFY passed on the tree before the checking states go on and before a
// merge.
@id("invariant.verify")
forbid (
  principal,
  action in [Pumi::Action::"merge", Pumi::Action::"checks"],
  resource
)
unless { context.verifyPassed };

// The change touches no protected path.
@id("invariant.protected-paths")
forbid (
  principal,
  action in [Pumi::Action::"merge", Pumi::Action::"checks"],
  resource
)
unless { context.pathsProtected.isEmpty() };

// The head is up to date, and its tree is the tree that the facts of the
// request are keyed to, which is the plan's tree.
@id("invariant.approved-head")
forbid (
  principal,
  action == Pumi::Action::"merge",
  resource
)
unless
{ context.headState.upToDate && context.headState.tree == resource.tree };

// No gate decision, no merge, and no retry, advance, resume, arbitrate,
// rework or reverse once usage is over a hard cap, because each leads to more
// spending (decision 0169, arbitration ARB-014, RVS-004). The
// caps come from the project configuration, set during bootstrapping, not
// from the profile. The permissions spend nothing, so the caps do not apply
// to them, and a cancel because a cap was reached is never forbidden by the
// cap (decision 0164). escalate and ask read no usage.
@id("invariant.caps")
forbid (
  principal,
  action in
    [Pumi::Action::"door",
     Pumi::Action::"spec",
     Pumi::Action::"planReview",
     Pumi::Action::"refinementCheck",
     Pumi::Action::"ambiguity",
     Pumi::Action::"scope",
     Pumi::Action::"budgets",
     Pumi::Action::"conformance",
     Pumi::Action::"dco",
     Pumi::Action::"outsideChecks",
     Pumi::Action::"mergeApproval",
     Pumi::Action::"checks",
     Pumi::Action::"merge",
     Pumi::Action::"retry",
     Pumi::Action::"advance",
     Pumi::Action::"resume",
     Pumi::Action::"arbitrate",
     Pumi::Action::"rework",
     Pumi::Action::"reverse"],
  resource
)
when
{
  context.usage.tokens > context.hardCaps.tokens ||
  context.usage.costMicrodollars > context.hardCaps.costMicrodollars ||
  context.usage.seconds > context.hardCaps.seconds
};

// Only a runner in the gate role writes a verdict (decision 0024).
@id("invariant.verdicts-by-gate-role")
forbid (
  principal,
  action == Pumi::Action::"writeVerdict",
  resource
)
unless { principal is Pumi::Runner && principal.role == "gate" };

// Only a person or a runner rejects.
@id("invariant.people-reject")
forbid (
  principal,
  action == Pumi::Action::"reject",
  resource
)
unless { principal is Pumi::Person || principal is Pumi::Runner };

// Only a person approves or overrides.
@id("invariant.people-decide")
forbid (
  principal,
  action in [Pumi::Action::"approve", Pumi::Action::"override"],
  resource
)
unless { principal is Pumi::Person };
