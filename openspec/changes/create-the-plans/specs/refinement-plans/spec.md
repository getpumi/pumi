<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Purpose

When an epic's story holds, refinement turns each sub-narrative into a plan with its own change, and a person decides the order in which they run. Each change reaches its plan without a pull request of its own, and merges with the plan's work.

Agreed by Michael on 2026-11-28.

## ADDED Requirements

### Requirement: [PLN-001] One change per sub-narrative
When the check passes, the refinement plan SHALL run an agent invocation in the agent role under the model role `planner` that writes, in its result tree, one change for each sub-narrative, in `openspec/changes/<plan>/`, where `<plan>` is the name of the sub-narrative's plan. The change's `proposal.md` SHALL have a `## Narrative` section that holds the sub-narrative word for word, followed by an agreement line, and SHALL hold the epic narrative and the sub-narrative's `Intended difference:` paragraph when it has one; its `design.md` SHALL hold the background and the sub-narrative's rough definition of done. The invocation's task SHALL hold, from the handoff document that the log keeps, the epic narrative, the background and each sub-narrative with its title, its narrative, its rough definition of done and its `Intended difference:` paragraph or none, and the track and the person who handed the document over.

#### Scenario: An epic with three sub-narratives passes the check
- **WHEN** the check passes an epic with three sub-narratives
- **THEN** the refinement plan's result holds three changes, each with its sub-narrative as its narrative

#### Scenario: A sub-narrative with an intended difference
- **WHEN** one of the sub-narratives has an `Intended difference:` paragraph
- **THEN** that plan's change keeps the paragraph

#### Scenario: The invocation that writes the changes
- **WHEN** the check passes an epic
- **THEN** the refinement plan's next invocation asks for the model role `planner` in the agent role, and its task holds the epic narrative, the background, each sub-narrative with its parts, the track and the person who handed the document over

### Requirement: [PLN-002] A proposed order that a person confirms
The invocation that writes the changes SHALL report each plan with the title of its sub-narrative and the plans of the epic that it depends on, which is the proposed order. No plan of the epic SHALL be added before a person confirms the order, as proposed or changed, with `pumi confirm <refinement plan>`, which records the person's approval of the tree that the refinement plan's decisions are keyed to, in the same append as the plans.

#### Scenario: A person confirms the proposed order
- **WHEN** refinement proposes that plan B depends on plan A and the person runs `pumi confirm` with no change
- **THEN** plan A and plan B are added, plan B depending on plan A, and the log holds the person's approval

#### Scenario: A person changes the order
- **WHEN** refinement proposes that plan B depends on plan A and the person removes that dependency with `pumi confirm --depends-on B=`
- **THEN** the plans are added with the person's order

#### Scenario: No confirmation
- **WHEN** refinement has proposed an order and no person has confirmed it
- **THEN** no plan of the epic has been added and none has started

### Requirement: [PLN-003] Each plan is added with its change
For each plan, `plan.added` SHALL name the epic's track, the plans it depends on and a tree that holds only the plan's change folder, `openspec/changes/<plan>/`, with the files that the refinement plan's result tree has there. No plan SHALL depend on the refinement plan.

#### Scenario: The plans join the track
- **WHEN** the person confirms the order
- **THEN** the log holds one plan.added for each change, each in the epic's track with its change tree

#### Scenario: A change tree holds only the change folder
- **WHEN** the person confirms the order
- **THEN** each plan.added names a tree whose only path is `openspec/changes/<plan>/`, with the files of that folder in the refinement plan's result tree

#### Scenario: A plan that depends on the refinement plan
- **WHEN** a person adds a plan that depends on a refinement plan
- **THEN** the control plane refuses it, and the log is unchanged

### Requirement: [PLN-004] A plan starts with its change
When a plan that was added with a change tree starts, the kernel SHALL add the plan's change folder to the tree of the trunk, and that tree SHALL be the plan's base tree and the input tree of its first invocation, while the plan's base commit stays the trunk's commit. After a restart, the plan SHALL keep the base tree and the base commit of its first invocation.

#### Scenario: A plan starts after another merged
- **WHEN** a plan starts after a plan it depends on has merged
- **THEN** its first input tree and its base tree are the trunk's tree with that merge and its own change folder, and its base commit is the trunk's commit with that merge

#### Scenario: The trunk moves before a restart
- **WHEN** a plan with a change tree has started, the trunk moves, and pumi starts again
- **THEN** the plan's next invocation has the same base tree and base commit as its first

### Requirement: [PLN-005] Refined
After the plans are added, the refinement plan SHALL end in the final state refined, and it SHALL never merge.

#### Scenario: The refinement plan ends
- **WHEN** every plan of the epic has been added
- **THEN** the refinement plan is refined, and the log has no merge of it

### Requirement: [PLN-006] The proposal shown to the person
While a refinement plan waits for a person's confirmation, `pumi status` SHALL show each proposed plan with the title of its sub-narrative, the plans it depends on and the reason the invocation gave, and the command that confirms them.

#### Scenario: A person reads the proposal
- **WHEN** a refinement plan waits for confirmation and a person runs `pumi status`
- **THEN** the output shows each proposed plan with its sub-narrative's title, the plans it depends on or none, and its reason, followed by the `pumi confirm` command for the refinement plan

### Requirement: [PLN-007] A proposal that does not hold
`pumi confirm` SHALL refuse, name the reason, and append nothing, when the plan is not a refinement plan that waits for confirmation; when the proposal does not give exactly one plan for each sub-narrative; when a plan's name is not a change name of lowercase letters, digits and single hyphens, or names a plan that the log already has; when a dependency, as proposed or as the person changed it, is not another plan of the proposal, or the order has a cycle; or when a plan's change folder is missing from the result tree or does not hold the parts that PLN-001 names.

#### Scenario: A change that does not carry its sub-narrative
- **WHEN** a person runs `pumi confirm` and the `## Narrative` of one plan's proposal does not hold its sub-narrative word for word
- **THEN** the command refuses it, names that plan in the reason, and the log is unchanged

#### Scenario: An order with a cycle
- **WHEN** a person runs `pumi confirm` with changes to the order that make plan A depend on plan B and plan B on plan A
- **THEN** the command refuses it, names the cycle in the reason, and the log is unchanged

#### Scenario: A plan that is not a refinement plan
- **WHEN** a person runs `pumi confirm` on a plan that a handoff document did not add
- **THEN** the command refuses it, and the log is unchanged
