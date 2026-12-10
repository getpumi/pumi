<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## ADDED Requirements

### Requirement: [PLN-016] A plan added by hand with its change
`pumi add --change <commit>` SHALL name in `plan.added` a tree that holds only the plan's change folder, `openspec/changes/<plan>/`, with the files that the commit has there, and the commit MAY be one that only the clone has. `pumi add` SHALL refuse, and append nothing, when the commit does not have that folder or is not a commit of the clone. Without `--change`, `plan.added` SHALL name no change tree. A plan added with `--change` SHALL start as PLN-004 says.

#### Scenario: A change from a local commit
- **WHEN** a person runs `pumi add --track t --change <commit> p`, where the commit is only in the clone and holds `openspec/changes/p/`
- **THEN** the log holds a plan.added of p whose change tree holds only `openspec/changes/p/` with that commit's files

#### Scenario: A commit with no change folder
- **WHEN** the commit has no `openspec/changes/p/`, or the clone has no such commit
- **THEN** `pumi add` fails with a message that names the commit and the folder, and the log is unchanged

#### Scenario: No change
- **WHEN** a person runs `pumi add --track t p`
- **THEN** the plan.added of p names no change tree
