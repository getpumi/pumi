<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# check-the-narratives

## Narrative

The refinement plan asks a model that was not in the grooming conversation whether each sub-narrative belongs to the epic narrative, and whether together they tell all of it. A difference that a person marked as intended passes. When the story does not hold, the plan ends as sent back, with findings that a person can read and act on.

Agreed by Michael on 2026-11-27.

## Epic narrative

The narrative of epic E15, Refinement (getpumi/pumi#154), which this change is part of:

A groomed epic reaches Pumi as a story that people wrote: an epic narrative, sub-narratives that break it into pieces of work, the background that binds them, and a rough idea of when each piece is done. Before any agent plans or builds, Pumi reads that story with eyes that were not in the grooming conversation. It asks whether each piece belongs to the epic's story, and whether the pieces together tell all of it. When they do not, the epic goes back to the people who groomed it, with findings they can act on. When they do, each piece becomes a plan in one track. The plan carries its own narrative, the background and its rough definition of done, and Pumi proposes the order in which the plans run. A person confirms that order before any plan starts. From then on, each plan writes its own requirements from its narrative, and plan review fixes them before implementing begins.

## Why

A model that did not take part in grooming reads the narratives before any plan exists, because the people who wrote them read their own story too generously (decisions 0302, 0305 and 0322).

## What Changes

- The refinement workflow's check: an agent task that reads the epic document against the standard of 0322 and returns a verdict, send-back findings with their evidence, and notes for planning.
- A difference that a person marked as intended passes.
- A sent-back epic ends the refinement plan as sent back, with the findings where a person reads them.
