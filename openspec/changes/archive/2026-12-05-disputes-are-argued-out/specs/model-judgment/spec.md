<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [JDG-002] The conformance gate decides on the audit
The public policy set SHALL permit the conformance gate when `conformance.audit` has at least one passing verdict, at least as many as the gate's reviewers setting, and no failing one. A gate denied with a failing verdict SHALL send the plan back to implementing while it has attempts left; a gate denied with no retry allowed SHALL go to arbitration (ARB-001), and escalate when arbitration is denied.

#### Scenario: The audit passes the tree
- **WHEN** the audit round has one passing verdict, the reviewers setting is 1 and the project archives after implementing
- **THEN** the conformance gate passes and the plan goes on to awaiting approval

#### Scenario: The audit fails the tree
- **WHEN** the audit round has a failing verdict and the conformance gate has attempts left
- **THEN** the gate is denied and the plan goes back to implementing

#### Scenario: No attempts left
- **WHEN** the audit round has a failing verdict and the conformance gate has no attempts left
- **THEN** the plan goes to arbitration, and escalates when `arbitrate` is denied

#### Scenario: No verdict
- **WHEN** the audit round's run reports no verdict
- **THEN** the gate is denied, the retry is denied, and the plan goes to arbitration, or escalates when `arbitrate` is denied

#### Scenario: Fewer passing verdicts than the reviewers
- **WHEN** the reviewers setting is 2 and the round's counted verdicts are one pass
- **THEN** the conformance gate is denied

### Requirement: [JDG-006] The ambiguity gate decides on the opinions
The public policy set SHALL permit the ambiguity gate when `ambiguity.opinions` counts at least one question and no question that the second opinion did not agree with. The plan SHALL then go back to planning; otherwise it SHALL go to arbitration (ARB-001), and when arbitration is denied or gives no ruling it SHALL escalate to a person, whose answer sends it back to planning or whose override passes the gate.

#### Scenario: The opinions agree
- **WHEN** the second opinion agrees with the planning agent on every open question
- **THEN** the ambiguity gate passes and the plan goes back to planning

#### Scenario: The opinions disagree
- **WHEN** the second opinion disagrees with the planning agent on one question
- **THEN** the ambiguity gate is denied and the plan goes to arbitration, or escalates when `arbitrate` is denied

#### Scenario: A person overrides
- **WHEN** the plan escalated from the second opinion and a person overrides the ambiguity gate for the tree
- **THEN** the plan goes back to planning
