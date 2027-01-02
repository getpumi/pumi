<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

The living spec of the runner's guards says only what the runner checks: an update of the trunk is no longer said to fail when the merged tree is not a tree, a check that the runner does not make.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-18.

## Why

[GRD-007] says that the update of the trunk SHALL fail "when the merged tree is not a tree". The change every-check-has-a-test (getpumi/pumi#353, merged in #374 as e2e3e5d) removed that check from `mergeTrees` in `internal/runner/update.go`, because the tree is the one that git merge-tree has just written, and its delta still carried the sentence. The code review of #374 found it after the archive step, when the living spec was protected (getpumi/pumi#375).

## What Changes

- [GRD-007] no longer names the merged tree check. Its other checks, the history check of `checkTrunk` included, and its scenarios stay as they are.
- No code changes.
