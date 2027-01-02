<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [EVD-004] A verdict that does not hold is no verdict, and the judge runs again
A judge's result SHALL be no verdict when it has no evidence check or its check has a problem; the runner SHALL add a problem when the output cites no evidence or an evidence holds no kind or more than one. For no verdict, the kernel SHALL fire the state's transitions on in-doubt in place of result, and the facts and the kernel's tasks SHALL leave the result out, as for a run in doubt (decisions 0201 and 0424).

#### Scenario: A misquote
- **WHEN** the result of a plan review run has an evidence check with a problem
- **THEN** the kernel fires in-doubt, the plan review runs again as a new invocation, and the plan.review fact does not count the first result

#### Scenario: No evidence
- **WHEN** a conformance audit's output passes the tree and cites no evidence
- **THEN** the result's evidence check has a problem, and the audit runs again

#### Scenario: No evidence check
- **WHEN** the result of a judge's run carries no evidence check
- **THEN** it is no verdict

#### Scenario: The good verdict of the next try counts
- **WHEN** the second plan review run passes the plan with proved points and no problem
- **THEN** the plan goes to implementing

#### Scenario: No verdict after every try
- **WHEN** every try of a plan review allowed by its attempts ends with no verdict
- **THEN** the plan goes to arbitration (ARB-001), and escalates when `arbitrate` is denied

#### Scenario: Not a judge
- **WHEN** an implementing run's result carries no evidence check
- **THEN** its result fires result, as before
