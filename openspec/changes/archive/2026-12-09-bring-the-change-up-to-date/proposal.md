<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

When the main branch moves on before a change is merged, Pumi brings the change up to date, runs every check and judge on the new result, and asks the person to approve it again. When the two cannot be combined without a conflict, the change goes back to the agent.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Epic narrative

Pumi takes a change from its spec to a result that a person approves, and today it stops there. A person then pushes the work, opens the pull request, waits for CI and merges by hand, and nothing in the repository says why the merge was allowed. Anyone who reads the history later has to trust that the rules were followed.

After this epic, Pumi carries an approved change the rest of the way. It opens the pull request, reads the results of the project's CI, and merges exactly the code a person approved. Each merge says in the repository which decision allowed it, and the decision itself is published beside it, so anyone with a copy of the repository can check that the rules allowed that exact code, without access to the machine that ran Pumi. A reviewer can send the change back with comments, from the pull request or from Pumi, and the agent works from those comments. Comments that do not ask for a change are not lost: after the merge they are turned into proposed follow-ups for a person to file.

When the main branch moves on before the merge, Pumi brings the change up to date, checks it again and asks the person to approve the new result. When a commit reaches the main branch without going through Pumi, Pumi notices it the next time it looks and records it, so a merge done by hand is never silent.

The epic is done when Pumi merges one of its own changes this way.

## Why

A branch must be up to date before it merges, and approval is bound to the tree, so once the main branch moves on an approved plan can no longer merge and would wait for a person to update it by hand. This plan has Pumi bring such a plan up to date itself, check the combined result again in full and ask for a new approval, and send a plan that conflicts back to the agent, so that nothing lands that a person did not approve.

## What Changes

- When a plan's head is no longer up to date with the main branch, Pumi merges the main branch into the plan; without a conflict it makes a new head commit.
- Every check and judge runs again on the new tree, and the plan waits for a new approval, which stays bound to the tree (`approved.by`).
- A plan whose merge with the main branch conflicts goes back to implementing.
- Nothing lands that a person did not approve.
