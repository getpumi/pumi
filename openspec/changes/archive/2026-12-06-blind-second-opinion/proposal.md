<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

When a plan leaves questions open, the second opinion answers them without seeing the planner's answers, and a fresh judge compares the two answers to each question. A question where they differ is argued out. A project may let the second opinion see the planner's answers instead, which counts as loosening its rules.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## Epic narrative

Pumi checks a coding agent's work by having other agents judge it: one checks the plan, one checks that the finished work does what the spec asks, and so on. An agent is rewarded when its work passes, so it has a reason to look for the easiest way through a check instead of meeting it. Today each judge follows its own instructions, may pass work without showing why, and can be swayed by what the work says about itself. When two judges disagree, or an agent asks to be let off a rule, the work stops until a person steps in.

After this epic, every judge in Pumi follows the same strict rules, and no workflow or project can leave them out. A judge must show its proof for every point it passes or fails, by quoting the work or by naming a command and its result, and Pumi checks every quote and runs every command again before the verdict counts. A judge treats the work's claims about itself as something to check, and work that tries to talk the judge into a pass fails for trying.

When judges disagree, when work still fails after its tries, or when an agent asks for an exception to a rule, the matter is argued out instead of waiting for a person: one side makes its case, a fresh agent looks for holes in it, and a third decides, on models other than the ones whose work is in dispute. Either side may back its argument with experiments, which Pumi runs again, and a result Pumi reproduced counts for more than any argument. A person still sees every ruling before the work is approved and can reverse any of them.

The epic is done when Pumi's own changes are judged this way.

## Why

A second opinion that sees the planner's answers tends to agree with them, so it is weak evidence that the plan's open questions were answered well. Decision 0432 makes the second opinion blind by default, with a fresh compare run that judges whether the two answers to each question agree, and sends a question where they differ to arbitration instead of to a person; showing the planner's answers stays possible, but only as a loosening.

## What Changes

- By default the second opinion's task holds no planner answers to the plan's open questions.
- A fresh compare run, a judge in its own role, reports for each question whether the planner's answer and the second opinion's answer agree.
- A question where the answers differ goes to arbitration.
- Blind or shown is a profile setting; both shipped levels of strictness answer blind, and a level that shows the planner's answers is a loosening of the gate.
