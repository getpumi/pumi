<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

Anyone with a copy of the repository can check each merge: that the code that landed is the code that was approved, and that the published decision allowed it. Pumi runs the same check whenever it looks at the main branch, and records any commit that reached it without going through Pumi.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Epic narrative

Pumi takes a change from its spec to a result that a person approves, and today it stops there. A person then pushes the work, opens the pull request, waits for CI and merges by hand, and nothing in the repository says why the merge was allowed. Anyone who reads the history later has to trust that the rules were followed.

After this epic, Pumi carries an approved change the rest of the way. It opens the pull request, reads the results of the project's CI, and merges exactly the code a person approved. Each merge says in the repository which decision allowed it, and the decision itself is published beside it, so anyone with a copy of the repository can check that the rules allowed that exact code, without access to the machine that ran Pumi. A reviewer can send the change back with comments, from the pull request or from Pumi, and the agent works from those comments. Comments that do not ask for a change are not lost: after the merge they are turned into proposed follow-ups for a person to file.

When the main branch moves on before the merge, Pumi brings the change up to date, checks it again and asks the person to approve the new result. When a commit reaches the main branch without going through Pumi, Pumi notices it the next time it looks and records it, so a merge done by hand is never silent.

The epic is done when Pumi merges one of its own changes this way.

## Why

A merge's trailers and published decision only help if someone checks them; without a check, a reader of the history still has to trust that the rules were followed, and a commit merged by hand passes in silence. This plan gives anyone with a copy of the repository a way to check each merge of the main branch from the repository alone, and has Pumi run the same check whenever it looks at the main branch and record every commit that reached it without a valid attestation.

## What Changes

- `pumi verify` checks the commits of the main branch from the repository alone: that each landed tree equals its `Pumi-Tree` and that the published merge decision, evaluated again against the pinned policy set, allowed it; it prints the JSON of the badge service.
- The trunk commit at Pumi's first check is the start; `pumi verify` finds it from the repository alone and reports older commits as made before Pumi.
- In embedded mode `pumi run` checks every trunk commit it has not checked yet when it starts, before a plan starts from trunk and after each merge, and appends `trunk.unattested` for a commit without a valid attestation.
- A commit merged by hand is reported by both `pumi verify` and `pumi run`.
