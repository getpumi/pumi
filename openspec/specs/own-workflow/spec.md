# own-workflow Specification

## Purpose

Form 31's own changes run on the whole workflow that Form 31 ships to everyone, through the merge, which Form 31 makes after a person approves it. When a change to Form 31 adds or changes a step of that workflow, Form 31's own next run follows it at once, with no copy of the workflow to bring up to date and no step for a person to do. Only the instructions that Form 31 gives its own agents, which differ from the shipped ones, are kept in Form 31's repository.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-10.

## Requirements

### Requirement: [OWF-001] The configuration names the first workflow
The configuration file SHALL name either a workflow file, `workflow`, or the first workflow built into the release, `first_workflow`, and f31 SHALL refuse a file that names both or neither, naming both fields. `first_workflow` SHALL say whether the workflow stops at merge approval, `until_merge_approval`, and MAY name a folder of task texts, `tasks`, relative to the file's directory or absolute (decision 0494).

#### Scenario: Both
- **WHEN** form31 reads a configuration file that sets `workflow` and `first_workflow`
- **THEN** it refuses the file with an error that names `workflow` and `first_workflow`

#### Scenario: Neither
- **WHEN** form31 reads a configuration file that sets neither `workflow` nor `first_workflow`
- **THEN** it refuses the file with an error that names `workflow` and `first_workflow`

#### Scenario: The first workflow as it is built in
- **WHEN** form31 reads a configuration file whose `first_workflow` sets neither `until_merge_approval` nor `tasks`
- **THEN** the workflow it runs has the states, transitions and task texts of the first workflow built into the release

### Requirement: [OWF-002] The first workflow up to merge approval
With `until_merge_approval`, the workflow SHALL be the first workflow of the `f31` that runs, with each transition whose target is `ready-to-merge` going to a final state `done` that does not mark the plan merged, and without the states that the plan can then no longer reach from the initial state. Every other state and transition SHALL be the first workflow's, unchanged (decision 0412). f31 SHALL refuse a first workflow in which no transition goes to `ready-to-merge`.

#### Scenario: The states
- **WHEN** the first workflow is loaded up to merge approval
- **THEN** it has no state `ready-to-merge`, `ready-to-merge-escalated`, `merging`, `merging-escalated` or `merged`, it has a final state `done` that does not mark the plan merged, and each other state equals the first workflow's once a target `ready-to-merge` is read as `done`

#### Scenario: After merge approval
- **WHEN** the mergeApproval gate passes a plan in `awaiting-approval` of the first workflow up to merge approval
- **THEN** the plan moves to `done`

#### Scenario: No transition to ready-to-merge
- **WHEN** a first workflow in which no transition goes to `ready-to-merge` is loaded up to merge approval
- **THEN** form31 refuses it with an error that says no transition goes to `ready-to-merge`, so that the merge states are not kept

### Requirement: [OWF-003] The project's task texts
Each file `<task>.md` in the folder that `tasks` names SHALL replace the text of that task of the first workflow, and every other task SHALL keep the first workflow's text. f31 SHALL refuse a folder that holds any other file, such as a workflow file or the text of a task that no agent run or external action of the workflow starts, naming the file, so that a text that no longer applies is not kept unnoticed.

#### Scenario: A text of the project's
- **WHEN** the folder holds `plan.md` and the first workflow is loaded with it
- **THEN** the task `plan` has the text of the folder's `plan.md`, and the task `implement`, which the folder does not hold, has the first workflow's text

#### Scenario: Another file
- **WHEN** the folder holds `workflow.txtpb` or `no-such-task.md`
- **THEN** loading the workflow fails with an error that names the file

### Requirement: [OWF-004] Form 31's own configuration names it
Form 31's own configuration file, `.form31/form31.txtpb`, SHALL name `first_workflow` with the tasks `workflows/full` and without `until_merge_approval`, so that Form 31's own runs go on to the merge, and `.form31/workflows/full/` SHALL hold only Form 31's own task texts, with no workflow file. The spec-only workflow, `.form31/workflows/spec/workflow.txtpb` (decision 0288), stays a workflow file of its own.

#### Scenario: Form 31's own configuration
- **WHEN** form31 reads `.form31/form31.txtpb`
- **THEN** it names no `workflow`, and its `first_workflow` sets the tasks `workflows/full` and does not set `until_merge_approval`

#### Scenario: Form 31's own task texts
- **WHEN** the files of `.form31/workflows/full/` are listed
- **THEN** each is a file `<task>.md` of a task that an agent run of Form 31's own workflow starts, and none is a workflow file

### Requirement: [OWF-005] A change to the first workflow is followed at once
When the first workflow gains or changes a state before merge approval, Form 31's own workflow, read with `.form31/form31.txtpb`, SHALL have that state as the first workflow has it, with no change to any file under `.form31/`.

#### Scenario: A state added to the first workflow
- **WHEN** the first workflow gains a state that the plan reaches before `awaiting-approval`, and f31 reads its workflow with `.form31/form31.txtpb` as the repository holds it
- **THEN** Form 31's own workflow has the new state, equal to the first workflow's
