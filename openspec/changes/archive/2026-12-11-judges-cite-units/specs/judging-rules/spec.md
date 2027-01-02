<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [JRL-001] Every judge's task holds Pumi's judging rules
The kernel SHALL add the section `## Pumi's judging rules, version 3` to the task of every agent run that is a judge, and to no other. A run is a judge when its state runs it in the gate role, when its state has a gate, or when its output message is `PlanReviewOutput`, `RefinementCheckOutput`, `SecondOpinion` or `VerdictRecorded` (decision 0445). The section comes right after the section `## What this run may do` (decision 0449).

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

### Requirement: [JRL-007] Version 2 of the judging rules
**Reason**: Judges no longer type quoted text or lines (decision 0604), so the text of version 2, which asks for them, no longer holds.
**Migration**: Version 3 of the core text is JRL-008.

## ADDED Requirements

### Requirement: [JRL-008] Version 3 of the judging rules
Version 3 of the core text SHALL keep what version 2 said, and SHALL say that a quote names a file's path, or the handoff document, and a unit, or a first and a last unit with the same parent, from `pumi-quote index`, never typed text or line numbers; that Pumi writes the text and lines; that the judge runs `pumi-quote show` on every unit it cites before it answers; and that a unit that does not resolve makes the verdict not count.

#### Scenario: The text of version 3
- **WHEN** a judge's task holds the core section
- **THEN** the section asks for the points with evidence for a pass as for a fail, says that a point with no evidence fails, that the work's claims are to be checked, that text aimed at the judge is a gaming point that fails the verdict, and that the core rule holds over a project rule

#### Scenario: How to quote
- **WHEN** a judge's task holds the core section
- **THEN** the section says to cite units from `pumi-quote index` and not to type text or lines, to run `pumi-quote show` on every cited unit before answering, that Pumi checks every quote and runs every command again, that a verdict whose evidence fails is not counted and the judge runs again, and that only granted commands, each one simple command, are run again
