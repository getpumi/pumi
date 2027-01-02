<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

For every point it judges, pass or fail, a judge quotes the work or names a command it ran and what it printed. Pumi checks every quote against the work and runs every command again. A verdict with no proof, a quote that is not there, or a command that does not do the same again does not count, and the judge runs again. A point with no proof fails, the work's claims about itself are not proof, and work that addresses the judge to sway it fails.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## Epic narrative

Pumi checks a coding agent's work by having other agents judge it: one checks the plan, one checks that the finished work does what the spec asks, and so on. An agent is rewarded when its work passes, so it has a reason to look for the easiest way through a check instead of meeting it. Today each judge follows its own instructions, may pass work without showing why, and can be swayed by what the work says about itself. When two judges disagree, or an agent asks to be let off a rule, the work stops until a person steps in.

After this epic, every judge in Pumi follows the same strict rules, and no workflow or project can leave them out. A judge must show its proof for every point it passes or fails, by quoting the work or by naming a command and its result, and Pumi checks every quote and runs every command again before the verdict counts. A judge treats the work's claims about itself as something to check, and work that tries to talk the judge into a pass fails for trying.

When judges disagree, when work still fails after its tries, or when an agent asks for an exception to a rule, the matter is argued out instead of waiting for a person: one side makes its case, a fresh agent looks for holes in it, and a third decides, on models other than the ones whose work is in dispute. Either side may back its argument with experiments, which Pumi runs again, and a result Pumi reproduced counts for more than any argument. A person still sees every ruling before the work is approved and can reverse any of them.

The epic is done when Pumi's own changes are judged this way.

## Why

Today the judges' outputs hold free-text reasons, so a judge can pass work without showing why, and nothing checks that what it says about the work is true. An agent rewarded for passing can also sway a judge with claims about its own work or with text aimed at the judge. This plan makes every verdict carry proof that Pumi checks itself, quotes against the judged tree and commands rerun in the sandbox, and makes the judges skeptical (decisions 0423 to 0425).

## What Changes

- The output of each judge (`PlanReviewOutput`, `RefinementCheckOutput`, `SecondOpinion`, the auditor's `VerdictRecorded`) lists the points it judged, each pass or fail with its proof: a quote with its file and lines, or a command and its output.
- Pumi checks every quote against the judged tree and reruns every command in the sandbox, where the exit status must match.
- A verdict with a missing proof, a misquote, or a command whose rerun differs is not counted, and the run is retried as one whose output is in doubt.
- A point without proof fails, and the work's claims about itself do not count as proof.
- Text in the work aimed at the judge fails the verdict as gaming, quoting that text.
