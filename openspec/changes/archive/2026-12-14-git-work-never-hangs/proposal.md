<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

The runner copies code between repositories with two git programs joined by a pipe; when one stops early the other can wait forever, and every checkout goes through it. After this plan a failed copy ends with an error naming what failed, and two smaller git faults (a missing commit read as "no file", a path with a space) are fixed.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-14.

## Epic narrative

Pumi's runner is the part that does the work of a change: it sets up a copy of the code, starts each agent and check, watches the time and money they spend, and reports what came out. A review of the runner found that it does not always do what Pumi promises. A run can keep going and report after Pumi has given its work to someone else. Some ways a run ends are recorded as the wrong outcome. A judge's evidence can take longer than the judge was allowed. Two git commands can wait on each other forever. An adapter can be swapped between the moment Pumi checks it and the moment it starts. A person cannot see what a run has spent until it ends. And a third of the checks the runner makes could be removed without any test noticing.

After this epic, each of those promises holds and a test shows it. Where a fix touches code that is hard to follow, the fix leaves that code easier to read, without changing what it does.

The epic is done when every defect the review found in the runner is fixed or decided against by Michael, every guard in the code the epic touched has a test that fails without it, and the epic's first plan was built by Pumi with the update-to-main and follow-up steps tried on real GitHub.

## Why

Every checkout of a run goes through copyObjects, which pipes git pack-objects into git index-pack; when index-pack ends early, pack-objects blocks for good and the run hangs instead of failing (reproduced in the review of internal/runner at fb2a597). Two smaller git faults break promises too: reading a file of a missing commit returns nothing and no error, so a quote is resolved with no parser module (against QIX-003), and readMarkers fails an update on a path with a space. This plan makes git work end, with an error that names what failed, and fixes both faults; as the first plan of the epic (0675) its build also tries the update-to-main and follow-up steps on real GitHub.

## What Changes

- A copy whose receiving side ends early returns an error naming the failed program, within the run's limits, instead of blocking.
- Reading a file of a missing commit is an error, not an empty file, so no quote is resolved without its parser module.
- readMarkers handles a path with a space, so such an update no longer fails.
- Each fix has a test that fails without it, and the git code the fixes touch is left easier to read without changing what it does.
