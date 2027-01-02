<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->

## Narrative

A project can name a second set of rules in its lock. At every decision Pumi also works out what that set would have decided, and records it beside the real decision, marked as a comparison. The comparison never stops, slows or changes the work, and never causes extra work; when it would need something the real run did not produce, it says so instead of guessing.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-11.

## Epic narrative

Pumi decides at each step of a change whether the work may go on, and it records every decision. But today a person cannot ask Pumi what a change cost, how long it took, or how often it had to stop and wait for someone. Those numbers are written down by hand, when they are written down at all. Nobody can tell yet whether the rules Pumi applies are too strict, too loose, or right, because there is nothing to compare them with.

After this epic, a project can name a second set of rules to compare against. Pumi keeps working under the project's own rules, and at every decision it also works out what the second set would have decided and records it, without acting on it and without doing any extra work. A person can ask Pumi for a report of each change and of each group of changes: what it cost in tokens and money, how long it took, how many attempts it needed, every time it stopped to wait for a person and why, and where the two sets of rules agreed and disagreed.

The epic is done when Pumi's own last change of this epic runs this way, compared with the public default rules, and the numbers for the epic come from Pumi's report instead of from notes.

## Why

Nobody can tell whether the rules a project applies are too strict, too loose or right, because nothing records what another set of rules would have decided. This plan lets a project name a second set of rules and has Pumi record, at every decision, what that set would have decided, without letting the comparison touch the work, so that there is something to compare the real rules with.

## What Changes

- A lock may name one shadow profile from a pinned set, beside the profile in use.
- Each gate decision under the profile in use gets a shadow decision under the shadow profile in the log, as `decision.made` with `MODE_SHADOW`.
- A shadow decision changes no state, raises no warning, does not count toward the warnings cap and is not the merge decision.
- A shadow decision that needs a fact the real run did not produce is recorded as not evaluated, with the fact named.
- No agent run, check or judge runs for the shadow profile alone.
