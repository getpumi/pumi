<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

Every judge, whatever workflow it runs in, gets the same core rules from Pumi, beside its own task. A project may add stricter rules of its own, and cannot take any away.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## Epic narrative

Pumi checks a coding agent's work by having other agents judge it: one checks the plan, one checks that the finished work does what the spec asks, and so on. An agent is rewarded when its work passes, so it has a reason to look for the easiest way through a check instead of meeting it. Today each judge follows its own instructions, may pass work without showing why, and can be swayed by what the work says about itself. When two judges disagree, or an agent asks to be let off a rule, the work stops until a person steps in.

After this epic, every judge in Pumi follows the same strict rules, and no workflow or project can leave them out. A judge must show its proof for every point it passes or fails, by quoting the work or by naming a command and its result, and Pumi checks every quote and runs every command again before the verdict counts. A judge treats the work's claims about itself as something to check, and work that tries to talk the judge into a pass fails for trying.

When judges disagree, when work still fails after its tries, or when an agent asks for an exception to a rule, the matter is argued out instead of waiting for a person: one side makes its case, a fresh agent looks for holes in it, and a third decides, on models other than the ones whose work is in dispute. Either side may back its argument with experiments, which Pumi runs again, and a result Pumi reproduced counts for more than any argument. A person still sees every ruling before the work is approved and can reverse any of them.

The epic is done when Pumi's own changes are judged this way.

## Why

Today each judge's rules live in its own task file beside the workflow file, so a workflow or a project can weaken or drop them, and the judges do not share one standard. Decision 0422 makes the judging protocol one versioned core text that the kernel adds to every judge's task, so that no workflow or project can leave it out; this plan builds that, including for the second opinion, which runs in the agent role and so is not reached by a rule for gate-role runs alone.

## What Changes

- The kernel holds one versioned core text of the judging rules and adds it to the task of every judge's run: the refinement check, the second opinion, plan review and the conformance audit.
- The second opinion, which runs in the agent role, gets the core text too, by a way other than "every gate-role run".
- A project may add rules of its own, which appear beside the core text in the judge's instructions.
- A project or workflow that tries to remove or replace the core text is refused.
