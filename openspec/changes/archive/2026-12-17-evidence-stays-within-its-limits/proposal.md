<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

Checking a judge's quotes counts toward the judge's time and money and stops at its limit; a cancel during the check leaves no half-checked output.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-14.

## Epic narrative

Pumi's runner is the part that does the work of a change: it sets up a copy of the code, starts each agent and check, watches the time and money they spend, and reports what came out. A review of the runner found that it does not always do what Pumi promises. A run can keep going and report after Pumi has given its work to someone else. Some ways a run ends are recorded as the wrong outcome. A judge's evidence can take longer than the judge was allowed. Two git commands can wait on each other forever. An adapter can be swapped between the moment Pumi checks it and the moment it starts. A person cannot see what a run has spent until it ends. And a third of the checks the runner makes could be removed without any test noticing.

After this epic, each of those promises holds and a test shows it. Where a fix touches code that is hard to follow, the fix leaves that code easier to read, without changing what it does.

The epic is done when every defect the review found in the runner is fixed or decided against by Michael, every guard in the code the epic touched has a test that fails without it, and the epic's first plan was built by Pumi with the update-to-main and follow-up steps tried on real GitHub.

## Why

The review of internal/runner at fb2a597 found that resolving a judge's quotes has no wall limit and is not counted in what the judge spent, so a judge's evidence can take longer than the judge was allowed; a cancel during quote resolution keeps half-resolved output; and usage seconds end at the adapter's exit, before quotes and reruns. This plan keeps the checking of a judge's evidence inside the judge's limits and leaves nothing half-checked behind.

## What Changes

- Quote checking runs under the judge's remaining time and stops at its limit.
- The time and money that quote checking takes are counted in what the judge spent, following the decision that 0204's reading needs on where usage seconds end.
- A cancel during quote checking keeps no output, rather than half-resolved output.
- Tests show the limit, the count and the cancel.
