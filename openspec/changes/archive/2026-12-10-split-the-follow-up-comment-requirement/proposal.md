<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

Every requirement in Pumi's living specs states one behavior, short enough to pass OpenSpec's strict check. The requirement on posting follow-up proposals after a merge states four behaviors in one, so the living specs fail that check today. This change splits it into one requirement per behavior and changes nothing that Pumi does.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-10.

## Epic narrative

Pumi takes a change from its spec to a result that a person approves, and today it stops there. A person then pushes the work, opens the pull request, waits for CI and merges by hand, and nothing in the repository says why the merge was allowed. Anyone who reads the history later has to trust that the rules were followed.

After this epic, Pumi carries an approved change the rest of the way. It opens the pull request, reads the results of the project's CI, and merges exactly the code a person approved. Each merge says in the repository which decision allowed it, and the decision itself is published beside it, so anyone with a copy of the repository can check that the rules allowed that exact code, without access to the machine that ran Pumi. A reviewer can send the change back with comments, from the pull request or from Pumi, and the agent works from those comments. Comments that do not ask for a change are not lost: after the merge they are turned into proposed follow-ups for a person to file.

When the main branch moves on before the merge, Pumi brings the change up to date, checks it again and asks the person to approve the new result. When a commit reaches the main branch without going through Pumi, Pumi notices it the next time it looks and records it, so a merge done by hand is never silent.

The epic is done when Pumi merges one of its own changes this way.

## Why

At getpumi/pumi main, `openspec validate --specs --strict` fails on the living spec `review-comments`: requirement RVW-011 ("Pumi posts the proposals on the merged pull request") is 687 characters, over OpenSpec's limit of 500, and OpenSpec asks for it to be split into requirements that each state one behavior. Its text also has a slip, "go on advance to". This is the change of the shown run of decision 0576, which ends epic E11 with Pumi merging one of its own changes.

## What Changes

- RVW-011 is split into requirements that each state one behavior: posting the proposals and going on to `merged`, filing nothing, and running again then escalating; keeping mentions from notifying anyone; and posting the body once, counting only a comment by the token's user. Each scenario of RVW-011 moves, unchanged in meaning, to the requirement it shows.
- The slip "go on advance to" is corrected.
- The tests and code comments that name RVW-011 name the requirement whose behavior they verify.
- Pumi's behavior does not change, and the living specs pass `openspec validate --specs --strict`.
