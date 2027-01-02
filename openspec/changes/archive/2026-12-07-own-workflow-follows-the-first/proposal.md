<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

Pumi's own changes run on the workflow that Pumi ships to everyone, stopped at the point where a person approves the merge. When a change to Pumi adds or changes a step of that workflow, Pumi's own next run follows it at once, with no copy of the workflow to bring up to date and no step for a person to do. Only the instructions that Pumi gives its own agents, which differ from the shipped ones, are kept in Pumi's repository.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-07.

## Why

Pumi's own full workflow is a copy of the first workflow kept by hand in `.pumi/workflows/full/workflow.txtpb`, a protected path that a test holds equal to the first workflow. In epic E17, four of eight builds changed the first workflow and needed a task for a person to copy the new states and task texts, each with a typed answer. Decision 0494 replaces the copy with a workflow that Pumi derives from the first workflow.

## What Changes

- Pumi's own runs use every state and transition of the first workflow up to merge approval, derived from the first workflow built into the release, with each transition to `ready-to-merge` going to a final state `done` that does not mark the plan merged (as 0412).
- `.pumi/workflows/full/workflow.txtpb` is removed; Pumi's own task texts stay in `.pumi/workflows/full/` and replace the first workflow's for own runs.
- The configuration names the derived workflow and the folder of task texts in a way that the planning of this change decides, with any design question asked of Michael.
- The test that compared the copy with the first workflow is replaced by tests of the derived workflow.
