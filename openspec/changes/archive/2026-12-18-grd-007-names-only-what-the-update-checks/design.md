<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Background

Filed in the friction walk of getpumi/pumi#353 as getpumi/pumi#375; Michael chose to fix it by hand before the closeout of the runner fix epic (getpumi/pumi#182). The change is made and archived by hand in one pull request.

The rework of #374 restored the history check of `checkTrunk`, which the first implementation had removed with the merged tree check: in a shallow workspace, `git pack-objects --revs` exits with status 0 for a history cut at the shallow boundary, so only the runner's own `git rev-list --objects` finds the gap. GRD-007 keeps "when the trunk's history back to the base is not all there" for that reason.

## Rough definition of done

`openspec/specs/runner-guards/spec.md` names no check of the update that `internal/runner/update.go` does not make, and the tests that verify GRD-007 pass unchanged.
