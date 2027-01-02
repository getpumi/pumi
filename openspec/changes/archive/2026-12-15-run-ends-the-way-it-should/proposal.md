<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

A run holds a lease while it works. After this plan a run that has lost its lease reports nothing and starts nothing more, and a log that cannot be sent does not throw away a result that is known. Every way a run can end gives the outcome the rules name, keeps the refusals the adapter reported, and clears the output of a run that did not succeed. A switch to a fallback model is reported only when the fallback runs.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-14.

## Epic narrative

Pumi's runner is the part that does the work of a change: it sets up a copy of the code, starts each agent and check, watches the time and money they spend, and reports what came out. A review of the runner found that it does not always do what Pumi promises. A run can keep going and report after Pumi has given its work to someone else. Some ways a run ends are recorded as the wrong outcome. A judge's evidence can take longer than the judge was allowed. Two git commands can wait on each other forever. An adapter can be swapped between the moment Pumi checks it and the moment it starts. A person cannot see what a run has spent until it ends. And a third of the checks the runner makes could be removed without any test noticing.

After this epic, each of those promises holds and a test shows it. Where a fix touches code that is hard to follow, the fix leaves that code easier to read, without changing what it does.

The epic is done when every defect the review found in the runner is fixed or decided against by Michael, every guard in the code the epic touched has a test that fails without it, and the epic's first plan was built by Pumi with the update-to-main and follow-up steps tried on real GitHub.

## Why

The review of internal/runner at fb2a597 found that a run does not always end as Pumi's rules say. A run sends its report after the keeper found its lease lost, starts an evidence rerun after the lease is lost, and lets one unreachable log batch drop a known result and stop Run (against 0666). settle's outcome depends on how the adapter exits, the meter-failure return drops the adapter's refusals (against 0249), a FAILED evidence check keeps its output, output files and tree (against 0351), and model_role.switched is recorded for a fallback run that never runs. This plan makes every ending give the outcome the rules name, decided in one place.

## What Changes

- A run that has lost its lease sends no report and starts no evidence rerun or other work.
- A log batch that cannot be sent at the report no longer drops a known result or stops Run.
- One function decides a run's outcome from what happened, so every exit path of an adapter gives the outcome the rules name (an unpriced figure gives FAILED) and keeps the refusals the adapter reported.
- A FAILED evidence check, like any run that did not succeed, keeps no output, output files or tree.
- model_role.switched is recorded only when the fallback run runs, following Michael's decision on the case.
- Each lease case, each adapter exit path and the failed evidence check has a test that shows the outcome.
