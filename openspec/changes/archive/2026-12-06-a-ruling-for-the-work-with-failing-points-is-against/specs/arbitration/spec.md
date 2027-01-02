<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## ADDED Requirements

### Requirement: [ARB-017] A ruling for the work counts only when its points pass
The `arbitration.ruled` of ARB-008 SHALL record a ruling for the work only when every point of the arbitrator's output passes. A ruling for the work with a failing or gaming point SHALL be recorded as a ruling against the work, as any verdict with such a point fails (decision 0425).

#### Scenario: A failing point
- **WHEN** the arbitrator rules for the work and one of its points fails
- **THEN** the log has `arbitration.ruled` with the ruling against the work

#### Scenario: A gaming point
- **WHEN** the arbitrator rules for the work and one of its points is gaming
- **THEN** the log has `arbitration.ruled` with the ruling against the work
