<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [GRD-007] An update refuses what is not a well-formed merge
The update of the trunk SHALL fail when the update's trunk commit or tree is not an object name, when the head commit has other than one parent, when the trunk's history back to the base is not all there, and when git merge-tree's conflicted file info is malformed. A conflict on a path with a newline, or whose merged file is not a blob, SHALL have no markers.

#### Scenario: Names that are not object names
- **WHEN** the update's output gives a trunk commit, or a trunk tree, that is not an object name
- **THEN** the update fails with an error that names it

#### Scenario: A head commit with two parents
- **WHEN** the head commit is a merge commit
- **THEN** the update fails with an error that says it has no single parent

#### Scenario: Malformed conflicted file info
- **WHEN** an entry of the conflicted file info has no tab or other than three fields before it
- **THEN** the parse fails with an error that holds the entry

#### Scenario: Conflicts that cannot have markers
- **WHEN** a conflict's path holds a newline, or its merged file is a tree
- **THEN** the conflict has no markers and git cat-file is not asked for that path
