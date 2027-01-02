<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

A project says the most that any agent may ever be allowed, and what each kind of agent gets within that: the one that plans, the ones that review, and the one that does the work. Pumi's own repository uses the limits decided for it.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-01.

## Epic narrative

Pumi lets coding agents work inside limits: which files they may change and which commands they may run. Today every agent in a run gets the same fixed limits, and no agent is told what they are. An agent that tries a command it was never allowed sees only a refusal, cannot tell why, and often gives up. In Pumi's own recent builds, every implementing agent gave up this way, and a person finished the work by hand.

After this epic, every agent is told in plain words what it may do before it starts. A project sets the most that any agent may ever be allowed, and nothing beyond that is granted without a person. Within that limit, each agent gets only what its work needs. The plan for a change says which commands the work will need and why, and the plan's reviewer judges whether each one is needed before any work starts. When an agent finds that it needs something that nobody predicted, it asks for it with a reason, and once the request is answered the work goes on from where it stopped. Every grant and every request is recorded, so a person can see later who was allowed what, and why.

The epic is done when Pumi's own builds run with agents that know their limits, get only what their plan justified, and ask instead of giving up.

## Why

Today every agent run of a project gets the same capability list, `base.capabilities` of the project configuration, so the list is both the most any run may get and what each run gets (decisions 0159, 0248 and 0310). The planner and the reviewers get the implementer's commands and write paths, which their work does not need. Decision 0355 has the configuration set a ceiling and a grant for each agent role within it, refuses a workflow that uses a role with no grant and a grant beyond the ceiling before the run starts, and decision 0358 sets the ceiling and role grants of Pumi's own runs.

## What Changes

- The project configuration holds a ceiling, the most that any agent run may be granted, and a grant for each agent role within it.
- Each agent run gets only its role's grant.
- A run whose workflow uses an agent role that the configuration gives no grant is refused before any work starts.
- A configuration whose grant for some role goes beyond the ceiling is refused before any work starts.
- Pumi's own configuration in `.pumi/pumi.txtpb` holds the ceiling and role grants of decision 0358; a person writes it by hand, because the path is protected.
