<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

The tests of #181 and every guard the review found untested, in code no other plan touched, get a test that fails without the guard; tests that wait out real time or copy large files are made fast.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-14.

## ADDED Requirements

### Requirement: [GRD-001] A check runs no model
An invocation that is not an agent run, such as a check, SHALL never start a fallback, and its result SHALL name no maker, no model and no harness adapter, even when the configuration gives the invocation's model role a fallback on another adapter and a maker, and even when its program reports the provider's limit.

#### Scenario: A limited check with a fallback configured
- **WHEN** a check whose model role has a fallback on another adapter runs a real check program that ends with the status limited
- **THEN** the invocation fails, the fallback's adapter does not start and the report carries no switch of the role

#### Scenario: A check with a maker configured
- **WHEN** a check whose model role has a model and the configuration has a maker succeeds
- **THEN** its result names no maker and no model

#### Scenario: A check names no harness
- **WHEN** a check succeeds
- **THEN** its result names no harness adapter, while the result of an agent run that succeeds names its adapter

### Requirement: [GRD-002] The fallback starts only with a fallback and budget left
When the claim says that the model role is on its fallback and the configuration gives it none, the invocation SHALL fail without starting an adapter. When a limit stops the first run, the fallback SHALL start only when the first run left part of every cap that the budget sets; a run that spent exactly a cap SHALL leave none of it.

#### Scenario: A switched claim without a fallback
- **WHEN** the claim says that the role is switched and the configuration gives the role no fallback
- **THEN** the invocation fails with a reason that names the role, and no adapter starts

#### Scenario: No budget left
- **WHEN** the first run reaches the provider's limit having spent all of the budget's tokens
- **THEN** the fallback's adapter does not start and the report carries no switch

#### Scenario: A cap spent exactly
- **WHEN** what is left is computed for a cap of 100 tokens after 100 tokens were spent, and after 99
- **THEN** after 100 it says that none is left, and after 99 it leaves 1 token

### Requirement: [GRD-003] A pin is 64 lowercase hexadecimal digits
The runner SHALL refuse a configuration, when it reads it, in which the SHA-256 of an adapter, a check program or the forge adapter is not 64 lowercase hexadecimal digits, such as one of 64 characters that holds an uppercase digit or a letter after f.

#### Scenario: A pin with an uppercase digit
- **WHEN** an adapter's SHA-256 is 64 characters with one of them `A`
- **THEN** the configuration is refused with an error that names the adapter

#### Scenario: A pin with a letter that is not hexadecimal
- **WHEN** a check program's SHA-256 is 64 characters with one of them `g`
- **THEN** the configuration is refused with an error that names the check program

### Requirement: [GRD-004] The lease follows the heartbeats
A lease timeout that a heartbeat's response gives SHALL replace the claim's for the schedule of the next heartbeats and for when the lease ends. Once the keeper found the lease lost, no keeper SHALL start again for the invocation, and the runner SHALL send no more heartbeats for it.

#### Scenario: A response with a shorter timeout
- **WHEN** the claim gives a long lease timeout and the first heartbeat's response a short one
- **THEN** the next heartbeats are sent on the short timeout's schedule

#### Scenario: The keeper found the lease lost
- **WHEN** the keeper's heartbeat finds the lease lost while no process of the invocation runs
- **THEN** no keeper starts after it and no heartbeat is sent after that one

### Requirement: [GRD-005] The first stop decides, and an unpriced figure fails
When both a cancel and the wall-time limit arrive, the one that stopped the adapter first SHALL decide the outcome, cancelled or cap reached. On the sign-in path a usage figure that cannot be priced SHALL fail the invocation whether or not a cancel or a cap stopped it first, and a cap that the meter counts after a cancel SHALL leave it cancelled.

#### Scenario: The wall-time limit, then a cancel
- **WHEN** the wall-time limit stops the adapter and a heartbeat then carries a cancel
- **THEN** the outcome is cap reached

#### Scenario: A cancel, then the wall-time limit
- **WHEN** a cancel stops the adapter and the wall-time limit passes before it exits
- **THEN** the outcome is cancelled

#### Scenario: An unpriced figure after a cancel
- **WHEN** a cancel stops an adapter on the sign-in path and it then passes a figure whose model the price table does not list
- **THEN** the outcome is failed

#### Scenario: The meter's cap after a cancel
- **WHEN** a cancel stops an adapter on the sign-in path and its figures then reach the token cap
- **THEN** the outcome is cancelled

### Requirement: [GRD-006] A merge status is read only from what it may be read from
MergeStatus SHALL refuse a document that is not an external action with a forge action, and SHALL fail when the forge adapter reaches the wall-time limit or ends with a status other than completed.

#### Scenario: A document that is not an external action
- **WHEN** MergeStatus is given a check's document
- **THEN** it returns an error and starts no adapter

#### Scenario: The forge adapter at its wall-time limit
- **WHEN** the forge adapter does not end before the document's wall-time limit
- **THEN** MergeStatus returns an error that says it reached the wall-time limit

#### Scenario: A result that is not completed
- **WHEN** the forge adapter ends with the status failed
- **THEN** MergeStatus returns an error that names the status

### Requirement: [GRD-007] An update refuses what is not a well-formed merge
The update of the trunk SHALL fail when the update's trunk commit or tree is not an object name, when the head commit has other than one parent, when the trunk's history back to the base is not all there, when the merged tree is not a tree, and when git merge-tree's conflicted file info is malformed. A conflict on a path with a newline, or whose merged file is not a blob, SHALL have no markers.

#### Scenario: Names that are not object names
- **WHEN** the update's output gives a trunk commit, or a trunk tree, that is not an object name
- **THEN** the update fails with an error that names it

#### Scenario: A head commit with two parents
- **WHEN** the head commit is a merge commit
- **THEN** the update fails with an error that says it has no single parent

#### Scenario: Malformed conflicted file info
- **WHEN** an entry of the conflicted file info has no tab or other than three fields before it
- **THEN** the parse fails with an error that holds the entry

#### Scenario: Conflicts that cannot have markers
- **WHEN** a conflict's path holds a newline, or its merged file is a tree
- **THEN** the conflict has no markers and git cat-file is not asked for that path

### Requirement: [GRD-008] Evidence and quotes are checked only where they apply
Only an agent run's output SHALL have its evidence checked, so a check whose output is a judge's message SHALL have no evidence check. Only a side of an arbitration SHALL have its reruns recorded. A run granted pumi-quote SHALL fail when the runner has no pumi-quote program, and a quote of a handoff line labelled `Done when:` SHALL hold the text without the label.

#### Scenario: A check with a judge's output
- **WHEN** a check succeeds with an output whose message is a judge's
- **THEN** its result has no evidence check

#### Scenario: A judge's reruns
- **WHEN** a judge that is not a side of an arbitration cites a command that is run again
- **THEN** the evidence check counts the command and records no rerun

#### Scenario: pumi-quote without its program
- **WHEN** a run is granted pumi-quote and the configuration names no pumi-quote program
- **THEN** the invocation fails with a reason that says so

#### Scenario: A labelled line
- **WHEN** a handoff quote names a unit whose line is `Done when: the tests pass`
- **THEN** the quote's text is `the tests pass`

### Requirement: [GRD-009] Reads and git refuse what they cannot use
A read of the check results with a check interval of zero SHALL not wait. checkTree SHALL refuse a name that is not an object name and an object that is not a tree, and reading a file of a commit SHALL refuse a commit name that is not an object name, each with an error that names it.

#### Scenario: A zero check interval
- **WHEN** a read of the check results runs with a check interval of zero
- **THEN** the forge adapter starts without the wait being noted

#### Scenario: checkTree with what is not a tree
- **WHEN** checkTree is given `HEAD`, which is not an object name, or the object name of a commit
- **THEN** it returns an error that names it

#### Scenario: A file of a name that is not an object name
- **WHEN** the runner reads a file of the commit name `main`
- **THEN** it returns an error that names it

### Requirement: [GRD-010] A failure's log gives its own reason
The log of an invocation that fails because of the adapter's result, or before the adapter starts, SHALL hold the line that gives that failure's own reason, not only a line of the runner.

#### Scenario: An invalid result
- **WHEN** the adapter writes a result that is not valid, such as a line that is not JSON or a second result
- **THEN** the log holds the runner's line that gives that reason

#### Scenario: A failure before the adapter starts
- **WHEN** the input tree is missing from the repository
- **THEN** the stored log holds the runner's line that names the missing tree

### Requirement: [GRD-011] Every listed guard can fail a test
Each guard of the change's list, checked again at the plan's base commit, SHALL have a test of internal/runner that fails when the guard is removed or broken, unless the guard is gone at the base or is removed by the change with a reason why no behavior changes. tasks.md SHALL record each guard's check.

#### Scenario: The mutation run
- **WHEN** each listed guard that the change keeps is removed or broken in turn and the package's tests run
- **THEN** a test fails for each, and the code is put back after

### Requirement: [GRD-012] The package's tests are fast
No test of internal/runner SHALL wait out a grace period, a wall-time limit or a check interval of the product except a test whose subject is that wall time, which says why it is slow. No test SHALL copy the test binary when another test's copy serves it. The package's test time SHALL not grow past the time measured at the plan's base, the same way.

#### Scenario: The test time
- **WHEN** the package's tests are timed at the base and after the change, the same way
- **THEN** the time after is not longer than the time at the base
