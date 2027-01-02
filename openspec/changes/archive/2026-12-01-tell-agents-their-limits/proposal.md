<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

Before an agent starts, its instructions say in plain words which commands it may run and which files it may change, and that a refused command stops only that command, not the agent's work.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-01.

## Epic narrative

Pumi lets coding agents work inside limits: which files they may change and which commands they may run. Today every agent in a run gets the same fixed limits, and no agent is told what they are. An agent that tries a command it was never allowed sees only a refusal, cannot tell why, and often gives up. In Pumi's own recent builds, every implementing agent gave up this way, and a person finished the work by hand.

After this epic, every agent is told in plain words what it may do before it starts. A project sets the most that any agent may ever be allowed, and nothing beyond that is granted without a person. Within that limit, each agent gets only what its work needs. The plan for a change says which commands the work will need and why, and the plan's reviewer judges whether each one is needed before any work starts. When an agent finds that it needs something that nobody predicted, it asks for it with a reason, and once the request is answered the work goes on from where it stopped. Every grant and every request is recorded, so a person can see later who was allowed what, and why.

The epic is done when Pumi's own builds run with agents that know their limits, get only what their plan justified, and ask instead of giving up.

## Why

Today the kernel's task text tells an agent its project, its narratives, its plan and its declared and protected paths, but not the commands and tools it may use (decisions 0159, 0250 and 0310). An agent that tries a command it was not given sees only a refusal and cannot tell why; in Pumi's own builds E10.3 to E10.5, the implementer read such refusals as a shell it could not use and returned no change. Decision 0354 has the kernel write each agent run's capabilities into its task text, for every harness.

## What Changes

- Each agent run's task text has a section that lists, in plain words, the commands it may run, the paths it may write, the tools it may use and its network access, taken from the same capability list that the adapter is given.
- The section says that a refused command stops only that command, so the agent goes on with what it may use.
