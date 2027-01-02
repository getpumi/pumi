<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [ARB-009] The arbitration fact
The control plane SHALL project the fact `arbitration`, keyed by plan and matter, from the plan's last `arbitration.ruled` of the matter: whether it is for the work, whether from other makers, its tree, the model roles, for the matter `planReview` the recorded decisions that the changes of the plan's last planning output before it are to, and whether a person reversed it, with the reversal's tree. A reversal SHALL turn whether it is for the work.

#### Scenario: A plan with a ruling
- **WHEN** the log has an `arbitration.ruled` of the plan for `conformance` against the work
- **THEN** `arbitration` for the plan and `conformance` is against the work, with the ruling's tree and models, and not reversed

#### Scenario: Another matter
- **WHEN** the plan's only ruling is for `conformance`
- **THEN** `arbitration` for the plan and `planReview` is missing

#### Scenario: A reversed ruling
- **WHEN** the log has an `arbitration.ruled` of the plan for `planReview` for the work on tree-3, and then a `ruling.reversed` of it on tree-9
- **THEN** `arbitration` for the plan and `planReview` is against the work, reversed, with the tree tree-3 and the reversal's tree tree-9

### Requirement: [ARB-016] The budgets of facts and events
The fact catalog SHALL hold 22 facts, `arbitration` among them, and its budget SHALL be 22 (decision 0430). There SHALL be 28 event types within a budget of 28: among them `arbitration.ruled` and `exception.requested`, which only the kernel appends, and `ruling.reversed`, which only a person appends.

#### Scenario: The catalog
- **WHEN** the fact catalog is read
- **THEN** it has 22 facts, `arbitration` keyed by plan and matter from model judgment, and the budget is 22

#### Scenario: The event types
- **WHEN** the event types are listed
- **THEN** there are 28, `dev.getpumi.arbitration.ruled` and `dev.getpumi.exception.requested` among them, whose only appender is the kernel, and `dev.getpumi.ruling.reversed`, whose only appender is a person
