<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [AMG-002] The merge decision reads head.state
The control plane SHALL project `head.state` from the output of the plan's last head state read that succeeded for the head commit that the decision's keys name, and leave it missing otherwise. The kernel SHALL name the plan's head commit in the keys of each merge decision. A core policy SHALL permit merge to the kernel, so that the invariants, among them the approved head, decide it.

#### Scenario: Up to date at the plan's tree
- **WHEN** the plan's last head state read reports its head commit up to date with the tree `t1`, and the merge is decided for the tree `t1` with VERIFY passed and no protected path changed
- **THEN** the merge is allowed, and its basis holds `head.state` with that value

#### Scenario: Behind the trunk
- **WHEN** the read reports the head commit not up to date
- **THEN** the merge is denied by `invariant.approved-head`, and the plan goes to `updating`, which brings it up to date with the trunk (trunk-update UPD-001)

#### Scenario: No read
- **WHEN** the merge is decided for a head commit that no head state read of the plan reported
- **THEN** `head.state` is missing and the merge is denied
