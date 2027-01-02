<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [RPT-001] pumi report prints the run metrics per plan and per track
`pumi report` SHALL print, for each plan of the log under its track and for each track, the run metrics of decision 0061: tokens and cost as RPT-006 sums them, wall time from its `plan.added` to its last `transition.fired`, attempts per gate counted as the attempts fact counts them, enforced gate outcomes per gate, one per attempt (RPT-007), and the counts of its warnings, overrides and ruling reversals. `--plan` and `--track` SHALL limit it to the plans named.

#### Scenario: One plan
- **WHEN** a plan of the track `t` has two invocation results with 1,000 and 500 tokens and 0.10 and 0.05 dollars, was added at 10:00 and had its last transition at 12:30, entered the state of the gate `checks` twice, and has one `warning.raised` and one `override.recorded`
- **THEN** its line of the report shows 1,500 tokens, 0.15 dollars, a wall time of 2h30m, 2 attempts of `checks`, 1 warning, 1 override and 0 reversals

#### Scenario: A track
- **WHEN** the track `t` holds two plans with 1,500 and 2,500 tokens
- **THEN** the report's total of the track `t` shows 4,000 tokens

#### Scenario: Gate outcomes
- **WHEN** the enforced decision of the scope gate of a plan is a deny in one attempt and an allow in the next
- **THEN** the report shows for that plan 1 allow and 1 deny of `scope`

#### Scenario: Only the named plan
- **WHEN** the log holds the plans `a` and `b` and the person runs `pumi report --plan a`
- **THEN** the report shows the plan `a` and its track, and not the plan `b`

#### Scenario: A log with no times
- **WHEN** the events of a plan have no `time` attribute
- **THEN** the report shows its wall time as not known, and its other metrics

### Requirement: [RPT-006] The totals match the recorded usage
The tokens and cost of each plan, track and the whole report SHALL sum, for each invocation of the plans they cover, the usage of its `invocation.result`, or with none the last `usage.recorded` of it. An invocation that started and has no result SHALL be listed with its plan as running while its last lease holds, else as cut off, with that spend so far or as having no reported spend; a total that covers one with no reported spend SHALL say that it leaves it out.

#### Scenario: The sums
- **WHEN** a log holds invocation results of a plan whose usage sums to 12,345 tokens and 678,900 microdollars
- **THEN** the report shows for that plan, its track and the whole report 12,345 tokens and 0.68 dollars, and the JSON 678900 microdollars

#### Scenario: A running invocation
- **WHEN** an invocation of a plan has an `invocation.started`, a `usage.recorded` with 1,000 tokens and 3,000 microdollars, no `invocation.result`, and a lease that has not ended
- **THEN** the report lists it as running with a spend so far of 1,000 tokens, and 3000 microdollars in the JSON, and the totals of the plan and its track include them

#### Scenario: A run cut off with a recorded spend
- **WHEN** an invocation of a plan has an `invocation.started`, `usage.recorded` events with 1,000 and then 1,500 tokens, no `invocation.result`, and a lease that expired
- **THEN** the report lists it as cut off with a last recorded spend of 1,500 tokens, the totals of the plan and its track include those 1,500 tokens, and they leave out no spend

#### Scenario: A run cut off before its result
- **WHEN** an invocation of a plan has an `invocation.started`, no `usage.recorded`, no `invocation.result`, and a lease that expired
- **THEN** the report lists it as cut off with no reported spend, and the totals of the plan and its track say that they leave out the spend of 1 run with no reported spend

#### Scenario: Text and JSON
- **WHEN** a person runs `pumi report` and `pumi report --json` on a log with a running invocation and a run cut off
- **THEN** both show the same totals, the same runs running and cut off, and the same spend of each
