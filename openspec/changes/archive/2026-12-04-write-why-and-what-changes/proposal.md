<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Narrative

When refinement writes a plan's change, the proposal also says why the plan exists and what it changes, in the two sections that OpenSpec requires, so the change passes the spec gate without anyone adding them by hand. The person reads both sections before confirming the plans, and `pumi confirm` refuses a change that lacks either one.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## Why

OpenSpec's strict validation refuses a proposal without `## Why` and `## What Changes`, and refinement's task does not ask for them, so every change that refinement writes fails the spec gate after planning, as the plan of #169 did. Until now each build thread added both sections by hand. Decision 0350 moves the work to refinement, where a person already reads every proposal at `pumi confirm`.

## What Changes

- The task of the refining state asks for a `## Why` section (one paragraph giving the sub-narrative's purpose, 50 to 1,000 characters) and a `## What Changes` section (a few bullets from the sub-narrative and its rough definition of done) in each proposal, after the narrative, the epic narrative and the intended difference.
- `pumi confirm` refuses a written change whose proposal lacks either section, names the plan and the missing section, and appends nothing.
