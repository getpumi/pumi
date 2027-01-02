<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

A project can require that a model's work be judged by a model from another maker, strictly or with a warning.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Epic narrative

Pumi is meant to hold coding agents to a standard: their work is checked before it lands, and a project decides how strict those checks are. Today only the first few checks are in place. The rest stop the work every time, and how strict a run is comes from one hand-written file.

After this epic, every check that Pumi promises takes part in the run. A project chooses how strict to be. Each check can stop the work, or let it go on and leave a warning for a person to review later. When warnings pile up unreviewed, the checks stop letting work through until a person catches up. The project's rules are pinned, so a change cannot loosen the checks that judge it.

Pumi measures the code itself, not only whether the tests pass, so a project can say how large and tangled its code may grow. When a model judges another model's work, a project can ask for a judge from a different company, so that two models trained the same way do not wave each other's mistakes through.

Pumi ships with a default level of strictness, and Pumi's own repository runs under a stricter one of its own. Both are first guesses that later data will tune. The epic is done when every check works at both levels.

## Why

Two models from the same maker are trained in similar ways and can miss the same mistakes, so a judge from the same maker as the model whose work it checks is weaker evidence than one from another maker. Each invocation already records the maker of its model, but no gate reads it: plan review, the conformance audit and the second opinion count a verdict the same way whoever made the judge's model, and a project has no way to ask for a judge from another maker.

## What Changes

- A level of strictness can require, for each check of another state's work, that every verdict come from another maker than the model whose work it checks: the planner's for plan review and the second opinion, the implementer's for the conformance audit. It is set to stop the work or to warn.
- When the requirement stops the work, a verdict from the same maker does not count toward the gate; when it warns, the verdict counts and the gate records a warning.
- A level of strictness can separately require that a gate's passing verdicts come from as many different makers as the gate needs reviewers. It is off unless set.
- The gates compare the makers that the runs recorded, also after a fallback to another adapter.
- The default level of strictness warns on a same-maker verdict and does not require different makers among the reviewers.
