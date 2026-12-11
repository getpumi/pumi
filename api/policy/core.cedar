// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors
// The core policies of the workflow actions (decisions 0169 to 0171). The
// control plane adds them, with the core invariants, to every policy set.
// The permits let the kernel move a plan with the six workflow actions,
// requestGrant among them (decision 0361), and invariant.caps still forbids
// retry, advance and resume over the hard caps. The forbid policies hold the
// retry limit, the rule for ask and the rule for requestGrant, so that no
// lower policy set can loosen them. The policies of arbitration, at the end,
// let the kernel argue a disputed judged gate, pass it on a ruling and send the
// work back (decisions 0426 to 0431).
// The kernel escalates a plan to a person. escalate reads no facts, so it
// is the transition that is always allowed (decision 0169).
@id("core.escalate")
permit (
  principal is Pumi::Kernel,
  action == Pumi::Action::"escalate",
  resource
);

// The kernel cancels a plan on cancel.requested, whose cancel the control
// plane already allowed for the person who asked when it was appended.
// cancel reads no facts, so it is always allowed as well (decision 0177).
@id("core.cancel")
permit (
  principal is Pumi::Kernel,
  action == Pumi::Action::"cancel",
  resource
);

// A person cancels a plan with pumi cancel. The control plane decides the
// person's cancel before it appends their cancel.requested for the plan
// (decision 0192).
@id("core.person-cancel")
permit (
  principal is Pumi::Person,
  action == Pumi::Action::"cancel",
  resource
);

// A person approves a tree of a plan, as pumi confirm does for a refinement
// plan. invariant.people-decide forbids an approval by anyone else, and each
// gate decides what an approval moves (decision 0345).
@id("core.person-approve")
permit (
  principal is Pumi::Person,
  action == Pumi::Action::"approve",
  resource
);

// A person overrides a gate for a tree of a plan, as pumi override does.
// invariant.people-decide forbids an override by anyone else, and each gate
// decides what an override passes (decision 0600).
@id("core.person-override")
permit (
  principal is Pumi::Person,
  action == Pumi::Action::"override",
  resource
);

// A person rejects a tree of a plan, as pumi reject does, and a runner rejects
// it when it reports a review that requests changes (review-comments RVW-005).
// invariant.people-reject forbids a rejection by anyone else.
@id("core.person-reject")
permit (
  principal is Pumi::Person,
  action == Pumi::Action::"reject",
  resource
);

@id("core.runner-reject")
permit (
  principal is Pumi::Runner,
  action == Pumi::Action::"reject",
  resource
);

// The kernel retries a gate, advances a plan to the next stage, resumes it
// after a person answered, asks for a second opinion, and asks a person to
// allow commands beyond the project's ceiling.
@id("core.workflow-actions")
permit (
  principal is Pumi::Kernel,
  action in
    [Pumi::Action::"retry",
     Pumi::Action::"advance",
     Pumi::Action::"resume",
     Pumi::Action::"ask",
     Pumi::Action::"requestGrant"],
  resource
);

// The kernel passes the checks gate of the checking states. The invariants
// forbid it unless VERIFY passed and no protected path changed, and over a
// hard cap (decision 0375).
@id("core.checks")
permit (
  principal is Pumi::Kernel,
  action == Pumi::Action::"checks",
  resource
);

// The kernel merges a plan. The invariants guard the merge: they forbid it
// unless VERIFY passed, no protected path changed and the head is up to date at
// the plan's tree, and over a hard cap (decision 0142, approved-merge
// AMG-002).
@id("core.merge")
permit (
  principal is Pumi::Kernel,
  action == Pumi::Action::"merge",
  resource
);

// A gate is retried only while it has attempts left: its attempts are fewer
// than the profile's maxAttempts for it (decisions 0044 and 0169).
@id("core.attempts-left")
forbid (
  principal,
  action == Pumi::Action::"retry",
  resource
)
unless { context.attempts < context.maxAttempts };

// A plan goes to a second opinion only when its planning output has open
// questions (decision 0171).
@id("core.questions-open")
forbid (
  principal,
  action == Pumi::Action::"ask",
  resource
)
unless { context.questionsOpen > 0 };

// A plan waits for a person's answer only while the commands of a grant
// request are unanswered (decisions 0356 and 0361).
@id("core.grant-pending")
forbid (
  principal,
  action == Pumi::Action::"requestGrant",
  resource
)
unless { context.grantPending > 0 };

// The kernel argues a disputed judged gate in place of a person (requirement
// ARB-001, decision 0426).
@id("core.arbitrate")
permit (
  principal is Pumi::Kernel,
  action == Pumi::Action::"arbitrate",
  resource
);

// A gate is argued out once per plan, whatever the tree: a later dispute over
// the same gate goes to a person (requirement ARB-012).
@id("core.arbitration.once")
forbid (
  principal,
  action == Pumi::Action::"arbitrate",
  resource
)
when { context has arbitration };

// A change to a recorded decision is not argued: it waits for a person
// (requirement ARB-013, plan-requirements PRQ-005, decision 0431).
@id("core.arbitration.decisions")
forbid (
  principal,
  action == Pumi::Action::"arbitrate",
  resource
)
when { context has planChanges && !context.planChanges.decisions.isEmpty() };

// A ruling for the work from other makers, on the decided tree and with no
// recorded decision, passes the judged gate that was in dispute. No core policy
// passes another gate on a ruling (requirement ARB-010, decisions 0428 and
// 0429).
@id("core.arbitration")
permit (
  principal is Pumi::Kernel,
  action in
    [Pumi::Action::"planReview",
     Pumi::Action::"ambiguity",
     Pumi::Action::"conformance"],
  resource
)
when
{
  context has arbitration &&
  context.arbitration.forWork &&
  context.arbitration.tree == resource.tree &&
  context.arbitration.otherMakers &&
  context.arbitration.decisions.isEmpty()
};

// A ruling for the work that is not from other makers passes the disputed gate
// with a warning, which the control plane records, while the open warnings are
// under the cap (requirement ARB-010, decision 0428).
@id("core.arbitration.sameMaker")
@response("warn")
permit (
  principal is Pumi::Kernel,
  action in
    [Pumi::Action::"planReview",
     Pumi::Action::"ambiguity",
     Pumi::Action::"conformance"],
  resource
)
when
{
  context has arbitration &&
  context.arbitration.forWork &&
  context.arbitration.tree == resource.tree &&
  !context.arbitration.otherMakers &&
  context.arbitration.decisions.isEmpty() &&
  context.warningsOpen < context.warningsCap
};

// A judged gate with no judgment never passes on its own, also under a warned
// response: only with an arbitration of the gate on the decided tree is a
// missing judgment not forbidden (requirement ARB-014).
@id("core.arbitration.unjudged")
forbid (
  principal,
  action in
    [Pumi::Action::"planReview",
     Pumi::Action::"ambiguity",
     Pumi::Action::"conformance"],
  resource
)
when
{
  (action == Pumi::Action::"planReview" &&
   !(context has planReview && context has planChanges)) ||
  (action == Pumi::Action::"ambiguity" && !(context has ambiguityOpinions)) ||
  (action == Pumi::Action::"conformance" && !(context has conformanceAudit))
}
unless { context has arbitration && context.arbitration.tree == resource.tree };

// A ruling against the work sends the plan back to where the work is done
// (requirement ARB-011, decision 0429).
@id("core.rework")
permit (
  principal is Pumi::Kernel,
  action == Pumi::Action::"rework",
  resource
)
when
{ !context.arbitration.forWork && context.arbitration.tree == resource.tree };

// A person's reversal of a ruling, on the tree that waits for approval, sends
// the plan back to where the ruling's work is done (requirement RVS-004,
// decision 0429).
@id("core.reverse")
permit (
  principal is Pumi::Kernel,
  action == Pumi::Action::"reverse",
  resource
)
when
{
  context.arbitration.reversed &&
  context.arbitration.reversalTree == resource.tree
};
