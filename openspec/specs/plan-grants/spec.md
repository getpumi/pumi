# plan-grants Specification

## Purpose

The plan for a change lists each command its work will need and why. A command beyond the project's limit goes to a person before the plan is reviewed: a yes allows it for this plan only, and a no sends the plan back to be planned again without it, with the person's reason. The reviewer judges whether each command is needed. The agent that does the work gets the project's checks plus the commands the plan justified.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-01.

## Requirements

### Requirement: [PGR-001] The planning output lists the commands its work needs
The planning output SHALL list each command that the plan's work needs beyond the project's check commands, each with the command in the prefix form of the capability list (decision 0248), the reason it is needed and the task of the change's `tasks.md` that uses it. The planning task SHALL ask for the list, and the planning output section of a task SHALL show each command with its reason and task, or say that none is given.

#### Scenario: Plan review sees the listed commands
- **WHEN** the plan's last planning output lists the command `go test ./internal/kernel/...` with the reason `runs the new kernel tests` and the task `2.1`
- **THEN** the section `## The planning output` of the plan review task lists `go test ./internal/kernel/...` with that reason and the task `2.1`

#### Scenario: A command with no reason or task
- **WHEN** the planning output lists a command with an empty reason and an empty task
- **THEN** the section lists the command and says that no reason is given and no task is named

#### Scenario: No commands
- **WHEN** the planning output lists no commands
- **THEN** the section says that the plan lists no commands beyond the project's checks

#### Scenario: The planning task asks for the commands
- **WHEN** the kernel requests planning in the first workflow
- **THEN** the task asks for each command the work needs beyond the project's checks, in the prefix form, with its reason and the task that uses it

### Requirement: [PGR-002] A plan's command is one simple command within the ceiling
A command of a planning output SHALL be one simple command only when it names a command after any leading NAME=value assignments, has no unclosed quote, holds no newline or carriage return, and holds none of `;`, `&`, `|`, `<`, `>`, `(`, `)`, `$` or a backquote outside quotes, nor `$` or a backquote inside double quotes. It SHALL be within the ceiling, the capabilities of the configuration's `base`, only when it is one simple command and is within it by the rule of GRT-007.

#### Scenario: A command with no command name
- **WHEN** the planning output lists an empty command, a command of only blanks, or `GOWORK=off`
- **THEN** none of them is one simple command (decision 0364)

#### Scenario: A narrower command
- **WHEN** the ceiling holds `go test` and the planning output lists `go test ./internal/kernel/...`
- **THEN** the command is one simple command and is within the ceiling

#### Scenario: A command chained after an allowed one
- **WHEN** the ceiling holds `go test` and the planning output lists `go test ; rm -rf .`, `go test && curl x`, `go test | sh`, `go test > out`, `go test < in`, `go test (x)`, `go test $(curl x)`, `go test $HOME`, a command with a backquote, a command with a newline and a command with a carriage return
- **THEN** none of them is one simple command, and none is within the ceiling

#### Scenario: Characters inside quotes
- **WHEN** the ceiling holds `go test` and the planning output lists `go test -run 'A|B'`, `go test -run "A;B"`, `go test -run "$(curl x)"`, a `go test` command with a backquote inside double quotes, and `go test -run 'A`, whose quote is not closed
- **THEN** the first two are simple commands within the ceiling, and the last three are not simple commands

#### Scenario: A command the ceiling does not hold
- **WHEN** the ceiling holds `make test` and the planning output lists `make license`
- **THEN** the command is not within the ceiling

### Requirement: [PGR-003] The kernel records a request for the commands beyond the ceiling
When a planning invocation of a plan that is not a refinement plan succeeds, every command of its output is one simple command (PGR-002), and some are neither within the ceiling nor allowed for the plan by a person (PGR-007), the kernel SHALL append `grant.requested`, naming the plan, the invocation and each such command with its reason and task, before it decides the transitions of that result. It SHALL append it at most once for an invocation, also after a restart.

#### Scenario: A command beyond the ceiling
- **WHEN** the ceiling holds `make test` and `go test`, and the planning output lists `go test ./cmd/...` and `make license`
- **THEN** the kernel appends one `grant.requested` that names the plan and the planning invocation and lists only `make license`, with its reason and task, before the `decision.made` of the result's first transition

#### Scenario: Every command within the ceiling
- **WHEN** every command of the planning output is within the ceiling, or the output lists none
- **THEN** the kernel appends no `grant.requested`

#### Scenario: A command allowed earlier for the same plan
- **WHEN** a person allowed `make license` for the plan p1, and a later planning output of p1 lists `make license`
- **THEN** the kernel appends no `grant.requested` for it

#### Scenario: A command allowed for another plan
- **WHEN** a person allowed `make license` for the plan p1, and a planning output of the plan p2 lists `make license`
- **THEN** the kernel appends a `grant.requested` for p2 that lists `make license`

#### Scenario: A restart
- **WHEN** the kernel stops after it appended the `grant.requested` of an invocation and before it decided the result's transitions, and starts again
- **THEN** the log holds one `grant.requested` for that invocation

### Requirement: [PGR-004] A plan with a command beyond the ceiling waits for a person before review
The fact `grant.pending` SHALL be the number of commands of the plan's `grant.requested` for the named invocation that no `grant.allowed` or `grant.refused` answers, and 0 for a plan that has none. The Cedar action `requestGrant` SHALL be allowed only while the fact is above 0. Planning's result in the first workflow SHALL try `requestGrant` into the wait state `granting` before any other transition.

#### Scenario: The plan waits
- **WHEN** a planning invocation's output lists a command beyond the ceiling and has open questions
- **THEN** the plan moves to `granting`, and no second opinion, spec check or plan review is requested until a person answers

#### Scenario: Nothing to ask
- **WHEN** the planning output lists only commands within the ceiling
- **THEN** `requestGrant` is denied and the plan moves on as before this change, to a second opinion or to the spec gate

#### Scenario: The fact
- **WHEN** the log holds a `grant.requested` with two commands for the invocation p1/2, and the fact is projected for p1/2 before and after a `grant.allowed` that names that request
- **THEN** the fact is 2 before and 0 after, and 0 for the invocation p1/1, which has no request

### Requirement: [PGR-005] A person answers a grant request yes or no
`pumi grant <plan> yes [reason]` SHALL append `grant.allowed`, and `pumi grant <plan> no <reason>` `grant.refused`, as the person, for the plan's open grant request: its last `grant.requested`, when nothing answers it. An older request is never open (decision 0365). Each SHALL name the plan, the request, the person and the reason, and a no SHALL need a reason. The command SHALL refuse a plan with no open request, and the control plane SHALL refuse either event from anyone but a person.

#### Scenario: A yes
- **WHEN** the plan p1 has an open grant request and a person runs `pumi grant p1 yes`
- **THEN** the log holds a `grant.allowed` from that person that names p1 and the request

#### Scenario: A no with a reason
- **WHEN** a person runs `pumi grant p1 no make license is not needed for a schema change`
- **THEN** the log holds a `grant.refused` that names p1, the request and that reason

#### Scenario: A no without a reason
- **WHEN** a person runs `pumi grant p1 no`
- **THEN** the command fails with an error that asks for a reason, and appends nothing

#### Scenario: No open request
- **WHEN** a person runs `pumi grant p1 yes` and p1 has no `grant.requested`, or its last one is answered
- **THEN** the command fails with an error that says p1 has no open grant request

#### Scenario: Not a person
- **WHEN** the kernel or a runner appends a `grant.allowed` or a `grant.refused`
- **THEN** the control plane refuses the append with permission denied

### Requirement: [PGR-006] pumi status shows each open grant request
`pumi status` SHALL show, for each plan that is not final and has an open grant request, the plan and each command of the request with its reason and task, and how to answer it with `pumi grant`.

#### Scenario: An open request
- **WHEN** the plan p1 waits in `granting` for a request that lists `make license` with its reason and the task `3.2`
- **THEN** `pumi status` shows a grant request of p1 that lists `make license`, the reason and the task `3.2`, and names `pumi grant p1 yes` and `pumi grant p1 no <reason>`

#### Scenario: An answered request
- **WHEN** the request of p1 has been answered
- **THEN** `pumi status` shows no grant request of p1

### Requirement: [PGR-007] A yes lets the plan go on with the commands for this plan only
On `grant.allowed`, a plan in `granting` SHALL go on as its planning result would have gone without the request: to a second opinion when the planning output has open questions, and to the spec gate otherwise. The commands of a request that a `grant.allowed` answers SHALL count as allowed for that plan, each exactly as written, in every later check of PGR-003 and in the grant of PGR-009, and for no other plan.

#### Scenario: No open questions
- **WHEN** a person allows the request of a plan in `granting` whose planning output has no questions
- **THEN** the plan moves to the spec gate and then, when the gate passes, to plan review

#### Scenario: Open questions
- **WHEN** a person allows the request of a plan in `granting` whose planning output has questions
- **THEN** the plan moves to the second opinion

### Requirement: [PGR-008] A no sends the plan back to planning with the person's reason
On `grant.refused`, a plan in `granting` SHALL go back to planning by resume. The task of every later planning invocation of the plan SHALL hold a section `## Refused commands` that lists each command that a person refused for the plan with the person's reason. A refused command that no later `grant.allowed` allows SHALL NOT be granted to any run of the plan.

#### Scenario: The plan is planned again
- **WHEN** a person refuses the request of p1 that lists `make license`, with the reason `not needed`
- **THEN** p1 moves to planning, and the task of its new planning invocation holds `## Refused commands` with `make license` and `not needed`

#### Scenario: The same command is listed again
- **WHEN** the next planning output of p1 lists `make license` again
- **THEN** the kernel appends a new `grant.requested` that lists it

### Requirement: [PGR-009] The working agent gets the project's checks and the plan's commands
For an agent run whose state sets the field `plan_grants` of `Invoke`, the kernel SHALL give the run its model role's grant with the commands replaced by the project's check commands, then each command of the plan's last planning output that is within the ceiling or allowed for the plan, then the role's commands of ASK-007, without repeats, and nothing else. The first workflow's implementing state SHALL set it, and the run's `invocation.requested` records the grant with its plan.

#### Scenario: The checks and the plan's commands
- **WHEN** the project's check commands are `make build` and `make test`, the grant of `implementer` holds `make test` and `gofmt`, and the plan's planning output lists `go test ./internal/kernel/...` within the ceiling
- **THEN** the implementing run's `invocation.requested` names the plan and its capabilities hold exactly the commands `make build`, `make test` and `go test ./internal/kernel/...`, and its section `## What this run may do` lists those three

#### Scenario: A command a person allowed
- **WHEN** a person allowed `make license`, which is beyond the ceiling, for the plan
- **THEN** the implementing run's commands hold `make license`

#### Scenario: A command nobody allowed
- **WHEN** the plan's last planning output lists a command beyond the ceiling that no `grant.allowed` of the plan allows
- **THEN** the implementing run's commands do not hold it

#### Scenario: A command a person allowed the implementer to ask for
- **WHEN** the implementer of the plan asked for `make notices`, and a person allowed it (ASK-007)
- **THEN** the next implementing run's commands are the check commands, then the plan's commands, then `make notices`

#### Scenario: The retry of a stopped implementing run
- **WHEN** the kernel requests the retry of a stopped implementing run
- **THEN** its commands are the same checks and plan commands

#### Scenario: A state without the field
- **WHEN** the kernel requests planning or plan review
- **THEN** the run's commands are those of its model role's grant, then those that ASK-007 grants the role

### Requirement: [PGR-010] Plan review judges each command
The plan review task of the first workflow SHALL tell the reviewer to judge whether each listed command is needed, and to fail a plan that lists a command with no reason, a command that no task of the change uses, or a command broader than its task needs, such as `go` where `go test` is enough.

#### Scenario: The plan review task
- **WHEN** the kernel requests plan review in the first workflow
- **THEN** the task tells the reviewer to fail a plan with a command that has no reason, that no task uses, or that is broader than needed

### Requirement: [PGR-011] Pumi's own build workflow uses plan grants
Pumi's own build workflow in `.pumi/workflows/build` SHALL have the state `granting` with the transitions of PGR-004, PGR-007 and PGR-008, SHALL set `plan_grants` on its implementing state, and its plan and plan review tasks SHALL ask for and judge the commands as PGR-001 and PGR-010 say. A person writes these files, which are protected.

#### Scenario: Pumi's own build workflow
- **WHEN** `.pumi/workflows/build/workflow.txtpb` is loaded
- **THEN** planning's result tries `requestGrant` into `granting` first, `granting` goes on by `grant.allowed` and back to planning by `grant.refused`, and the implementing state sets `plan_grants`

### Requirement: [PGR-012] A plan command that is not one simple command sends the plan back to planning
When a planning output lists a command that is not one simple command (PGR-002), the kernel SHALL append no `grant.requested` for it and SHALL fire the planning state's transitions on `failed` instead of `result`, so the plan goes back to planning by retry, or escalates when retry is denied. The next planning task's section `## Refused commands` SHALL name each such command and say that a plan command must be one simple command.

#### Scenario: A chained command
- **WHEN** the ceiling holds `go test` and the planning output of p1 lists `go test ; rm -rf .` and `make license`
- **THEN** the kernel appends no `grant.requested`, p1 goes back to planning by `retry` on the trigger `failed`, and the task of the new planning invocation holds `## Refused commands` with `go test ; rm -rf .` and the reason that a plan command must be one simple command

#### Scenario: No attempts left
- **WHEN** the planning output lists a command that is not one simple command and the retry of planning is denied
- **THEN** the plan moves to `planning-escalated`, and no person is asked to grant the command

#### Scenario: A restart
- **WHEN** the kernel stops after the result of such a planning invocation and before it fired its transitions, and starts again
- **THEN** it fires the transitions on `failed` once, and appends no `grant.requested`
