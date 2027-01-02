<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

Pumi's own repository runs under these rules from this epic on.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## Epic narrative

Pumi checks a coding agent's work by having other agents judge it: one checks the plan, one checks that the finished work does what the spec asks, and so on. An agent is rewarded when its work passes, so it has a reason to look for the easiest way through a check instead of meeting it. Today each judge follows its own instructions, may pass work without showing why, and can be swayed by what the work says about itself. When two judges disagree, or an agent asks to be let off a rule, the work stops until a person steps in.

After this epic, every judge in Pumi follows the same strict rules, and no workflow or project can leave them out. A judge must show its proof for every point it passes or fails, by quoting the work or by naming a command and its result, and Pumi checks every quote and runs every command again before the verdict counts. A judge treats the work's claims about itself as something to check, and work that tries to talk the judge into a pass fails for trying.

When judges disagree, when work still fails after its tries, or when an agent asks for an exception to a rule, the matter is argued out instead of waiting for a person: one side makes its case, a fresh agent looks for holes in it, and a third decides, on models other than the ones whose work is in dispute. Either side may back its argument with experiments, which Pumi runs again, and a result Pumi reproduced counts for more than any argument. A person still sees every ruling before the work is approved and can reverse any of them.

The epic is done when Pumi's own changes are judged this way.

## Why

The epic is done when Pumi's own changes are judged this way, and decision 0433 has Pumi's own runs use the judging protocol from this epic on. This plan moves Pumi's own configuration and workflow onto the protocol, with the grants of the arbitration roles, and shows it working on a real change of Pumi's own repository.

## What Changes

- Pumi's own configuration gives the advocate, the challenger, the arbitrator and the compare run their grants: the advocate and the challenger read, run the project's check commands and apply a patch only to a copy of the tree; the arbitrator and the compare run read only.
- Pumi's own workflow runs every judge under the core rules and the evidence rule, with the second opinion blind.
- Because Pumi's own runs use only Claude, their arbitrations run on another Claude model and record a warning.
- A shown run of a change of Pumi's own repository, on Pumi's own configuration, has every judge cite proof that Pumi checked, and settles at least one dispute or exception by arbitration.
