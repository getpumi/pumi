<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## ADDED Requirements

### Requirement: [RPT-007] The report counts each attempt of a gate once
The report SHALL count each attempt of a gate once, with the decisions from one attempt that the attempts fact counts to the next: in the enforced outcomes with the outcome of its last decision that allowed or denied, any other outcome being skipped; in the comparison as a disagreement when any shadow decision differed, else not evaluated when any was not evaluated, else an agreement. An open attempt counts with its decisions. A decision of an action that is no gate counts alone.

#### Scenario: A wait on CI
- **WHEN** a plan enters `outside-checks` once, its `outsideChecks` gate is denied on 30 reads with a check pending, each read entering `outside-checks` again with `checks_pending`, and is then allowed, and the shadow decision of each read allows
- **THEN** the report shows for that plan 1 allow and 0 deny of `outsideChecks`, and 1 disagreement of `outsideChecks`, listed once with deny under the profile in use and allow under the shadow profile

#### Scenario: Not evaluated in an attempt that does not disagree
- **WHEN** an attempt of the budgets gate has two enforced decisions, the shadow decision of the first agrees and that of the second is not evaluated with the missing fact `budgets.breached`
- **THEN** the report counts 1 not evaluated and no agreement for `budgets`, and lists it once with `budgets.breached`

#### Scenario: A disagreement outweighs not evaluated
- **WHEN** an attempt of the scope gate has three enforced decisions whose shadow decisions are, in order, not evaluated, a different outcome and the same outcome
- **THEN** the report counts 1 disagreement and no not evaluated for `scope`, listed with the second pair, and lists no not evaluated for it

#### Scenario: An attempt that agrees throughout
- **WHEN** every shadow decision of an attempt of the spec gate has the outcome of its enforced decision
- **THEN** the report counts 1 agreement for `spec` and lists nothing for it

#### Scenario: One decision per attempt counts as before
- **WHEN** the scope gate of a plan is denied in its first attempt and allowed in its second, one decision each, and each shadow decision allows
- **THEN** the report shows 1 allow and 1 deny of `scope`, and 1 agreement and 1 disagreement for `scope`

#### Scenario: A deny then an allow with no counted transition between
- **WHEN** the scope gate of a plan is denied and then allowed from its escalated state, with no transition that the attempts fact counts between the two decisions, and each shadow decision allows
- **THEN** the report shows 1 allow and 0 deny of `scope` and 1 disagreement for `scope`

#### Scenario: An attempt still open
- **WHEN** the log ends while a plan waits in `outside-checks`, after three reads with a check pending whose `outsideChecks` decisions denied
- **THEN** the report shows 1 deny and 0 allow of `outsideChecks` for that plan

#### Scenario: An action that is no gate
- **WHEN** a plan has two enforced decisions of `retry`, each with a shadow decision of another outcome, and no transition between them
- **THEN** the report counts 2 disagreements for `retry`

#### Scenario: Text and JSON
- **WHEN** a person runs `pumi report` and `pumi report --json` on a log with a wait on CI
- **THEN** both show the same counts of each attempt once, in the gate outcomes and in the comparison

## MODIFIED Requirements

### Requirement: [RPT-001] pumi report prints the run metrics per plan and per track
`pumi report` SHALL print, for each plan of the log under its track and for each track, the run metrics of decision 0061: tokens and cost from its invocations' results, wall time from its `plan.added` to its last `transition.fired`, attempts per gate counted as the attempts fact counts them, enforced gate outcomes per gate, one per attempt (RPT-007), and the counts of its warnings, overrides and ruling reversals. `--plan` and `--track` SHALL limit it to the plans named.

#### Scenario: One plan
- **WHEN** a plan of the track `t` has two invocation results with 1,000 and 500 tokens and 0.10 and 0.05 dollars, was added at 10:00 and had its last transition at 12:30, entered the state of the gate `checks` twice, and has one `warning.raised` and one `override.recorded`
- **THEN** its line of the report shows 1,500 tokens, 0.15 dollars, a wall time of 2h30m, 2 attempts of `checks`, 1 warning, 1 override and 0 reversals

#### Scenario: A track
- **WHEN** the track `t` holds two plans with 1,500 and 2,500 tokens
- **THEN** the report's total of the track `t` shows 4,000 tokens

#### Scenario: Gate outcomes
- **WHEN** the enforced decision of the scope gate of a plan is a deny in one attempt and an allow in the next
- **THEN** the report shows for that plan 1 allow and 1 deny of `scope`

#### Scenario: Only the named plan
- **WHEN** the log holds the plans `a` and `b` and the person runs `pumi report --plan a`
- **THEN** the report shows the plan `a` and its track, and not the plan `b`

#### Scenario: A log with no times
- **WHEN** the events of a plan have no `time` attribute
- **THEN** the report shows its wall time as not known, and its other metrics

### Requirement: [RPT-003] The report compares the enforced and the shadow decisions
For each gate, per plan and per track, the report SHALL count the attempts of the gate whose shadow decisions, the `decision.made` with `MODE_SHADOW` caused by its enforced decisions, agree, disagree or are not evaluated, as RPT-007 settles them, and SHALL list each attempt that disagrees or is not evaluated once, with its plan, gate, the outcomes and missing facts of the pair that settled it. A log with no shadow decision SHALL say that it has no shadow profile.

#### Scenario: The two profiles disagree
- **WHEN** a plan's enforced scope decision allows and its shadow decision denies
- **THEN** the report counts 1 disagreement for `scope` and lists it with the plan, allow under the profile in use and deny under the shadow profile

#### Scenario: Not evaluated
- **WHEN** a shadow decision of the budgets gate has the outcome not evaluated with the missing fact `budgets.breached`
- **THEN** the report counts it as not evaluated, not as an agreement or a disagreement, and lists it with `budgets.breached`

#### Scenario: Agreement
- **WHEN** the enforced and the shadow decision of the spec gate both allow
- **THEN** the report counts 1 agreement for `spec` and lists nothing for it

#### Scenario: Several decisions in one attempt
- **WHEN** an attempt of the `outsideChecks` gate has 15 enforced decisions whose shadow decisions all differ from them
- **THEN** the report counts 1 disagreement for `outsideChecks` and lists it once, with the first pair

#### Scenario: No shadow profile
- **WHEN** the log holds no decision with `MODE_SHADOW`
- **THEN** the report says that the log has no shadow decisions, and shows no comparison
