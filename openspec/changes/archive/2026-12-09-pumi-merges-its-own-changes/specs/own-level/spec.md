<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [OWN-003] Pumi's own full workflow
The workflow that `.pumi/pumi.txtpb` names (OWF-004) SHALL be the whole first workflow of the running `pumi`, up to and including the merge, with Pumi's own task texts (OWF-003). The file SHALL name its programs, roles and grants, and its plan and review tasks SHALL treat commands as PGR-001 and PGR-010 say.

#### Scenario: The states of the first workflow
- **WHEN** Pumi's own full workflow and the first workflow are loaded
- **THEN** Pumi's own workflow has every state and transition of the first workflow, unchanged, among them `ready-to-merge`, `merging` and `merged`, and no state `done`

#### Scenario: After merge approval
- **WHEN** the mergeApproval gate passes a plan in Pumi's own `awaiting-approval` state
- **THEN** the plan moves to `ready-to-merge`

#### Scenario: Programs, roles and grants
- **WHEN** pumi reads `.pumi/pumi.txtpb` with Pumi's own full workflow
- **THEN** it names a program for `spec`, `checks` and `metrics`, a forge adapter, and a model role and a grant for each model role of the workflow

#### Scenario: The commands in the tasks
- **WHEN** the tasks `plan` and `review-plan` of Pumi's own full workflow are read
- **THEN** they are the texts of `.pumi/workflows/full/plan.md` and `.pumi/workflows/full/review-plan.md`, the plan task asks for the commands with a reason and a task as PGR-001 says, and the review task tells the reviewer to fail a command with no reason, no task or that is broader than needed, as PGR-010 says

## REMOVED Requirements

### Requirement: [OWN-005] One of Pumi's own changes runs the full workflow
**Reason**: Its shown run ended in `done` after merge approval, and Pumi's own full workflow now goes on to the merge (OWN-003), so its scenario no longer holds.
**Migration**: The shown run of one of Pumi's own changes through the merge is own-merge OMG-003.
