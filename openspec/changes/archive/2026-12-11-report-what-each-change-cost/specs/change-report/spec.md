<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

A person can ask Pumi for a report of one change or of a group of changes: tokens, money, time, attempts, every stop with its cause and length, warnings, overrides and reversals, and where the comparison rules agreed or disagreed with the real ones. The report can be read as text or as data, and it can be made from a log that was copied away from the machine where the work ran.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-11.

## ADDED Requirements

### Requirement: [RPT-001] pumi report prints the run metrics per plan and per track
`pumi report` SHALL print, for each plan of the log under its track and for each track, the run metrics of decision 0061: tokens and cost from the usage of its invocations' results, wall time from its `plan.added` to its last `transition.fired`, attempts per gate counted as the attempts fact counts them, enforced gate outcomes per gate, and the counts of its warnings, overrides and ruling reversals. `--plan` and `--track` SHALL limit it to the plans named.

#### Scenario: One plan
- **WHEN** a plan of the track `t` has two invocation results with 1,000 and 500 tokens and 0.10 and 0.05 dollars, was added at 10:00 and had its last transition at 12:30, entered the state of the gate `checks` twice, and has one `warning.raised` and one `override.recorded`
- **THEN** its line of the report shows 1,500 tokens, 0.15 dollars, a wall time of 2h30m, 2 attempts of `checks`, 1 warning, 1 override and 0 reversals

#### Scenario: A track
- **WHEN** the track `t` holds two plans with 1,500 and 2,500 tokens
- **THEN** the report's total of the track `t` shows 4,000 tokens

#### Scenario: Gate outcomes
- **WHEN** the enforced decisions of the scope gate of a plan are a deny and then an allow
- **THEN** the report shows for that plan 1 allow and 1 deny of `scope`

#### Scenario: Only the named plan
- **WHEN** the log holds the plans `a` and `b` and the person runs `pumi report --plan a`
- **THEN** the report shows the plan `a` and its track, and not the plan `b`

#### Scenario: A log with no times
- **WHEN** the events of a plan have no `time` attribute
- **THEN** the report shows its wall time as not known, and its other metrics

### Requirement: [RPT-002] The report lists the stops by cause
The report SHALL list each wait of a plan for a person, as person-waits WAI-004 bounds it, with its cause, its start, its end and its length, and SHALL give per plan and per track the number and the total length of the waits of each cause. A wait with no later `transition.fired` SHALL be shown as open, with no end, and its length up to the time of the last event of the log.

#### Scenario: A wait that ended
- **WHEN** a plan enters `implementing-escalated` with the wait cause attempts used up at 10:00 and its next `transition.fired` is at 10:30
- **THEN** the report lists a stop of the cause attempts used up from 10:00 to 10:30, 30m long, and the plan's total for that cause is 1 stop of 30m

#### Scenario: An open wait
- **WHEN** a plan entered `awaiting-approval` with the cause approval at 11:00 and the last event of the log is at 11:20
- **THEN** the report lists an open stop of the cause approval from 11:00, 20m long so far

#### Scenario: Two causes
- **WHEN** a plan stopped once for approval and twice for a cap
- **THEN** its totals show 1 stop of the cause approval and 2 of the cause cap reached

### Requirement: [RPT-003] The report compares the enforced and the shadow decisions
For each gate, per plan and per track, the report SHALL count the enforced decisions whose shadow decision, the `decision.made` with `MODE_SHADOW` caused by it, has the same outcome, a different outcome, or the outcome not evaluated, and SHALL list each one of a different outcome or not evaluated with its plan, gate, both outcomes and the missing facts. A log with no shadow decision SHALL say that it has no shadow profile.

#### Scenario: The two profiles disagree
- **WHEN** a plan's enforced scope decision allows and its shadow decision denies
- **THEN** the report counts 1 disagreement for `scope` and lists it with the plan, allow under the profile in use and deny under the shadow profile

#### Scenario: Not evaluated
- **WHEN** a shadow decision of the budgets gate has the outcome not evaluated with the missing fact `budgets.breached`
- **THEN** the report counts it as not evaluated, not as an agreement or a disagreement, and lists it with `budgets.breached`

#### Scenario: Agreement
- **WHEN** the enforced and the shadow decision of the spec gate both allow
- **THEN** the report counts 1 agreement for `spec` and lists nothing for it

#### Scenario: No shadow profile
- **WHEN** the log holds no decision with `MODE_SHADOW`
- **THEN** the report says that the log has no shadow decisions, and shows no comparison

### Requirement: [RPT-004] The report as JSON
`pumi report --json` SHALL print the same report as one JSON object: the tracks, each with its plans and totals, each plan with its metrics, its stops and its comparison, the cost in microdollars and the lengths in seconds, with the same numbers as the text.

#### Scenario: The same numbers
- **WHEN** a person runs `pumi report` and `pumi report --json` on the same log
- **THEN** the JSON parses, and its tokens, cost, attempts, stops and comparison counts of each plan and track are those of the text

### Requirement: [RPT-005] The report reads a log copied out of its clone
`pumi report --log <file>` SHALL read the copy of a clone's `log.jsonl` at that path, with no clone, no configuration and no running pumi, and SHALL leave out the lines after the head when a `head` file is beside it. It SHALL refuse a copy whose line does not parse as a Pumi event or does not chain to the line before it, naming the line, and SHALL change no file.

#### Scenario: A copied log
- **WHEN** a plan's run ends, its `log.jsonl` and `head` are copied to a directory outside any git clone, and the clone is removed
- **THEN** `pumi report --log` on the copy, run outside any clone, prints the report of that plan

#### Scenario: A damaged copy
- **WHEN** a line of the copy was changed, so that the next line's prevhash does not match it
- **THEN** `pumi report --log` fails and names the line

#### Scenario: Lines after the head
- **WHEN** the copy holds a line after the position its `head` names
- **THEN** the report leaves that line out

### Requirement: [RPT-006] The totals match the recorded usage
The tokens and cost of each plan, each track and the whole report SHALL be the sums of the usage of the log's `invocation.result` events of the plans they cover. An invocation that started and has no result SHALL be listed as cut off, with its plan, and its spend as not known, and a total that covers one SHALL say that it leaves their spend out.

#### Scenario: The sums
- **WHEN** a log holds invocation results of a plan whose usage sums to 12,345 tokens and 678,900 microdollars
- **THEN** the report shows for that plan, its track and the whole report 12,345 tokens and 0.68 dollars, and the JSON 678900 microdollars

#### Scenario: A run cut off before its result
- **WHEN** an invocation of a plan has an `invocation.started` and no `invocation.result`
- **THEN** the report lists it as cut off with its spend not known, and the totals of the plan and its track say that they leave out the spend of 1 run cut off
