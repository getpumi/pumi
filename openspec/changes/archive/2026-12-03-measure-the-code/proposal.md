<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

A separate measuring tool reports how large and tangled the code is, and the project's limits are checked against that report.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Epic narrative

Pumi is meant to hold coding agents to a standard: their work is checked before it lands, and a project decides how strict those checks are. Today only the first few checks are in place. The rest stop the work every time, and how strict a run is comes from one hand-written file.

After this epic, every check that Pumi promises takes part in the run. A project chooses how strict to be. Each check can stop the work, or let it go on and leave a warning for a person to review later. When warnings pile up unreviewed, the checks stop letting work through until a person catches up. The project's rules are pinned, so a change cannot loosen the checks that judge it.

Pumi measures the code itself, not only whether the tests pass, so a project can say how large and tangled its code may grow. When a model judges another model's work, a project can ask for a judge from a different company, so that two models trained the same way do not wave each other's mistakes through.

Pumi ships with a default level of strictness, and Pumi's own repository runs under a stricter one of its own. Both are first guesses that later data will tune. The epic is done when every check works at both levels.

## Why

The coupling and size budgets gate never decides today. The Cedar schema has a `budgets` action that reads the names of the metrics over the profile's thresholds, the `budgets.breached` fact exists, and the full workflow has a `budgets` state, but nothing measures the code or writes the fact. Pumi defines no metrics report format and no contract for a metrics adapter, no metrics adapter exists, and a level of strictness has no place for metric thresholds. A project therefore cannot say how large and tangled its code may grow, and Pumi cannot hold an agent's work to such a limit.

## What Changes

- Pumi defines a metrics report format and the contract of a metrics adapter, a separate process that measures a tree and reports its metrics.
- A first metrics adapter measures the code and reports in that format.
- A level of strictness sets which metrics are checked and their thresholds.
- After implementing, a run measures the plan's tree with the metrics adapter, compares the report with the thresholds, and records the metrics over their thresholds as a fact.
- The budgets gate passes a tree with no metric over its threshold, and stops it or warns about it, as the level of strictness says, when there is one.
