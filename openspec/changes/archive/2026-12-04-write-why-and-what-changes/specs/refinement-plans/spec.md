<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## ADDED Requirements

### Requirement: [PLN-014] The Why and What Changes of a written change
The task of the writing SHALL ask that each written change's `proposal.md` hold, after the parts that PLN-008 names, a `## Why` section of one paragraph that gives the sub-narrative's purpose in 50 to 1,000 characters, and a `## What Changes` section of a few bullets drawn from the sub-narrative and its rough definition of done. These are the two sections that OpenSpec's strict validation requires of a proposal.

#### Scenario: The task asks for both sections
- **WHEN** the check passes an epic and the refinement plan writes its changes
- **THEN** the task of the writing asks for a `## Why` section of 50 to 1,000 characters and a `## What Changes` section in each `proposal.md`, after the narrative, the epic narrative and the intended difference

#### Scenario: A written change with both sections
- **WHEN** the writing writes a change whose proposal holds the parts that PLN-008 names, a `## Why` of 50 to 1,000 characters and a `## What Changes` with bullets
- **THEN** `pumi confirm` adds the plan with that change

### Requirement: [PLN-015] Confirming only a change with Why and What Changes
`pumi confirm` SHALL refuse, name the plan and the section, and append nothing, when a written change's `proposal.md` has no `## Why` or no `## What Changes` section, when either is empty, or when its `## Why` holds fewer than 50 or more than 1,000 characters, counted as Unicode characters after the white space at its start and end is trimmed.

#### Scenario: A proposal without Why
- **WHEN** a person runs `pumi confirm` and one plan's proposal has no `## Why` section
- **THEN** the command refuses it, names that plan and `## Why` in the reason, and the log is unchanged

#### Scenario: A proposal without What Changes
- **WHEN** a person runs `pumi confirm` and one plan's proposal has no `## What Changes` section
- **THEN** the command refuses it, names that plan and `## What Changes` in the reason, and the log is unchanged

#### Scenario: An empty What Changes
- **WHEN** a person runs `pumi confirm` and one plan's proposal has a `## What Changes` heading with nothing under it but white space
- **THEN** the command refuses it, names that plan and `## What Changes` in the reason, and the log is unchanged

#### Scenario: A Why that is too short
- **WHEN** a person runs `pumi confirm` and one plan's `## Why` holds 49 characters, or 25 two-byte characters such as `é`, which are 50 bytes
- **THEN** the command refuses it, names that plan and `## Why` in the reason, and the log is unchanged

#### Scenario: A Why that is too long
- **WHEN** a person runs `pumi confirm` and one plan's `## Why` holds 1,001 characters
- **THEN** the command refuses it, names that plan and `## Why` in the reason, and the log is unchanged

#### Scenario: A Why at either bound
- **WHEN** a person runs `pumi confirm` and one plan's `## Why` holds 50 two-byte characters, and the other's holds 1,000 characters with white space before and after them
- **THEN** the command adds both plans, as PLN-002 and PLN-003 say
