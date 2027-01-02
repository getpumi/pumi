<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

An agent that needs to be let off a rule, such as deferring part of its work, adding a dependency the project does not yet allow, accepting a license, adding a new agent identity or loosening a check, asks for it with its reasons and proof. The request is argued out like any dispute. When a granted exception changes a file only a person may change, the person says yes or no with the ruling in front of them. An agent that needs a command it was not given, within the project's limit, asks the same way; a command beyond the limit still needs a person.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## ADDED Requirements

### Requirement: [EXC-001] An agent's output can ask for an exception
The message `pumi.harness.v1alpha1.ExceptionRequest` SHALL hold the kind (a deferral, a license exception, an allowlist addition, a new agent identity or another loosening of a gate), the rule, the reason, the task it serves, the proof as points with evidence, for a deferral the deferred work, and for any other kind its entries, each a path and the file's whole new content. The eight agent output messages with `command_requests` SHALL each have the field `exception_request` of one.

#### Scenario: An implementer asks for a license exception
- **WHEN** an implementing run completes with an output whose `exceptionRequest` has the kind license exception, the rule `0078`, a reason, the task `3.1`, a point with a command as evidence and the entry `.pumi/license-exceptions.json` with its new content
- **THEN** the runner parses the output into `ImplementationOutput`, and the output holds that request

#### Scenario: The output schemas
- **WHEN** the runner gives an adapter the output schema of any of the eight messages
- **THEN** its JSON Schema has the property `exceptionRequest`, whose properties include `kind`, `rule`, `reason`, `task`, `points`, `deferred` and `entries`

### Requirement: [EXC-002] The agent is told how to ask for an exception
For an agent run whose state tries `arbitrate` on `asked` (EXC-005), the section `## What this run may do` SHALL say, before its closing words (LIM-004), that an agent that needs to be let off a rule stops and asks in `exceptionRequest` with the kind, rule, reason, task and proof, that an arbitration decides it, and that a granted entry at a protected path also waits for a person. The section of any other run SHALL say nothing about exceptions.

#### Scenario: An implementing run
- **WHEN** the kernel requests implementing in the first workflow
- **THEN** its section `## What this run may do` names `exceptionRequest`, says that an arbitration decides the request and that an entry at a protected path waits for a person, and still ends with the closing words of LIM-004

#### Scenario: A refinement run
- **WHEN** the kernel requests a run of the refinement workflow, whose states do not try `arbitrate` on `asked`
- **THEN** its section does not name `exceptionRequest`

### Requirement: [EXC-003] A request that cannot be argued fails the run
When the plan's agent run succeeds with an `exception_request` that has no reason, has entries for a deferral or none for another kind, has an entry at a path that is not protected, comes with command requests, or has the kind and rule of an exception refused for the plan, or its state does not try `arbitrate` on `asked`, the kernel SHALL append no `exception.requested`, SHALL fire `failed`, and the next task of the role SHALL give the reason in `## Refused exceptions`.

#### Scenario: An entry at a path that is not protected
- **WHEN** the implementer asks for an allowlist addition whose entry is `internal/x.go`, and `internal/**` is not a protected path
- **THEN** the kernel appends no `exception.requested`, the plan goes back to implementing by `retry` on `failed`, and the next implementing task's `## Refused exceptions` says that an entry must be at a protected path

#### Scenario: Asked again
- **WHEN** an arbitration refused the plan's deferral with the rule `0092`, and a later implementing run asks for a deferral with the rule `0092`
- **THEN** the kernel appends no `exception.requested` and fires `failed`, and the next task repeats the refusal, because agents cannot appeal

#### Scenario: A refinement plan
- **WHEN** the refining run of a refinement plan asks for a deferral
- **THEN** the kernel appends no `exception.requested` and fires `failed`

### Requirement: [EXC-004] The kernel records an exception request
Otherwise the kernel SHALL append `exception.requested`, caused by the run's `invocation.finished` and before it decides: the plan, the run, its model role, its state, the request, and the request's tree, which is the run's result tree or else its input tree. It SHALL append it at most once for the run, also after a restart, and SHALL fire the state's transitions on `asked`. The output SHALL NOT replace the plan's planning output.

#### Scenario: The implementer asks
- **WHEN** the implementing run p1/7 of `implementer` succeeds with a result tree tree-7 and an output that asks for a deferral
- **THEN** the kernel appends one `exception.requested`, caused by the run's `invocation.finished`, that names p1, p1/7, `implementer`, `implementing`, the request and tree-7, before the `decision.made` of the first transition on `asked`

#### Scenario: A restart
- **WHEN** the kernel stops after it appended that `exception.requested` and before it decided the transitions on `asked`, and starts again
- **THEN** the log holds one `exception.requested` for p1/7, and the transitions on `asked` fire once

### Requirement: [EXC-005] A request goes to arbitration
Each state of the first workflow with a transition on `asked` SHALL try first, on `asked`, `arbitrate` to `request-advocating`. The kernel SHALL ask for it for an exception request and for a grant request whose every command is within the ceiling, and SHALL skip it with a denial that says why otherwise, or when ARB-006 finds no model role. Its decision SHALL read the `arbitration` keyed by the request's event id, not by the state's gate.

#### Scenario: A command within the ceiling
- **WHEN** the ceiling holds `go test`, and the implementer asks for `go test ./internal/kernel/...`
- **THEN** the kernel appends `grant.requested` as before, and the plan goes to `request-advocating` by `arbitrate`

#### Scenario: A command beyond the ceiling
- **WHEN** the ceiling does not hold `make license`, and the implementer asks for `make license` and `go test ./x`
- **THEN** the kernel does not ask for `arbitrate`, and the plan goes to `implementing-asking` by `requestGrant`, where a person answers

#### Scenario: Plan review asks after a dispute
- **WHEN** the plan has an `arbitration` of `planReview`, and a later plan review run asks for a command within the ceiling
- **THEN** `arbitrate` is allowed, as no `arbitration` of the request exists

#### Scenario: No other model
- **WHEN** an exception is asked for and every configured model was recorded by the run that asked
- **THEN** no `arbitrate` decision is made, and the plan escalates with a question that names decision 0428 and the request

### Requirement: [EXC-006] The request is argued as a dispute
`request-advocating`, `request-challenging` and `request-ruling` SHALL argue the plan's open request as ARB-002 to ARB-006 and ARB-017 argue a dispute, on the request's tree, with the run that asked as the disputed run and `## The request` in place of `## The dispute`: the request, its proof, and that a ruling for the work grants it. A run that cannot finish SHALL escalate to `request-escalated`. The `arbitration.ruled` SHALL name the request's event id as its matter.

#### Scenario: The advocate of an exception
- **WHEN** the plan enters `request-advocating` for an exception request with the rule `0078`, the reason "the module is MPL-2.0" and one point
- **THEN** the advocate's task has `## The request`, which gives the kind, the rule, the reason, the point with its evidence, each entry and that a ruling for the work grants the request, and its input tree is the request's tree

#### Scenario: The ruling
- **WHEN** the arbitrator rules for the work with a point whose evidence holds
- **THEN** the log has `arbitration.ruled` whose matter is the id of the request's event, and whose disputed run is the run that asked

#### Scenario: A run that cannot finish
- **WHEN** the challenger's run fails and its retry is denied
- **THEN** the plan goes to `request-escalated`

### Requirement: [EXC-007] The plan goes back to the state that asked
The workflow schema SHALL let a transition hold for the requester only: the kernel skips it unless its target is the state whose run made the plan's open request. From `request-ruling`, `request-escalated` and `exception-approving`, the first workflow SHALL go back by `resume` to each state that can ask by such a transition. The rerun SHALL start from the tree of ASK-008, as if no arbitration ran between, or after a person's yes from the person's tree (EXC-011).

#### Scenario: Back to implementing
- **WHEN** the implementing run p1/7 stopped with tree-7 to ask, and the arbitrator rules on the request
- **THEN** the plan goes to `implementing` by `resume`, every other transition to a state that can ask is skipped, and the next implementing run starts from tree-7

#### Scenario: Back to plan review
- **WHEN** a plan review run asked for a command within the ceiling, and the arbitrator rules on it
- **THEN** the plan goes back to `plan-review`

### Requirement: [EXC-008] A ruling on a command request
After a ruling for a grant request, its commands SHALL be granted to the model role of the run that asked, as ASK-007 grants a person's yes; after a ruling against it, refused as ASK-009 refuses a person's no, with the ruling's reason and points. A command that a ruling refused for the plan SHALL NOT be argued again: a later request that lists it SHALL go to a person, as one beyond the ceiling does.

#### Scenario: Granted
- **WHEN** the arbitrator rules for the implementer's request of `go test ./internal/kernel/...`
- **THEN** the next implementing run of the plan has the command, and a planning run of the plan and an implementing run of another plan do not

#### Scenario: Refused
- **WHEN** the arbitrator rules against it with the reason "make test runs it"
- **THEN** the next implementing task holds `## Refused commands` with the command and that reason

#### Scenario: Asked again
- **WHEN** a later implementing run of the plan asks for the refused command
- **THEN** the kernel does not ask for `arbitrate`, and the plan goes to `implementing-asking`

### Requirement: [EXC-009] A granted exception takes effect for the plan only
After a ruling for a deferral, or a person's yes to an exception with entries, every later agent task of the plan SHALL hold `## Granted exceptions`, listing each exception granted to the plan with its kind, rule, deferred work or entry paths, and the ruling's reason, and saying not to fail or redo the work for it. `pumi status` SHALL list them for a plan in `awaiting-approval`. No other plan's task or status SHALL list them.

#### Scenario: A deferral
- **WHEN** the arbitrator rules for the implementer's deferral of "the Windows build" with the rule `0092`
- **THEN** the plan goes back to implementing with no person asked, and the next implementing task and the conformance audit's task hold `## Granted exceptions` with the deferral

#### Scenario: At final approval
- **WHEN** that plan waits in `awaiting-approval`
- **THEN** `pumi status` lists the granted deferral with the ruling's reason

#### Scenario: Another plan
- **WHEN** the kernel requests a run of another plan
- **THEN** its task has no `## Granted exceptions`

### Requirement: [EXC-010] A granted entry waits for a person
After a ruling for an exception with entries, the plan SHALL go from `request-ruling` to `exception-approving`, a wait for an exception's approval, by `escalate`, which the kernel skips otherwise, and SHALL raise an escalation whose question gives the request, each entry's path and content, the ruling's reason and points with Pumi's checks of their evidence (ARB-005), and how to answer with `pumi grant`. A denied resume SHALL keep the plan in the wait.

#### Scenario: A license exception is granted
- **WHEN** the arbitrator rules for a license exception whose entry is `.pumi/license-exceptions.json`
- **THEN** the plan enters `exception-approving`, and `pumi status` shows the question with the entry's content, the ruling's reason and points, the evidence as Pumi checked it, and `pumi grant p1 yes` and `pumi grant p1 no <reason>`

#### Scenario: A deferral
- **WHEN** the arbitrator rules for a deferral
- **THEN** the transition into `exception-approving` is skipped

### Requirement: [EXC-011] The person's yes puts exactly the entries in the plan's tree
While a plan waits in `exception-approving`, `pumi grant <plan> yes` SHALL append `escalation.resolved` with the request's tree with each entry's content at its path and nothing else changed, and each entry's path with its object; `pumi grant <plan> no <reason>` one with the reason and no tree. `pumi answer` SHALL refuse such a plan. The kernel SHALL take the tree as the plan's head and the paths as a person's changes (PRS-004, PRS-005).

#### Scenario: A yes
- **WHEN** a person runs `pumi grant p1 yes` for the license exception
- **THEN** the log holds an `escalation.resolved` whose tree differs from the request's tree only at `.pumi/license-exceptions.json`, holding the entry's content, and p1 goes back to implementing, whose next run starts from that tree

#### Scenario: The checks after a yes
- **WHEN** the plan's tree still holds the person's object at `.pumi/license-exceptions.json` when the checks run
- **THEN** the check program reports no protected path for it, so `invariant.protected-paths`, which reads no ruling, does not deny the checks gate

#### Scenario: pumi answer
- **WHEN** a person runs `pumi answer p1 ok` while p1 waits in `exception-approving`
- **THEN** the command fails with an error that says to answer with `pumi grant`, and appends nothing

### Requirement: [EXC-012] A refused exception returns the work with the reason
After a ruling against an exception request, or a person's no, the plan SHALL go back to the state that asked, and every later task of that run's model role in the plan SHALL hold `## Refused exceptions`, naming each refused request with the ruling's reason and points or the person's reason, and telling the agent to work without it and not to ask for it again.

#### Scenario: A ruling against
- **WHEN** the arbitrator rules against the implementer's allowlist addition with the reason "the standard library suffices"
- **THEN** the plan goes back to implementing, and the next implementing task's `## Refused exceptions` names the request and that reason

#### Scenario: A person's no
- **WHEN** a person runs `pumi grant p1 no use the existing module` while p1 waits in `exception-approving`
- **THEN** the plan goes back to the state that asked, its tree is unchanged, and the next task of the role names the request and that reason

### Requirement: [EXC-013] A request uses no attempt
A transition by `resume` that brings the plan back to the state that asked, after a transition by `arbitrate` on `asked` took its request to arbitration, SHALL count neither as an attempt of that state's gate nor as an in-doubt attempt, as a person's answer to a request does not (ASK-006). A retry of a run of the arbitration SHALL count as any run's retry does. `transition.fired` SHALL record the transition's action, so that the arbitration is known whatever its states are named.

#### Scenario: Plan review asks
- **WHEN** p1 entered `plan-review` once, its run asks for a command within the ceiling, and after the ruling p1 enters `plan-review` again
- **THEN** the attempts of the gate `planReview` for p1 are 1

#### Scenario: Implementing asks
- **WHEN** the implementing run of p1 asks for an exception, and after the ruling implementing runs again
- **THEN** the in-doubt attempts of p1 are the same as before the request

### Requirement: [EXC-014] The exception request event
The event type `dev.getpumi.exception.requested`, whose data is `pumi.events.v1alpha1.ExceptionRequested` with the plan, the invocation, the model role, the state, the request and the tree, SHALL be appended only by the kernel.

#### Scenario: Who appends it
- **WHEN** the event types and their appenders are listed
- **THEN** `dev.getpumi.exception.requested` is among them, and its only appender is the kernel
