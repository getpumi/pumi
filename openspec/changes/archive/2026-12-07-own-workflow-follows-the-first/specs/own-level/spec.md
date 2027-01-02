<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [OWN-003] Pumi's own full workflow
The workflow that `.pumi/pumi.txtpb` names (OWF-004) SHALL be the first workflow up to merge approval as OWF-002 derives it, with Pumi's own task texts (OWF-003), ending in a final state `done` that does not mark the plan merged. The file SHALL name its programs, roles and grants, and its plan and review tasks SHALL treat commands as PGR-001 and PGR-010 say.

#### Scenario: The states of the first workflow
- **WHEN** Pumi's own full workflow and the first workflow are loaded
- **THEN** each state of the first workflow before `ready-to-merge` is in Pumi's own workflow with the same gate, invocation and transitions, a target `ready-to-merge` read as `done`, and Pumi's own workflow has no other state but `done`

#### Scenario: After merge approval
- **WHEN** the mergeApproval gate passes a plan in Pumi's own `awaiting-approval` state
- **THEN** the plan moves to `done`, which is final and does not mark the plan merged

#### Scenario: Programs, roles and grants
- **WHEN** pumi reads `.pumi/pumi.txtpb` with Pumi's own full workflow
- **THEN** it names a program for `spec`, `checks` and `metrics`, and a model role and a grant for each model role of the workflow

#### Scenario: The commands in the tasks
- **WHEN** the tasks `plan` and `review-plan` of Pumi's own full workflow are read
- **THEN** they are the texts of `.pumi/workflows/full/plan.md` and `.pumi/workflows/full/review-plan.md`, the plan task asks for the commands with a reason and a task as PGR-001 says, and the review task tells the reviewer to fail a command with no reason, no task or that is broader than needed, as PGR-010 says
