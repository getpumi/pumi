<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Purpose

Before any plan exists, a model that was not in the grooming conversation reads the epic's narratives for their spirit and confirms that they can be used. It sends the epic back only when they cannot, with findings that show why.

Agreed by Michael on 2026-11-28.

## ADDED Requirements

### Requirement: [NCK-001] The check reads the narratives for their spirit
The refinement plan SHALL run an agent task that reads the handoff document and judges whether each sub-narrative is consistent with the epic narrative and whether together they serve all of its purpose, reading for the spirit of the epic and not as instructions.

#### Scenario: Added detail in the spirit of the epic
- **WHEN** a sub-narrative adds a detail that the epic narrative does not mention and that does not contradict it
- **THEN** the check does not send the epic back for it

### Requirement: [NCK-002] Reasons to send an epic back
The check SHALL send an epic back only for a contradiction, a gap in the epic narrative's purpose, or a sub-narrative that serves a goal outside the epic, and each such finding SHALL quote the parts involved and say what a plan could not do because of them.

#### Scenario: A contradiction
- **WHEN** a sub-narrative says plans start without waiting for a person and the epic narrative says a person confirms the order before any plan starts
- **THEN** the check sends the epic back with a finding that quotes both parts

#### Scenario: A gap
- **WHEN** no sub-narrative serves a part of the epic narrative's purpose
- **THEN** the check sends the epic back with a finding that quotes that part

### Requirement: [NCK-003] Notes for planning
The check SHALL report everything else it notices as notes for planning, and the notes SHALL NOT change its verdict.

#### Scenario: A consistent epic with notes
- **WHEN** the check finds no reason to send back but notices an undefined term
- **THEN** the epic passes and the term is reported as a note

### Requirement: [NCK-004] A difference marked as intended
A difference between a sub-narrative and the epic narrative that the sub-narrative's `Intended difference:` paragraph names SHALL NOT be a reason to send the epic back.

#### Scenario: A marked difference
- **WHEN** a sub-narrative contradicts the epic narrative and its `Intended difference:` paragraph names that difference
- **THEN** the check does not send the epic back for it

### Requirement: [NCK-005] Sent back
When the check sends an epic back, the refinement plan SHALL end in the final state sent back, and a person SHALL be able to read the findings.

#### Scenario: An epic is sent back
- **WHEN** the check sends an epic back
- **THEN** the refinement plan ends as sent back, no other plan is added, and a person can read the findings
