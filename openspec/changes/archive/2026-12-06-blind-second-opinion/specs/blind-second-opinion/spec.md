<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

When a plan leaves questions open, the second opinion answers them without seeing the planner's answers, and a fresh judge compares the two answers to each question. A question where they differ is argued out. A project may let the second opinion see the planner's answers instead, which counts as loosening its rules.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## ADDED Requirements

### Requirement: [BSO-001] The second opinion does not see the planner's answers
Unless the profile shows the answers (BSO-002), no part of the second opinion's task SHALL hold the planning agent's answer to an open question, and the task SHALL ask the run to answer each question on its own. Pumi SHALL NOT read whether a second opinion's answer says that it agrees: only the compare run decides that (decision 0432).

#### Scenario: A blind task
- **WHEN** the plan's last planning output has the question `q1`, "Which order?", with the agent's answer "File order.", and the plan goes to a second opinion at a level that does not show the answers
- **THEN** the second opinion's task lists `q1` with "Which order?", and no part of the task holds "File order."

#### Scenario: An answer that says it agrees
- **WHEN** the second opinion's answer to `q1` sets `agrees` to true, and the compare run reports that the answers to `q1` differ
- **THEN** `ambiguity.opinions` holds `q1` as disagreed

### Requirement: [BSO-002] Blind or shown is a profile setting
A profile's settings of the gate `ambiguity` SHALL take `show_answers`, false when unset, and pumi SHALL refuse it for any other gate, naming the gate. The configuration file's `settings` section has no such field, so without a lock the second opinion is blind. With `show_answers`, the second opinion's task SHALL list each question with the planning agent's answer.

#### Scenario: A profile that shows the answers
- **WHEN** the lock chooses a profile that sets `show_answers` for `ambiguity`, and the plan goes to a second opinion on the question `q1` with the agent's answer "File order."
- **THEN** the second opinion's task lists `q1` with "File order." as the planning agent's answer

#### Scenario: The setting on another gate
- **WHEN** the lock chooses a profile that sets `show_answers` for `planReview`
- **THEN** pumi run refuses to start, naming `planReview`

#### Scenario: No lock
- **WHEN** the configuration file names no lock
- **THEN** the second opinion's task holds no planning agent's answer

### Requirement: [BSO-003] A fresh compare run follows the second opinion
After a result of the second opinion, the first workflow SHALL go by `advance` to the state `comparing`, which decides the gate `ambiguity` and runs, in the gate role, the model role `comparer` with the task `compare-answers` and the output message `AnswerComparison`, and on `asked` waits in `comparing-asking` as ASK-005 says. The state `second-opinion` SHALL decide no gate, and on in-doubt SHALL retry and then escalate.

#### Scenario: From the second opinion to the compare run
- **WHEN** the second opinion's run has a result and `advance` is allowed
- **THEN** the plan goes to `comparing`, and the kernel requests a run of the model role `comparer` on the same tree

#### Scenario: The answers agree
- **WHEN** the compare run reports that the answers to every question agree
- **THEN** the ambiguity gate passes and the plan goes back to planning

#### Scenario: A second opinion with no verdict after every try
- **WHEN** every try of the second opinion allowed by its attempts ends in doubt
- **THEN** the plan escalates to `second-opinion-escalated`, with no `arbitrate` decision

### Requirement: [BSO-004] The compare run sees both answers
The compare run's task SHALL have a section `## The answers to compare` that lists each open question of the plan's last planning output with its id, its text, the planning agent's answer, and the answer of the plan's last second opinion after that output, with its evidence, or that it gave none. A second opinion's result that is no verdict SHALL count as giving no answer.

#### Scenario: Two questions
- **WHEN** the planning output has `q1` with the agent's answer "File order." and `q2`, and the second opinion answered `q1` with "Name order." and did not answer `q2`
- **THEN** the compare run's task lists `q1` with "File order." and "Name order.", and `q2` with the agent's answer and that the second opinion gave none

#### Scenario: A second opinion that is no verdict
- **WHEN** the last second opinion's result before the compare run is no verdict
- **THEN** the compare run's task says for each question that the second opinion gave no answer

### Requirement: [BSO-005] The compare run is a judge
`AnswerComparison` SHALL hold, for each question by its id, whether the two answers agree, a reason and evidence, and SHALL hold `points` as every judge's output and `command_requests` as the outputs of ASK-001. The runner SHALL check its evidence as a judge's (EVD-002 to EVD-004), its task SHALL hold Pumi's judging rules, and an agreement with no evidence, or any agreement of an output with a gaming point, SHALL count as one that does not agree.

#### Scenario: The output message
- **WHEN** `AnswerComparison` is read from the api module
- **THEN** it has `comparisons`, each with `question_id`, `agree`, `reason` and `evidence`, `points` and `command_requests`, and its JSON Schema has the properties `points` and `commandRequests`

#### Scenario: An agreement with no evidence
- **WHEN** the compare run reports that the answers to `q1` agree and gives no evidence for it
- **THEN** `ambiguity.opinions` holds `q1` as disagreed

#### Scenario: A misquote
- **WHEN** the compare run's output quotes a line that its input tree does not hold
- **THEN** its result is no verdict, and the compare run runs again

#### Scenario: The judging rules
- **WHEN** the kernel asks for a compare run
- **THEN** its task holds the section `## Pumi's judging rules, version 2`

### Requirement: [BSO-006] Both shipped levels answer blind
The public set's profile `default` and Pumi's own level SHALL leave `show_answers` unset, so that a run at either level asks the second opinion blind and decides the ambiguity gate on the compare run.

#### Scenario: The default level
- **WHEN** the lock chooses the public set's profile `default`
- **THEN** the level does not show the answers

#### Scenario: Pumi's own level
- **WHEN** pumi reads `.pumi/pumi.txtpb` and loads the level its lock chooses on trunk
- **THEN** the level does not show the answers

### Requirement: [BSO-007] Showing the answers is a loosening
Setting `show_answers` SHALL count as loosening the ambiguity gate (decision 0432), judged by the level on trunk as LVL-007 says: a plan whose tree sets it in the profile that the trunk's lock chooses SHALL still run with the trunk's blind second opinion, and only a run after the change is on trunk SHALL show the answers.

#### Scenario: A plan that shows the answers
- **WHEN** the trunk's profile leaves `show_answers` unset and a plan's tree sets it
- **THEN** the level read for the plan does not show the answers

#### Scenario: After the change is on trunk
- **WHEN** the change that sets `show_answers` is on trunk and pumi run starts again
- **THEN** the level shows the answers

### Requirement: [BSO-008] The compare role needs a grant
The model role `comparer` of the first workflow SHALL need a grant in the configuration, as every agent run's model role does (decision 0355), and pumi SHALL refuse a configuration that runs the first workflow without one. Pumi's own configuration SHALL grant `comparer` the read tool and the gateway's network only.

#### Scenario: A configuration with no grant for the compare run
- **WHEN** a configuration that runs the first workflow has grants for every model role but `comparer`
- **THEN** pumi refuses it with an error that names `comparer`

#### Scenario: Pumi's own grant
- **WHEN** pumi reads `.pumi/pumi.txtpb`
- **THEN** the grant of `comparer` has the tool kind read only, no commands, no write paths and the network access of the gateway

### Requirement: [BSO-009] An ambiguity dispute shows both answers
In an arbitration of the gate `ambiguity`, the section `## The dispute` SHALL list, for the compare run, each question with the planning agent's answer, the second opinion's answer, and whether the compare run found that they agree, with its reason, and the compare run's points.

#### Scenario: The advocate of an ambiguity dispute
- **WHEN** the compare run reported that the answers to `q1`, "File order." and "Name order.", differ, with the reason "the orders differ", and the plan goes to `comparing-advocating`
- **THEN** the advocate's task has `## The dispute`, which names `ambiguity` and lists `q1` with both answers, that they do not agree, and "the orders differ"
