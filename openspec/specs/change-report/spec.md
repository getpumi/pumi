# change-report Specification

## Purpose

A person can ask Pumi for a report of one change or of a group of changes: tokens, money, time, attempts, every stop with its cause and length, warnings, overrides and reversals, and where the comparison rules agreed or disagreed with the real ones. The report can be read as text or as data, and it can be made from a log that was copied away from the machine where the work ran.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-11.

## Requirements

### Requirement: [RPT-001] pumi report prints the run metrics per plan and per track
`pumi report` SHALL print, for each plan of the log under its track and for each track, the run metrics of decision 0061: tokens and cost as RPT-006 sums them, wall time from its `plan.added` to its last `transition.fired`, attempts per gate counted as the attempts fact counts them, enforced gate outcomes per gate, one per attempt (RPT-007), and the counts of its warnings, overrides and ruling reversals. `--plan` and `--track` SHALL limit it to the plans named.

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

### Requirement: [RPT-002] The report lists the stops by cause
The report SHALL list each wait of a plan for a person, as person-waits WAI-004 bounds it, with its cause, its start, its end and its length, and SHALL give per plan and per track the number and the total length of the waits of each cause. A wait with no later `transition.fired` SHALL be shown as open, with no end, and its length up to the time of the last event of the log.

#### Scenario: A wait that ended
- **WHEN** a plan enters `implementing-escalated` with the wait cause attempts used up at 10:00 and its next `transition.fired` is at 10:30
- **THEN** the report lists a stop of the cause attempts used up from 10:00 to 10:30, 30m long, and the plan's total for that cause is 1 stop of 30m

#### Scenario: An open wait
- **WHEN** a plan entered `awaiting-approval` with the cause approval at 11:00 and the last event of the log is at 11:20
- **THEN** the report lists an open stop of the cause approval from 11:00, 20m long so far

#### Scenario: Two causes
- **WHEN** a plan stopped once for approval and twice for a cap
- **THEN** its totals show 1 stop of the cause approval and 2 of the cause cap reached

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

### Requirement: [RPT-004] The report as JSON
`pumi report --json` SHALL print the same report as one JSON object: the tracks, each with its plans and totals, each plan with its metrics, its stops and its comparison, the cost in microdollars and the lengths in seconds, with the same numbers as the text.

#### Scenario: The same numbers
- **WHEN** a person runs `pumi report` and `pumi report --json` on the same log
- **THEN** the JSON parses, and its tokens, cost, attempts, stops and comparison counts of each plan and track are those of the text

### Requirement: [RPT-005] The report reads a log copied out of its clone
`pumi report --log <file>` SHALL read the copy of a clone's `log.jsonl` at that path, with no clone, no configuration and no running pumi, and SHALL leave out the lines after the head when a `head` file is beside it. It SHALL refuse a copy whose line does not parse as a Pumi event or does not chain to the line before it, naming the line, and SHALL change no file.

#### Scenario: A copied log
- **WHEN** a plan's run ends, its `log.jsonl` and `head` are copied to a directory outside any git clone, and the clone is removed
- **THEN** `pumi report --log` on the copy, run outside any clone, prints the report of that plan

#### Scenario: A damaged copy
- **WHEN** a line of the copy was changed, so that the next line's prevhash does not match it
- **THEN** `pumi report --log` fails and names the line

#### Scenario: Lines after the head
- **WHEN** the copy holds a line after the position its `head` names
- **THEN** the report leaves that line out

### Requirement: [RPT-006] The totals match the recorded usage
The tokens and cost of each plan, track and the whole report SHALL sum, for each invocation of the plans they cover, the usage of its `invocation.result`, or with none the last `usage.recorded` of it. An invocation that started and has no result SHALL be listed with its plan as running while its last lease holds, else as cut off, with that spend so far or as having no reported spend; a total that covers one with no reported spend SHALL say that it leaves it out.

#### Scenario: The sums
- **WHEN** a log holds invocation results of a plan whose usage sums to 12,345 tokens and 678,900 microdollars
- **THEN** the report shows for that plan, its track and the whole report 12,345 tokens and 0.68 dollars, and the JSON 678900 microdollars

#### Scenario: A running invocation
- **WHEN** an invocation of a plan has an `invocation.started`, a `usage.recorded` with 1,000 tokens and 3,000 microdollars, no `invocation.result`, and a lease that has not ended
- **THEN** the report lists it as running with a spend so far of 1,000 tokens, and 3000 microdollars in the JSON, and the totals of the plan and its track include them

#### Scenario: A run cut off with a recorded spend
- **WHEN** an invocation of a plan has an `invocation.started`, `usage.recorded` events with 1,000 and then 1,500 tokens, no `invocation.result`, and a lease that expired
- **THEN** the report lists it as cut off with a last recorded spend of 1,500 tokens, the totals of the plan and its track include those 1,500 tokens, and they leave out no spend

#### Scenario: A run cut off before its result
- **WHEN** an invocation of a plan has an `invocation.started`, no `usage.recorded`, no `invocation.result`, and a lease that expired
- **THEN** the report lists it as cut off with no reported spend, and the totals of the plan and its track say that they leave out the spend of 1 run with no reported spend

#### Scenario: Text and JSON
- **WHEN** a person runs `pumi report` and `pumi report --json` on a log with a running invocation and a run cut off
- **THEN** both show the same totals, the same runs running and cut off, and the same spend of each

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
