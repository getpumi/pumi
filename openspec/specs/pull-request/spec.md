# pull-request Specification

## Purpose

When a change passes Form 31's own checks, Form 31 pushes it and opens the pull request, so the project's CI runs on exactly that code. When the change is revised, Form 31 updates the same pull request. The pull request lists any follow-up work that is outside the change's scope.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Requirements

### Requirement: [PUL-001] The head commit is pushed before the outside checks
The first workflow SHALL push the plan's head commit through the forge adapter, with the forge action push and the output `form31.forge.v1alpha1.PullRequest`, in a state `pushing` that the dco gate leads to, by its result or an override, and that goes on to `outside-checks` on advance; and likewise in `archived-pushing` between `archived-dco` and `archived-outside-checks`. A failed push SHALL run again, then escalate, and a person's answer SHALL push again.

#### Scenario: The DCO passes
- **WHEN** the dco gate passes the plan's tree
- **THEN** the plan enters `pushing`, which starts an external action with the forge action push, and on its result goes on to `outside-checks`

#### Scenario: Under the archive step after the conformance audit
- **WHEN** the dco gate passes the archived tree in `archived-dco`
- **THEN** the plan enters `archived-pushing`, which pushes the archived tree's head commit, and on its result goes on to `archived-outside-checks`

#### Scenario: An override of the dco gate
- **WHEN** a person overrides the dco gate while the plan waits in `dco-escalated` or `archived-dco-escalated`
- **THEN** the plan goes to `pushing` or `archived-pushing`, not straight to the outside checks

#### Scenario: A push that fails
- **WHEN** the push fails and the retry is denied
- **THEN** the plan waits in `pushing-escalated`, and a person's answer sends it back to `pushing`, which pushes again

### Requirement: [PUL-002] One branch and one pull request for each plan
The kernel SHALL put in the forge action of a push the branch `form31/<plan>`, the plan's head commit of the input tree and the trunk. The branch SHALL be the same for every push of the plan, so that a later head commit of the plan, after a rework or the archive step, goes to the same branch and updates the same pull request rather than opening another.

#### Scenario: The first push
- **WHEN** the plan `a1` with the trunk `main` enters `pushing` with the tree `t1`
- **THEN** the document of the push names the branch `form31/a1`, the plan's head commit of `t1` and the trunk `main`

#### Scenario: A later head commit
- **WHEN** the plan `a1` enters `pushing` again with another tree `t2`, after the checks sent it back to implementing
- **THEN** the push names the same branch `form31/a1` and the head commit of `t2`

### Requirement: [PUL-003] The title and the body of the pull request
The kernel SHALL give the push the title, the first line of the message of the plan's head commit, which is the plan's title, and the body: the summary of the plan's last implementation output that asks for nothing, then the living specs line, if any (MSG-004), then, when that output lists follow-ups, a section `## Proposed follow-up` with each follow-up's work and reason (decision 0092). With no follow-ups the body SHALL have no such section.

#### Scenario: Follow-ups
- **WHEN** the plan `a1` with the title `Adds X` enters `pushing` and its last implementation output has the summary `Adds X.` and the follow-up `Rename Y` with the reason `another topic`
- **THEN** the push's title is `Adds X` and its body is `Adds X.`, then the section `## Proposed follow-up` with an item that names `Rename Y` and `another topic`

#### Scenario: No follow-ups
- **WHEN** the plan's last implementation output has a summary and no follow-ups
- **THEN** the push's body is the summary alone

#### Scenario: A later implementation output
- **WHEN** a later implementing run's output has another summary and no follow-ups, and the plan enters `pushing` again
- **THEN** the push's body is the later summary, without the earlier follow-ups

#### Scenario: After the archive step
- **WHEN** the plan enters `archived-pushing` with a tree that changes `openspec/specs/a/spec.md` against its base tree, and its last implementation output has the summary `Adds X.` and the follow-up `Rename Y`
- **THEN** the push's body is `Adds X.`, the line `Living specs changed by the archive step: openspec/specs/a/spec.md`, then the section `## Proposed follow-up`, each after a blank line

### Requirement: [PUL-004] The implementer lists the follow-ups outside the change's scope
`form31.workflow.v1alpha1.ImplementationOutput` SHALL have the field `follow_ups`, each with the work and the reason it is outside the change's scope. The implement task of the first workflow SHALL tell the agent to list there only work outside the change's scope, never work that the change needs to be correct, tested and passing its checks (decision 0092).

#### Scenario: The field
- **WHEN** an implementing run's output holds `followUps` with a work and a reason
- **THEN** it parses into `ImplementationOutput` with the follow-up's work and reason

#### Scenario: The task
- **WHEN** the kernel writes the task of an implementing run of the first workflow
- **THEN** the task tells the agent to list the work outside the change's scope in `followUps`, each with its reason, and not to defer work the change needs

### Requirement: [PUL-005] A push in doubt runs again
For an external action in doubt whose forge action is push, the kernel SHALL NOT ask the forge adapter whether it happened, and SHALL fire the state's transitions on in-doubt, whose retry pushes again: a push of a plan's head commit to its branch, which opens or updates the branch's one pull request, does the same when it runs twice.

#### Scenario: f31 run stops during the push
- **WHEN** f31 run starts again while the push of a plan was requested and never finished
- **THEN** the kernel does not ask whether the push happened, and the plan's `pushing` state retries the push as a new invocation

### Requirement: [PUL-006] No person pushes or opens the pull request
f31 run with the first workflow, also until merge approval, SHALL push each plan's head commit and open its pull request through the forge adapter before the outside checks, with no command of a person. Form 31's own configuration SHALL name the GitHub adapter in its `forge` section, since its full workflow now pushes.

#### Scenario: A run to merge approval
- **WHEN** f31 run takes a plan of the first workflow until merge approval to `done`, with the test adapter as its forge adapter
- **THEN** the forge adapter was asked for the push of the plan's head commit to `form31/<plan>` before the plan entered `outside-checks`, and no person pushed or opened anything

#### Scenario: Form 31's own configuration
- **WHEN** form31 reads `.form31/form31.txtpb` and loads its full workflow
- **THEN** the configuration names a forge adapter, `adapter-github`, with the repository `form31/form31`, and the full workflow, which pushes, passes the check that a workflow that starts an external action has one
