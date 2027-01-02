<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

The plan for a change lists each command its work will need and why. A command beyond the project's limit goes to a person before the plan is reviewed: a yes allows it for this plan only, and a no sends the plan back to be planned again without it, with the person's reason. The reviewer judges whether each command is needed. The agent that does the work gets the project's checks plus the commands the plan justified.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-01.

## Epic narrative

Pumi lets coding agents work inside limits: which files they may change and which commands they may run. Today every agent in a run gets the same fixed limits, and no agent is told what they are. An agent that tries a command it was never allowed sees only a refusal, cannot tell why, and often gives up. In Pumi's own recent builds, every implementing agent gave up this way, and a person finished the work by hand.

After this epic, every agent is told in plain words what it may do before it starts. A project sets the most that any agent may ever be allowed, and nothing beyond that is granted without a person. Within that limit, each agent gets only what its work needs. The plan for a change says which commands the work will need and why, and the plan's reviewer judges whether each one is needed before any work starts. When an agent finds that it needs something that nobody predicted, it asks for it with a reason, and once the request is answered the work goes on from where it stopped. Every grant and every request is recorded, so a person can see later who was allowed what, and why.

The epic is done when Pumi's own builds run with agents that know their limits, get only what their plan justified, and ask instead of giving up.

## Why

Since E16.2, each agent role gets its own grant within the project's ceiling (decisions 0355, 0359), but the implementer's grant is fixed in the configuration, so it holds every command any plan might need, and nobody judges whether a plan needs them. Decision 0360 gave Pumi's own implementer `make generate`, `make buf`, `make cedar`, `go test`, `go build`, `go vet` and `gofmt` only until plan grants exist. Decision 0356 has each plan list the commands its work needs, with a reason naming the task, has the kernel send a command beyond the ceiling to a person before plan review, has plan review judge whether each command is needed, and gives the implementer the project's check commands plus the plan's approved commands.

## What Changes

- The planning output lists each command the plan's work needs, in the prefix form of the capability list, with a reason that names the task it serves.
- The kernel checks the listed commands against the project's ceiling. A command beyond the ceiling goes to a person before plan review: a yes grants it for this plan only and the plan goes on to review, and a no sends the plan back to planning with the person's reason.
- Plan review fails a plan that lists a command with no reason, a command that no task uses, or a command broader than needed.
- The implementer gets the project's check commands plus the plan's approved commands, and nothing else.
- Each grant is recorded in the log with its plan.
- Pumi's own configuration in `.pumi/pumi.txtpb` drops the implementer's extra commands of decision 0360; a person writes it by hand, because the path is protected.
