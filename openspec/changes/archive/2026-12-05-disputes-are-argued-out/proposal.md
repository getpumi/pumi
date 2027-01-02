<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

When judges disagree, when work still fails after its tries, or when a plan's reviewer does not agree with a change the plan made to its own goals, one side makes its case, a fresh agent looks for holes, and a third decides, each on a model other than those whose work is in dispute, from another company when one is configured. Either side may run experiments, Pumi runs them again, and a reproduced result counts for more than argument. Each side gets one round. When no ruling comes, a person decides.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## Epic narrative

Pumi checks a coding agent's work by having other agents judge it: one checks the plan, one checks that the finished work does what the spec asks, and so on. An agent is rewarded when its work passes, so it has a reason to look for the easiest way through a check instead of meeting it. Today each judge follows its own instructions, may pass work without showing why, and can be swayed by what the work says about itself. When two judges disagree, or an agent asks to be let off a rule, the work stops until a person steps in.

After this epic, every judge in Pumi follows the same strict rules, and no workflow or project can leave them out. A judge must show its proof for every point it passes or fails, by quoting the work or by naming a command and its result, and Pumi checks every quote and runs every command again before the verdict counts. A judge treats the work's claims about itself as something to check, and work that tries to talk the judge into a pass fails for trying.

When judges disagree, when work still fails after its tries, or when an agent asks for an exception to a rule, the matter is argued out instead of waiting for a person: one side makes its case, a fresh agent looks for holes in it, and a third decides, on models other than the ones whose work is in dispute. Either side may back its argument with experiments, which Pumi runs again, and a result Pumi reproduced counts for more than any argument. A person still sees every ruling before the work is approved and can reverse any of them.

The epic is done when Pumi's own changes are judged this way.

## Why

Today, when judges disagree, when a gate still fails after its attempts, or when a plan's reviewer does not agree with a change the plan made to its own goals, the work stops until a person steps in, through the stopgaps of 0321, 0385 and design #146. Decisions 0426 to 0431 replace those stopgaps with arbitration: an advocate, a fresh challenger and a fresh arbitrator on models other than those of the disputed work, with experiments that Pumi reruns and that outweigh argument, so that a dispute is settled on evidence without waiting for a person.

## What Changes

- Judges who disagree, a gate that still fails after its attempts, a gate whose every try ended with no verdict, and a reviewer's disagreement with a change a plan made to its own goals each go to arbitration instead of a person.
- Arbitration runs an advocate, a fresh challenger and a fresh arbitrator, each an agent role with its own grant within the ceiling; one case, one challenge and one ordered round per side, under the budgets.
- The challenger and the arbitrator run on a model other than every model of the disputed work and its judges, from another maker when configured, and with a recorded warning otherwise.
- Pumi reruns every experiment either side cites, and the arbitrator sees the rerun result, which counts for more than argument.
- The ruling reaches the gate that was in dispute; a case with no ruling, or past its budget, goes to a person, and a change to a recorded decision still waits for a person.
- A new fact, `arbitration`, keyed by plan and matter, and a new event for an arbitration ruling record the case and its ruling.
