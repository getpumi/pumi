<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## ADDED Requirements

### Requirement: [PLN-016] A plan added by hand with its change
`pumi add --change <commit>` SHALL name in `plan.added` a tree that holds only `openspec/changes/<plan>/` with the commit's files there, and the commit MAY be one that only the clone has. It SHALL refuse, and append nothing, when the clone has no such commit or folder, or the plan's name is not a change name. Without `--change`, `plan.added` SHALL name no change tree. Such a plan SHALL start as PLN-004 says.

#### Scenario: A change from a local commit
- **WHEN** a person runs `pumi add --track t --change <commit> p`, where the commit is only in the clone and holds `openspec/changes/p/`
- **THEN** the log holds a plan.added of p whose change tree holds only `openspec/changes/p/` with that commit's files

#### Scenario: A commit with no change folder
- **WHEN** the commit has no `openspec/changes/p/`, or the clone has no such commit
- **THEN** `pumi add` fails with a message that names the commit and the folder, and the log is unchanged

#### Scenario: A plan name that is not a change name
- **WHEN** a person runs `pumi add --track t --change <commit> a/b`, or with the plan `p/` or `P`
- **THEN** `pumi add` fails, and the log is unchanged

#### Scenario: No change
- **WHEN** a person runs `pumi add --track t p`
- **THEN** the plan.added of p names no change tree
