<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [PUL-003] The title and the body of the pull request
The kernel SHALL give the push the title, the first line of the message of the plan's head commit, which is the plan's title, and the body: the summary of the plan's last implementation output that asks for nothing, then the living specs line, if any (MSG-004), then, when that output lists follow-ups, a section `## Proposed follow-up` with each follow-up's work and reason (decision 0092). With no follow-ups the body SHALL have no such section.

#### Scenario: Follow-ups
- **WHEN** the plan `a1` with the title `Adds X` enters `pushing` and its last implementation output has the summary `Adds X.` and the follow-up `Rename Y` with the reason `another topic`
- **THEN** the push's title is `Adds X` and its body is `Adds X.`, then the section `## Proposed follow-up` with an item that names `Rename Y` and `another topic`

#### Scenario: No follow-ups
- **WHEN** the plan's last implementation output has a summary and no follow-ups
- **THEN** the push's body is the summary alone

#### Scenario: A later implementation output
- **WHEN** a later implementing run's output has another summary and no follow-ups, and the plan enters `pushing` again
- **THEN** the push's body is the later summary, without the earlier follow-ups

#### Scenario: After the archive step
- **WHEN** the plan enters `archived-pushing` with a tree that changes `openspec/specs/a/spec.md` against its base tree, and its last implementation output has the summary `Adds X.` and the follow-up `Rename Y`
- **THEN** the push's body is `Adds X.`, the line `Living specs changed by the archive step: openspec/specs/a/spec.md`, then the section `## Proposed follow-up`, each after a blank line
