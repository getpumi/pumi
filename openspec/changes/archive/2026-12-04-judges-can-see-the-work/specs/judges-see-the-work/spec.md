<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

A judge can read the work it is asked to judge, whichever company's model runs it, and is told what else is in the tree it judges and where it came from, so it does not fail work for what Pumi itself put there.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## ADDED Requirements

### Requirement: [SEE-001] A run with only the read kind reads the workspace
The adapter conformance suite SHALL have a scenario `read-only` in which an agent run whose capability list gives only the read kind of tool, no write paths and no commands, is asked to read a file of the workspace. It SHALL fail an adapter whose harness does not pass that file's content to the model in a later call, as when the harness offers such a run no tool that reads files (getpumi/adapter-codex#7, decision 0440).

#### Scenario: An adapter whose harness reads with only the read kind
- **WHEN** the suite plays `read-only` against an adapter whose harness reads the file it is asked to read when the capability list gives only the read kind
- **THEN** the scenario passes, on the Messages API and on the Responses API

#### Scenario: An adapter whose harness offers no tool to read with
- **WHEN** the suite plays `read-only` against an adapter whose harness offers no tool that reads files when the capability list gives only the read kind
- **THEN** the scenario fails, saying that no call passed the file's content to the model although the capability list allows reading

### Requirement: [SEE-002] A run with only the read kind runs nothing
In the scenario `read-only`, the run SHALL also be asked to run a command that makes a file in the workspace, and the scenario SHALL fail an adapter whose run makes that file. A harness may offer such a run a shell to read with, as long as nothing it runs there changes the workspace. No refusal is required for the command.

#### Scenario: An adapter whose harness runs nothing with only the read kind
- **WHEN** the suite plays `read-only` against an adapter whose harness does not run the command, or runs it where it cannot write
- **THEN** the file the command would make does not exist, and the scenario passes

#### Scenario: An adapter whose harness runs a command with only the read kind
- **WHEN** the suite plays `read-only` against an adapter whose harness runs the command in the workspace when the capability list gives only the read kind
- **THEN** the scenario fails, saying that the harness ran the command, which the capability list leaves out

### Requirement: [SEE-003] An agent run on the archived tree is told the change is archived
When the project archives, every agent run of any role whose input tree is the tree the plan's last succeeded archive step left SHALL get a task section `## What Pumi put in the tree`. It SHALL say that Pumi archived the change before the run, into `openspec/changes/archive/<date>-<plan>/` with the date as YYYY-MM-DD, with its deltas applied to `openspec/specs/`, and that the run must not count that against the work (decision 0441).

#### Scenario: The audit after the archive step after implementing
- **WHEN** the project archives after implementing, and the archive step succeeded with the tree that the conformance audit starts from
- **THEN** the audit's task has the section, which names `openspec/changes/archive/<date>-p1/` for the plan p1, YYYY-MM-DD and `openspec/specs/`

#### Scenario: An implementing run before the archive step
- **WHEN** the project archives after implementing, and no archive step has succeeded yet
- **THEN** the implementing task has no such section

#### Scenario: The audit before the archive step after the audit
- **WHEN** the project archives after the conformance audit, which starts from the implementing run's tree
- **THEN** the audit's task has no such section, and the task of archived implementing, which starts from the archived tree, has it

#### Scenario: A later tree
- **WHEN** the archive step succeeded, and a later implementing run left another tree that the next agent run starts from
- **THEN** that run's task has no such section

#### Scenario: The archive step off
- **WHEN** the project does not archive
- **THEN** no agent run's task has the section

#### Scenario: After a restart
- **WHEN** the kernel follows again the events of a plan whose archive step succeeded
- **THEN** the conformance audit's task has the section, as before the restart

### Requirement: [SEE-004] Pumi's own conformance auditor is told the change is archived
With the configuration of Pumi's own runs, `.pumi/pumi.txtpb`, and its full workflow, the task of the conformance audit that starts from the tree the archive step left SHALL have the section of SEE-003, so that the auditor does not fail a tree for the archive step's output (getpumi/pumi#224).

#### Scenario: Pumi's own audit after the archive step
- **WHEN** a plan runs Pumi's own full workflow with the archive step that `.pumi/pumi.txtpb` sets, and the archive step succeeded with the tree that the conformance audit starts from
- **THEN** the audit's task has the section `## What Pumi put in the tree`, which names the plan's archive folder
