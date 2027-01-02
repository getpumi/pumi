<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

Commit sign-off, checks that Pumi does not run itself, and a person's approval before merge each take part.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Epic narrative

Pumi is meant to hold coding agents to a standard: their work is checked before it lands, and a project decides how strict those checks are. Today only the first few checks are in place. The rest stop the work every time, and how strict a run is comes from one hand-written file.

After this epic, every check that Pumi promises takes part in the run. A project chooses how strict to be. Each check can stop the work, or let it go on and leave a warning for a person to review later. When warnings pile up unreviewed, the checks stop letting work through until a person catches up. The project's rules are pinned, so a change cannot loosen the checks that judge it.

Pumi measures the code itself, not only whether the tests pass, so a project can say how large and tangled its code may grow. When a model judges another model's work, a project can ask for a judge from a different company, so that two models trained the same way do not wave each other's mistakes through.

Pumi ships with a default level of strictness, and Pumi's own repository runs under a stricter one of its own. Both are first guesses that later data will tune. The epic is done when every check works at both levels.

## Why

Three gates of the full workflow never pass today. The Cedar schema has the `dco`, `outsideChecks` and `mergeApproval` actions, and the first workflow has a `dco`, an `outside-checks` and an `awaiting-approval` state, but these gates have no policy of their own, so they pass only on a warning or a person's override. Nothing checks the sign-off of the plan's commits and writes the `dco.signed` fact, and nothing brings the result of a check that Pumi does not run, such as a CI job, into a run as the `outside.checks` fact. A project therefore cannot require signed-off commits, checks of its own outside Pumi, or a person's approval before merge, and a missing sign-off, a failed or missing outside check, or a missing approval does not stop the work as the level of strictness says.

## What Changes

- A run checks that the plan's commits carry the sign-off that the DCO requires and records the result as a fact.
- The result of a check that Pumi does not run can be brought into a run for the plan's head commit and recorded as a fact.
- The DCO gate passes a tree whose commits are signed off, and stops it or warns about it, as the level of strictness says, when one is not.
- The outside checks gate passes a tree when every required outside check passed on the head commit, and stops it or warns about it, as the level of strictness says, when one failed or has no result.
- The merge approval gate passes a tree that a person approved, and stops it or warns about it, as the level of strictness says, when no person approved it.
