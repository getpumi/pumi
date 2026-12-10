# refinement-plans Specification

## Purpose

When an epic's story holds, refinement turns each sub-narrative into a plan with its own change, and a person decides the order in which they run. Each change reaches its plan without a pull request of its own, and merges with the plan's work.

Agreed by Michael on 2026-11-28.

## Requirements

### Requirement: [PLN-001] One change per sub-narrative
When the check passes, the refinement plan SHALL run an agent invocation in the agent role under the model role `planner` that writes, in its result tree, one change for each sub-narrative, in `openspec/changes/<plan>/`, where `<plan>` is the name of the sub-narrative's plan.

#### Scenario: An epic with three sub-narratives passes the check
- **WHEN** the check passes an epic with three sub-narratives
- **THEN** the refinement plan's result holds three changes, each with its sub-narrative as its narrative

#### Scenario: The invocation that writes the changes
- **WHEN** the check passes an epic
- **THEN** the refinement plan's next invocation asks for the model role `planner` in the agent role

### Requirement: [PLN-008] The parts of a written change
Each written change's `proposal.md` SHALL have a `## Narrative` section that holds the sub-narrative word for word, followed by the agreement line that the task of the writing gives (PLN-013), and SHALL hold the epic narrative and the sub-narrative's `Intended difference:` paragraph when it has one. Its `design.md` SHALL hold the background and the sub-narrative's rough definition of done.

#### Scenario: A sub-narrative with an intended difference
- **WHEN** one of the sub-narratives has an `Intended difference:` paragraph
- **THEN** that plan's change keeps the paragraph

#### Scenario: A change that passes its door check
- **WHEN** a written change has these parts and no spec delta
- **THEN** the door check of the plan that starts from it passes

### Requirement: [PLN-009] The task of the writing
The task of the invocation that writes the changes SHALL hold, from the handoff document that the log keeps, the epic narrative, the background, the track, the person who handed the document over, and each sub-narrative with its title, its narrative, its rough definition of done and its `Intended difference:` paragraph or none.

#### Scenario: The task holds the handoff document's parts
- **WHEN** the check passes an epic whose second sub-narrative has an `Intended difference:` paragraph
- **THEN** the task of the writing holds the epic narrative, the background, each sub-narrative with its parts, including that paragraph, the track and the person who handed the document over

### Requirement: [PLN-013] The agreement line of the written changes
The task of the writing SHALL give the agreement line `Agreed by <person> on <date>.`, where `<person>` is the person that the source of the refinement plan's `plan.added` names and `<date>` is the UTC date, as YYYY-MM-DD, on which `pumi refine` handed the document over, as `plan.added` keeps it.

#### Scenario: The agreement line
- **WHEN** person@example.com hands over a document with `pumi refine` on 2026-11-30 UTC and the check passes the epic
- **THEN** the task of the writing gives the agreement line `Agreed by person@example.com on 2026-11-30.`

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

### Requirement: [PLN-007] Confirming only a waiting refinement plan
`pumi confirm` SHALL refuse, name the reason, and append nothing, when the plan it names is not a refinement plan that waits for confirmation, or when the proposal does not give exactly one plan for each sub-narrative.

#### Scenario: A plan that is not a refinement plan
- **WHEN** a person runs `pumi confirm` on a plan that a handoff document did not add
- **THEN** the command refuses it, and the log is unchanged

#### Scenario: A refinement plan that is still checking
- **WHEN** a person runs `pumi confirm` on a refinement plan whose check has not passed
- **THEN** the command refuses it, says that the plan does not wait for confirmation, and the log is unchanged

#### Scenario: A proposal that leaves out a sub-narrative
- **WHEN** a person runs `pumi confirm` and the proposal gives no plan for one sub-narrative
- **THEN** the command refuses it, names that sub-narrative in the reason, and the log is unchanged

### Requirement: [PLN-010] The names of the proposed plans
`pumi confirm` SHALL refuse, name the plan, and append nothing, when a proposed plan's name is not a change name of lowercase letters, digits and single hyphens, or names a plan that the log already has.

#### Scenario: A name that is not a change name
- **WHEN** a person runs `pumi confirm` and the proposal names a plan `Add_Plans`
- **THEN** the command refuses it, names `Add_Plans` in the reason, and the log is unchanged

#### Scenario: A name that the log already has
- **WHEN** a person runs `pumi confirm` and the proposal names a plan that the log already has
- **THEN** the command refuses it, names that plan in the reason, and the log is unchanged

### Requirement: [PLN-011] The confirmed order
`pumi confirm` SHALL refuse, name the reason, and append nothing, when a dependency, as proposed or as the person changed it, is not another plan of the proposal, or when the order has a cycle.

#### Scenario: An order with a cycle
- **WHEN** a person runs `pumi confirm` with changes to the order that make plan A depend on plan B and plan B on plan A
- **THEN** the command refuses it, names the cycle in the reason, and the log is unchanged

#### Scenario: A dependency that is not a plan of the proposal
- **WHEN** a person runs `pumi confirm --depends-on B=Z` and Z is not a plan of the proposal
- **THEN** the command refuses it, names Z in the reason, and the log is unchanged

### Requirement: [PLN-012] The written changes that are confirmed
`pumi confirm` SHALL refuse, name the plan, and append nothing, when a plan's change folder is missing from the refinement plan's result tree or does not hold the parts that PLN-008 names.

#### Scenario: A change that does not carry its sub-narrative
- **WHEN** a person runs `pumi confirm` and the `## Narrative` of one plan's proposal does not hold its sub-narrative word for word
- **THEN** the command refuses it, names that plan in the reason, and the log is unchanged

#### Scenario: A change with another agreement line
- **WHEN** a person runs `pumi confirm` and the `## Narrative` of one plan's proposal ends with an agreement line other than the one that the task of the writing gave
- **THEN** the command refuses it, names that plan in the reason, and the log is unchanged

#### Scenario: A missing change folder
- **WHEN** a person runs `pumi confirm` and the refinement plan's result tree has no change folder for one proposed plan
- **THEN** the command refuses it, names that plan in the reason, and the log is unchanged

### Requirement: [PLN-014] The Why and What Changes of a written change
The task of the writing SHALL ask that each written change's `proposal.md` hold, after the parts that PLN-008 names, a `## Why` section of one paragraph that gives the sub-narrative's purpose, and a `## What Changes` section of a few bullets drawn from the sub-narrative and its rough definition of done. These are the two sections that OpenSpec requires of a proposal.

#### Scenario: The task asks for both sections
- **WHEN** the check passes an epic and the refinement plan writes its changes
- **THEN** the task of the writing asks for a `## Why` section of one paragraph and a `## What Changes` section in each `proposal.md`, after the narrative, the epic narrative and the intended difference

#### Scenario: A written change with both sections
- **WHEN** the writing writes a change whose proposal holds the parts that PLN-008 names, a `## Why` paragraph and a `## What Changes` with bullets
- **THEN** `pumi confirm` adds the plan with that change

### Requirement: [PLN-015] Confirming only a change with Why and What Changes
`pumi confirm` SHALL refuse, name the plan and the section, and append nothing, when a written change's `proposal.md` has no `## Why` or no `## What Changes` section, or when either holds nothing but white space. It SHALL NOT refuse a `## Why` for its length, which OpenSpec's spec check does not limit.

#### Scenario: A proposal without Why
- **WHEN** a person runs `pumi confirm` and one plan's proposal has no `## Why` section
- **THEN** the command refuses it, names that plan and `## Why` in the reason, and the log is unchanged

#### Scenario: A proposal without What Changes
- **WHEN** a person runs `pumi confirm` and one plan's proposal has no `## What Changes` section
- **THEN** the command refuses it, names that plan and `## What Changes` in the reason, and the log is unchanged

#### Scenario: An empty What Changes
- **WHEN** a person runs `pumi confirm` and one plan's proposal has a `## What Changes` heading with nothing under it but white space
- **THEN** the command refuses it, names that plan and `## What Changes` in the reason, and the log is unchanged

#### Scenario: An empty Why
- **WHEN** a person runs `pumi confirm` and one plan's proposal has a `## Why` heading with nothing under it but white space
- **THEN** the command refuses it, names that plan and `## Why` in the reason, and the log is unchanged

#### Scenario: A Why of any length
- **WHEN** a person runs `pumi confirm` and one plan's `## Why` holds 6 characters, and the other's holds 5,000 characters with white space before and after them
- **THEN** the command adds both plans, as PLN-002 and PLN-003 say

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
