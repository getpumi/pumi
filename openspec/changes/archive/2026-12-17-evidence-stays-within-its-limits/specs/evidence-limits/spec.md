<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

Checking a judge's quotes counts toward the judge's time and money and stops at its limit; a cancel during the check leaves no half-checked output.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-14.

## ADDED Requirements

### Requirement: [ELM-001] Quote checking runs under the judge's remaining wall time
After a judge's or a side's run succeeds, the runner SHALL resolve the quotes of its output only within the wall time that the budget's seconds leave after the adapter's run. When that time runs out while the quotes are resolved, the runner SHALL stop the resolution and end the invocation cap reached, with no structured output and no evidence check. The quotes' time SHALL count against the time left for the reruns.

#### Scenario: A parser that does not finish
- **WHEN** a judge's run with a budget of 5 s completes with a quote of a file whose project parser never ends
- **THEN** the runner stops the resolution at the wall-time limit, long before the parser's own time of a minute, the invocation ends cap reached with no structured output and no evidence check, and the log says that it reached its wall-time limit

#### Scenario: The quotes' time counts against the reruns
- **WHEN** a judge's run with a budget of 5 s completes with a quote whose parser takes 3 s and a command `sleep 3`, each of which alone fits in what the adapter's run left
- **THEN** the invocation ends cap reached, because the quote and the rerun together reach the limit

### Requirement: [ELM-002] The usage's seconds count the evidence check
The seconds of the usage of an agent run whose evidence the runner checks SHALL be the wall time from the start of its adapter to the end of the check, the quotes resolved and the commands run again included, rounded up to whole seconds, whether the check ends normally, at the wall-time limit or by a cancel. The usage's tokens and cost SHALL stay those of the adapter's run, because the check calls no model.

#### Scenario: Slow quotes
- **WHEN** a judge's run with no limit on its seconds completes with a quote whose parser takes 3 s
- **THEN** the invocation succeeds, and its usage has at least 3 seconds and the tokens and cost of the adapter's run

#### Scenario: A rerun
- **WHEN** a judge's run with no limit on its seconds completes with the command `sleep 2` as its evidence
- **THEN** the invocation succeeds, and its usage has at least 2 seconds

#### Scenario: The limit during the quotes
- **WHEN** the runner stops the resolution of a judge's quotes at the wall-time limit of 5 s
- **THEN** the invocation's usage has at least 5 seconds

#### Scenario: The limit during the reruns
- **WHEN** two reruns of `sleep 3` reach a judge's wall-time limit of 5 s
- **THEN** the invocation's usage has at least 5 seconds

### Requirement: [ELM-003] A cancel during quote checking keeps no output
When a person cancels a judge's or a side's run while the runner resolves the quotes of its output, the runner SHALL stop the resolution and end the invocation cancelled, with no structured output, half-resolved or otherwise, no output files listed or stored in the blob store, and no evidence check.

#### Scenario: A cancel while a parser runs
- **WHEN** a judge's run completes with an output file and a quote of a file whose project parser never ends, and a person cancels the invocation while the runner resolves the quote
- **THEN** the invocation ends cancelled, its result holds no structured output, no output files and no evidence check, and the blob store gets only the log
