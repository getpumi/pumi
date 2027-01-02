# plan-requirements Specification

## Purpose

A plan of Form 31's starts from a change that people wrote as a story, and writes its own requirements from it. The requirements are judged against the narrative before any code is written, and what the plan changed in its definition of done or background is seen by a second agent and by a person.

Agreed by Michael on 2026-11-28.

## Requirements

### Requirement: [PRQ-001] Door check of the narratives
The first state of the build workflow SHALL check that the plan's change exists and that its narratives are there and well formed, and SHALL NOT require the change to have requirements.

#### Scenario: A change with only narratives passes the door check
- **WHEN** a plan starts from a change whose proposal has a narrative and whose deltas give each new capability a Purpose, with no requirements
- **THEN** the door check passes and the plan moves to planning

#### Scenario: A change without a narrative fails the door check
- **WHEN** a plan starts from a change whose proposal has no narrative
- **THEN** the door check fails and the plan escalates to a person

### Requirement: [PRQ-002] Spec gate after planning
The full spec gate SHALL run after planning, on the change as planning left it, and a failure SHALL send the plan back to planning.

#### Scenario: Planning wrote valid requirements
- **WHEN** planning writes requirements and scenarios that pass the spec gate
- **THEN** the plan moves to plan review

#### Scenario: Planning wrote requirements that fail the gate
- **WHEN** the change fails the spec gate after planning
- **THEN** the plan goes back to planning with the gate's findings

### Requirement: [PRQ-003] Plan review fixes the requirements
Plan review SHALL judge the change's requirements against the narrative, and a plan that fails plan review SHALL go back to planning. After plan review passes, the requirements SHALL change only through escalation.

#### Scenario: Plan review finds a requirement the narrative does not support
- **WHEN** plan review judges that a requirement does not serve the narrative
- **THEN** the plan goes back to planning

#### Scenario: An implementing agent edits a requirement
- **WHEN** the agent that implements the plan changes a requirement of the change after plan review passed
- **THEN** the change to the requirement does not go on without an escalation that a person resolves

### Requirement: [PRQ-004] Changes to the definition of done and the background
The planning output SHALL list each change the plan made to its rough definition of done and to its background. A change SHALL go on only when plan review agrees with it or an arbitration rules for the work (ARB-010); when plan review does not agree, the plan SHALL go to arbitration (ARB-001), and wait for a person when arbitration is denied or gives no ruling for the work.

#### Scenario: Plan review agrees with a change
- **WHEN** the plan lists a change to its definition of done and plan review agrees with it
- **THEN** the plan goes on without a person

#### Scenario: Plan review does not agree with a change
- **WHEN** the plan lists a change to its background and plan review does not agree with it
- **THEN** the plan goes to arbitration

#### Scenario: Arbitration gives no ruling
- **WHEN** plan review does not agree with a change and the arbitration of the dispute ends with no ruling
- **THEN** the plan waits for a person

### Requirement: [PRQ-005] A change to a recorded decision waits for a person
When the planning output proposes to change a decision that a person already made, the plan SHALL stop until a person decides, whatever plan review says.

#### Scenario: Planning proposes to change a recorded decision
- **WHEN** the planning output proposes to change a recorded decision
- **THEN** the plan waits for a person, also when plan review agrees

### Requirement: [PRQ-006] The list of changes at final approval
The list of the plan's changes to its definition of done and its background SHALL be shown to the person at the plan's final approval.

#### Scenario: A plan with changes reaches approval
- **WHEN** a plan that changed its definition of done reaches awaiting approval
- **THEN** the person sees the list of changes with the approval request

### Requirement: [PRQ-007] A warned plan review still leaves its changes to a person
A policy of the public set SHALL deny the planReview gate, with no warning, when the plan's last plan review round disagreed with a change that the planning output lists, or the output lists a change to a recorded decision, also when the gate's response is warn and the open warnings are under the cap, unless a person overrode the gate for the tree, so that PRQ-004 and PRQ-005 hold at every level.

#### Scenario: A warned review that disagrees with a change
- **WHEN** the planReview gate warns, no warning is open, and the round's one review passes the plan and does not agree with the listed change `c1`
- **THEN** the planReview gate is denied by `gate.planReview.changes`, no `warning.raised` is appended, the retry is denied, and the plan goes to arbitration

#### Scenario: A warned review of a change to a recorded decision
- **WHEN** the planReview gate warns, no warning is open, and the planning output lists a change to the decision 0277 that the review agrees with
- **THEN** the planReview gate is denied by `gate.planReview.changes`, and the plan waits for a person

#### Scenario: A person overrode the gate
- **WHEN** the planReview gate warns, the review did not agree with `c1`, and a person overrode the planReview gate for the tree
- **THEN** the planReview gate passes, and no `warning.raised` is appended

#### Scenario: A warned review that fails a plan with no such change
- **WHEN** the planReview gate warns, no warning is open, and the round's one review fails a plan whose listed changes it all agrees with
- **THEN** the planReview gate passes by `gate.warn` with a `warning.raised` that names `planReview`

#### Scenario: An enforced gate
- **WHEN** the planReview gate enforces and the review passes the plan and does not agree with `c1`
- **THEN** the planReview gate is denied, as before, and the denial names `gate.planReview.changes`
