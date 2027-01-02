<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->

## Narrative

Each time a change stops to wait for a person, Pumi records why: a question only a person can answer, an approval, attempts used up, a limit reached, a run that failed, or an outcome Pumi could not confirm. It also records when the wait ended, so the time a change spent waiting is known.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-11.

## Epic narrative

Pumi decides at each step of a change whether the work may go on, and it records every decision. But today a person cannot ask Pumi what a change cost, how long it took, or how often it had to stop and wait for someone. Those numbers are written down by hand, when they are written down at all. Nobody can tell yet whether the rules Pumi applies are too strict, too loose, or right, because there is nothing to compare them with.

After this epic, a project can name a second set of rules to compare against. Pumi keeps working under the project's own rules, and at every decision it also works out what the second set would have decided and records it, without acting on it and without doing any extra work. A person can ask Pumi for a report of each change and of each group of changes: what it cost in tokens and money, how long it took, how many attempts it needed, every time it stopped to wait for a person and why, and where the two sets of rules agreed and disagreed.

The epic is done when Pumi's own last change of this epic runs this way, compared with the public default rules, and the numbers for the epic come from Pumi's report instead of from notes.

## Why

Today an escalation records only its plan and its question, so nobody can tell from the log why a change stopped to wait for a person or how long it waited. This plan has every wait on a person record its cause and when it started and ended, so that the stops of a change and the time they cost are known.

## What Changes

- Every escalation and every wait for a person's approval records its cause from a fixed list: a question, an approval, attempts used up, a cap reached, a failed run, or in doubt.
- Each such wait records the time it started and the time it ended.
- `escalation.raised` gains the cause, beside its plan and question.
- `pumi status` shows the cause of an open wait.
