<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

A judge can read the work it is asked to judge, whichever company's model runs it, and is told what else is in the tree it judges and where it came from, so it does not fail work for what Pumi itself put there.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## Epic narrative

Pumi checks a coding agent's work by having other agents judge it: one checks the plan, one checks that the finished work does what the spec asks, and so on. An agent is rewarded when its work passes, so it has a reason to look for the easiest way through a check instead of meeting it. Today each judge follows its own instructions, may pass work without showing why, and can be swayed by what the work says about itself. When two judges disagree, or an agent asks to be let off a rule, the work stops until a person steps in.

After this epic, every judge in Pumi follows the same strict rules, and no workflow or project can leave them out. A judge must show its proof for every point it passes or fails, by quoting the work or by naming a command and its result, and Pumi checks every quote and runs every command again before the verdict counts. A judge treats the work's claims about itself as something to check, and work that tries to talk the judge into a pass fails for trying.

When judges disagree, when work still fails after its tries, or when an agent asks for an exception to a rule, the matter is argued out instead of waiting for a person: one side makes its case, a fresh agent looks for holes in it, and a third decides, on models other than the ones whose work is in dispute. Either side may back its argument with experiments, which Pumi runs again, and a result Pumi reproduced counts for more than any argument. A person still sees every ruling before the work is approved and can reverse any of them.

The epic is done when Pumi's own changes are judged this way.

## Why

Under the evidence rule of this epic a judge must quote the work it judges, so a judge that cannot read the workspace can only return no verdict, and a judge that does not know what Pumi itself put in the tree fails work for it. Today a role with only the read kind on Codex is offered no shell and cannot read the workspace (getpumi/adapter-codex#7), and in Pumi's own runs the conformance auditor is not told that the change was archived before the audit, so it failed a tree for the archive step's own output (getpumi/pumi#224).

## What Changes

- A judge whose role has only the read kind can read the files of the workspace on either harness, Claude or Codex, and still runs nothing beyond what read access allows; the Codex side is fixed in getpumi/adapter-codex and Pumi takes up that fix.
- A judge's task tells it what else is in the tree it judges that Pumi put there, and where it came from.
- The conformance auditor of Pumi's own workflow is told that the change is already archived and where, and does not fail a tree for the archive step's output.
