<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

Pumi's own changes go through every check at the self-development level, and the default level ships with Pumi.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Epic narrative

Pumi is meant to hold coding agents to a standard: their work is checked before it lands, and a project decides how strict those checks are. Today only the first few checks are in place. The rest stop the work every time, and how strict a run is comes from one hand-written file.

After this epic, every check that Pumi promises takes part in the run. A project chooses how strict to be. Each check can stop the work, or let it go on and leave a warning for a person to review later. When warnings pile up unreviewed, the checks stop letting work through until a person catches up. The project's rules are pinned, so a change cannot loosen the checks that judge it.

Pumi measures the code itself, not only whether the tests pass, so a project can say how large and tangled its code may grow. When a model judges another model's work, a project can ask for a judge from a different company, so that two models trained the same way do not wave each other's mistakes through.

Pumi ships with a default level of strictness, and Pumi's own repository runs under a stricter one of its own. Both are first guesses that later data will tune. The epic is done when every check works at both levels.

## Why

Pumi's own runs still use the short build workflow, which has no check between implementing and the archive step, so the checks that epic E10 built do not judge Pumi's own changes. Their settings are a block written by hand in `.pumi/pumi.txtpb`, not a level of strictness: the self-development level that profiles.md drafts does not exist, and nothing shows that every check fires under it or under the default level.

## What Changes

- Pumi's own repository has a set of its own that holds the self-development level, as drafted in profiles.md: plan review, scope and the conformance audit warn, the coupling and size budgets enforce, DCO is on, the warnings cap is 20, parallelism is off and a person approves the merge. Like the default level, it warns when a judge is from the same maker as the work it judges.
- A lock file pins that set and the public set, and the configuration of Pumi's own runs names the lock and the full workflow in place of its hand-written settings and the short build workflow.
- Every check fires under both the default and the self-development level.
