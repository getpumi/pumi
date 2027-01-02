<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Background

Design: [getpumi/design#228](https://github.com/getpumi/design/issues/228), decisions [0589](https://github.com/getpumi/design/blob/main/decisions/0589-reviewed-by-publishes-the-configured-forge-identity.md), [0590](https://github.com/getpumi/design/blob/main/decisions/0590-planner-writes-the-plans-title.md) and [0591](https://github.com/getpumi/design/blob/main/decisions/0591-merge-summary-true-after-the-archive-step.md). At getpumi/pumi main:

- **Head commit.** `internal/shared/headcommit.go` writes the message `Plan <plan>`, `Track: <track>` and the sign-off (merge-gates, decision 0402). The kernel, `pumi branch` and the DCO check use this commit; its name changes with its message, and it stays the same for the same plan, tree, title and sign-off.
- **Pull request and merge message.** PUL-003 gives the push the head commit's first line as its title and the last implementation output's summary as its body; AMG-003 to AMG-005 give the merge message and the section that shows it, built in `internal/kernel/merge.go` (`mergeMessage`, `mergeSection`).
- **Approvers.** `ApprovalRecorded.person` is the clone's git `user.email` (decision 0208); `approvers()` in `internal/kernel/merge.go` lists them for `Reviewed-by`. The `forge` section's `reviewers` maps a login to a person; `.pumi/pumi.txtpb` maps `WalkingDisaster` to `215039+WalkingDisaster@users.noreply.github.com`. The published identity for Michael is `WalkingDisaster <215039+WalkingDisaster@users.noreply.github.com>`.
- **Outputs and task texts.** `PlanningOutput` and `ImplementationOutput` are in `api/proto/pumi/workflow/v1alpha1/outputs.proto`; the planning, plan review and implementing task texts of the first workflow, and Pumi's own texts in `.pumi/workflows/full`, say what each run writes and judges.
- **Archive step.** The archive step (decision 0278) changes the living specs under `openspec/specs/` after the conformance audit; the kernel has the trees before and after it.
- **Protected paths.** `.pumi/` is a protected path, so the reviewer identity in `.pumi/pumi.txtpb` and any change to `.pumi/workflows/full` are tasks for a person (decision 0470).

## Rough definition of done

A plan's head commit, pull request title and merge message start with the title its planning output gave and plan review passed, and the head commit names the plan on a `Plan:` line. The merge message and the pull request body hold the implementer's summary and Pumi's line naming each living spec the archive step changed. `Reviewed-by` is the identity the `forge` section gives for the approver, when it gives one, and the approver as Pumi knows them otherwise. Pumi's own configuration gives Michael's identity. The tests show each of these, and Pumi merges the change after Michael's approval, with CI green.
