<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [JDG-004] The second opinion sees the questions
The task of the second opinion SHALL have a section `## The open questions` that lists each open question of the plan's last planning output with its id and its text, and with the planning agent's own answer only when the profile shows the answers (blind-second-opinion BSO-002). The second opinion's output SHALL give, for each question by its id, its own answer with its evidence.

#### Scenario: Two questions
- **WHEN** the plan's last planning output has the questions `q1` and `q2`, each with the agent's answer, and the plan goes to a second opinion at a level that does not show the answers
- **THEN** the second opinion's task has a section `## The open questions` that lists `q1` and `q2` with their texts and without the agent's answers

#### Scenario: Two questions, shown
- **WHEN** the same planning output goes to a second opinion at a level that shows the answers
- **THEN** the section lists `q1` and `q2` with their texts and the agent's answers

### Requirement: [JDG-005] The second opinion's answers are a fact
The control plane SHALL project `ambiguity.opinions` for the plan and the named compare run: the number of open questions of the plan's last planning output before the run; the ids of those that the run did not report as agreeing or that the plan's last second opinion before it did not answer, or all of them when either lists a gaming point, sorted; and the model roles of that second opinion and the run. It SHALL be missing for any other run.

#### Scenario: Every answer agrees
- **WHEN** the planning output has the questions `q1` and `q2`, the second opinion answers both, and the compare run reports with evidence that the answers to both agree
- **THEN** `ambiguity.opinions` has questions 2 and no disagreed question

#### Scenario: One answer disagrees and one is missing
- **WHEN** the planning output has the questions `q1`, `q2` and `q3`, the second opinion does not answer `q3`, and the compare run reports that the answers to `q1` agree and to `q2` differ
- **THEN** `ambiguity.opinions` has questions 3 and the disagreed questions `q2` and `q3`

#### Scenario: A gaming point
- **WHEN** the second opinion lists a gaming point, and the compare run reports with evidence that every answer agrees
- **THEN** `ambiguity.opinions` holds every question as disagreed

#### Scenario: Not a second opinion
- **WHEN** the named run is a plan review
- **THEN** `ambiguity.opinions` is missing

#### Scenario: Not a compare run
- **WHEN** the named run is a second opinion
- **THEN** `ambiguity.opinions` is missing

### Requirement: [JDG-006] The ambiguity gate decides on the opinions
The public policy set SHALL permit the ambiguity gate when `ambiguity.opinions` counts at least one question and no question that the compare run did not report as agreeing. The plan SHALL then go back to planning; otherwise it SHALL go to arbitration (ARB-001), and when arbitration is denied or gives no ruling it SHALL escalate to a person, whose answer sends it back to planning or whose override passes the gate.

#### Scenario: The opinions agree
- **WHEN** the compare run reports that the planning agent's and the second opinion's answers agree on every open question
- **THEN** the ambiguity gate passes and the plan goes back to planning

#### Scenario: The opinions disagree
- **WHEN** the compare run reports that the answers to one question differ
- **THEN** the ambiguity gate is denied and the plan goes to `comparing-advocating`, or escalates when `arbitrate` is denied

#### Scenario: A person overrides
- **WHEN** the plan escalated from the compare run and a person overrides the ambiguity gate for the tree
- **THEN** the plan goes back to planning

### Requirement: [JDG-007] Planning gets the second opinion's answers
When the plan's last compare run has a result later than its last planning output, the task of the next planning run SHALL have a section `## The second opinion` that lists each question with the planning agent's answer, the second opinion's answer and whether the compare run found that they agree. Any other task SHALL have no such section.

#### Scenario: Planning after the second opinion
- **WHEN** the ambiguity gate passed and the plan goes back to planning
- **THEN** the planning task has the section `## The second opinion` with each question, both answers and whether they agree

#### Scenario: The first planning run
- **WHEN** the plan's first planning run is requested
- **THEN** its task has no section `## The second opinion`
