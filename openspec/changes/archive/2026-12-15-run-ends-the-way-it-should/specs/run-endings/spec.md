<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

A run holds a lease while it works. After this plan a run that has lost its lease reports nothing and starts nothing more, and a log that cannot be sent does not throw away a result that is known. Every way a run can end gives the outcome the rules name, keeps the refusals the adapter reported, and clears the output of a run that did not succeed. A switch to a fallback model is reported only when the fallback runs.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-14.

## ADDED Requirements

### Requirement: [END-001] A run that has lost its lease reports nothing and starts nothing more
When the runner has found an invocation's lease lost, because a heartbeat or a log batch said that it is not current or the control plane could not be reached until the lease ended, it SHALL start no further work of the invocation: no evidence checkout, quote resolution or command rerun, no fallback run, and no report. RunOne SHALL return the error of the lost lease, as when the lease is lost while the adapter runs (decision 0666).

#### Scenario: The lease is lost before the report
- **WHEN** an agent run's adapter completes, and while the runner stores the log a heartbeat says that the lease is not current
- **THEN** the runner sends no report, and RunOne returns the heartbeat's error

#### Scenario: The lease ends before the report while the control plane cannot be reached
- **WHEN** an agent run's adapter completes, and every heartbeat after it exits cannot reach the control plane until the lease would end
- **THEN** the runner sends no report, and RunOne returns an error that says the lease ended

#### Scenario: The lease is lost before an evidence command runs again
- **WHEN** a judge's run completes with a command as its evidence, and a heartbeat after the adapter exits says that the lease is not current
- **THEN** the runner does not run the command again and sends no report

#### Scenario: The lease is lost before the quotes are resolved
- **WHEN** a judge's run completes with a quote as its evidence, and a heartbeat after the adapter exits says that the lease is not current
- **THEN** the runner checks no tree out for the evidence, resolves no quote and sends no report

#### Scenario: The lease is lost before the fallback runs
- **WHEN** the provider's limit stops an agent run whose model role has a fallback on another adapter, and a heartbeat after the first adapter exits says that the lease is not current
- **THEN** the runner does not start the fallback's adapter and sends no report

### Requirement: [END-002] A log batch that cannot be sent at the report keeps the result
When the log batch that the runner sends before the report fails because the control plane cannot be reached while the lease holds, the runner SHALL still report the invocation with the result and outcome it knows, with the hash of the full log, which holds the batch's lines, and RunOne SHALL return no error for the batch, so that Run goes on. A batch that says that the lease is not current SHALL end the invocation as END-001 says.

#### Scenario: One unreachable batch at the report
- **WHEN** an agent run's adapter completes, and the log batch before the report cannot reach the control plane while the lease holds
- **THEN** the runner reports the invocation succeeded with the hash of the full log, the blob store's log holds the adapter's last line, and RunOne returns no error

#### Scenario: Run goes on after the batch
- **WHEN** Run runs an invocation whose log batch before the report cannot reach the control plane, and the report succeeds
- **THEN** Run claims again after the report, rather than returning the batch's error

#### Scenario: A batch at the report says that the lease is not current
- **WHEN** an agent run's adapter completes, and the log batch before the report fails because the lease is not current
- **THEN** the runner sends no report, and RunOne returns the batch's error

### Requirement: [END-003] One decision gives the outcome of every ending
The runner SHALL decide each invocation's outcome in one place from what happened, whatever way the adapter exited: usage that cannot be counted, from a usage figure the price table does not list or gateway totals that cannot be read, gives failed; else a cancel that stopped the run gives cancelled; else the wall-time limit or a token or cost cap gives cap reached; else a failed exit, result or later step gives failed; else the result's status decides.

#### Scenario: An unpriced figure and an adapter that exits with an error
- **WHEN** an adapter on the sign-in path passes a usage figure whose model the price table does not list, and exits with status 1 and no result
- **THEN** the invocation ends failed, and the log names the model

#### Scenario: An unpriced figure at the token cap
- **WHEN** an adapter on the sign-in path passes a figure whose model the price table does not list and whose tokens reach the budget's token cap, and exits with status 1
- **THEN** the invocation ends failed, not cap reached

#### Scenario: An unpriced figure and a cancel
- **WHEN** an unpriced figure stops an adapter on the sign-in path, a person cancels the invocation during the grace period, and the runner kills the adapter
- **THEN** the invocation ends failed, not cancelled

#### Scenario: A cancel and an adapter that is killed
- **WHEN** a person cancels an agent run and the runner kills its adapter after the grace period with no result
- **THEN** the invocation ends cancelled

#### Scenario: The wall-time limit and an adapter that exits with an error
- **WHEN** the runner stops an agent run at its wall-time limit and the adapter exits with status 1 and no result
- **THEN** the invocation ends cap reached

#### Scenario: A cancel after the wall-time limit
- **WHEN** the runner stops an agent run at its wall-time limit and a person cancels it during the grace period
- **THEN** the invocation ends cap reached, because the limit stopped it first

#### Scenario: The gateway's cap and a completed result
- **WHEN** the model gateway refused a call of an agent run at its token cap and the adapter exits with status 0 and the status completed
- **THEN** the invocation ends cap reached

#### Scenario: A completed result and an exit with an error
- **WHEN** nothing stopped an agent run and its adapter writes a result with the status completed and exits with status 1
- **THEN** the invocation ends failed, with the exit status in the log

#### Scenario: No result
- **WHEN** nothing stopped an agent run and its adapter exits with status 0 without a result
- **THEN** the invocation ends failed, and the log says that it wrote no result

#### Scenario: A stop that the runner did not ask for
- **WHEN** nothing stopped an agent run and its adapter reports the status stopped
- **THEN** the invocation ends failed

#### Scenario: The provider's limit
- **WHEN** nothing stopped an agent run whose role has no fallback and its adapter reports the status limited
- **THEN** the invocation ends failed, with the limit as its reason in the log

### Requirement: [END-004] The adapter's refusals stay whatever the outcome
When the adapter wrote a result that the runner read, the runner SHALL put the result's refusals, masked, in the invocation's result and name them in the log, whatever the outcome: also when the adapter exited with a non-zero status, a usage figure could not be priced, the run was cancelled or reached a cap, or a later step failed the invocation (decision 0249).

#### Scenario: Refusals and an unpriced figure
- **WHEN** an adapter on the sign-in path passes a figure whose model the price table does not list, and writes a result with a refusal
- **THEN** the invocation ends failed, and its result holds the refusal

#### Scenario: Refusals and an exit with an error
- **WHEN** an adapter writes a result with the status failed and a refusal, and exits with status 1
- **THEN** the invocation ends failed, and its result holds the refusal

#### Scenario: Refusals at the wall-time limit
- **WHEN** the runner stops an agent run at its wall-time limit and the adapter writes a result with the status stopped and a refusal
- **THEN** the invocation ends cap reached, and its result holds the refusal

### Requirement: [END-005] Only an invocation that succeeded keeps its output
An agent run that ends failed, cap reached or cancelled SHALL carry no structured output, and no invocation that does not succeed SHALL list output files or store them in the blob store, whichever step ended it. A check and an external action keep their structured output as before. The tree of a run that did not succeed SHALL be as stopped-run-work SRW-001 says.

#### Scenario: A cancel with a structured output
- **WHEN** a person cancels an agent run and the adapter writes a result with the status stopped and a structured output
- **THEN** the invocation ends cancelled, and its result holds no structured output

#### Scenario: A cancel during an evidence command's rerun
- **WHEN** a person cancels a judge's run while the runner runs one of its evidence commands again
- **THEN** the invocation ends cancelled, and its result holds no structured output and no output files

### Requirement: [END-006] A failed evidence check ends the run as any failed run
When the runner's check of a judge's or a side's evidence fails the invocation, as when a parser module cannot be read from the base commit or the evidence checkout cannot be made, the invocation SHALL end failed as any agent run that failed: with no structured output, no output files listed or stored in the blob store, and the workspace's tree only as stopped-run-work SRW-001 keeps it.

#### Scenario: A judge whose base commit is missing writes an output file
- **WHEN** a judge's run completes with a quote, an output file and a base commit that the repository does not hold
- **THEN** the invocation ends failed, its result holds no structured output and no output files, and the blob store gets only the log

#### Scenario: A failed evidence check after a change within the write paths
- **WHEN** a judge's run changes a file within its write paths and completes, and its evidence check fails because its base commit is missing
- **THEN** the invocation ends failed, and its result carries the tree of the workspace with the changed file

### Requirement: [END-007] The switch to the fallback is reported only when the fallback runs
The runner SHALL report model_role.switched only with an invocation whose run on the fallback's adapter started. When the first run left none of the budget for the fallback, or the fallback's adapter cannot be started, as when its SHA-256 differs from the pinned one, the invocation SHALL end failed with the reason in the log and without the switch, so that the role stays on its own adapter (decision 0246).

#### Scenario: No budget left for the fallback
- **WHEN** the provider's limit stops an agent run whose role has a fallback on another adapter, after the run used all of the budget's tokens
- **THEN** the invocation ends failed, the report carries no model_role.switched, and the log says that the first run left none of the budget

#### Scenario: The fallback's adapter cannot start
- **WHEN** the provider's limit stops an agent run whose role has a fallback on another adapter, and the fallback's adapter has another SHA-256 than the configuration pins
- **THEN** the invocation ends failed, the report carries no model_role.switched, and the log names the SHA-256 that differs

#### Scenario: The fallback runs
- **WHEN** the provider's limit stops an agent run whose role has a fallback on another adapter, and budget is left
- **THEN** the fallback's adapter runs, and the report carries model_role.switched with its result
