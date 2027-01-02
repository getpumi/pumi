<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [OWF-004] Pumi's own configuration names it
Pumi's own configuration file, `.pumi/pumi.txtpb`, SHALL name `first_workflow` with the tasks `workflows/full` and without `until_merge_approval`, so that Pumi's own runs go on to the merge, and `.pumi/workflows/full/` SHALL hold only Pumi's own task texts, with no workflow file. The spec-only workflow, `.pumi/workflows/spec/workflow.txtpb` (decision 0288), stays a workflow file of its own.

#### Scenario: Pumi's own configuration
- **WHEN** pumi reads `.pumi/pumi.txtpb`
- **THEN** it names no `workflow`, and its `first_workflow` sets the tasks `workflows/full` and does not set `until_merge_approval`

#### Scenario: Pumi's own task texts
- **WHEN** the files of `.pumi/workflows/full/` are listed
- **THEN** each is a file `<task>.md` of a task that an agent run of Pumi's own workflow starts, and none is a workflow file
