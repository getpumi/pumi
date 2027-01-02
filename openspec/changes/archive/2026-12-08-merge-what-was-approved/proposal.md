<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

After a person approves the result, Pumi merges exactly that code. The merge carries a short record of which decision allowed it, and the decision itself is published in the repository beside it. If Pumi is stopped in the middle of a merge, it finds out afterwards whether the merge happened instead of merging twice.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Epic narrative

Pumi takes a change from its spec to a result that a person approves, and today it stops there. A person then pushes the work, opens the pull request, waits for CI and merges by hand, and nothing in the repository says why the merge was allowed. Anyone who reads the history later has to trust that the rules were followed.

After this epic, Pumi carries an approved change the rest of the way. It opens the pull request, reads the results of the project's CI, and merges exactly the code a person approved. Each merge says in the repository which decision allowed it, and the decision itself is published beside it, so anyone with a copy of the repository can check that the rules allowed that exact code, without access to the machine that ran Pumi. A reviewer can send the change back with comments, from the pull request or from Pumi, and the agent works from those comments. Comments that do not ask for a change are not lost: after the merge they are turned into proposed follow-ups for a person to file.

When the main branch moves on before the merge, Pumi brings the change up to date, checks it again and asks the person to approve the new result. When a commit reaches the main branch without going through Pumi, Pumi notices it the next time it looks and records it, so a merge done by hand is never silent.

The epic is done when Pumi merges one of its own changes this way.

## Why

Today Pumi stops at a person's approval, a person merges by hand, and nothing in the repository says why the merge was allowed; every merge decision is also denied because nothing produces `head.state`. This plan has Pumi merge an approved plan itself, at exactly the approved head commit, with the attestation trailers and the merge decision published in the repository beside the merge, and resolve a merge left in doubt by asking the forge instead of merging twice.

## What Changes

- The forge adapter produces `head.state`, so the merge decision can allow a merge.
- Pumi merges an approved plan through the forge adapter at the approved head commit, so the forge refuses the merge if the head moved; squash and merge commits are allowed.
- The merge commit message carries the plan's title and summary, its `Signed-off-by`, an `Assisted-by` per harness and model that wrote code, a `Reviewed-by` per person who approved the tree, then the `Pumi-Decision`, `Pumi-Tree`, `Pumi-Log-Head`, `Pumi-Mode` and `Pumi-Kernel` trailers; the pull request shows it before approval.
- Pumi publishes the merge decision in the repository with the merge: the `decision.made` event with its policy set digest, the facts it read with their values, the log head and the plan.
- The merge is recorded in Pumi's log as `merge.performed`, and a merge in doubt is resolved by asking the forge adapter whether it happened.
- For a change Pumi merges, `pumi approve` replaces the thread approval of decision 0178.
