<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## ADDED Requirements

### Requirement: [OMG-004] Pumi's own configuration publishes the maintainer's identity
Pumi's own configuration SHALL map, in `forge.identities`, the maintainer's login `WalkingDisaster` to `WalkingDisaster <215039+WalkingDisaster@users.noreply.github.com>`, so that the `Reviewed-by` of each merge that the maintainer approves names that identity (merge-message MSG-005 and MSG-006, decision 0589).

#### Scenario: The identity
- **WHEN** pumi reads `.pumi/pumi.txtpb`
- **THEN** its `forge` section maps the reviewer `WalkingDisaster` to `215039+WalkingDisaster@users.noreply.github.com` and gives `WalkingDisaster` the identity `WalkingDisaster <215039+WalkingDisaster@users.noreply.github.com>`

#### Scenario: The maintainer's merge
- **WHEN** with the kernel configuration that pumi takes from `.pumi/pumi.txtpb`, a plan that `215039+WalkingDisaster@users.noreply.github.com` approved enters `merging`
- **THEN** its merge message has `Reviewed-by: WalkingDisaster <215039+WalkingDisaster@users.noreply.github.com>`

### Requirement: [OMG-005] Pumi merges this change after the maintainer's approval
Pumi SHALL merge this change, run with `.pumi/pumi.txtpb`, after the maintainer's `pumi approve`, with each CI job that Pumi's own level requires read passed from the forge for the merged head commit. A person makes the run and shows it on the change's issue.

#### Scenario: The shown merge
- **WHEN** a person adds this change with `pumi add --signoff`, runs `pumi run --config .pumi/pumi.txtpb` in a clone of getpumi/pumi with `PUMI_GITHUB_TOKEN` set, and approves the tree with `pumi approve`
- **THEN** the plan's last state is `merged`, and its log holds a check.ingested passed from the forge for each required check for the merged head commit and a merge.performed of the plan
