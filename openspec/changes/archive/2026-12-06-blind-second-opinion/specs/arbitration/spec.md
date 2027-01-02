<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [ARB-001] A dispute over a judged gate goes to arbitration
The first workflow's states `plan-review`, `comparing` and `conformance-audit` SHALL each try, on result and on in-doubt, the action `arbitrate` to the state's arbitration after their gate and retry and before escalate, so that a judged gate still denied with no retry, or with no verdict after every try, goes to arbitration instead of a person. The states of `spec`, `scope` and `budgets` SHALL NOT.

#### Scenario: Plan review does not agree with a change
- **WHEN** plan review passes the plan but does not agree with a change that the planning output lists, so that the gate and the retry are denied
- **THEN** `arbitrate` is decided next, and when it is allowed the plan goes to `plan-review-advocating`

#### Scenario: The audit still fails after its attempts
- **WHEN** the audit fails the tree and the conformance gate has no attempts left
- **THEN** the plan goes to `conformance-audit-advocating`

#### Scenario: The second opinion disagrees
- **WHEN** the compare run reports that the second opinion's answer to a question differs from the planning agent's
- **THEN** the plan goes to `comparing-advocating`

#### Scenario: No verdict after every try
- **WHEN** every try of plan review allowed by its attempts ends with no verdict
- **THEN** the plan goes to `plan-review-advocating`

#### Scenario: A measured gate
- **WHEN** the spec, scope or budgets gate is denied and its retry is denied
- **THEN** the plan escalates to a person, as before, with no `arbitrate` decision

### Requirement: [ARB-007] The disputed runs and their models
The disputed runs of a dispute SHALL be the plan's runs before it whose output is the judged gate's judge output or the output of the work it judges: planning and plan review for `planReview`, planning, the second opinion and the compare run for `ambiguity`, implementing and the audit for `conformance`. The result of every agent run SHALL record its model beside its maker: the model role's model, or the fallback's when the fallback ran.

#### Scenario: The model of a run
- **WHEN** an agent run of the model role `planner` on `claude-opus-5-5` succeeds
- **THEN** its `invocation.result` has the model `claude-opus-5-5` and the maker Anthropic

#### Scenario: The runs of an audit dispute
- **WHEN** the plan's planning ran on `claude-opus-5-5`, its implementing on `claude-sonnet-5-5` and its audit on `claude-opus-5-5`
- **THEN** the disputed models of the conformance dispute are `claude-sonnet-5-5` and `claude-opus-5-5`

#### Scenario: The runs of an ambiguity dispute
- **WHEN** the plan's planning ran on `claude-opus-5-5`, its second opinion on `claude-sonnet-5-5` and its compare run on `claude-fable-5-2`
- **THEN** the disputed models of the ambiguity dispute are `claude-opus-5-5`, `claude-sonnet-5-5` and `claude-fable-5-2`
