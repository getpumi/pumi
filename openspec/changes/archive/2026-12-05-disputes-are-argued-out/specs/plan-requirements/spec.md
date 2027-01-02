<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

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
