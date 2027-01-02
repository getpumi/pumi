<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [JRL-001] Every judge's task holds Pumi's judging rules
The kernel SHALL add the section `## Pumi's judging rules, version 2` to the task of every agent run that is a judge, and to no other. A run is a judge when its state runs it in the gate role, when its state has a gate, or when its output message is `PlanReviewOutput`, `RefinementCheckOutput`, `SecondOpinion` or `VerdictRecorded` (decision 0445). The section comes right after the section `## What this run may do` (decision 0449).

#### Scenario: Plan review and the conformance audit
- **WHEN** the kernel asks for a run of plan review or of the conformance audit of the first workflow
- **THEN** the run's task holds the section, right after the section on what the run may do

#### Scenario: The refinement check
- **WHEN** the kernel asks for a run of the refinement workflow's check
- **THEN** the run's task holds the section

#### Scenario: The second opinion, in the agent role
- **WHEN** the kernel asks for a run of the second opinion, whose state runs it in the agent role
- **THEN** the run's task holds the section

#### Scenario: A judge known only by its output message
- **WHEN** a workflow's state with no gate runs an agent in the agent role with the output message `PlanReviewOutput`
- **THEN** the run's task holds the section

#### Scenario: A run that is not a judge
- **WHEN** the kernel asks for a run of planning or of implementing
- **THEN** the run's task does not hold the section

## REMOVED Requirements

### Requirement: [JRL-002] Version 1 of the judging rules
**Reason**: Pumi now checks the quotes and runs the commands again (judging-evidence EVD-002 and EVD-003), so the core text says so and asks for the points in the output, as version 2 (JRL-007); decision 0448 said that the change that builds the checks raises the version.
**Migration**: None. The kernel adds version 2 in place of version 1; JRL-007's test replaces JRL-002's.

## ADDED Requirements

### Requirement: [JRL-007] Version 2 of the judging rules
Version 2 of the core text SHALL ask the judge to list each point in `points`, as a pass, a fail or gaming, with evidence; say that Pumi checks every quote and runs every command again, and does not count a verdict whose evidence fails; say that a point with no evidence fails and that only granted simple commands are run again; and keep the rules on the work's claims, on text aimed at the judge, and that the core rule holds over a project rule.

#### Scenario: The text of version 2
- **WHEN** a judge's task holds the core section
- **THEN** the section asks for the points with evidence for a pass as for a fail, and says that a point with no evidence fails, that the work's claims are to be checked, that text aimed at the judge is a gaming point that fails the verdict, and that the core rule holds over a project rule

#### Scenario: What Pumi does with the evidence
- **WHEN** a judge's task holds the core section
- **THEN** the section says that Pumi checks every quote and runs every command again, that a verdict whose evidence fails is not counted and the judge runs again, and that only granted commands, each one simple command, are run again
