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
The workflow that `.pumi/pumi.txtpb` names (OWF-004) SHALL be the whole first workflow of the running `pumi`, up to and including the merge, with Pumi's own task texts (OWF-003). The file SHALL name its programs, roles and grants, and its plan and review tasks SHALL treat commands as PGR-001 and PGR-010 say.

#### Scenario: The states of the first workflow
- **WHEN** Pumi's own full workflow and the first workflow are loaded
- **THEN** Pumi's own workflow has every state and transition of the first workflow, unchanged, among them `ready-to-merge`, `merging` and `merged`, and no state `done`

#### Scenario: After merge approval
- **WHEN** the mergeApproval gate passes a plan in Pumi's own `awaiting-approval` state
- **THEN** the plan moves to `ready-to-merge`

#### Scenario: Programs, roles and grants
- **WHEN** pumi reads `.pumi/pumi.txtpb` with Pumi's own full workflow
- **THEN** it names a program for `spec`, `checks` and `metrics`, a forge adapter, and a model role and a grant for each model role of the workflow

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
