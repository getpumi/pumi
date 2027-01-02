<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# create-the-plans

## Narrative

When the story holds, refinement writes one change per sub-narrative, each carrying its sub-narrative, the epic narrative, the background and the rough definition of done, and proposes the order of the plans. A person confirms the proposed order or changes it, and each plan joins the epic's track with its change. A plan starts when the plans it depends on have merged. The refinement plan ends as refined, and each plan starts with its change added to the tree of the trunk it starts from.

Agreed by Michael on 2026-11-27.

## Epic narrative

The narrative of epic E15, Refinement (getpumi/pumi#154), which this change is part of:

A groomed epic reaches Pumi as a story that people wrote: an epic narrative, sub-narratives that break it into pieces of work, the background that binds them, and a rough idea of when each piece is done. Before any agent plans or builds, Pumi reads that story with eyes that were not in the grooming conversation. It asks whether each piece belongs to the epic's story, and whether the pieces together tell all of it. When they do not, the epic goes back to the people who groomed it, with findings they can act on. When they do, each piece becomes a plan in one track. The plan carries its own narrative, the background and its rough definition of done, and Pumi proposes the order in which the plans run. A person confirms that order before any plan starts. From then on, each plan writes its own requirements from its narrative, and plan review fixes them before implementing begins.

## Why

A refined epic has to become plans that a person orders, and each plan's change has to reach the plan without a pull request of its own (decisions 0302, 0319 and 0320).

## What Changes

- When the check passes, the refinement plan writes one change per sub-narrative and proposes an order as dependencies between the plans.
- A person confirms or changes the order; each plan is added to the track with its dependencies and a tree that holds only its change folder.
- When a plan starts, the kernel adds its change folder to the trunk's tree.
- The refinement plan ends as refined and never merges.
