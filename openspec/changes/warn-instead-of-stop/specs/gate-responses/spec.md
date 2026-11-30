<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Purpose

At a lenient level a check lets the work go on and leaves a warning for a person. When too many warnings wait unreviewed, those checks stop the work again. A person can let one change past a check with a reason, and a level can require a person to agree before a check passes.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## ADDED Requirements

### Requirement: [WRN-001] Each gate's response and approval in the profile
A profile SHALL give each settable gate a response, enforce or warn, and SHALL say for each settable gate whether it requires a person's approval. A gate that the profile gives no response SHALL enforce, and a gate that the profile does not mark SHALL require no approval. Every decision of a settable gate, and every retry, SHALL read the gate's response and approval setting from the chosen profile. pumi SHALL refuse to start with a profile that gives the confirmation gate a response or an approval requirement, naming the gate. A configuration file that names no lock SHALL enforce every gate and require no approval. The public set's profile `default` SHALL warn the coupling and size budgets gate, SHALL require a person's approval for the merge approval gate, and SHALL enforce every other gate and require no other approval, as the first draft of the profiles in the design's profiles.md gives them.

#### Scenario: A profile that warns the scope gate
- **WHEN** the lock chooses a profile that gives the scope gate the response warn and requires a person's approval for plan review
- **THEN** pumi run starts, the scope gate's decisions read the response warn, and plan review's decisions read that a person's approval is required

#### Scenario: A profile that warns the confirmation gate
- **WHEN** the lock chooses a profile that gives the confirmation gate the response warn
- **THEN** pumi run refuses to start, naming the confirmation gate

#### Scenario: The default profile
- **WHEN** a run pins the profile `default` of the public set
- **THEN** the budgets gate warns, the merge approval gate requires a person's approval, and every other settable gate enforces and requires no approval

### Requirement: [WRN-002] A warned gate lets the work go on
When the profile warns a settable gate and the gate's own policy does not pass the tree, the gate SHALL pass while the project's open warnings are fewer than the profile's warnings cap, and the control plane SHALL append, in the same append as that decision, a `warning.raised` that names the gate, the plan, the tree, the project, the decision and what the gate warns about. A warned gate whose own policy passes the tree, or that a person overrode for the tree, SHALL record no warning. An enforced gate that its own policy does not pass SHALL deny as before. The core invariants and the hard caps SHALL still deny a warned gate.

#### Scenario: A warned check that fails
- **WHEN** the profile warns the spec gate, no warning is open, and the spec adapter reports a plan's spec not valid
- **THEN** the spec gate passes, the plan goes on to plan review, and the log has a `warning.raised` for the spec gate, the plan and the tree, which names the decision

#### Scenario: A warned check that passes
- **WHEN** the profile warns the spec gate and the spec adapter reports the plan's spec valid
- **THEN** the spec gate passes and the log has no `warning.raised`

#### Scenario: An enforced check that fails
- **WHEN** the profile enforces the spec gate and the spec adapter reports the plan's spec not valid
- **THEN** the spec gate denies and no `warning.raised` is appended

#### Scenario: A warned check over a hard cap
- **WHEN** the profile warns the spec gate and the plan's usage is over the token hard cap
- **THEN** the spec gate denies, the decision names `invariant.caps`, and no `warning.raised` is appended

### Requirement: [WRN-003] Too many open warnings stop the work again
When the project's open warnings, those that no person has reviewed, are as many as the profile's warnings cap or more, a warned gate SHALL decide as an enforced gate does: it SHALL deny a tree that its own policy does not pass, and the plan SHALL be retried or escalated as for an enforced gate. Once a person's review brings the open warnings under the cap, the warned gate SHALL again pass with a warning. Two decisions made at the same time SHALL never take the open warnings over the cap.

#### Scenario: The cap is reached
- **WHEN** the profile warns the spec gate with a warnings cap of 2, two warnings are open, and the spec adapter reports a plan's spec not valid
- **THEN** the spec gate denies, no `warning.raised` is appended, and the plan goes back to planning on retry

#### Scenario: A review brings the warnings under the cap
- **WHEN** two warnings are open with a warnings cap of 2, a person reviews one of them, and the spec gate is decided again for a spec that is not valid
- **THEN** the spec gate passes with a new `warning.raised`

#### Scenario: Two decisions at once at the edge of the cap
- **WHEN** one warning is open with a warnings cap of 2 and the log's head moves between the control plane's decision of a warned gate and its append
- **THEN** the control plane decides again at the new head, and the open warnings never exceed 2

### Requirement: [WRN-004] A person reviews a warning
`pumi warnings` SHALL list each open warning of the project with its id, gate, plan, tree and message, or say that none is open. `pumi review <warning>` SHALL append the person's `warning.reviewed` of the warning, which clears it from the open warnings. pumi review SHALL refuse an id that is not a `warning.raised` of the log, and a warning that was already reviewed, naming the id.

#### Scenario: Listing and reviewing a warning
- **WHEN** the log has one open warning of the spec gate for the plan `p1` and the person runs `pumi warnings` and then `pumi review` with its id
- **THEN** pumi warnings lists the warning with its id, the gate spec, the plan `p1`, its tree and its message, the log then has the person's `warning.reviewed` of it, and pumi warnings then says that no warning is open

#### Scenario: A warning reviewed twice
- **WHEN** the person runs `pumi review` with the id of a warning that was already reviewed
- **THEN** pumi review refuses, naming the warning, and appends nothing

### Requirement: [WRN-005] A person overrides a gate for one change
Every settable gate SHALL pass a plan's tree that a person overrode the gate for, whatever its own policy and its response say, unless a core invariant or a person's approval requirement denies it. The override SHALL hold only for that plan and tree. `pumi override <plan> <gate> <reason>...` SHALL append the person's `override.recorded` for the plan's current tree with the reason, naming the gate's last decision that denied the plan. It SHALL refuse an empty reason, a gate that is not a settable gate, the confirmation gate, a plan that the log does not have, and a gate that has not denied the plan. Every decision of a settable gate or of a workflow action SHALL record the action and the plan it decided.

#### Scenario: Overriding the scope gate
- **WHEN** the scope gate denied a plan's tree, the plan escalated, and a person runs `pumi override` for the plan and the gate scope with a reason
- **THEN** the log has the person's `override.recorded` for the plan's tree with the reason and the id of the scope gate's denying decision, and the plan goes on past the scope gate

#### Scenario: An override does not carry to a new tree
- **WHEN** a person overrode the spec gate for one tree of a plan and the plan's next tree has a spec that is not valid
- **THEN** the spec gate denies the next tree

#### Scenario: An override with no reason
- **WHEN** a person runs `pumi override` for a plan and the gate scope with no reason
- **THEN** pumi override refuses and appends nothing

#### Scenario: An override of a gate that has not denied the plan
- **WHEN** a person runs `pumi override` for a plan and the gate budgets, which has made no denying decision for the plan
- **THEN** pumi override refuses, naming the gate and the plan

### Requirement: [WRN-006] A gate that requires a person's approval waits for one
When the profile requires a person's approval for a settable gate, the gate SHALL deny a tree that no person approved and no person overrode the gate for, even when its own policy or its warn response would pass it. A retry of that gate SHALL be denied while the tree has no person's approval, so that the plan escalates to a person instead of running the work again. The escalation's question SHALL name the policies that denied each action. `pumi approve <plan>` SHALL append the person's approval of the plan's current tree. When a person approves the tree of a plan that waits at such a gate, the gate SHALL be decided again and SHALL pass when its own policy or its response passes the tree. An approval SHALL hold only for the tree that it approves.

#### Scenario: A plan review that passes waits for a person
- **WHEN** the profile requires a person's approval for plan review and plan review passes a plan's tree
- **THEN** the plan review gate denies with `gate.approval`, the retry is denied, and the plan escalates with a question that names `gate.approval`

#### Scenario: The person approves
- **WHEN** the plan waits for a person's approval at plan review and the person runs `pumi approve` for the plan
- **THEN** the log has the person's approval of the plan's tree, the plan review gate passes, and the plan goes on to implementing

#### Scenario: An approval of a tree that its check fails
- **WHEN** the profile requires a person's approval for the spec gate, the spec adapter reports the spec not valid, and the person approves the tree
- **THEN** the spec gate denies and the plan stays escalated

#### Scenario: A warned gate that requires approval
- **WHEN** the profile warns the spec gate and requires a person's approval for it, and the spec adapter reports the spec not valid
- **THEN** the spec gate denies with `gate.approval` and no `warning.raised` is appended

#### Scenario: An override in place of an approval
- **WHEN** the profile requires a person's approval for the scope gate and a person overrides the scope gate for the plan's tree
- **THEN** the scope gate passes the tree
