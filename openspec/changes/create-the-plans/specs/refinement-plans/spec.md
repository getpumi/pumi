<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Purpose

When an epic's story holds, refinement turns each sub-narrative into a plan with its own change, and a person decides the order in which they run. Each change reaches its plan without a pull request of its own, and merges with the plan's work.

Agreed by Michael on 2026-11-28.

## ADDED Requirements

### Requirement: [PLN-001] One change per sub-narrative
When the check passes, the refinement plan SHALL write one change for each sub-narrative, whose narrative is the sub-narrative and which carries the epic narrative, the background, the sub-narrative's rough definition of done and its `Intended difference:` paragraph when it has one.

#### Scenario: An epic with three sub-narratives passes the check
- **WHEN** the check passes an epic with three sub-narratives
- **THEN** the refinement plan's result holds three changes, each with its sub-narrative as its narrative

#### Scenario: A sub-narrative with an intended difference
- **WHEN** one of the sub-narratives has an `Intended difference:` paragraph
- **THEN** that plan's change keeps the paragraph

### Requirement: [PLN-002] A proposed order that a person confirms
The refinement plan SHALL propose the order of the plans as the plans each one depends on, and no plan SHALL be added before a person confirms the order or changes it.

#### Scenario: A person changes the order
- **WHEN** refinement proposes that plan B depends on plan A and the person removes that dependency
- **THEN** the plans are added with the person's order

#### Scenario: No confirmation
- **WHEN** refinement has proposed an order and no person has confirmed it
- **THEN** no plan of the epic has been added and none has started

### Requirement: [PLN-003] Each plan is added with its change
For each plan, `plan.added` SHALL name the epic's track, the plans it depends on and a tree that holds only the plan's change folder. No plan SHALL depend on the refinement plan.

#### Scenario: The plans join the track
- **WHEN** the person confirms the order
- **THEN** the log holds one plan.added for each change, each in the epic's track with its change tree

### Requirement: [PLN-004] A plan starts with its change
When a plan starts, the kernel SHALL add the plan's change folder to the tree of the trunk, and that tree SHALL be the plan's first input tree, while the plan's base tree and base commit stay the trunk's.

#### Scenario: A plan starts after another merged
- **WHEN** a plan starts after a plan it depends on has merged
- **THEN** its first input tree is the trunk's tree with that merge and its own change folder

### Requirement: [PLN-005] Refined
After the plans are added, the refinement plan SHALL end in the final state refined, and it SHALL never merge.

#### Scenario: The refinement plan ends
- **WHEN** every plan of the epic has been added
- **THEN** the refinement plan is refined and has no pull request
