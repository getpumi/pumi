# own-level Specification

## Purpose

Pumi's own changes go through every check at the self-development level, and the default level ships with Pumi.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Requirements

### Requirement: [OWN-001] Pumi's own configuration names its level
Pumi's own configuration file, `.pumi/pumi.txtpb`, SHALL name a lock and SHALL have no `settings` section. The lock SHALL pin the public set that the release bundles and a set of Pumi's own, and SHALL choose that set's profile `self-development`. The level SHALL load from the lock and the set's files as a commit of the trunk holds them.

#### Scenario: Pumi's own level loads
- **WHEN** a clone's trunk holds the lock that `.pumi/pumi.txtpb` names and the files of the sets it pins, as the repository holds them, and pumi reads `.pumi/pumi.txtpb` there
- **THEN** the level loads, its lock chooses the profile `self-development` of a set that is not `public`, and its policies begin with the public set's

#### Scenario: No settings section
- **WHEN** pumi reads `.pumi/pumi.txtpb`
- **THEN** the file names a lock and has no `settings` section

### Requirement: [OWN-002] Every gate has its attempts at both levels
For a run whose lock chooses the public set's profile `default`, and for Pumi's own level, each gate of the schema but `confirmation` that a state decides in the first workflow, in Pumi's own full workflow or in the refinement workflow SHALL have maxAttempts above 0, and so SHALL the retry of an invocation in doubt, so that no gate is denied for want of a setting.

#### Scenario: The gates of the three workflows
- **WHEN** each level is loaded and the gates of the states of the three workflows are read
- **THEN** each such gate but `confirmation`, and in-doubt, has maxAttempts above 0 at both levels

### Requirement: [OWN-003] Pumi's own full workflow
The workflow that `.pumi/pumi.txtpb` names (OWF-004) SHALL be the first workflow up to merge approval as OWF-002 derives it, with Pumi's own task texts (OWF-003), ending in a final state `done` that does not mark the plan merged. The file SHALL name its programs, roles and grants, and its plan and review tasks SHALL treat commands as PGR-001 and PGR-010 say.

#### Scenario: The states of the first workflow
- **WHEN** Pumi's own full workflow and the first workflow are loaded
- **THEN** each state of the first workflow before `ready-to-merge` is in Pumi's own workflow with the same gate, invocation and transitions, a target `ready-to-merge` read as `done`, and Pumi's own workflow has no other state but `done`

#### Scenario: After merge approval
- **WHEN** the mergeApproval gate passes a plan in Pumi's own `awaiting-approval` state
- **THEN** the plan moves to `done`, which is final and does not mark the plan merged

#### Scenario: Programs, roles and grants
- **WHEN** pumi reads `.pumi/pumi.txtpb` with Pumi's own full workflow
- **THEN** it names a program for `spec`, `checks` and `metrics`, and a model role and a grant for each model role of the workflow

#### Scenario: The commands in the tasks
- **WHEN** the tasks `plan` and `review-plan` of Pumi's own full workflow are read
- **THEN** they are the texts of `.pumi/workflows/full/plan.md` and `.pumi/workflows/full/review-plan.md`, the plan task asks for the commands with a reason and a task as PGR-001 says, and the review task tells the reviewer to fail a command with no reason, no task or that is broader than needed, as PGR-010 says

### Requirement: [OWN-004] The door, spec, plan review and refinement check at both levels
For a run whose lock chooses the public set's profile `default` and for Pumi's own level, the door, spec and refinementCheck gates SHALL pass a tree that their check passes and deny one it fails, and a plan review that fails the plan SHALL deny planReview with no warning. Pumi's own level SHALL set the response of planReview and conformance to enforce, so that a failure after their attempts goes to arbitration, and SHALL warn the scope gate (decision 0493).

#### Scenario: The default level
- **WHEN** the lock chooses the public set's profile `default`, and in turn the narratives, the spec and the refinement check pass and fail, and a plan review passes and fails the plan
- **THEN** the door, spec, refinementCheck and planReview gates each pass the first and deny the second, with no warning

#### Scenario: Pumi's own level
- **WHEN** pumi reads `.pumi/pumi.txtpb`, and in turn the same facts are given
- **THEN** the door, spec, refinementCheck and planReview gates each pass the first and deny the second, with no warning

#### Scenario: Pumi's own responses
- **WHEN** pumi reads the level of `.pumi/pumi.txtpb`
- **THEN** the responses of planReview and conformance enforce, and the response of scope warns

### Requirement: [OWN-005] One of Pumi's own changes runs the full workflow
One of Pumi's own changes SHALL run with `.pumi/pumi.txtpb` at the self-development level through Pumi's own full workflow, in a clone whose trunk holds the level, from the door to a person's merge approval, and the pull request that brings the level SHALL show the run.

#### Scenario: A shown run
- **WHEN** a person adds one of Pumi's own changes with `pumi add --signoff` and runs `pumi run --config .pumi/pumi.txtpb` in a clone whose trunk holds this change
- **THEN** the plan goes through the checking, scope, budgets, dco, outside checks and conformance audit states and waits in `awaiting-approval`, and after the person's `pumi approve` ends in `done`
