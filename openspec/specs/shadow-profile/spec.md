# shadow-profile Specification

## Purpose

A project can name a second set of rules in its lock. At every decision Form 31 also works out what that set would have decided, and records it beside the real decision, marked as a comparison. The comparison never stops, slows or changes the work, and never causes extra work; when it would need something the real run did not produce, it says so instead of guessing.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-11.

## Requirements

### Requirement: [SHD-001] A lock may name one shadow profile
A lock MAY name one shadow profile with `shadow_profile` and `shadow_profile_set`, beside the profile in use. f31 SHALL check the lock and the shadow profile's settings as for the profile in use, and SHALL refuse a lock that sets only one of the two fields, names a set it does not pin, or a profile the set lacks or whose settings it would refuse. code-metrics MTR-005 SHALL apply to the profile in use only. A lock with no shadow profile SHALL load as before.

#### Scenario: A shadow profile from the public set
- **WHEN** a lock chooses the profile `strict` of a project's own set and names the profile `default` of the public set as its shadow profile
- **THEN** form31 loads the level with the settings of `strict` and, beside them, the settings of `default` as the shadow settings

#### Scenario: A set the lock does not pin
- **WHEN** a lock names a shadow profile of a set `other` that it does not pin
- **THEN** form31 refuses the lock, and the error names the set `other`

#### Scenario: A profile the set does not have
- **WHEN** a lock names the shadow profile `missing` of the public set
- **THEN** form31 refuses the lock, and the error names the profile `missing`

#### Scenario: One field without the other
- **WHEN** a lock sets `shadow_profile` and leaves `shadow_profile_set` empty
- **THEN** form31 refuses the lock, and the error says that both are needed

#### Scenario: A shadow profile with a refused setting
- **WHEN** the shadow profile gives the gate `spec` a reviewers setting
- **THEN** form31 refuses the lock, as it would for the profile in use, and the error names the shadow profile and the gate

#### Scenario: Shadow thresholds with no metrics adapter
- **WHEN** the configuration names the first workflow and no program for its measuring check `metrics`, the profile in use sets no metric threshold, and the lock names the public `default`, which sets metric thresholds, as its shadow profile
- **THEN** form31 loads the level with the shadow settings and does not refuse it under MTR-005

#### Scenario: No shadow profile
- **WHEN** a lock names no shadow profile
- **THEN** form31 loads the level with no shadow settings

### Requirement: [SHD-002] Each gate decision has a shadow decision
When the lock names a shadow profile, each decision of a gate of the schema SHALL be followed in the same append, after its `warning.raised` if it has one, by a `decision.made` with `MODE_SHADOW`: the same action, plan, policy set digest and log head, decided with the same policies and the facts as of the same position under the shadow profile's settings, caused by the real decision. No other decision SHALL get one.

#### Scenario: The two profiles disagree
- **WHEN** the profile in use warns the scope gate and the shadow profile enforces it, and the scope gate is decided for a tree with a changed path outside the declared paths while the open warnings are under the cap
- **THEN** the log holds the enforced allow, its `warning.raised`, and then a `decision.made` with `MODE_SHADOW`, the outcome deny, the action `scope`, the same plan, digest and log head, and the enforced decision's id as its cause

#### Scenario: Not a gate
- **WHEN** the lock names a shadow profile, and the merge action, a retry and a person's permission are decided
- **THEN** none of those decisions is followed by a decision with `MODE_SHADOW`

#### Scenario: No shadow profile
- **WHEN** the lock names no shadow profile and a gate is decided
- **THEN** the log holds only the enforced decision and its warning, as before

### Requirement: [SHD-003] A shadow decision changes nothing
A shadow decision SHALL NOT change what Form 31 does: no transition, retry, escalation or merge SHALL follow from it, it SHALL raise no warning and count toward no warnings cap, `f31 override` SHALL NOT take it for a gate's denial, and the merge decision that Form 31 publishes, with its `Form31-Mode: enforced`, SHALL be the enforced decision alone.

#### Scenario: Only the shadow denies
- **WHEN** a gate's enforced decision allows a plan's tree and its shadow decision denies it
- **THEN** the plan moves on as it would without the shadow profile, and no retry or escalation is appended

#### Scenario: The shadow profile warns
- **WHEN** the shadow profile warns a gate that the profile in use enforces, and the gate's own policy does not pass the tree
- **THEN** no `warning.raised` is appended for the shadow decision, and the open warnings are what they were

#### Scenario: Override of a gate only the shadow denied
- **WHEN** a person runs `f31 override` for a gate of a plan whose only denial of that gate is a shadow decision
- **THEN** form31 refuses it, because the gate has not denied the plan

#### Scenario: The published merge decision
- **WHEN** a plan of a lock with a shadow profile merges
- **THEN** the git note and the merge message name the enforced merge decision, with `Form31-Mode: enforced`

### Requirement: [SHD-004] A shadow decision that lacks a fact is not evaluated
A shadow decision that would deny while a fact that its action declares is missing SHALL be recorded with the outcome `OUTCOME_NOT_EVALUATED` and the names of the missing facts in `missing_facts`, instead of a deny, because the real run did not produce what it needed. A shadow decision that allows without such a fact SHALL be recorded as an allow, since it did not need it.

#### Scenario: A measurement the real run did not make
- **WHEN** the profile in use checks no metric, the shadow profile checks `function.parameters`, and the budgets gate is decided for a plan that has no measurement
- **THEN** the enforced decision allows, and the shadow decision has the outcome `OUTCOME_NOT_EVALUATED` and the missing fact `budgets.breached`

#### Scenario: A missing fact that was not needed
- **WHEN** neither profile checks a metric and the budgets gate is decided for a plan that has no measurement
- **THEN** the shadow decision allows and names no missing fact

### Requirement: [SHD-005] The shadow compares the report with its own thresholds
The shadow decision of the budgets gate SHALL read `budgets.breached` computed from the same report of the plan's last measurement of the head tree with the shadow profile's metric thresholds, not with those of the profile in use. A metric that the shadow profile checks, that the profile in use does not check and for which no unit of the report gives a value SHALL make the fact missing for the shadow.

#### Scenario: Stricter thresholds
- **WHEN** the profile in use has the threshold 16 for `function.parameters`, the shadow profile 7, and the report's highest value is 9
- **THEN** the enforced decision allows, and the shadow decision denies with `budgets.breached` naming `function.parameters`

#### Scenario: A metric only the shadow checks and the report lacks
- **WHEN** the shadow profile also checks `function.cyclomatic_complexity`, the profile in use does not, and the report gives no value of it
- **THEN** the shadow decision has the outcome `OUTCOME_NOT_EVALUATED` and the missing fact `budgets.breached`

### Requirement: [SHD-006] The shadow does not count work that did not run
A shadow decision SHALL be recorded as not evaluated, instead of a deny, when the shadow profile asks for work that the profile in use did not: for plan review or the conformance audit, more reviewers than the profile in use, naming the gate's verdicts fact; for the outsideChecks gate, a required check that the profile in use does not require and that has not passed, naming `outside.checks`.

#### Scenario: More reviewers
- **WHEN** the profile in use needs 1 reviewer for plan review, the shadow profile 2, and the one judge passed the tree
- **THEN** the enforced decision allows, and the shadow decision has the outcome `OUTCOME_NOT_EVALUATED` and the missing fact `plan.review`

#### Scenario: A check only the shadow requires
- **WHEN** the shadow profile requires the outside check `e2e`, the profile in use requires none, and no result of `e2e` passed
- **THEN** the shadow decision of the outsideChecks gate has the outcome `OUTCOME_NOT_EVALUATED` and the missing fact `outside.checks`

#### Scenario: Fewer reviewers
- **WHEN** the profile in use needs 2 reviewers for plan review, the shadow profile 1, and one of the two judges passed the tree
- **THEN** the enforced decision denies, and the shadow decision allows

### Requirement: [SHD-007] No extra work for the shadow
No agent run, check, measurement or judge SHALL run for the shadow profile alone: the kernel, the runner and the check programs SHALL read only the profile in use, so that a run with a shadow profile requests the same invocations with the same documents, fires the same transitions and reaches the same merge decision as the same run without one.

#### Scenario: The same run with and without a shadow profile
- **WHEN** the same plan is played to its merge once with a lock that names no shadow profile and once with a lock whose shadow profile has other reviewers, thresholds, outside checks, responses and parallelism
- **THEN** both runs request the same invocations with the same documents and fire the same transitions, and only the second log holds decisions with `MODE_SHADOW`, one after each gate decision

### Requirement: [SHD-008] Form 31's own runs compare with the public default
Form 31's own lock SHALL name the profile `default` of the public set as its shadow profile, beside the profile `self-development` of Form 31's own set, so that Form 31's own runs record what the public default rules would have decided. The own level's shadow settings SHALL be those of the public `default`, and the `f31 report` of a plan played with them SHALL show both profiles' decisions, counted once per attempt of each gate (change-report RPT-007), the plan's stops and its metrics.

#### Scenario: Form 31's own lock
- **WHEN** form31 reads the level of `.form31/form31.txtpb`
- **THEN** the lock chooses `self-development` of the set `form31` and names `default` of the set `public` as its shadow profile, and the level has shadow settings

#### Scenario: The shadow settings are the public default's
- **WHEN** form31 reads the level of `.form31/form31.txtpb` and the level of a lock that chooses the profile `default` of the public set it pins
- **THEN** the shadow settings of the first are the settings of the second

#### Scenario: The report of a run compared with the public default
- **WHEN** a plan is played to its merge with the own level's shadow settings, waiting once for its approval, and `f31 report --json` reads its log
- **THEN** for each gate that the log decides, the report's counts of agreements, disagreements and not evaluated add up to the gate's enforced outcomes, one per attempt, and equal the log's shadow decisions compared once per attempt by RPT-007's rules; it lists a stop of the cause approval, and its tokens and attempts are those of the log
