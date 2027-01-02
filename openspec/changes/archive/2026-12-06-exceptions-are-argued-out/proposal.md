<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

An agent that needs to be let off a rule, such as deferring part of its work, adding a dependency the project does not yet allow, accepting a license, adding a new agent identity or loosening a check, asks for it with its reasons and proof. The request is argued out like any dispute. When a granted exception changes a file only a person may change, the person says yes or no with the ruling in front of them. An agent that needs a command it was not given, within the project's limit, asks the same way; a command beyond the limit still needs a person.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## Epic narrative

Pumi checks a coding agent's work by having other agents judge it: one checks the plan, one checks that the finished work does what the spec asks, and so on. An agent is rewarded when its work passes, so it has a reason to look for the easiest way through a check instead of meeting it. Today each judge follows its own instructions, may pass work without showing why, and can be swayed by what the work says about itself. When two judges disagree, or an agent asks to be let off a rule, the work stops until a person steps in.

After this epic, every judge in Pumi follows the same strict rules, and no workflow or project can leave them out. A judge must show its proof for every point it passes or fails, by quoting the work or by naming a command and its result, and Pumi checks every quote and runs every command again before the verdict counts. A judge treats the work's claims about itself as something to check, and work that tries to talk the judge into a pass fails for trying.

When judges disagree, when work still fails after its tries, or when an agent asks for an exception to a rule, the matter is argued out instead of waiting for a person: one side makes its case, a fresh agent looks for holes in it, and a third decides, on models other than the ones whose work is in dispute. Either side may back its argument with experiments, which Pumi runs again, and a result Pumi reproduced counts for more than any argument. A person still sees every ruling before the work is approved and can reverse any of them.

The epic is done when Pumi's own changes are judged this way.

## Why

No path exists today for an agent to ask to be let off a rule: deferring work, a license exception, an allowlist addition, a new agent identity and any other loosening of a gate each stop the work for a person, and so does a request for a command within the project's ceiling. This plan gives every such exception one request path, with reasons and proof, that arbitration decides; because the invariants never read a model's verdict, a granted exception that changes a protected file in `.pumi/` still waits for a person's yes, shown the ruling and its proof.

## What Changes

- An agent can ask for each kind of exception, deferring work, a license exception, an allowlist addition, a new agent identity or another loosening of a gate, with its reason and proof, through one request path, recorded by a new event for an agent's exception request.
- Each request goes to arbitration, like any dispute.
- A granted exception that changes a protected file waits for a person's yes, who sees the ruling and its proof, and the plan's tree then holds exactly the approved entry without the invariant reading the ruling.
- A granted exception takes effect for that plan only, a granted deferral on the ruling, and a refused one returns the work with the reason.
- A command request within the project's ceiling goes to arbitration instead of a person, still as `grant.requested`; one beyond the ceiling goes to a person.
