<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [ARB-016] The budgets of facts and events
The fact catalog SHALL hold 22 facts, `arbitration` among them, and its budget SHALL be 22 (decision 0430). There SHALL be 29 event types within a budget of 29, decision 0017's budget as raised for `usage.recorded` by the decision on it of #322: among them `arbitration.ruled` and `exception.requested`, which only the kernel appends, `ruling.reversed`, which only a person appends, and `usage.recorded`, which only the control plane appends.

#### Scenario: The catalog
- **WHEN** the fact catalog is read
- **THEN** it has 22 facts, `arbitration` keyed by plan and matter from model judgment, and the budget is 22

#### Scenario: The event types
- **WHEN** the event types are listed
- **THEN** there are 29 within a budget of 29, `dev.getpumi.arbitration.ruled` and `dev.getpumi.exception.requested` among them, whose only appender is the kernel, `dev.getpumi.ruling.reversed`, whose only appender is a person, and `dev.getpumi.usage.recorded`, whose only appender is the control plane
