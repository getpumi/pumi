<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

When a plan has tasks that no agent may do, such as a change to Pumi's own configuration, the run stops after implementing and asks a person to do them, and the checks then run on the tree that the person gives back, so a plan whose work needs a person's change can still pass its checks in the run.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-06.

## Why

In the build of E17.4 the plan changed the first workflow, and Pumi's own tests require `.pumi/workflows/full` to match it. Copying the states there is a task for a person, because `.pumi/` is a protected path (decision 0371), but the checks ran before any person could do it, failed on those tests, and the run escalated with no way through but finishing by hand (E17.4 friction F1).

## What Changes

- The planning output lists the tasks for a person, each with its number and text.
- The first workflow, and Pumi's own full workflow, get a wait after implementing, `tasks-for-a-person`, which a plan enters once, only when its last planning output lists such tasks.
- `pumi answer --tree <commit>` answers that wait with a commit that holds the tasks done; its tree becomes the plan's tree, and the answer carries each path it changed.
- The check program leaves the paths the person changed out of the protected paths and the paths outside the declared paths, while they keep the person's objects.
