<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->

## Narrative

Pumi's own runs name the public default rules as their comparison, so every change to Pumi from now on also shows what the default would have decided. The last change of this epic is the first to run this way, and the epic's numbers come from its report.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-11.

## Epic narrative

Pumi decides at each step of a change whether the work may go on, and it records every decision. But today a person cannot ask Pumi what a change cost, how long it took, or how often it had to stop and wait for someone. Those numbers are written down by hand, when they are written down at all. Nobody can tell yet whether the rules Pumi applies are too strict, too loose, or right, because there is nothing to compare them with.

After this epic, a project can name a second set of rules to compare against. Pumi keeps working under the project's own rules, and at every decision it also works out what the second set would have decided and records it, without acting on it and without doing any extra work. A person can ask Pumi for a report of each change and of each group of changes: what it cost in tokens and money, how long it took, how many attempts it needed, every time it stopped to wait for a person and why, and where the two sets of rules agreed and disagreed.

The epic is done when Pumi's own last change of this epic runs this way, compared with the public default rules, and the numbers for the epic come from Pumi's report instead of from notes.

## Why

Pumi's own changes run under its `self-development` profile, and nothing yet shows what the public `default` would have decided for them, while the epic's numbers are still taken from notes. This plan makes Pumi's own runs compare with the public default, keeps each build's log so that it can be reported on, and has the epic's last change be the first to run this way, so that the epic's numbers come from `pumi report`.

## What Changes

- Pumi's own lock names the public `default` as its shadow profile.
- The build kit copies each build's log to project files before the build's folder is removed.
- The epic's last plan runs with the shadow profile, and its `pumi report` shows both profiles' decisions, its stops and its metrics.
- The E12 closeout fills its row of history/epic-metrics.md, with the new columns for stops by cause and the highest and median run spend and hours of one build, from `pumi report`.
