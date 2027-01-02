// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors
// The policies of the settable gates, in the public policy set that each
// release bundles (decisions 0037 and 0299, choose-how-strict LVL-001). The
// control plane decides with them after the core invariants and the core
// policies, so the invariants still forbid what they forbid.
// The door gate: the kernel may pass it when the spec adapter reports the
// narratives of the plan's change valid for the tree, or when a person
// overrode the door gate for the tree (decisions 0318, 0327 and 0139).
@id("gate.door")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"door",
  resource
)
when { context.narrativesValid || context.overrides.contains("door") };

// The spec gate: the kernel may pass it when the spec adapter reports the
// plan's spec valid for the tree, or when a person overrode the spec gate
// for the tree (decisions 0139, 0277 and 0300).
@id("gate.spec")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"spec",
  resource
)
when { context.specValid || context.overrides.contains("spec") };

// The plan review gate: the kernel may pass it when plan review passed the
// plan, with at least as many passing reviews as the reviewers setting and
// none failing, agreed with every change that the planning output lists, and
// no listed change is to a recorded decision (decisions 0137, 0138 and
// 0326). Under otherMaker enforce only a pass from another maker than the
// judged work's counts, and with distinctMakers the passes must come from at
// least as many distinct makers as the reviewers setting; under warn a pass
// counts only when every pass is from another maker, and the policy below
// passes the rest with a warning. A failing review denies the gate under every
// setting (judge-from-another-maker MKR-005 to MKR-007).
@id("gate.planReview")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"planReview",
  resource
)
when
{
  context has planReview &&
  context has planChanges &&
  context.planReview.fail == 0 &&
  context.planChanges.disagreed.isEmpty() &&
  context.planChanges.decisions.isEmpty() &&
  ((context.otherMaker == "enforce" &&
    context.planReview.otherMakerPass > 0 &&
    context.planReview.otherMakerPass >= context.reviewers &&
    (!context.distinctMakers ||
     context.planReview.otherMakerPassMakers >= context.reviewers)) ||
   (context.otherMaker != "enforce" &&
    context.planReview.pass > 0 &&
    context.planReview.pass >= context.reviewers &&
    (!context.distinctMakers ||
     context.planReview.passMakers >= context.reviewers) &&
    (context.otherMaker != "warn" ||
     context.planReview.otherMakerPass == context.planReview.pass)))
};

// A plan review from the same maker, under otherMaker warn: the kernel may
// pass the plan review gate when the review would pass it with every pass
// counted but a counted pass is not from another maker, while the open
// warnings are under the cap. This policy alone allowing the decision, the
// control plane records a warning with it (judge-from-another-maker MKR-006).
@id("gate.planReview.sameMaker")
@response("warn")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"planReview",
  resource
)
when
{
  context.otherMaker == "warn" &&
  context has planReview &&
  context has planChanges &&
  context.planReview.fail == 0 &&
  context.planChanges.disagreed.isEmpty() &&
  context.planChanges.decisions.isEmpty() &&
  context.planReview.pass > 0 &&
  context.planReview.pass >= context.reviewers &&
  (!context.distinctMakers ||
   context.planReview.passMakers >= context.reviewers) &&
  context.planReview.otherMakerPass != context.planReview.pass &&
  context.warningsOpen < context.warningsCap
};

// A person overrode the plan review gate for the tree (decision 0139), as
// when plan review disagreed with a change, or a change is to a recorded
// decision, and a person decided.
@id("gate.planReview.override")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"planReview",
  resource
)
when { context.overrides.contains("planReview") };

// A plan review that disagrees with a listed change, or a plan that lists a
// change to a recorded decision, is left to a person at every level: the
// planReview gate is denied, also when its response is warn and the open
// warnings are under the cap, so that gate.warn does not pass it with a
// warning, unless a person overrode the gate for the tree (plan-requirements
// PRQ-004, PRQ-005 and PRQ-007). Under enforce it changes no outcome, only the
// policies that a denial names. A decision after an arbitration has no plan
// changes to read; gate.arbitration.lost below holds there.
@id("gate.planReview.changes")
forbid (
  principal,
  action == Form31::Action::"planReview",
  resource
)
when
{
  context has planChanges &&
  (!context.planChanges.disagreed.isEmpty() ||
   !context.planChanges.decisions.isEmpty())
}
unless { context.overrides.contains("planReview") };

// A decision with no judgment to read, after a ruling on the tree that is
// against the work or that lists a recorded decision, is denied also under a
// warned response, so that gate.warn does not pass what the arbitration did not
// let through: a ruling against the work warns nothing (arbitration ARB-011 and
// ARB-013, plan-requirements PRQ-004 and PRQ-005). A person's override passes
// it.
@id("gate.arbitration.lost")
forbid (
  principal,
  action in
    [Form31::Action::"planReview",
     Form31::Action::"ambiguity",
     Form31::Action::"conformance"],
  resource
)
when
{
  context has arbitration &&
  context.arbitration.tree == resource.tree &&
  (!context.arbitration.forWork || !context.arbitration.decisions.isEmpty()) &&
  ((action == Form31::Action::"planReview" &&
    !(context has planReview && context has planChanges)) ||
   (action == Form31::Action::"ambiguity" &&
    !(context has ambiguityOpinions)) ||
   (action == Form31::Action::"conformance" && !(context has conformanceAudit)))
}
unless
{
  (action == Form31::Action::"planReview" &&
   context.overrides.contains("planReview")) ||
  (action == Form31::Action::"ambiguity" &&
   context.overrides.contains("ambiguity")) ||
  (action == Form31::Action::"conformance" &&
   context.overrides.contains("conformance"))
};

// A plan whose plan review did not fail it is not retried: when the review
// passed the plan but the gate denied it, because plan review disagrees with
// a listed change, or the review gave no verdict, a person decides, so the
// plan escalates instead of going back to planning (decisions 0326 and
// 0333). The attribute is given only when the plan's last invocation is a
// plan review with a result.
@id("gate.planReview.retry")
forbid (
  principal,
  action == Form31::Action::"retry",
  resource
)
when { context has planReview && context.planReview.fail == 0 };

// A plan that lists a change to a recorded decision is not retried either,
// also when plan review failed it: the change waits for a person (decisions
// 0326 and 0333).
@id("gate.planReview.retry-decision")
forbid (
  principal,
  action == Form31::Action::"retry",
  resource
)
when { context has planChanges && !context.planChanges.decisions.isEmpty() };

// The ambiguity gate: the kernel may pass it when the second opinion on the
// planning output's open questions counts at least one question and agrees
// with the planning agent on every question, so that the plan goes back to
// planning with both answers; otherwise the plan escalates to a person
// (decisions 0171 and 0385, model-judgment JDG-006). Under otherMaker off the
// second opinion may be from any maker; under enforce and warn it must be from
// another maker than the planning runs, and the policy below passes one that
// is not, under warn, with a warning (judge-from-another-maker MKR-005 and
// MKR-006).
@id("gate.ambiguity")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"ambiguity",
  resource
)
when
{
  context has ambiguityOpinions &&
  context.ambiguityOpinions.questions > 0 &&
  context.ambiguityOpinions.disagreed.isEmpty() &&
  (context.otherMaker == "off" || context.ambiguityOpinions.fromOtherMaker)
};

// A second opinion from the same maker, under otherMaker warn: the kernel may
// pass the ambiguity gate when the second opinion agrees on every question but
// is not from another maker, while the open warnings are under the cap. This
// policy alone allowing the decision, the control plane records a warning with
// it (judge-from-another-maker MKR-006).
@id("gate.ambiguity.sameMaker")
@response("warn")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"ambiguity",
  resource
)
when
{
  context.otherMaker == "warn" &&
  context has ambiguityOpinions &&
  context.ambiguityOpinions.questions > 0 &&
  context.ambiguityOpinions.disagreed.isEmpty() &&
  !context.ambiguityOpinions.fromOtherMaker &&
  context.warningsOpen < context.warningsCap
};

// The conformance gate: the kernel may pass it when the audit of the tree
// has at least one passing verdict, at least as many as the reviewers
// setting, and no failing one, as the plan review gate counts its reviews,
// with the makers requirements of the plan review gate (decisions 0137, 0138
// and 0387, model-judgment JDG-002, judge-from-another-maker MKR-005 to
// MKR-007).
@id("gate.conformance")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"conformance",
  resource
)
when
{
  context has conformanceAudit &&
  context.conformanceAudit.fail == 0 &&
  ((context.otherMaker == "enforce" &&
    context.conformanceAudit.otherMakerPass > 0 &&
    context.conformanceAudit.otherMakerPass >= context.reviewers &&
    (!context.distinctMakers ||
     context.conformanceAudit.otherMakerPassMakers >= context.reviewers)) ||
   (context.otherMaker != "enforce" &&
    context.conformanceAudit.pass > 0 &&
    context.conformanceAudit.pass >= context.reviewers &&
    (!context.distinctMakers ||
     context.conformanceAudit.passMakers >= context.reviewers) &&
    (context.otherMaker != "warn" ||
     context.conformanceAudit.otherMakerPass == context.conformanceAudit.pass)))
};

// An audit from the same maker, under otherMaker warn: the kernel may pass the
// conformance gate when the audit would pass it with every pass counted but a
// counted pass is not from another maker, while the open warnings are under
// the cap. This policy alone allowing the decision, the control plane records
// a warning with it (judge-from-another-maker MKR-006).
@id("gate.conformance.sameMaker")
@response("warn")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"conformance",
  resource
)
when
{
  context.otherMaker == "warn" &&
  context has conformanceAudit &&
  context.conformanceAudit.fail == 0 &&
  context.conformanceAudit.pass > 0 &&
  context.conformanceAudit.pass >= context.reviewers &&
  (!context.distinctMakers ||
   context.conformanceAudit.passMakers >= context.reviewers) &&
  context.conformanceAudit.otherMakerPass != context.conformanceAudit.pass &&
  context.warningsOpen < context.warningsCap
};

// A tree whose audit did not fail it is not retried: when the gate denied it
// with no failing verdict, because the audit gave none or too few passing
// ones, a person decides, so the plan escalates instead of going back to
// implementing (model-judgment JDG-002). The attribute is given only in the
// conformance audit's state.
@id("gate.conformance.retry")
forbid (
  principal,
  action == Form31::Action::"retry",
  resource
)
when { context has conformanceAudit && context.conformanceAudit.fail == 0 };

// The refinement check gate: the kernel may pass a refinement plan to
// refining when the check of its narratives passed the epic: a pass verdict
// with no findings (decisions 0322 and 0323).
@id("gate.refinementCheck")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"refinementCheck",
  resource
)
when { context has refinementCheck && context.refinementCheck.pass };

// A person overrode the refinement check gate for the tree (decision 0139),
// as when the check gave no verdict that holds and a person decided. The
// refinementCheck fact need not be there.
@id("gate.refinementCheck.override")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"refinementCheck",
  resource
)
when { context.overrides.contains("refinementCheck") };

// A refinement plan ends as sent back when its check sent the epic back with
// a send-back that holds: at least one finding, each with a kind, quotes that
// the handoff document has in the part each names, and what a plan could not
// do (decisions 0322 and 0323). It spends nothing, so the hard caps do not
// apply to it, as to a cancel.
@id("gate.refinementCheck.sendBack")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"sendBack",
  resource
)
when { context.refinementCheck.sendBack };

// The confirmation gate: the kernel may move a refinement plan from
// confirming to refined when a person approved the tree its decisions are
// keyed to, which f31 confirm records with the plans it adds (decisions
// 0342 and 0345).
@id("gate.confirmation")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"confirmation",
  resource
)
when { !context.approvedBy.isEmpty() };

// The scope gate: the kernel may pass it when the plan's last check of the
// tree reports no changed path outside the plan's declared paths (plan-scope
// SCP-004). The warn, override and approval policies below decide the paths
// that the check does report.
@id("gate.scope")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"scope",
  resource
)
when { context.pathsOutside.isEmpty() };

// The budgets gate: the kernel may pass it when the level checks no metric,
// which has no measurement, or when the metrics adapter's report puts no
// metric over its threshold, so that budgets.breached is given and empty
// (metrics MTR-008). The warn, override and approval policies below decide
// the metrics that are over.
@id("gate.budgets")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"budgets",
  resource
)
when
{
  context.metricsChecked.isEmpty() ||
  (context has budgetsBreached && context.budgetsBreached.isEmpty())
};

// A level that checks a metric denies a tree that has no budgets.breached,
// because the tree was not measured, also under warn and against an
// override: only a measurement of the tree passes the gate, so that a missing
// measurement never passes as a warning (decision 0143, metrics MTR-008).
@id("gate.budgets.unmeasured")
forbid (
  principal,
  action == Form31::Action::"budgets",
  resource
)
when { !context.metricsChecked.isEmpty() && !(context has budgetsBreached) };

// The DCO gate: the kernel may pass it when the DCO check reports the plan's
// head commit signed off by a person (merge gates MRG-005). The warn,
// override and approval policies below decide a commit that is not.
@id("gate.dco")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"dco",
  resource
)
when { context.dcoSigned };

// The outside checks gate: the kernel may pass it when every required check,
// enforced or warned, passed on the head commit (merge gates MRG-008, decision
// 0140). A level that requires none passes it.
@id("gate.outsideChecks")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"outsideChecks",
  resource
)
when
{
  context.outsideChecks.containsAll(context.outsideChecksEnforced) &&
  context.outsideChecks.containsAll(context.outsideChecksWarned)
};

// A warned check that has no pass: the kernel may pass the outside checks gate
// when every enforced check passed and a warned one did not, while the open
// warnings are under the cap. This policy alone allowing the decision, the
// control plane records a warning with it (merge gates MRG-008, decision
// 0352).
@id("gate.outsideChecks.warned")
@response("warn")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"outsideChecks",
  resource
)
when
{
  context.outsideChecks.containsAll(context.outsideChecksEnforced) &&
  !context.outsideChecks.containsAll(context.outsideChecksWarned) &&
  context.warningsOpen < context.warningsCap
};

// The merge approval gate: the kernel may pass it when at least one person
// approved the tree (merge gates MRG-009). A rejection takes a person's
// approval back, so a tree whose last answers are rejections is denied.
@id("gate.mergeApproval")
permit (
  principal is Form31::Kernel,
  action == Form31::Action::"mergeApproval",
  resource
)
when { !context.approvedBy.isEmpty() };

// A warned gate: the kernel may pass a settable gate whose response in the
// chosen profile is warn while the project's open warnings are fewer than
// the profile's warnings cap. When this policy alone allows a decision, the
// gate's own policy and any override did not pass the tree, so the control
// plane records a warning with the decision (warn-instead-of-stop WRN-002
// and WRN-003, decision 0352). The control plane finds the policy by its
// @response annotation, which only this set's permits may carry, because a
// project's own set has no permit (choose-how-strict LVL-009).
@id("gate.warn")
@response("warn")
permit (
  principal is Form31::Kernel,
  action in
    [Form31::Action::"door",
     Form31::Action::"spec",
     Form31::Action::"planReview",
     Form31::Action::"refinementCheck",
     Form31::Action::"ambiguity",
     Form31::Action::"scope",
     Form31::Action::"budgets",
     Form31::Action::"conformance",
     Form31::Action::"dco",
     Form31::Action::"outsideChecks",
     Form31::Action::"mergeApproval"],
  resource
)
when
{ context.response == "warn" && context.warningsOpen < context.warningsCap };

// A person overrode a settable gate that has no override permit of its own
// for the tree (decision 0139, warn-instead-of-stop WRN-005). The door, spec,
// plan review and refinement check gates have theirs above.
@id("gate.override")
permit (
  principal is Form31::Kernel,
  action in
    [Form31::Action::"ambiguity",
     Form31::Action::"scope",
     Form31::Action::"budgets",
     Form31::Action::"conformance",
     Form31::Action::"dco",
     Form31::Action::"outsideChecks",
     Form31::Action::"mergeApproval"],
  resource
)
when
{
  (action == Form31::Action::"ambiguity" &&
   context.overrides.contains("ambiguity")) ||
  (action == Form31::Action::"scope" && context.overrides.contains("scope")) ||
  (action == Form31::Action::"budgets" &&
   context.overrides.contains("budgets")) ||
  (action == Form31::Action::"conformance" &&
   context.overrides.contains("conformance")) ||
  (action == Form31::Action::"dco" && context.overrides.contains("dco")) ||
  (action == Form31::Action::"outsideChecks" &&
   context.overrides.contains("outsideChecks")) ||
  (action == Form31::Action::"mergeApproval" &&
   context.overrides.contains("mergeApproval"))
};

// A gate whose profile requires a person's approval denies a tree that no
// person approved, also when its own policy or its warn response would pass
// it, unless a person overrode the gate for the tree, which counts as the
// approval (warn-instead-of-stop WRN-006).
@id("gate.approval")
forbid (
  principal,
  action in
    [Form31::Action::"door",
     Form31::Action::"spec",
     Form31::Action::"planReview",
     Form31::Action::"refinementCheck",
     Form31::Action::"ambiguity",
     Form31::Action::"scope",
     Form31::Action::"budgets",
     Form31::Action::"conformance",
     Form31::Action::"dco",
     Form31::Action::"outsideChecks",
     Form31::Action::"mergeApproval"],
  resource
)
when { context.approvalRequired && context.approvedBy.isEmpty() }
unless
{
  (action == Form31::Action::"door" && context.overrides.contains("door")) ||
  (action == Form31::Action::"spec" && context.overrides.contains("spec")) ||
  (action == Form31::Action::"planReview" &&
   context.overrides.contains("planReview")) ||
  (action == Form31::Action::"refinementCheck" &&
   context.overrides.contains("refinementCheck")) ||
  (action == Form31::Action::"ambiguity" &&
   context.overrides.contains("ambiguity")) ||
  (action == Form31::Action::"scope" && context.overrides.contains("scope")) ||
  (action == Form31::Action::"budgets" &&
   context.overrides.contains("budgets")) ||
  (action == Form31::Action::"conformance" &&
   context.overrides.contains("conformance")) ||
  (action == Form31::Action::"dco" && context.overrides.contains("dco")) ||
  (action == Form31::Action::"outsideChecks" &&
   context.overrides.contains("outsideChecks")) ||
  (action == Form31::Action::"mergeApproval" &&
   context.overrides.contains("mergeApproval"))
};

// A gate that requires a person's approval is not retried while nobody
// approved the tree: Cedar names only the forbid policies of a deny, so the
// control plane cannot tell a missing approval from a failed check, and the
// plan escalates to a person instead of running the work again
// (warn-instead-of-stop WRN-006). approvedBy is given when the request names
// a tree.
@id("gate.approval.retry")
forbid (
  principal,
  action == Form31::Action::"retry",
  resource
)
when
{
  context.approvalRequired &&
  context has approvedBy &&
  context.approvedBy.isEmpty()
};
