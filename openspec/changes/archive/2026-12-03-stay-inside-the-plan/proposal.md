<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

A change that reaches outside the files its plan said it would touch is stopped or warned.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Epic narrative

Pumi is meant to hold coding agents to a standard: their work is checked before it lands, and a project decides how strict those checks are. Today only the first few checks are in place. The rest stop the work every time, and how strict a run is comes from one hand-written file.

After this epic, every check that Pumi promises takes part in the run. A project chooses how strict to be. Each check can stop the work, or let it go on and leave a warning for a person to review later. When warnings pile up unreviewed, the checks stop letting work through until a person catches up. The project's rules are pinned, so a change cannot loosen the checks that judge it.

Pumi measures the code itself, not only whether the tests pass, so a project can say how large and tangled its code may grow. When a model judges another model's work, a project can ask for a judge from a different company, so that two models trained the same way do not wave each other's mistakes through.

Pumi ships with a default level of strictness, and Pumi's own repository runs under a stricter one of its own. Both are first guesses that later data will tune. The epic is done when every check works at both levels.

## Why

The scope gate never decides today. The Cedar schema has a `scope` action that reads the changed paths outside the plan's declared paths, and the public policy set gives it only the warn and override permits, with no permit of its own. Nothing in a run computes those paths or writes the `paths.outside` fact, so a plan that stays inside its declared paths cannot pass the gate, and a plan that writes outside them is not told which paths it wrote. The harness limits an agent's file edits to the write paths of its model role, which the configuration sets for every plan, not to the paths that one plan declared.

## What Changes

- After implementing, a run lists the paths that the plan's tree changed outside the paths its plan declared, and records them as a fact.
- The scope gate passes a tree with no such path, and stops it or warns about it, as the level of strictness says, when there is one.
