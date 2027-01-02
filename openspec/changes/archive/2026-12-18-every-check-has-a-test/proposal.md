<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

The tests of #181 and every guard the review found untested, in code no other plan touched, get a test that fails without the guard; tests that wait out real time or copy large files are made fast.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-14.

## Epic narrative

Pumi's runner is the part that does the work of a change: it sets up a copy of the code, starts each agent and check, watches the time and money they spend, and reports what came out. A review of the runner found that it does not always do what Pumi promises. A run can keep going and report after Pumi has given its work to someone else. Some ways a run ends are recorded as the wrong outcome. A judge's evidence can take longer than the judge was allowed. Two git commands can wait on each other forever. An adapter can be swapped between the moment Pumi checks it and the moment it starts. A person cannot see what a run has spent until it ends. And a third of the checks the runner makes could be removed without any test noticing.

After this epic, each of those promises holds and a test shows it. Where a fix touches code that is hard to follow, the fix leaves that code easier to read, without changing what it does.

The epic is done when every defect the review found in the runner is fixed or decided against by Michael, every guard in the code the epic touched has a test that fails without it, and the epic's first plan was built by Pumi with the update-to-main and follow-up steps tried on real GitHub.

## Why

The review of internal/runner at fb2a597 removed 109 guards one at a time and found that 37 of them left the tests passing, so a third of the runner's checks could go without any test noticing; the four tests of #181 are still missing; and some tests wait out real time (about 25 s) or copy a 25 MB binary per test. This plan gives every untested guard that no other plan of the epic touched a test that fails without it, adds #181's tests, and makes the slow tests fast.

## What Changes

- #181's four tests are written, each failing without the behavior it checks.
- Every guard the review found untested, in code no other plan of the epic touched, gets a test that fails without the guard, so the mutation run on internal/runner finds no survivor among the guards listed.
- Tests that wait out real time are made to use controlled time, and tests that copy a 25 MB binary per test stop doing so.
- The package's test time does not grow.
