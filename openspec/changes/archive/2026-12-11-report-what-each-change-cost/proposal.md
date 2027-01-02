<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->

## Narrative

A person can ask Pumi for a report of one change or of a group of changes: tokens, money, time, attempts, every stop with its cause and length, warnings, overrides and reversals, and where the comparison rules agreed or disagreed with the real ones. The report can be read as text or as data, and it can be made from a log that was copied away from the machine where the work ran.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-11.

## Epic narrative

Pumi decides at each step of a change whether the work may go on, and it records every decision. But today a person cannot ask Pumi what a change cost, how long it took, or how often it had to stop and wait for someone. Those numbers are written down by hand, when they are written down at all. Nobody can tell yet whether the rules Pumi applies are too strict, too loose, or right, because there is nothing to compare them with.

After this epic, a project can name a second set of rules to compare against. Pumi keeps working under the project's own rules, and at every decision it also works out what the second set would have decided and records it, without acting on it and without doing any extra work. A person can ask Pumi for a report of each change and of each group of changes: what it cost in tokens and money, how long it took, how many attempts it needed, every time it stopped to wait for a person and why, and where the two sets of rules agreed and disagreed.

The epic is done when Pumi's own last change of this epic runs this way, compared with the public default rules, and the numbers for the epic come from Pumi's report instead of from notes.

## Why

The cost, time, attempts and stops of a change are written down by hand today, when they are written down at all, even though the log records what they come from. This plan adds a report that a person can ask Pumi for, per change and per group of changes, as text or as data, including from a log copied away from where the work ran, so that those numbers and the comparison of the two sets of rules come from Pumi instead of from notes.

## What Changes

- A new `pumi report` command prints, per plan and per track, the run metrics of 0061: tokens, cost, wall time, attempts, gate outcomes, warnings, overrides and reverts.
- The report prints the stops by cause, with how long each waited.
- The report prints each gate's outcome under both the profile in use and the shadow profile, showing where they agreed and disagreed.
- The report prints the same as JSON.
- The report reads a log copied out of its clone, and its totals match the usage the log records.
