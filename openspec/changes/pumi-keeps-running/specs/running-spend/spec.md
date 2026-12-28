<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## MODIFIED Requirements

### Requirement: [SPD-003] The result's usage counts for a run that reports
Once an invocation reports, its `invocation.result` SHALL count for it in `pumi report` and the usage fact, not the `usage.recorded` before it. An invocation in doubt SHALL count its whole budget in the usage fact (decision 0199) and its last recorded usage in the report (change-report RPT-006). In the usage fact, an agent run that a stop of Pumi cut off (persistent-service SVC-008) SHALL count its last `usage.recorded`, or its whole budget with none (decision 0761).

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
