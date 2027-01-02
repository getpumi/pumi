<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

When Pumi merges a change, the commit it leaves behind reads like one a careful person wrote. Its first line says what the change does. Its description says what the merged code does, including the specs that changed with it. It names the people who approved the change the way they chose to be named in public, so a reviewer can stay anonymous on the forge while Pumi still knows who they are.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-10.

## Why

The first change Pumi merged on its own, getpumi/pumi `98dd055`, has a merge message with three problems. Its first line, which is also the pull request's title, is `Plan split-the-follow-up-comment-requirement`: the plan's name, which does not say what the change does. Its description is the summary the implementing agent wrote before the archive step, so it says "I did not edit the living spec `openspec/specs/review-comments/spec.md`" while the merged commit edits that file, and it is written in the first person. Its `Reviewed-by` line is a bare email address with no name, and it is the address Pumi knows the person by, which for another person could be a private one.

## What Changes

- The planner gives each plan a title, one line that says what the change does, and plan review judges it. The title is the first line of the plan's head commit, and so the pull request's title and the merge message's first line; the plan's name moves to a `Plan:` line (decision 0590).
- The implementer's task says that its summary is the body of the pull request and of the merge commit: it describes the change as it will merge, in the third person, and does not describe the living specs as unchanged. After the archive step, Pumi adds a line of its own that names each living spec the archive step changed (decision 0591).
- Each reviewer that the `forge` section maps from a login to a person can also give the name and address Pumi publishes for them, in `Name <email>` form. `Reviewed-by` uses it; a person with none is written as today. Pumi's own configuration gives one for Michael (decision 0589).
