<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

A plan whose work needs a change that no agent may make waits for a person to make it after implementing, and its checks run on the tree that the person gives back.

## ADDED Requirements

### Requirement: [PRS-001] The planning output lists the tasks for a person
The planning output SHALL list the tasks for a person: each task of the change's `tasks.md` that no agent may do, because it changes a protected path or a path outside the implementer's paths, with its number and text. A workflow's wait SHALL say whether it is the wait for the tasks for a person, and the first workflow SHALL have such a wait, `tasks-for-a-person`, after implementing.

#### Scenario: The tasks in the output
- **WHEN** the planner lists the tasks 5.1 and 5.2 as tasks for a person
- **THEN** the planning output holds both, each with its number and text

### Requirement: [PRS-002] The plan waits once for its tasks for a person
After implementing, the kernel SHALL move a plan into the wait for its tasks for a person when its last planning output lists any and the plan has not waited there before, and SHALL raise an escalation whose question lists each task and says how to answer with a tree. Otherwise the kernel SHALL skip that transition, so the plan goes on as before. A plan that is in the wait SHALL be kept there when the answer's resume is denied. The kernel SHALL decide this from the log alone.

#### Scenario: A plan with tasks for a person
- **WHEN** a plan whose last planning output lists two tasks for a person finishes implementing
- **THEN** it enters the wait, and the question lists both tasks and the command `pumi answer --tree <commit> <plan> <answer>`

#### Scenario: A plan with none
- **WHEN** a plan whose last planning output lists no task for a person finishes implementing
- **THEN** it goes on to the next state after implementing, as before

#### Scenario: A denied resume
- **WHEN** the plan waits for its tasks for a person and the resume of the answer is denied
- **THEN** the plan stays in the wait

### Requirement: [PRS-003] The person's answer brings the tree
`pumi answer --tree <commit>` SHALL be refused unless the plan waits for its tasks for a person. Otherwise the answer SHALL carry the commit's tree and each path whose object differs from the plan's last tree, with its object there, all zeros for a deleted path. The kernel SHALL take that tree as the plan's tree, also after a restart, and SHALL take no tree from an answer to another escalation.

#### Scenario: An answer with a tree
- **WHEN** a person answers the wait with `--tree` and a commit that changes `.pumi/pumi.txtpb`
- **THEN** the answer carries the commit's tree and the path with its object, and the checks start from that tree

#### Scenario: A tree where the plan does not wait for it
- **WHEN** a person answers another escalation with `--tree`
- **THEN** pumi answer refuses it and appends nothing

### Requirement: [PRS-004] The checks are given the person's changes
The kernel SHALL give the check program the paths and objects of the person's answer with the plan's checks.

#### Scenario: The checks after the answer
- **WHEN** the plan's checks run after an answer with a tree
- **THEN** the checks' input holds the person's changes

### Requirement: [PRS-005] A person's change is not an agent's
The check program SHALL leave out of the protected paths and out of the paths outside the declared paths each changed path whose object in the plan's tree is the object that the person's answer gave it, a deletion included. A path whose object differs from the person's SHALL be checked as before.

#### Scenario: A person's change to a protected path
- **WHEN** the plan's tree changes `.pumi/pumi.txtpb` with the object of the person's answer
- **THEN** the check program reports neither a protected path nor a path outside the declared paths for it

#### Scenario: A later change by an agent
- **WHEN** the plan's tree holds another object at a path that the person changed
- **THEN** the check program reports the path as before
