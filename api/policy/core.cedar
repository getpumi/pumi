// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors
// The core policies of the workflow actions (decisions 0169 to 0171). The
// control plane adds them, with the core invariants, to every policy set.
// The permits let the kernel move a plan with the six workflow actions,
// requestGrant among them (decision 0361), and invariant.caps still forbids
// retry, advance and resume over the hard caps. The forbid policies hold the
// retry limit, the rule for ask and the rule for requestGrant, so that no
// lower policy set can loosen them.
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
