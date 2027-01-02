<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [SPD-003] The result's usage counts for a run that reports
A reported invocation's `invocation.result` SHALL count for it in `pumi report` and the usage fact. One in doubt SHALL count its whole budget in the usage fact (decision 0199) and its last recorded usage in the report (RPT-006). In the usage fact, an agent run that a stop of Pumi cut off (SVC-008) SHALL count its last `usage.recorded`, or its whole budget with none, plus that of each such run of its step directly before it; any other run of the step ends the row (decision 0761).

#### Scenario: A result after records
- **WHEN** an invocation of a plan has `usage.recorded` events with 1,000 and then 1,500 tokens, and its `invocation.result` has 1,800 tokens
- **THEN** the report shows 1,800 tokens for the plan, and the usage fact of the invocation has 1,800 tokens

#### Scenario: An invocation in doubt
- **WHEN** an invocation with a budget of 100,000 tokens has a `usage.recorded` with 1,000 tokens and its lease expired with no result while the control plane ran
- **THEN** the usage fact of the invocation has 100,000 tokens, and the report counts 1,000 tokens for it

#### Scenario: An agent run that a stop of Pumi cut off
- **WHEN** an agent run with a budget of 100,000 tokens has a `usage.recorded` with 1,000 tokens, and its lease expired with no result when the control plane started, because the process that held it ended
- **THEN** the usage fact of the invocation has 1,000 tokens, and the report counts 1,000 tokens for it

#### Scenario: Cut off with no recorded usage
- **WHEN** such an agent run has no `usage.recorded`, as on the Codex adapter, which passes no usage while it runs
- **THEN** the usage fact of the invocation has 100,000 tokens, and the report lists it as cut off with no reported spend

#### Scenario: Cut off again and again
- **WHEN** three agent runs of the same step of a plan, each with a budget of 100,000 tokens and a `usage.recorded` of 1,000 tokens, are cut off in a row by a stop of Pumi and run again
- **THEN** their usage facts have 1,000, 2,000 and 3,000 tokens, and the report counts 1,000 tokens for each

#### Scenario: A result ends the row
- **WHEN** a run of that step reports with 500 tokens between the second and the third
- **THEN** the third run's usage fact has 1,000 tokens and the reporting run's has 500
