<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

At a lenient level a check lets the work go on and leaves a warning for a person. When too many warnings wait unreviewed, those checks stop the work again. A person can let one change past a check with a reason, and a level can require a person to agree before a check passes.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Epic narrative

Pumi is meant to hold coding agents to a standard: their work is checked before it lands, and a project decides how strict those checks are. Today only the first few checks are in place. The rest stop the work every time, and how strict a run is comes from one hand-written file.

After this epic, every check that Pumi promises takes part in the run. A project chooses how strict to be. Each check can stop the work, or let it go on and leave a warning for a person to review later. When warnings pile up unreviewed, the checks stop letting work through until a person catches up. The project's rules are pinned, so a change cannot loosen the checks that judge it.

Pumi measures the code itself, not only whether the tests pass, so a project can say how large and tangled its code may grow. When a model judges another model's work, a project can ask for a judge from a different company, so that two models trained the same way do not wave each other's mistakes through.

Pumi ships with a default level of strictness, and Pumi's own repository runs under a stricter one of its own. Both are first guesses that later data will tune. The epic is done when every check works at both levels.

## Why

Today every settable gate that denies stops the work, whatever the profile says. A profile already names a response for each gate and a cap on unreviewed warnings, and the log already has the warning and override events, but nothing uses them: a project cannot let a check go on with a warning, a person cannot let one change past a check with a reason, and a level cannot require a person to agree before a check passes (decisions 0044, 0139 and 0141).

## What Changes

- A settable gate that the chosen profile warns lets the work go on when it denies, and records a warning for a person to review.
- A person can review a warning, which clears it. When the open warnings reach the profile's cap, the warned gates stop the work again.
- A person can override a settable gate for one tree with a reason, and the work goes past it.
- A gate whose profile requires a person's approval waits for one before it passes.
