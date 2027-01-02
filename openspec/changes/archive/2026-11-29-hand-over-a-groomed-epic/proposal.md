<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# hand-over-a-groomed-epic

## Narrative

A person who has finished grooming gives the epic to Pumi as one document: the epic narrative, the sub-narratives, the background and a rough definition of done for each. Pumi refuses a document that is missing a part, such as a sub-narrative with no rough definition of done, and otherwise keeps it in the log and starts a new track whose first plan is its refinement.

Agreed by Michael on 2026-11-27.

## Epic narrative

The narrative of epic E15, Refinement (getpumi/pumi#154), which this change is part of:

A groomed epic reaches Pumi as a story that people wrote: an epic narrative, sub-narratives that break it into pieces of work, the background that binds them, and a rough idea of when each piece is done. Before any agent plans or builds, Pumi reads that story with eyes that were not in the grooming conversation. It asks whether each piece belongs to the epic's story, and whether the pieces together tell all of it. When they do not, the epic goes back to the people who groomed it, with findings they can act on. When they do, each piece becomes a plan in one track. The plan carries its own narrative, the background and its rough definition of done, and Pumi proposes the order in which the plans run. A person confirms that order before any plan starts. From then on, each plan writes its own requirements from its narrative, and plan review fixes them before implementing begins.

## Why

Grooming happens outside Pumi, and there is no project management adapter, so a groomed epic needs a form that Pumi reads and a way to hand it over that commits nothing (decisions 0317 and 0319).

## What Changes

- A Markdown form for the handoff document, with fixed headings for the epic narrative, the sub-narratives, the background and each rough definition of done.
- `pumi refine <file>`, which reads the document, refuses one that is missing a part with the reason, and otherwise keeps it in the log and starts a track whose first plan is the refinement plan.
