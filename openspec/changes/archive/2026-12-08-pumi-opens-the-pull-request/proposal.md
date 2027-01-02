<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

When a change passes Pumi's own checks, Pumi pushes it and opens the pull request, so the project's CI runs on exactly that code. When the change is revised, Pumi updates the same pull request. The pull request lists any follow-up work that is outside the change's scope.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Epic narrative

Pumi takes a change from its spec to a result that a person approves, and today it stops there. A person then pushes the work, opens the pull request, waits for CI and merges by hand, and nothing in the repository says why the merge was allowed. Anyone who reads the history later has to trust that the rules were followed.

After this epic, Pumi carries an approved change the rest of the way. It opens the pull request, reads the results of the project's CI, and merges exactly the code a person approved. Each merge says in the repository which decision allowed it, and the decision itself is published beside it, so anyone with a copy of the repository can check that the rules allowed that exact code, without access to the machine that ran Pumi. A reviewer can send the change back with comments, from the pull request or from Pumi, and the agent works from those comments. Comments that do not ask for a change are not lost: after the merge they are turned into proposed follow-ups for a person to file.

When the main branch moves on before the merge, Pumi brings the change up to date, checks it again and asks the person to approve the new result. When a commit reaches the main branch without going through Pumi, Pumi notices it the next time it looks and records it, so a merge done by hand is never silent.

The epic is done when Pumi merges one of its own changes this way.

## Why

Today a person pushes the work and opens the pull request by hand once Pumi's own checks pass, so the project's CI may run on code other than the code Pumi checked. This plan has Pumi push the plan's head commit and open the pull request itself when the plan reaches its outside checks, so CI runs on exactly that commit, a revision updates the same pull request, and the follow-ups outside the change's scope are listed where reviewers see them.

## What Changes

- When a plan's own checks pass and it reaches its outside checks, Pumi pushes the plan's head commit through the forge adapter and opens a pull request for it, replacing the thread's push of decision 0289.
- A later head commit of the same plan is pushed to the same branch and updates the same pull request rather than opening another.
- The pull request lists the plan's out-of-scope follow-ups.
- No person has to push or open anything for a plan to reach CI.
