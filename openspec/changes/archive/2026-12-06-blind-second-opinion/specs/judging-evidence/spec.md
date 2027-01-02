<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [EVD-006] A point with no evidence fails
A pass of plan review, the conformance audit or the refinement check SHALL count only when its output lists at least one point and every point is a pass with at least one evidence; otherwise a pass of plan review or the audit SHALL count as a fail, and the refinement check's as neither pass nor send-back. A plan review's or a compare run's agreement with no evidence SHALL count as one that does not agree (decisions 0425 and 0432).

#### Scenario: A pass with a point without evidence
- **WHEN** a plan review passes the plan, and one of its points has no evidence
- **THEN** plan.review counts it as a fail

#### Scenario: A pass with no points
- **WHEN** an audit passes the tree and lists no point
- **THEN** conformance.audit counts it as a fail

#### Scenario: A pass with a failed point
- **WHEN** a refinement check passes the epic and one of its points is a fail
- **THEN** refinement.check is neither a pass nor a send-back

#### Scenario: An agreement and an answer without evidence
- **WHEN** a plan review agrees with a change, or a compare run reports that the two answers to a question agree, with no evidence
- **THEN** the change counts as one plan review does not agree with, and the question as disagreed
