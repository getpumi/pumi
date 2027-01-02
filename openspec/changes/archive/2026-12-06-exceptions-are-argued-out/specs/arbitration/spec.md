<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [ARB-016] The budgets of facts and events
The fact catalog SHALL hold 22 facts, `arbitration` among them, and its budget SHALL be 22 (decision 0430). There SHALL be 27 event types, `arbitration.ruled` and `exception.requested` among them, each of which only the kernel appends, within a budget of 28.

#### Scenario: The catalog
- **WHEN** the fact catalog is read
- **THEN** it has 22 facts, `arbitration` keyed by plan and matter from model judgment, and the budget is 22

#### Scenario: The event types
- **WHEN** the event types are listed
- **THEN** there are 27, `dev.getpumi.arbitration.ruled` and `dev.getpumi.exception.requested` among them, whose only appender is the kernel
