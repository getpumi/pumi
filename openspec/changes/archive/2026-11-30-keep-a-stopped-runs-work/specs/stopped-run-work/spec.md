<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

When a run is stopped or fails, the retry continues from what it left.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## ADDED Requirements

### Requirement: [SRW-001] A stopped agent run keeps its tree
When an agent run ends failed or cap reached, the runner SHALL put its workspace's tree in the result when the workspace differs from the input tree and changed only paths the run may write, also when the adapter exited with a non-zero status, wrote no result or was killed. A workspace that changed another path SHALL give no tree and leave the outcome as it is, and the runner's log SHALL name the path. A cancelled run and a check SHALL carry a tree only as before.

#### Scenario: The adapter exits with an error at the cap
- **WHEN** an agent run changes a file, the model gateway refuses its calls at its token cap and the adapter exits with status 1 and no result
- **THEN** the invocation ends cap reached, and its result carries the tree of the workspace with the changed file

#### Scenario: The adapter reports a failure
- **WHEN** an agent run changes a file and the adapter reports the status failed
- **THEN** the invocation ends failed, and its result carries the tree of the workspace with the changed file

#### Scenario: The runner stops the adapter at its wall-time limit
- **WHEN** an agent run changes a file and the runner kills its adapter after the grace period at its wall-time limit
- **THEN** the invocation ends cap reached, and its result carries the tree of the workspace with the changed file

#### Scenario: A result that fails the invocation
- **WHEN** an agent run changes a file and completes with an output file that cannot be stored
- **THEN** the invocation ends failed, and its result carries the tree of the workspace with no structured output and no output files

#### Scenario: The gateway's totals cannot be read
- **WHEN** an agent run changes a file and the runner cannot read the model gateway's totals after the adapter exits
- **THEN** the invocation ends failed, and its result carries the tree of the workspace with the changed file

#### Scenario: A stopped run that wrote outside its paths
- **WHEN** an agent run that ends failed changed a file outside its write paths
- **THEN** its result carries no tree, and the runner's log names the path

#### Scenario: A run at the cap that wrote outside its paths
- **WHEN** an agent run changed a file outside its write paths and the model gateway refused its calls at its token cap
- **THEN** the invocation still ends cap reached, its result carries no tree, and the runner's log names the path

#### Scenario: A completed run that wrote outside its paths
- **WHEN** an agent run that changed a file outside its write paths completes
- **THEN** the invocation ends failed, as before, and its result carries no tree

#### Scenario: A cancelled run that is killed
- **WHEN** a person cancels an agent run that changed a file, and the runner kills its adapter after the grace period with no result
- **THEN** the invocation ends cancelled, and its result carries no tree

#### Scenario: The fallback after a limit
- **WHEN** the provider's limit stops the first adapter of an agent run after it changed a file, and the model role's fallback on another adapter changes another file and reports the status failed
- **THEN** the invocation ends failed, and its result carries the tree of the fallback's workspace, with the fallback's file and without the first adapter's file

#### Scenario: A failed check
- **WHEN** a check that does not return a tree fails after it changed a file
- **THEN** its result carries no tree

### Requirement: [SRW-002] The retry starts from the stopped invocation's tree
When an agent run ends failed or cap reached with a tree in its result, each later invocation of the same state of the plan SHALL start from that tree, also after a resolved escalation or a restart, until an invocation of the plan succeeds or another agent run stops with a tree of its own. An invocation of another state SHALL start from the plan's tree. The base tree and base commit SHALL stay the plan's.

#### Scenario: A retry after a failure
- **WHEN** a1/1 ends failed with the tree tree-failed, and its state's failed transition runs it again
- **THEN** a1/2 starts from tree-failed, with the trunk's tree as its base tree

#### Scenario: A resume after the budget stop
- **WHEN** a1/1 ends cap reached with the tree tree-capped, the plan escalates, and a person resolves the escalation so that the state runs again
- **THEN** a1/2 starts from tree-capped

#### Scenario: The retry is in doubt
- **WHEN** a1/2, which started from a1/1's stopped tree, is in doubt and runs again as a1/3
- **THEN** a1/3 also starts from a1/1's stopped tree

#### Scenario: A stopped run with no tree
- **WHEN** an invocation ends failed and its result carries no tree
- **THEN** the retry starts from the tree that the stopped invocation started from

#### Scenario: Another state runs next
- **WHEN** an invocation of the state implementing ends failed with a tree, and the next invocation of the plan is of another state
- **THEN** that invocation starts from the plan's tree, not from the stopped invocation's tree

#### Scenario: A stop with no tree in between
- **WHEN** implementing's invocation ends failed with the tree tree-stopped, an invocation of another state then ends failed with no tree, and implementing runs again
- **THEN** implementing's invocation starts from tree-stopped

#### Scenario: A restart between the stop and the retry
- **WHEN** pumi stops after a1/1 ends cap reached with a tree and before the escalation is resolved, and starts again
- **THEN** the retry after the resolution starts from a1/1's tree

#### Scenario: A failed check with a tree
- **WHEN** implementing's invocation succeeds with the tree tree-implemented, and the archive step, a check that returns a tree, then ends failed with a tree
- **THEN** the archive step's retry starts from tree-implemented, because only an agent run is a stopped invocation

### Requirement: [SRW-003] A stopped invocation's tree becomes the plan's tree only through a success
A stopped invocation's tree SHALL NOT by itself be the plan's tree, which other states start from and `pumi branch` writes. When a later invocation succeeds, the plan's tree SHALL be its result's tree, or, when its result has none and its input tree was a stopped invocation's tree, that input tree; `pumi branch` SHALL then name the stopped invocation.

#### Scenario: The retry adds to the stopped work
- **WHEN** a1/2 starts from a1/1's stopped tree and succeeds with a tree of its own
- **THEN** the plan's tree is a1/2's tree

#### Scenario: The retry changes nothing more
- **WHEN** a1/2 starts from a1/1's stopped tree tree-capped and succeeds with no tree in its result
- **THEN** the plan's tree is tree-capped, the next state starts from it, and `pumi branch` writes it and names a1/1 in the commit message

#### Scenario: No success after the stop
- **WHEN** the only invocation of a plan that changed the tree ended cap reached
- **THEN** `pumi branch` refuses the plan, because it has no result tree of an invocation that succeeded

### Requirement: [SRW-004] The agent is told that it continues earlier work
The task of an agent run that starts from a stopped invocation's tree SHALL end with a section `## Earlier work` that names that invocation, says whether it failed or reached a cap of its budget, and tells the agent that its workspace holds the work it left, to continue rather than start over. Any other task SHALL have no such section.

#### Scenario: The retry's task
- **WHEN** a1/2 is an agent run that starts from the tree of a1/1, which ended cap reached
- **THEN** its task ends with `## Earlier work`, names a1/1, says that it reached a cap of its budget, and says to continue the work in the workspace

#### Scenario: A first run
- **WHEN** a plan's first invocation is requested
- **THEN** its task has no section `## Earlier work`

#### Scenario: Another state after a stop
- **WHEN** an invocation of implementing ends failed with a tree, and the next invocation of the plan is an agent run of another state
- **THEN** its task has no section `## Earlier work`

### Requirement: [SRW-005] Only an invocation that succeeds stores output files
The runner SHALL upload the output files that the adapter reports to the blob store, and list them in the result, only when the invocation succeeds. When the invocation ends failed, cap reached or cancelled, its result SHALL list no output files and the runner SHALL store none of them; it SHALL still store the log.

#### Scenario: An invocation that succeeds
- **WHEN** an agent run completes with two output files
- **THEN** the invocation ends succeeded, its result lists both files with their hashes, and the blob store holds them

#### Scenario: The adapter reports a failure with output files
- **WHEN** an agent run writes an output file and the adapter reports the status failed with that file in its result
- **THEN** the invocation ends failed, its result lists no output files, and the blob store gets only the log

#### Scenario: The wall-time limit with output files
- **WHEN** the runner stops an agent run at its wall-time limit and the adapter reports the status stopped with an output file
- **THEN** the invocation ends cap reached, its result lists no output files, and the blob store gets only the log

#### Scenario: A cancel with output files
- **WHEN** a person cancels an agent run and the adapter reports the status stopped with an output file
- **THEN** the invocation ends cancelled, its result lists no output files, and the blob store gets only the log
