<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [AMG-003] The merge message and its trailers
The kernel SHALL give the merge's forge action a merge message whose parts each follow a blank line: the head commit's title, the plan's last implementation summary, the living specs line, if any (MSG-004), and one block of trailers, in order: the plan's `Signed-off-by`, if any, an `Assisted-by` for each harness and model that wrote code, a `Reviewed-by` for each person who approved the tree, `Pumi-Decision`, `Pumi-Tree`, `Pumi-Log-Head`, `Pumi-Mode` and `Pumi-Kernel`.

#### Scenario: The message of a merge
- **WHEN** the plan `a1` with the title `Adds X`, added with the sign-off `Jane <jane@example.com>`, whose implementing run of the harness `claude-code` and the model `m1` wrote its tree, and which `jane@example.com` approved, enters `merging` with a tree that changes no living spec, and the configuration gives no identity for `jane@example.com`
- **THEN** the merge message is `Adds X`, the summary, and the trailers `Signed-off-by: Jane <jane@example.com>`, `Assisted-by: claude-code (m1)`, `Reviewed-by: jane@example.com`, then the five `Pumi-` trailers, in that order

#### Scenario: No sign-off
- **WHEN** the plan was added without a sign-off
- **THEN** the trailers start with the `Assisted-by` trailers

#### Scenario: After the archive step
- **WHEN** the plan enters `merging` with an archived tree that changes `openspec/specs/a/spec.md` against its base tree
- **THEN** the merge message is the title, the summary, the line `Living specs changed by the archive step: openspec/specs/a/spec.md` and the trailers, each part after a blank line

### Requirement: [AMG-005] The pull request shows the merge message
The body of each push SHALL end with a section `## Merge commit message` that holds, in a fenced block, the merge message as it stands at the push, with `<set at merge>` as the value of one `Reviewed-by`, of `Pumi-Decision` and of `Pumi-Log-Head`, which only the approval and the merge decision give. A person thus sees the message before approving.

#### Scenario: The body of a push
- **WHEN** the plan `a1` with the title `Adds X` enters `pushing` with the tree `t1`
- **THEN** the push's body ends with `## Merge commit message` and a fenced block that holds the title `Adds X`, the summary, the plan's `Signed-off-by` and `Assisted-by` trailers, `Reviewed-by: <set at merge>`, `Pumi-Decision: <set at merge>`, `Pumi-Tree: t1`, `Pumi-Log-Head: <set at merge>`, `Pumi-Mode` and `Pumi-Kernel`
