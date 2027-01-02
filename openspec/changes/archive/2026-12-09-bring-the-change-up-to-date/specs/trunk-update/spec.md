<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

When the main branch moves on before a change is merged, Pumi brings the change up to date, runs every check and judge on the new result, and asks the person to approve it again. When the two cannot be combined without a conflict, the change goes back to the agent.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## ADDED Requirements

### Requirement: [UPD-001] A head behind the trunk goes to the update
When the merge is denied, the first workflow's `ready-to-merge` state SHALL go on advance to a new state `updating`, on a transition marked `behind` that comes before its retry. The kernel SHALL skip that transition unless the output of the head state read whose result fired it reports the plan's head commit not up to date with the trunk, also when it reads the log again on start.

#### Scenario: The head is behind
- **WHEN** a plan in `ready-to-merge` gets a head state read that reports its head commit `h1` at its tree `t1` and not up to date
- **THEN** the merge is denied by `invariant.approved-head`, and the plan enters `updating` by advance

#### Scenario: Up to date at another tree
- **WHEN** the read reports `h1` up to date with a tree other than the plan's
- **THEN** the kernel skips the transition to `updating`, and the plan goes back to implementing on retry, as before

#### Scenario: Up to date
- **WHEN** the read reports `h1` up to date at `t1`, and VERIFY passed with no protected path changed
- **THEN** the plan enters `merging`, and not `updating`

### Requirement: [UPD-002] The update fetches the trunk
The `api` module SHALL define the forge action update, whose output `pumi.forge.v1alpha1.Update` holds the trunk's head commit and its tree: the forge adapter fetches it into the workspace's repository with its history back to the head commit's parent and their objects, and changes nothing on the forge. `updating` SHALL start it with the task `update`; one that fails or is in doubt SHALL run again, then escalate, and the kernel SHALL NOT ask whether it happened.

#### Scenario: The document of the update
- **WHEN** the plan `a1`, whose trunk is `main`, enters `updating` with the tree `t1`
- **THEN** the kernel requests an external action with the task `update`, the output `pumi.forge.v1alpha1.Update` and a document whose forge action is the update, with the plan's head commit of `t1` and the trunk `main`

#### Scenario: An update in doubt
- **WHEN** pumi run starts again while the update of a plan was requested and never finished
- **THEN** the kernel does not ask whether it happened, and `updating` runs the update again as a new invocation

#### Scenario: An update that fails
- **WHEN** the update fails and its retry is denied
- **THEN** the plan waits in `updating-escalated`, and a person's answer sends it back to `updating` by resume

### Requirement: [UPD-003] Pumi merges the trunk into the plan
For an update that succeeds, the runner SHALL copy the trunk commit, with its history back to the head commit's parent and their objects, from the workspace's repository into the project's, and three-way merge it into the head commit. The result's tree SHALL be the merged tree; its output SHALL list each conflicting path, whether its file holds conflict markers and which sides hold it. The runner SHALL fail an update whose commit, history or tree is missing or wrong.

#### Scenario: No conflict
- **WHEN** the plan's head commit changed `a.txt` since the plan's base commit, the trunk commit `c2` that the forge adapter reports changed `b.txt`, and the update succeeds
- **THEN** the project's repository holds `c2`, the result's tree holds both changes, and its output names `c2` and its tree and lists no conflicting path

#### Scenario: A trunk several commits ahead
- **WHEN** the plan's base commit is `c1`, the trunk moved on by `c2` and then `c3`, `c2` changed the first line of `a.txt`, the plan changed its last line, and the forge adapter fetched `c3` with its history
- **THEN** the project's repository holds `c2` and `c3` and their trees, the merge's base is `c1`, and the result's tree holds `a.txt` with both changes and no conflict

#### Scenario: A conflict
- **WHEN** the plan's head commit and the trunk commit each changed the same lines of `a.txt`
- **THEN** the result's tree holds `a.txt` with conflict markers, and its output lists `a.txt` as conflicting, with markers, held by the base, the plan and the trunk

#### Scenario: A conflict with no markers
- **WHEN** the plan's head commit changed `a.txt` and the trunk commit deleted it
- **THEN** the result's tree holds the plan's `a.txt`, and its output lists `a.txt` as conflicting, with no markers, held by the base and the plan and not by the trunk

#### Scenario: A trunk the workspace does not hold
- **WHEN** the forge adapter reports a trunk commit that the workspace's repository does not hold, or a tree that is not that commit's, or fetched the trunk commit without its parent
- **THEN** the update fails, its result has no tree and no output, and the log says why

### Requirement: [UPD-004] The plan's base moves to the trunk
After an update that succeeds, the kernel SHALL take its trunk commit as the plan's base commit, and its trunk tree, with the plan's change folder added when the plan was added with a change tree, as the plan's base tree, also when it reads the log again on start. Every head commit of the plan written after it SHALL have the trunk commit as its parent, so that it is up to date with the trunk.

#### Scenario: The new head commit
- **WHEN** the update of the plan `a1`, whose base commit was `c1`, succeeds with the trunk commit `c2` and the merged tree `t2`
- **THEN** the plan's tree is `t2`, its base commit is `c2`, and its next head commit is the commit of `t2` whose parent is `c2`

#### Scenario: After a restart
- **WHEN** pumi run starts again after that update
- **THEN** the plan's base commit is `c2` and its base tree is the tree of `c2`, not the base of its first invocation

#### Scenario: A plan with a change tree
- **WHEN** the plan was added with a change tree and its update succeeds with the trunk commit `c2`
- **THEN** its base tree is the tree of `c2` with the plan's change folder added

### Requirement: [UPD-005] Without a conflict every check and judge runs again
After an update with no conflict, the plan SHALL go on advance to `archiving` under the archive steps after implementing and after the conformance audit, and to `checking` under the archive step off. It SHALL then pass the checks, the push of its new head commit and the outside checks again, and the conformance audit unless the change was archived after it, before it waits in `awaiting-approval`.

#### Scenario: Archived after implementing
- **WHEN** a plan of a project that archives after implementing is updated with no conflict and every gate passes
- **THEN** it visits `archiving`, `checking`, `scope`, `budgets`, `dco`, `pushing`, `outside-checks`, `report-coverage` and `conformance-audit`, in that order, and waits in `awaiting-approval`

#### Scenario: Archived after the conformance audit
- **WHEN** a plan of a project that archives after the conformance audit is updated with no conflict and every gate passes
- **THEN** it visits `archiving`, `archived-checking`, `archived-scope`, `archived-budgets`, `archived-dco`, `archived-pushing` and `archived-outside-checks`, in that order, and waits in `awaiting-approval`

#### Scenario: The push of the new head
- **WHEN** the updated plan enters `pushing`
- **THEN** the push names the plan's head commit of the merged tree, whose parent is the trunk commit

### Requirement: [UPD-006] A conflict goes back to the agent
After an update with conflicts, the plan SHALL go on advance to `implementing`, or to `archived-implementing` under the archive step after the conformance audit, on a transition marked `conflict`. The kernel SHALL skip a transition marked `conflict` after an update with none, and every other result transition of the state but escalate after one with conflicts. The next implementing task SHALL name each conflicting path and say what the merge left in its file.

#### Scenario: A conflict
- **WHEN** the update of a plan whose project archives after implementing lists `a.txt` as conflicting, with markers
- **THEN** the plan enters `implementing` with the merged tree, and the task of its next run has a section that names `a.txt` and says that its conflict markers are to be resolved

#### Scenario: A conflict with no markers
- **WHEN** the update lists `b.txt` as conflicting, with no markers, held by the base and the plan and not by the trunk
- **THEN** the section names `b.txt` and says that the plan changed it, the trunk deleted it, and the file holds the plan's side, to be resolved with both sides' changes

#### Scenario: No conflict
- **WHEN** the update lists no conflicting path
- **THEN** the kernel skips the transition to `implementing` and the plan enters `archiving`

### Requirement: [UPD-007] Nothing lands that a person did not approve
An updated plan SHALL reach `merging` only through `awaiting-approval` and a person's approval of its new tree; an approval of an earlier tree of the plan SHALL NOT pass the mergeApproval gate for it. The merge SHALL be decided on a head state read of the new head commit.

#### Scenario: The earlier approval
- **WHEN** a person approved the tree `t1`, the plan was updated to the tree `t2`, and the mergeApproval gate is decided for `t2` with no approval of `t2`
- **THEN** the gate is denied, and the plan does not enter `ready-to-merge`

#### Scenario: The new approval
- **WHEN** a person approves `t2` in `awaiting-approval`, and the head state read reports the head commit of `t2` up to date at `t2`
- **THEN** the plan enters `merging`, and the merge names the head commit of `t2`

### Requirement: [UPD-008] The loader's rules for behind and conflict
The workflow loader SHALL refuse `behind` on a transition that is not on `result` of a state whose external action reads the head state, and `conflict` on one that is not on `result` of a state whose external action is the update, naming the state.

#### Scenario: Behind elsewhere
- **WHEN** a workflow sets `behind` on a transition of a state that starts a harness, on a transition on `failed`, or on a state whose external action is the merge
- **THEN** the loader refuses it, naming the state and `behind`

#### Scenario: Conflict elsewhere
- **WHEN** a workflow sets `conflict` on a transition of a state whose external action reads the head state, or on a transition on `in_doubt` of `updating`
- **THEN** the loader refuses it, naming the state and `conflict`

#### Scenario: The first workflow
- **WHEN** the loader reads the first workflow, which sets `behind` on `ready-to-merge` and `conflict` on `updating`
- **THEN** it loads it

### Requirement: [UPD-009] The suite checks the update
`RunForge` SHALL have a scenario of the update: after the fake forge's trunk moved, the adapter SHALL report the trunk's head commit and its tree, leave that commit, its history back to the head commit's parent and their objects in the workspace's repository, and change no branch or pull request on the forge. Its scenarios of the token and of no head commit SHALL include the update.

#### Scenario: An adapter that updates
- **WHEN** `RunForge` runs a fake forge adapter that fetches the trunk into the workspace's repository and reports its commit and tree
- **THEN** the update scenario passes

#### Scenario: Another commit or no objects
- **WHEN** a fake adapter reports the trunk commit from before the trunk moved, reports the new one without fetching it into the workspace's repository, or fetches it without its history
- **THEN** the update scenario fails, and only it

### Requirement: [UPD-010] pumi run brings an approved plan up to date
pumi run with the first workflow SHALL take a plan whose head fell behind the trunk after `pumi approve` through `updating`, the checks and `awaiting-approval` again, and to `merged` after a second `pumi approve`, merging its new head commit; a plan whose update conflicts SHALL go back to `implementing`. No `pumi` command other than `add` and `approve` SHALL be needed.

#### Scenario: A run that updates and merges
- **WHEN** pumi run takes a plan of the first workflow with the test adapter as its forge adapter, whose first head state read reports the head behind and whose update reports a trunk commit that changed another file, and a person runs `pumi add` and `pumi approve` twice
- **THEN** the plan reaches `merged`, the log holds two pushes and a merge.performed of the head commit whose parent is that trunk commit, and the merged tree holds the trunk's change

#### Scenario: A run whose update conflicts
- **WHEN** the update's trunk commit changed the same lines as the plan
- **THEN** the plan goes back to `implementing`, and the task of that run names the conflicting path
