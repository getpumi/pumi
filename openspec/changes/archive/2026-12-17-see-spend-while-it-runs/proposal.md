<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

Pumi records a run's spending as it goes, so a person or a limit sees it before the run ends (#322).

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-14.

## Epic narrative

Pumi's runner is the part that does the work of a change: it sets up a copy of the code, starts each agent and check, watches the time and money they spend, and reports what came out. A review of the runner found that it does not always do what Pumi promises. A run can keep going and report after Pumi has given its work to someone else. Some ways a run ends are recorded as the wrong outcome. A judge's evidence can take longer than the judge was allowed. Two git commands can wait on each other forever. An adapter can be swapped between the moment Pumi checks it and the moment it starts. A person cannot see what a run has spent until it ends. And a third of the checks the runner makes could be removed without any test noticing.

After this epic, each of those promises holds and a test shows it. Where a fix touches code that is hard to follow, the fix leaves that code easier to read, without changing what it does.

The epic is done when every defect the review found in the runner is fixed or decided against by Michael, every guard in the code the epic touched has a test that fails without it, and the epic's first plan was built by Pumi with the update-to-main and follow-up steps tried on real GitHub.

## Why

While a run works, its usage reaches only the log, and HeartbeatRequest carries no usage, so a person cannot see what a running invocation has spent until it ends, and a run that is cut off may leave its spend unrecorded (#322). This plan records a run's spending as it goes, so a person or a limit sees it before the run ends; it needs an api change and Michael's decision on how.

## What Changes

- The spend so far of a running invocation is recorded in the log during the run, in the way Michael's decision sets, with the api change it needs.
- `pumi status` or `pumi report` shows the spend so far of a running invocation.
- A run that is cut off leaves the spend it had reached recorded, and a test shows it.
