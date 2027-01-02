<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

Pumi records a run's spending as it goes, so a person or a limit sees it before the run ends (#322).

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-14.

## ADDED Requirements

### Requirement: [SPD-001] Each heartbeat carries the usage so far
While an invocation runs, each heartbeat of the runner SHALL carry its count of the invocation's usage so far: the tokens, the cost in microdollars and the whole seconds since the first adapter started. On the gateway path the count SHALL be the gateway's totals so far, on the sign-in path the runner's count of the adapter's usage figures, with the first run's usage added on a fallback. With no count, as before any figure on the sign-in path, a heartbeat SHALL carry none.

#### Scenario: The gateway path
- **WHEN** an agent run's adapter makes a model call through the gateway, which counts 1,000 tokens and 3,000 microdollars for it, and then waits
- **THEN** the next heartbeat carries 1,000 tokens, 3,000 microdollars and the whole seconds since the adapter started

#### Scenario: The sign-in path
- **WHEN** an agent run's adapter on the sign-in path passes two usage figures and then waits
- **THEN** the next heartbeat carries the runner's count and price of the two figures, as the result would count them

#### Scenario: No figures yet
- **WHEN** an agent run's adapter on the sign-in path passes no usage figure while it runs, as the Codex adapter does
- **THEN** its heartbeats carry no usage

#### Scenario: After the adapter exits
- **WHEN** the runner checks the evidence of a judge's output after the judge's adapter exited with the gateway's totals of 2,000 tokens
- **THEN** the heartbeats that renew the lease during the check carry 2,000 tokens

#### Scenario: On the fallback
- **WHEN** a provider's limit stopped an agent run's first run after 1,000 tokens, and its fallback's run has used 500 tokens so far
- **THEN** the next heartbeat carries 1,500 tokens

### Requirement: [SPD-002] The control plane records a changed usage so far
When a heartbeat under the current lease carries a usage whose tokens or cost differ from the last `dev.getpumi.usage.recorded` of the invocation, none counting as zero, the control plane SHALL append a `usage.recorded` with the invocation, the lease number and that usage before it answers. A heartbeat with no usage, with the same tokens and cost and other seconds, or under a lease that is not current SHALL append nothing.

#### Scenario: The first usage
- **WHEN** the runner holding the current lease sends a heartbeat with 1,000 tokens, 3,000 microdollars and 4 seconds, and the invocation has no `usage.recorded`
- **THEN** the log holds one `usage.recorded` of the invocation with its lease number, 1,000 tokens, 3,000 microdollars and 4 seconds, and the heartbeat renews the lease

#### Scenario: The same count
- **WHEN** the next heartbeat carries 1,000 tokens, 3,000 microdollars and 8 seconds
- **THEN** the control plane appends no `usage.recorded`, and the heartbeat renews the lease

#### Scenario: A changed count
- **WHEN** the next heartbeat carries 1,500 tokens
- **THEN** the log holds a second `usage.recorded` of the invocation, with 1,500 tokens

#### Scenario: Nothing spent yet
- **WHEN** a heartbeat carries 0 tokens and 0 microdollars, or no usage, and the invocation has no `usage.recorded`
- **THEN** the control plane appends no `usage.recorded`

#### Scenario: A lease that is not current
- **WHEN** a heartbeat carries a changed usage under a lease that expired
- **THEN** the call fails with the code aborted and the control plane appends no `usage.recorded`

#### Scenario: The report after records
- **WHEN** an invocation has two `usage.recorded` events and its runner then reports its result
- **THEN** the report is appended with `invocation.result`, `invocation.finished` and `lease.released`

### Requirement: [SPD-003] The result's usage counts for a run that reports
Once an invocation reports, the usage of its `invocation.result` SHALL be the one that counts for it: `pumi report` and the usage fact SHALL take it and leave out the `usage.recorded` events before it. An invocation in doubt, whose last lease ended with no result, SHALL count its whole budget in the usage fact, as decision 0199 sets, and its last recorded usage in the report (change-report RPT-006).

#### Scenario: A result after records
- **WHEN** an invocation of a plan has `usage.recorded` events with 1,000 and then 1,500 tokens, and its `invocation.result` has 1,800 tokens
- **THEN** the report shows 1,800 tokens for the plan, and the usage fact of the invocation has 1,800 tokens

#### Scenario: An invocation in doubt
- **WHEN** an invocation with a budget of 100,000 tokens has a `usage.recorded` with 1,000 tokens and its lease expired with no result
- **THEN** the usage fact of the invocation has 100,000 tokens, and the report counts 1,000 tokens for it
