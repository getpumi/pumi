# own-judging Specification

## Purpose

Form 31's own repository runs under these rules from this epic on.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## Requirements

### Requirement: [OJD-001] Form 31's own arbitration roles have their grants
Form 31's own configuration, `.form31/form31.txtpb`, SHALL grant the model roles `advocate` and `challenger` the tools to read, edit and run commands, the project's check commands and no other commands, the write paths of the ceiling, and the network of the implementer's grant, in a workspace that is a copy (ARB-002). It SHALL grant `arbitrator`, as it grants `comparer` (BSO-008), only the read tool, no commands, no write paths and the gateway's network.

#### Scenario: The advocate and the challenger
- **WHEN** form31 reads `.form31/form31.txtpb`
- **THEN** the grants of `advocate` and `challenger` each have the tools read, edit and run commands, commands equal to the project's `check_commands`, write paths equal to the base capabilities' write paths, and the network of the grant of `implementer`

#### Scenario: The arbitrator
- **WHEN** form31 reads `.form31/form31.txtpb`
- **THEN** the grant of `arbitrator` has only the tool read, no commands, no write paths and the network access of the gateway

### Requirement: [OJD-002] Form 31's own arbitrations are of other makers
With the model roles of Form 31's own configuration and its level, the kernel SHALL choose for the challenger and the arbitrator of a dispute over `planReview` or `conformance`, and of an agent's request, a model role whose maker no disputed run recorded, so that `arbitration.ruled` records the ruling as from other makers and a ruling for the work passes the gate by `core.arbitration` with no warning (ARB-006, ARB-010, decision 0428).

#### Scenario: A plan review dispute
- **WHEN** a plan runs with the model roles of `.form31/form31.txtpb` at Form 31's own level, plan review passes the plan and does not agree with a change it lists, and the arbitrator rules for the work
- **THEN** the challenger's and the arbitrator's runs are of a model role of another maker than Anthropic, the `arbitration.ruled` records other makers, and the planReview gate passes by `core.arbitration` with no `warning.raised`

#### Scenario: A conformance dispute
- **WHEN** a plan runs with the model roles of `.form31/form31.txtpb` at Form 31's own level, and every try of the conformance audit allowed by its attempts ends with no verdict
- **THEN** the plan goes to `conformance-audit-advocating`, and the challenger's and the arbitrator's runs are of a model role of another maker than Anthropic

#### Scenario: A request for a command
- **WHEN** a plan runs with the model roles of `.form31/form31.txtpb` at Form 31's own level, and the implementing run stops to ask for a command within the project's ceiling
- **THEN** the plan goes to `request-advocating`, and the challenger's and the arbitrator's runs are of a model role of another maker than Anthropic

### Requirement: [OJD-003] A run's log shows whether it was judged this way
A check of a plan's log SHALL report each result of a judge's run (JRL-001, read from its `invocation.requested`) that has an output and no evidence check, or whose evidence check has no problem and counts no quote and no command, and SHALL report a log that has no `arbitration.ruled` of the plan. Neither a result whose evidence check has a problem, which is no verdict (EVD-004), nor one whose output asks for commands, a request (0357), is reported.

#### Scenario: A log judged this way
- **WHEN** the check reads the log of the golden case `arbitration/plan-review-ruled-for`
- **THEN** it reports nothing

#### Scenario: A judge's result with no evidence check
- **WHEN** the log has the result of a plan review run with an output and no evidence check
- **THEN** the check reports that result by its invocation

#### Scenario: A verdict with no proof
- **WHEN** the log has the result of a conformance audit run whose evidence check has no problem, no quote and no command
- **THEN** the check reports that result by its invocation

#### Scenario: A verdict that did not count
- **WHEN** the log has the result of a plan review run whose evidence check has a problem
- **THEN** the check does not report it

#### Scenario: No arbitration
- **WHEN** the log has no `arbitration.ruled` of the plan
- **THEN** the check reports that no dispute or request was settled by arbitration

#### Scenario: A judge's request for a command
- **WHEN** the log has the result of a plan review run whose output asks for a command and that has no evidence check
- **THEN** the check does not report it

#### Scenario: Not a judge
- **WHEN** the log has the result of an implementing run with no evidence check
- **THEN** the check does not report it

### Requirement: [OJD-004] One of Form 31's own changes is judged this way
One of Form 31's own changes SHALL run with `.form31/form31.txtpb` through Form 31's own full workflow, in a clone whose trunk holds this change, so that the check of OJD-003 reports nothing on its log: every judge cites proof that Form 31 checked, and at least one dispute or request is settled by arbitration. The pull request that brings this change SHALL show the run and the check's output.

#### Scenario: The shown run
- **WHEN** a person adds one of Form 31's own changes with `f31 add --signoff`, runs it with `f31 run --config .form31/form31.txtpb` to `awaiting-approval`, and runs the shown test of the check on the clone's log
- **THEN** the test passes, and its output lists each judge's result with the counts of its quotes and commands, and each `arbitration.ruled` with its matter, its ruling and whether it is from other makers
