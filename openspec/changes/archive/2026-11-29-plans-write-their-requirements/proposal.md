<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# plans-write-their-requirements

## Narrative

A plan starts from a change that has only narratives and a rough definition of done. A cheap check at the start confirms that the change and its narratives exist and are well formed. Planning writes the requirements and scenarios, and the full spec gate runs after planning and sends a failure back to planning. Plan review judges the requirements against the narrative and fixes them, and a plan that fails review goes back to planning. The plan lists each change it made to the definition of done and to the background, and a change goes on only when the agent that reviews the plan agrees with it. When they disagree, the plan waits for a person. A person sees the list at the plan's final approval. A change to a decision that a person already made waits for a person.

Agreed by Michael on 2026-11-27.

## Epic narrative

The narrative of epic E15, Refinement (getpumi/pumi#154), which this change is part of:

A groomed epic reaches Pumi as a story that people wrote: an epic narrative, sub-narratives that break it into pieces of work, the background that binds them, and a rough idea of when each piece is done. Before any agent plans or builds, Pumi reads that story with eyes that were not in the grooming conversation. It asks whether each piece belongs to the epic's story, and whether the pieces together tell all of it. When they do not, the epic goes back to the people who groomed it, with findings they can act on. When they do, each piece becomes a plan in one track. The plan carries its own narrative, the background and its rough definition of done, and Pumi proposes the order in which the plans run. A person confirms that order before any plan starts. From then on, each plan writes its own requirements from its narrative, and plan review fixes them before implementing begins.

## Why

Refinement creates changes that hold only narratives and a rough definition of done, and today's first state is the full spec gate, which refuses a change with no requirements. Plans have to write their own requirements, and the gate has to judge them after planning (decisions 0304, 0318 and 0321).

## What Changes

- The first state of the build workflow is a door check of the change and its narratives.
- Planning writes the change's requirements and scenarios, and the full spec gate runs after planning, with a failure going back to planning.
- The planning output lists the plan's changes to the rough definition of done and to the background; a change goes on only when plan review agrees, and otherwise the plan waits for a person.
- A proposed change to a recorded decision stops the plan for a person.
- The list of changes is shown at final approval.
