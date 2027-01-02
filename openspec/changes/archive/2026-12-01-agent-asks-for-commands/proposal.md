<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

An agent that finds it needs a command it was not given stops and asks for it, saying why and for which task. A person answers. A yes lets the work go on from where it stopped, with the command for the rest of the plan; a no lets the work go on without it, with the person's reason.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-01.

## Epic narrative

Pumi lets coding agents work inside limits: which files they may change and which commands they may run. Today every agent in a run gets the same fixed limits, and no agent is told what they are. An agent that tries a command it was never allowed sees only a refusal, cannot tell why, and often gives up. In Pumi's own recent builds, every implementing agent gave up this way, and a person finished the work by hand.

After this epic, every agent is told in plain words what it may do before it starts. A project sets the most that any agent may ever be allowed, and nothing beyond that is granted without a person. Within that limit, each agent gets only what its work needs. The plan for a change says which commands the work will need and why, and the plan's reviewer judges whether each one is needed before any work starts. When an agent finds that it needs something that nobody predicted, it asks for it with a reason, and once the request is answered the work goes on from where it stopped. Every grant and every request is recorded, so a person can see later who was allowed what, and why.

The epic is done when Pumi's own builds run with agents that know their limits, get only what their plan justified, and ask instead of giving up.

## Why

Since E16.3, a plan lists the commands its work needs, plan review judges each one, and the implementer gets the project's check commands plus the plan's approved commands (decisions 0356 and 0361). An agent that finds during its run that it needs a command nobody listed still has no way to ask for it: it sees a refusal and goes on without it, or gives up. Decision 0357 has such an agent stop with a request that names the command, the reason and the task, has a person answer every request, and has a yes rerun the stopped step from the stopped run's tree with the command for the rest of the plan, and a no rerun it without the command and with the person's reason.

## What Changes

- An agent run of any role can stop with a request for commands it was not granted, each with the reason and the task it serves.
- Each agent's task text says how to ask.
- The kernel records the request in the log, and the plan waits for a person. The stop is not a failed run and does not use one of the plan's attempts.
- A person answers the request. A yes reruns the stopped step from the stopped run's tree, and the command stays granted to that role for the rest of the plan; a person may grant beyond the ceiling. A no reruns the step from the same tree without the command, and its task text gives the refusal and the person's reason.
- Every request and every answer is recorded in the log.
