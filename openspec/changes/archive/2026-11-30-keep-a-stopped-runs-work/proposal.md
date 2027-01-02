<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

When a run is stopped or fails, the retry continues from what it left.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Epic narrative

Pumi is meant to hold coding agents to a standard: their work is checked before it lands, and a project decides how strict those checks are. Today only the first few checks are in place. The rest stop the work every time, and how strict a run is comes from one hand-written file.

After this epic, every check that Pumi promises takes part in the run. A project chooses how strict to be. Each check can stop the work, or let it go on and leave a warning for a person to review later. When warnings pile up unreviewed, the checks stop letting work through until a person catches up. The project's rules are pinned, so a change cannot loosen the checks that judge it.

Pumi measures the code itself, not only whether the tests pass, so a project can say how large and tangled its code may grow. When a model judges another model's work, a project can ask for a judge from a different company, so that two models trained the same way do not wave each other's mistakes through.

Pumi ships with a default level of strictness, and Pumi's own repository runs under a stricter one of its own. Both are first guesses that later data will tune. The epic is done when every check works at both levels.

## Intended difference

Intended difference: the epic narrative is about checking work and how strict the checks are, and this sub-narrative is about keeping a stopped run's work. It is in this epic on purpose: the checks judge the work that a run leaves, an earlier epic left the question of which work a later run starts from to this one, and Michael placed it here (decisions 0234 and 0348).

## Why

Today only an invocation that succeeded moves a plan's tree (decisions 0235 and 0315). When an invocation stops at its budget or fails and its state runs again, the retry starts from the plan's last tree of an invocation that succeeded, so the work the stopped invocation left is lost and is done again (getpumi/pumi#164). Decision 0348 has the retry continue from the stopped invocation's tree, and tells its agent that it continues earlier work.

## What Changes

- When an invocation stops at its budget or fails and its state runs again, the next invocation starts from the stopped invocation's result tree.
- The agent of that invocation is told that it continues the work of the stopped invocation.
