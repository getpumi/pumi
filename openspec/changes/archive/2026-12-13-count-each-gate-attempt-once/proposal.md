<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

When Pumi decides a gate again and again while it waits, as it does while the project's CI runs, the report counts that wait once. Its comparison of the two sets of rules then shows how they differ, not how often Pumi looked, and a wait where the second set would have let the change go on sooner still shows as a disagreement.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-13.

## Why

`pumi report` counts every decision of a gate. While a plan waits for outside checks, Pumi decides the gate again on each read of the pull request's checks, so one wait on CI gave 30 disagreements and about as many denies in the E12.4 build. Those numbers grow with CI time, not with how the two profiles differ. Decision 0667 counts each attempt of a gate once.

## What Changes

- The report's shadow comparison counts each attempt of a gate once: a disagreement when the shadow outcome differed in any decision of the attempt, listed once with the first pair that differed.
- The report's enforced allow and deny counts of a gate count each attempt once, with the outcome of the attempt's last decision.
- A gate that decides once per attempt counts as before.
