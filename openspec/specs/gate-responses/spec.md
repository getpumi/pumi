# gate-responses Specification

## Purpose

At a lenient level a check lets the work go on and leaves a warning for a person. When too many warnings wait unreviewed, those checks stop the work again. A person can let one change past a check with a reason, and a level can require a person to agree before a check passes.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Requirements

### Requirement: [WRN-001] Each gate's response and approval in the profile
A profile SHALL give each settable gate a response, enforce or warn, and SHALL say for each settable gate whether it requires a person's approval. A gate with no response SHALL enforce, and a gate not marked SHALL require no approval. Every decision of a settable gate, and every retry of it, SHALL read the gate's response and approval setting from the chosen profile.

#### Scenario: A profile that warns the scope gate
- **WHEN** the lock chooses a profile that gives the scope gate the response warn and requires a person's approval for plan review
- **THEN** pumi run starts, the scope gate's decisions read the response warn, and plan review's decisions read that a person's approval is required

#### Scenario: A profile that sets nothing for a gate
- **WHEN** the lock chooses a profile that gives the scope gate no response and no approval setting
- **THEN** the scope gate's decisions read the response enforce and that no approval is required

#### Scenario: A configuration file that names no lock
- **WHEN** pumi runs with a configuration file that names no lock
- **THEN** every settable gate's decisions read the response enforce and that no approval is required

### Requirement: [WRN-007] The confirmation gate takes no response or approval
pumi SHALL refuse to start with a profile that gives the confirmation gate a response or an approval requirement, naming the gate.

#### Scenario: A profile that warns the confirmation gate
- **WHEN** the lock chooses a profile that gives the confirmation gate the response warn
- **THEN** pumi run refuses to start, naming the confirmation gate

#### Scenario: A profile that requires approval for the confirmation gate
- **WHEN** the lock chooses a profile that requires a person's approval for the confirmation gate
- **THEN** pumi run refuses to start, naming the confirmation gate

### Requirement: [WRN-008] The public set's default profile
The public set's profile `default` SHALL warn the coupling and size budgets gate, SHALL require a person's approval for the merge approval gate, and SHALL enforce every other settable gate and require no other approval, as the first draft of the profiles in the design's profiles.md gives them.

#### Scenario: The default profile
- **WHEN** a run pins the profile `default` of the public set
- **THEN** the budgets gate warns, the merge approval gate requires a person's approval, and every other settable gate enforces and requires no approval

### Requirement: [WRN-002] A warned gate lets the work go on
When the profile warns a settable gate and the gate's own policy does not pass the tree, the gate SHALL pass while the project's open warnings are fewer than the profile's warnings cap. The control plane SHALL append, in the same append as that decision, a `warning.raised` that names the gate, the plan, the tree, the project, the decision and what the gate warns about.

#### Scenario: A warned check that fails
- **WHEN** the profile warns the spec gate, no warning is open, and the spec adapter reports a plan's spec not valid
- **THEN** the spec gate passes, the plan goes on to plan review, and the log has a `warning.raised` for the spec gate, the plan and the tree, which names the decision

### Requirement: [WRN-009] Only a warned gate that the check fails records a warning
A warned gate whose own policy passes the tree, or that a person overrode for the tree, SHALL pass and record no warning. An enforced gate that its own policy does not pass SHALL deny and record no warning. The core invariants and the hard caps SHALL still deny a warned gate.

#### Scenario: A warned check that passes
- **WHEN** the profile warns the spec gate and the spec adapter reports the plan's spec valid
- **THEN** the spec gate passes and the log has no `warning.raised`

#### Scenario: A warned check that a person overrode
- **WHEN** the profile warns the scope gate, the scope check fails the plan's tree, and a person overrode the scope gate for that tree
- **THEN** the scope gate passes and no `warning.raised` is appended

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

#### Scenario: An id that is not a warning
- **WHEN** the person runs `pumi review` with an id that is not a `warning.raised` of the log
- **THEN** pumi review refuses, naming the id, and appends nothing

### Requirement: [WRN-005] A person's override passes a gate for one tree
Every settable gate SHALL pass a plan's tree that a person overrode the gate for, whatever its own policy and its response say, unless a core invariant denies it. The override SHALL hold only for that plan and tree.

#### Scenario: Overriding the scope gate
- **WHEN** the scope gate denied a plan's tree, the plan escalated, and a person overrides the scope gate for the plan's tree with a reason
- **THEN** the plan goes on past the scope gate

#### Scenario: An override does not carry to a new tree
- **WHEN** a person overrode the spec gate for one tree of a plan and the plan's next tree has a spec that is not valid
- **THEN** the spec gate denies the next tree

### Requirement: [WRN-010] pumi override records a person's override
`pumi override <plan> <gate> <reason>...` SHALL append the person's `override.recorded` for the plan's current tree with the reason, naming the gate's last decision that denied the plan. It SHALL refuse an empty reason, a gate that is not a settable gate, the confirmation gate, a plan that the log does not have, and a gate that has not denied the plan, and SHALL append nothing when it refuses.

#### Scenario: Recording an override of the scope gate
- **WHEN** the scope gate denied a plan's tree and a person runs `pumi override` for the plan and the gate scope with a reason
- **THEN** the log has the person's `override.recorded` for the plan's tree with the reason and the id of the scope gate's denying decision

#### Scenario: An override with no reason
- **WHEN** a person runs `pumi override` for a plan and the gate scope with no reason
- **THEN** pumi override refuses and appends nothing

#### Scenario: An override of a gate that has not denied the plan
- **WHEN** a person runs `pumi override` for a plan and the gate budgets, which has made no denying decision for the plan
- **THEN** pumi override refuses, naming the gate and the plan

#### Scenario: An override of the confirmation gate
- **WHEN** a person runs `pumi override` for a plan and the confirmation gate
- **THEN** pumi override refuses, naming the gate

### Requirement: [WRN-011] A decision records its action and plan
Every `decision.made` of a settable gate or of a workflow action SHALL record the action and the plan it decided.

#### Scenario: A gate decision in the log
- **WHEN** the spec gate decides a plan's tree
- **THEN** the log's `decision.made` names the spec gate's action and the plan

### Requirement: [WRN-006] A gate that requires a person's approval waits for one
When the profile requires a person's approval for a settable gate, the gate SHALL deny a tree that no person approved and no person overrode the gate for, even when its own policy or its warn response would pass it. A retry of that gate SHALL be denied while the tree has no person's approval, so that the plan escalates to a person instead of running the work again.

#### Scenario: A plan review that passes waits for a person
- **WHEN** the profile requires a person's approval for plan review and plan review passes a plan's tree
- **THEN** the plan review gate denies with `gate.approval`, the retry is denied, and the plan escalates

#### Scenario: A warned gate that requires approval
- **WHEN** the profile warns the spec gate and requires a person's approval for it, and the spec adapter reports the spec not valid
- **THEN** the spec gate denies with `gate.approval` and no `warning.raised` is appended

#### Scenario: An override in place of an approval
- **WHEN** the profile requires a person's approval for the scope gate and a person overrides the scope gate for the plan's tree
- **THEN** the scope gate passes the tree

### Requirement: [WRN-012] The escalation names the policies that denied
The question of a plan's escalation SHALL name, for each denied action, the policies that denied it, also when the decision is read back from the log.

#### Scenario: An escalation for a missing approval
- **WHEN** the plan review gate denies with `gate.approval` and the plan escalates
- **THEN** the escalation's question names `gate.approval`

### Requirement: [WRN-013] A person approves a plan's tree
`pumi approve <plan>` SHALL append the person's approval of the plan's current tree. When a person approves the tree of a plan that waits at a gate that requires approval, the gate SHALL be decided again and SHALL pass when its own policy or its response passes the tree. An approval SHALL hold only for the tree that it approves.

#### Scenario: The person approves
- **WHEN** the plan waits for a person's approval at plan review and the person runs `pumi approve` for the plan
- **THEN** the log has the person's approval of the plan's tree, the plan review gate passes, and the plan goes on to implementing

#### Scenario: An approval of a tree that its check fails
- **WHEN** the profile requires a person's approval for the spec gate, the spec adapter reports the spec not valid, and the person approves the tree
- **THEN** the spec gate denies and the plan stays escalated

#### Scenario: An approval does not carry to a new tree
- **WHEN** a person approved one tree of a plan at plan review and the plan's next tree comes to plan review
- **THEN** the plan review gate denies the next tree with `gate.approval`

### Requirement: [WRN-014] A response this release does not know is refused
pumi SHALL refuse to load a level whose chosen profile gives any gate a `response` value that is none of the values this release knows, such as a value that a later release adds. The error SHALL name the gate, the value and the values this release knows. A profile whose gates have only known `response` values SHALL load as before, and no unknown value SHALL ever be read as enforce.

#### Scenario: An unknown response for a settable gate
- **WHEN** the lock chooses a profile that gives the scope gate the `response` value 3
- **THEN** pumi refuses to load the level, and the error names the gate scope, the value 3 and the values `RESPONSE_ENFORCE`, `RESPONSE_UNSPECIFIED` and `RESPONSE_WARN`

#### Scenario: An unknown response for the confirmation gate
- **WHEN** the lock chooses a profile that gives the confirmation gate the `response` value 3
- **THEN** pumi refuses to load the level, and the error names the gate confirmation and the value 3

#### Scenario: Known responses load as before
- **WHEN** the lock chooses a profile that gives the scope gate `RESPONSE_WARN`, the spec gate `RESPONSE_ENFORCE` and the budgets gate `RESPONSE_UNSPECIFIED`
- **THEN** the level loads, the scope gate's response is warn, the spec gate's is enforce, and the budgets gate has no response, so it enforces

#### Scenario: The public set's default profile
- **WHEN** the lock chooses the public set's profile `default`
- **THEN** the level loads with the responses that WRN-008 gives
