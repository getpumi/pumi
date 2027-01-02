<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

While a change waits for the project's CI, Pumi reads the results for that exact code from GitHub and goes on when they are in. A person can still report the result of a check that GitHub does not know about.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Epic narrative

Pumi takes a change from its spec to a result that a person approves, and today it stops there. A person then pushes the work, opens the pull request, waits for CI and merges by hand, and nothing in the repository says why the merge was allowed. Anyone who reads the history later has to trust that the rules were followed.

After this epic, Pumi carries an approved change the rest of the way. It opens the pull request, reads the results of the project's CI, and merges exactly the code a person approved. Each merge says in the repository which decision allowed it, and the decision itself is published beside it, so anyone with a copy of the repository can check that the rules allowed that exact code, without access to the machine that ran Pumi. A reviewer can send the change back with comments, from the pull request or from Pumi, and the agent works from those comments. Comments that do not ask for a change are not lost: after the merge they are turned into proposed follow-ups for a person to file.

When the main branch moves on before the merge, Pumi brings the change up to date, checks it again and asks the person to approve the new result. When a commit reaches the main branch without going through Pumi, Pumi notices it the next time it looks and records it, so a merge done by hand is never silent.

The epic is done when Pumi merges one of its own changes this way.

## Why

Today a plan in its outside checks waits until a person brings each CI result in with `pumi ingest`. This plan has Pumi read the results of the head commit's checks from GitHub itself while the plan waits, so the plan goes on when CI is in, on results for exactly the code that was pushed, while a person can still report a check that GitHub does not know about.

## What Changes

- While a plan waits in its outside checks, the forge adapter asks GitHub at intervals for the check results of the plan's head commit, and Pumi appends `check.ingested` for each; embedded mode takes no webhooks.
- A pending result keeps the plan waiting and a failed one stops it, as the outside-checks gate already does.
- Results are read only for the plan's current head commit, never for an older one.
- `pumi ingest` stays for results the forge cannot see.
