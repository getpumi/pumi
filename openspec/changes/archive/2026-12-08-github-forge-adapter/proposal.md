<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

Pumi reaches GitHub through an adapter of its own, a separate program that a project names in its configuration, as it names the harness adapters and check programs. The adapter does the repository work: branches, pull requests, CI results and merges. It uses a GitHub token that the person gives it in their environment, and no other part of Pumi, and no agent, can see that token. Another forge can be added later as another adapter, without a change to Pumi.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Epic narrative

Pumi takes a change from its spec to a result that a person approves, and today it stops there. A person then pushes the work, opens the pull request, waits for CI and merges by hand, and nothing in the repository says why the merge was allowed. Anyone who reads the history later has to trust that the rules were followed.

After this epic, Pumi carries an approved change the rest of the way. It opens the pull request, reads the results of the project's CI, and merges exactly the code a person approved. Each merge says in the repository which decision allowed it, and the decision itself is published beside it, so anyone with a copy of the repository can check that the rules allowed that exact code, without access to the machine that ran Pumi. A reviewer can send the change back with comments, from the pull request or from Pumi, and the agent works from those comments. Comments that do not ask for a change are not lost: after the merge they are turned into proposed follow-ups for a person to file.

When the main branch moves on before the merge, Pumi brings the change up to date, checks it again and asks the person to approve the new result. When a commit reaches the main branch without going through Pumi, Pumi notices it the next time it looks and records it, so a merge done by hand is never silent.

The epic is done when Pumi merges one of its own changes this way.

## Why

Nothing in Pumi calls GitHub today, and every other part of this epic needs to: pushing the work, opening the pull request, reading CI results and merging. This plan gives Pumi one way to reach a forge, a separate adapter program that the project names in its configuration, so that the forge's token stays with that program alone and no agent run, check or rerun can see it, and so that another forge can later be added as another adapter without a change to Pumi.

## What Changes

- A new repository, getpumi/adapter-github, holds the GitHub adapter: a program with the process contract of the other adapters, which does the repository work (branch, pull request, CI results, merge).
- The project configuration names the forge adapter for external actions, in place of `check_adapter`, and names the environment variable that holds its token; Pumi runs every forge action through the adapter.
- A conformance suite in the conformance module, run against a fake forge, shows that an adapter does each forge action as Pumi expects.
- The adapter reads its token only from the named environment variable, never from gh's stored sign-in; the runner gives that variable only to the forge adapter and removes it from every agent run, check and rerun of evidence.
- The token appears in no event or log; the vanity Worker of getpumi/website learns the new module path.
