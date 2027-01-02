<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

A reviewer can send a change back with comments, either by requesting changes on the pull request or with a Pumi command, and the agent gets those comments, with the lines they name, when it works on the change again. Comments that do not ask for changes do not hold the work up; after the merge an agent goes through each one and proposes whether it needs an issue or a documentation change, and a person decides what to file.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Epic narrative

Pumi takes a change from its spec to a result that a person approves, and today it stops there. A person then pushes the work, opens the pull request, waits for CI and merges by hand, and nothing in the repository says why the merge was allowed. Anyone who reads the history later has to trust that the rules were followed.

After this epic, Pumi carries an approved change the rest of the way. It opens the pull request, reads the results of the project's CI, and merges exactly the code a person approved. Each merge says in the repository which decision allowed it, and the decision itself is published beside it, so anyone with a copy of the repository can check that the rules allowed that exact code, without access to the machine that ran Pumi. A reviewer can send the change back with comments, from the pull request or from Pumi, and the agent works from those comments. Comments that do not ask for a change are not lost: after the merge they are turned into proposed follow-ups for a person to file.

When the main branch moves on before the merge, Pumi brings the change up to date, checks it again and asks the person to approve the new result. When a commit reaches the main branch without going through Pumi, Pumi notices it the next time it looks and records it, so a merge done by hand is never silent.

The epic is done when Pumi merges one of its own changes this way.

## Why

Today a person can only approve at final approval: `approval.recorded` has a rejected answer that nothing writes and no reason, so a reviewer cannot send work back, and comments on the pull request never reach the agent. This plan lets a reviewer send a change back with comments, from the pull request or from Pumi, so that the agent works from them, and makes sure that comments that do not ask for a change still get a proposed follow-up after the merge, which a person decides whether to file.

## What Changes

- A "request changes" review on a plan's pull request, read through the forge adapter with its comments and the lines they name, sends the plan back as a rejection; a GitHub login is mapped to a person for this.
- A new `pumi` command records a person's rejection with written comments; approval is still given only through `pumi approve`.
- Either rejection writes `approval.recorded` with its rejected answer and the comments, which reach the agent's next run on the plan.
- A review that only comments does not stop the plan; after the merge an agent reviews each such comment and proposes nothing, an issue or a documentation change, and Pumi posts the proposals on the merged pull request for a person to file.
- Pumi files nothing in a project management tool.
