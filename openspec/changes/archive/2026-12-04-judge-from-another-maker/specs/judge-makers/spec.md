<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

A project can require that a model's work be judged by a model from another maker, strictly or with a warning.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## ADDED Requirements

### Requirement: [MKR-001] The maker settings of a profile
A profile SHALL be able to set `other_maker`, off when unset, enforce or warn, for `planReview`, `ambiguity` and `conformance`, and `distinct_makers` for `planReview` and `conformance`. pumi SHALL refuse either for another gate, naming the gate. Those gates' decisions SHALL read them as `otherMaker` (`off`, `enforce` or `warn`) and `distinctMakers`. The configuration file's `settings` section has neither, so without a lock both are off.

#### Scenario: A profile that requires another maker for the scope gate
- **WHEN** the lock chooses a profile that gives the gate `scope` the setting `other_maker` warn
- **THEN** pumi run refuses to start, naming `scope`

#### Scenario: A profile that requires distinct makers for the ambiguity gate
- **WHEN** the lock chooses a profile that gives the gate `ambiguity` the setting `distinct_makers`
- **THEN** pumi run refuses to start, naming `ambiguity`

#### Scenario: A profile that enforces another maker for plan review
- **WHEN** the lock chooses a profile that gives `planReview` the setting `other_maker` enforce and `distinct_makers`
- **THEN** the planReview gate's decisions read `otherMaker` `enforce` and `distinctMakers` true

#### Scenario: No lock
- **WHEN** pumi runs with a configuration file that names no lock
- **THEN** the decisions of the planReview, ambiguity and conformance gates read `otherMaker` `off` and, for planReview and conformance, `distinctMakers` false

### Requirement: [MKR-002] The makers of the judged work
The makers of judged work SHALL be those that its work runs' results recorded: the plan's runs with a result, requested before the judge's run, whose output message is `PlanningOutput` for plan review and the second opinion, or `ImplementationOutput` for the conformance audit. A judge's run SHALL be from another maker only when it recorded a maker, there is a work run, every work run recorded a maker, and none recorded the judge's.

#### Scenario: A planner and a reviewer of two makers
- **WHEN** the plan's only planning run recorded the maker `Anthropic` and its plan review recorded `OpenAI`
- **THEN** the review is from another maker, and the work's makers are `Anthropic`

#### Scenario: After a fallback to another adapter
- **WHEN** the planner's role fell back to its fallback on another adapter, so that the planning run recorded the fallback model's maker `OpenAI`, and the plan review recorded `OpenAI`
- **THEN** the review is not from another maker

#### Scenario: Work runs of two makers
- **WHEN** the plan has two implementing runs with results, one that recorded `Anthropic` and one that recorded `OpenAI`, and the audit recorded `OpenAI`
- **THEN** the audit is not from another maker

#### Scenario: A maker that was not recorded
- **WHEN** the plan's planning run recorded `Anthropic` and the plan review recorded no maker
- **THEN** the review is not from another maker

#### Scenario: No work run
- **WHEN** the plan has no implementing run with a result before its audit, which recorded `OpenAI`
- **THEN** the audit is not from another maker

### Requirement: [MKR-003] The verdict counts name the makers
`plan.review` and `conformance.audit` SHALL also give, of the verdicts they count: the passing ones from another maker (`otherMakerPass`), the number of distinct recorded makers of the passing ones (`passMakers`) and of the passing ones from another maker (`otherMakerPassMakers`), the maker of each counted verdict (`makers`), and the makers of the judged work (`workMakers`), by MKR-002.

#### Scenario: Two reviews, one from another maker
- **WHEN** the planning run recorded `Anthropic`, and the plan's last plan review round has two passing reviews of the head tree, one that recorded `Anthropic` and one that recorded `OpenAI`
- **THEN** `plan.review` has pass 2, otherMakerPass 1, passMakers 2, otherMakerPassMakers 1, makers `Anthropic` and `OpenAI`, and workMakers `Anthropic`

#### Scenario: Two audits from the same other maker
- **WHEN** the implementing run recorded `Anthropic`, and the audit round has two passing audits of the head tree that both recorded `OpenAI`
- **THEN** `conformance.audit` has pass 2, otherMakerPass 2, passMakers 1 and otherMakerPassMakers 1

### Requirement: [MKR-004] The second opinion's maker
`ambiguity.opinions` SHALL also give whether the second opinion is from another maker (`fromOtherMaker`), by MKR-002, the second opinion's recorded maker (`makers`) and the makers of the planning runs before it (`workMakers`).

#### Scenario: A second opinion from another maker
- **WHEN** the planning run recorded `Anthropic` and the second opinion recorded `OpenAI`
- **THEN** `ambiguity.opinions` has fromOtherMaker true, makers `OpenAI` and workMakers `Anthropic`

#### Scenario: A second opinion from the same maker
- **WHEN** the planning run and the second opinion both recorded `Anthropic`
- **THEN** `ambiguity.opinions` has fromOtherMaker false

### Requirement: [MKR-005] A same-maker pass does not count when strict
With `otherMaker` enforce, the planReview and conformance gates SHALL count only passing verdicts from another maker toward the passes they need, and `distinctMakers` only their makers, while any failing verdict still denies the gate. The ambiguity gate SHALL pass only a second opinion from another maker. A gate that same-maker passes would pass is denied, and with no failing verdict the plan escalates.

#### Scenario: A plan review from the same maker
- **WHEN** planReview has `otherMaker` enforce and 1 reviewer, and the round's one review passes the plan and is not from another maker
- **THEN** the planReview gate is denied, the retry is denied, and the plan escalates

#### Scenario: A plan review from another maker
- **WHEN** planReview has `otherMaker` enforce and 1 reviewer, and the round's one review passes the plan and is from another maker
- **THEN** the planReview gate passes, and no warning is recorded

#### Scenario: A same-maker audit fails the tree
- **WHEN** conformance has `otherMaker` enforce and 2 reviewers, and the round has a passing audit from another maker and a failing audit from the same maker
- **THEN** the conformance gate is denied, and the retry is allowed

#### Scenario: A second opinion from the same maker
- **WHEN** ambiguity has `otherMaker` enforce, and the second opinion agrees on every question and is not from another maker
- **THEN** the ambiguity gate is denied, and the plan escalates

### Requirement: [MKR-006] A same-maker pass counts with a warning when lenient
With `otherMaker` warn, every verdict SHALL count as with no requirement. When a gate passes on them and a counted passing verdict, or the second opinion, is not from another maker, only a `@response("warn")` policy SHALL allow it, under the warnings cap, so that a `warning.raised` is recorded for the gate; at the cap the gate SHALL be denied. With every such verdict from another maker the gate passes with no warning.

#### Scenario: A plan review from the same maker
- **WHEN** planReview has `otherMaker` warn and 1 reviewer, the open warnings are under the cap, and the round's one review passes the plan and is not from another maker
- **THEN** the planReview gate passes, the decision is warned, and a `warning.raised` for the gate `planReview` is appended

#### Scenario: An audit from another maker
- **WHEN** conformance has `otherMaker` warn, and the round's one audit passes the tree and is from another maker
- **THEN** the conformance gate passes, and no warning is recorded

#### Scenario: The warnings are at the cap
- **WHEN** conformance has `otherMaker` warn, the open warnings equal the cap, and the round's one audit passes the tree and is not from another maker
- **THEN** the conformance gate is denied

#### Scenario: A second opinion from the same maker
- **WHEN** ambiguity has `otherMaker` warn, the open warnings are under the cap, and the second opinion agrees on every question and is not from another maker
- **THEN** the ambiguity gate passes with a warning, and the plan goes back to planning

#### Scenario: A same-maker review fails the plan
- **WHEN** planReview has `otherMaker` warn, and the round's one review fails the plan and is not from another maker
- **THEN** the planReview gate is denied, and the retry to planning is allowed

### Requirement: [MKR-007] Passing verdicts from distinct makers
With `distinctMakers` true, the planReview and conformance gates SHALL also need the counted passing verdicts to come from at least as many distinct recorded makers as the gate's reviewers setting: `passMakers`, or `otherMakerPassMakers` under enforce. With it false, the makers of the passing verdicts are not compared with each other.

#### Scenario: Two reviews from one maker
- **WHEN** planReview has 2 reviewers, `distinctMakers` true and `otherMaker` off, and both reviews of the round pass the plan and recorded `OpenAI`
- **THEN** the planReview gate is denied

#### Scenario: Two reviews from two makers
- **WHEN** planReview has 2 reviewers, `distinctMakers` true and `otherMaker` off, and the round's two passing reviews recorded `Anthropic` and `OpenAI`
- **THEN** the planReview gate passes

#### Scenario: Distinct makers not required
- **WHEN** conformance has 2 reviewers, `distinctMakers` false and `otherMaker` off, and both audits of the round pass the tree and recorded `OpenAI`
- **THEN** the conformance gate passes

### Requirement: [MKR-008] The default level warns
The public set's profile `default` SHALL set `other_maker` warn for `planReview`, `ambiguity` and `conformance`, and SHALL set `distinct_makers` for no gate.

#### Scenario: The default profile
- **WHEN** the lock chooses the public set's profile `default`
- **THEN** the planReview, ambiguity and conformance gates' decisions read `otherMaker` `warn`, and planReview's and conformance's read `distinctMakers` false

### Requirement: [MKR-009] The same at both levels
For a run whose lock chooses the public set's profile `default`, a plan review, an audit or a second opinion from the same maker as the work SHALL pass its gate with a warning, and one from another maker with none. For a run with `.pumi/pumi.txtpb` as it stands on trunk, which sets no maker requirement, both SHALL pass with no warning.

#### Scenario: The default level
- **WHEN** the lock chooses the public set's profile `default`, and in turn a plan review, an audit and a second opinion each agree with the work, first from the work's maker and then from another maker
- **THEN** each gate passes, with a warning the first time and with none the second time

#### Scenario: Pumi's own level
- **WHEN** pumi reads `.pumi/pumi.txtpb`, and the same plan reviews, audits and second opinions are given
- **THEN** each gate passes with no warning
