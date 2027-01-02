<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

From this epic on, Pumi's own changes go all the way through Pumi, up to and including the merge, after Michael approves them. The project's CI still has to pass.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Epic narrative

Pumi takes a change from its spec to a result that a person approves, and today it stops there. A person then pushes the work, opens the pull request, waits for CI and merges by hand, and nothing in the repository says why the merge was allowed. Anyone who reads the history later has to trust that the rules were followed.

After this epic, Pumi carries an approved change the rest of the way. It opens the pull request, reads the results of the project's CI, and merges exactly the code a person approved. Each merge says in the repository which decision allowed it, and the decision itself is published beside it, so anyone with a copy of the repository can check that the rules allowed that exact code, without access to the machine that ran Pumi. A reviewer can send the change back with comments, from the pull request or from Pumi, and the agent works from those comments. Comments that do not ask for a change are not lost: after the merge they are turned into proposed follow-ups for a person to file.

When the main branch moves on before the merge, Pumi brings the change up to date, checks it again and asks the person to approve the new result. When a commit reaches the main branch without going through Pumi, Pumi notices it the next time it looks and records it, so a merge done by hand is never silent.

The epic is done when Pumi merges one of its own changes this way.

## Why

The epic is done when Pumi merges one of its own changes this way, and today Pumi's own configuration cuts the first workflow at merge approval, so a person still merges Pumi's own changes by hand after a thread approval. This plan moves Pumi's own runs onto the whole first workflow, up to and including the merge, after Michael's `pumi approve` and with the project's CI still required, and shows it working on a real change of Pumi's own repository.

## What Changes

- Pumi's own configuration runs the whole first workflow, including the merge, and no longer cuts it at merge approval (decisions 0412 and 0496).
- Pumi's own configuration names the GitHub forge adapter and the environment variable of its token.
- For a change Pumi merges, Michael's `pumi approve` replaces the thread approval of decision 0178; CI, still required by the `main` ruleset, and Michael's approval decide every merge.
- A shown run of a change of Pumi's own repository ends with Pumi merging it after Michael's approval, with CI green, and `pumi verify` accepts the merge.
