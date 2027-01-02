<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

Before a person approves the work, they see every ruling made along the way, and may reverse any ruling with a reason. No agent can appeal a ruling.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## Epic narrative

Pumi checks a coding agent's work by having other agents judge it: one checks the plan, one checks that the finished work does what the spec asks, and so on. An agent is rewarded when its work passes, so it has a reason to look for the easiest way through a check instead of meeting it. Today each judge follows its own instructions, may pass work without showing why, and can be swayed by what the work says about itself. When two judges disagree, or an agent asks to be let off a rule, the work stops until a person steps in.

After this epic, every judge in Pumi follows the same strict rules, and no workflow or project can leave them out. A judge must show its proof for every point it passes or fails, by quoting the work or by naming a command and its result, and Pumi checks every quote and runs every command again before the verdict counts. A judge treats the work's claims about itself as something to check, and work that tries to talk the judge into a pass fails for trying.

When judges disagree, when work still fails after its tries, or when an agent asks for an exception to a rule, the matter is argued out instead of waiting for a person: one side makes its case, a fresh agent looks for holes in it, and a third decides, on models other than the ones whose work is in dispute. Either side may back its argument with experiments, which Pumi runs again, and a result Pumi reproduced counts for more than any argument. A person still sees every ruling before the work is approved and can reverse any of them.

The epic is done when Pumi's own changes are judged this way.

## Why

Once arbitration settles disputes and exceptions without a person, a person must still keep the last word over the work they approve. This plan shows every ruling of a plan at final approval and lets a person reverse any of them with a reason bound to the tree, while no agent can reopen a ruling, so that arbitration cannot be appealed round and round by the agents whose work it judged.

## What Changes

- Final approval lists every ruling of the plan, including granted deferrals.
- A person can reverse a ruling with a reason, bound to the tree, recorded by a new event for a person's reversal of a ruling.
- The work follows the reversal.
- Nothing lets an agent reopen or appeal a ruling.
