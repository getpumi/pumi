<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

Each time a change stops to wait for a person, Pumi records why: a question only a person can answer, an approval, attempts used up, a limit reached, a run that failed, or an outcome Pumi could not confirm. It also records when the wait ended, so the time a change spent waiting is known.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-11.

## ADDED Requirements

### Requirement: [WAI-001] A wait for a person has a cause
The kernel SHALL give the `transition.fired` that takes a plan into a wait for a person a `wait_cause` from a fixed list: question, approval, attempts used up, cap reached, failed run, in doubt. A wait for a person is a state entered by a transition whose action is `escalate` or `requestGrant`, or a state whose gate is `mergeApproval` or `confirmation`. Every other `transition.fired` SHALL have no wait cause.

#### Scenario: An escalation
- **WHEN** implementing fails and the retry is denied, so the plan goes to `implementing-escalated` on `escalate`
- **THEN** that `transition.fired` has a wait cause

#### Scenario: Awaiting approval
- **WHEN** the outside checks pass and the plan goes to `awaiting-approval` on `outsideChecks`
- **THEN** that `transition.fired` has the wait cause approval

#### Scenario: A move that does not wait
- **WHEN** planning goes to the spec gate on `advance`
- **THEN** that `transition.fired` has no wait cause

### Requirement: [WAI-002] How the cause is chosen
The cause SHALL be the first that holds: cap reached, when the trigger is `cap_reached` or `invariant.caps` denied a transition tried for the trigger; in doubt, when the trigger is `in_doubt`; approval, for `requestGrant`, a `mergeApproval` or `confirmation` gate, `exception-approving`, or a denial by `gate.approval` or `gate.approval.retry`; attempts used up, when `core.attempts-left` denied the retry; failed run, when the trigger is `failed`; question otherwise.

#### Scenario: A cap
- **WHEN** an invocation reaches its wall-time limit and the plan escalates on `cap_reached`
- **THEN** the cause is cap reached

#### Scenario: Attempts used up
- **WHEN** an implementing run fails and `core.attempts-left` denies the retry
- **THEN** the cause is attempts used up

#### Scenario: A failed run
- **WHEN** an implementing run fails and the retry is denied by no cap, approval or attempts policy
- **THEN** the cause is failed run

#### Scenario: In doubt
- **WHEN** a lease ends with no result and the retry is denied
- **THEN** the cause is in doubt

#### Scenario: A request for commands
- **WHEN** a planning run asks for commands beyond the ceiling and the plan goes to `planning-asking` on `requestGrant`
- **THEN** the cause is approval

#### Scenario: A question
- **WHEN** a run asks for an exception that cannot be argued, or the plan waits for its tasks for a person
- **THEN** the cause is question

### Requirement: [WAI-003] escalation.raised carries the cause
Each `escalation.raised` SHALL hold, beside its plan and its question, the cause of the wait that the transition it follows starts, the same as that `transition.fired`'s wait cause.

#### Scenario: The cause of an escalation
- **WHEN** a plan escalates on `cap_reached`
- **THEN** its `escalation.raised` has the cause cap reached

### Requirement: [WAI-004] Each event records when it was appended
The control plane SHALL write the CloudEvents `time` attribute of every event it appends, from its clock, in place of any time the appender gave, before the log chains it. Event validation SHALL refuse a `time` attribute that is not a timestamp. A wait SHALL start at the time of the `transition.fired` that has its cause and end at the time of the plan's next `transition.fired`.

#### Scenario: The time of an append
- **WHEN** the kernel appends a `transition.fired` while the control plane's clock reads 2026-12-11T10:00:00Z
- **THEN** the event in the log has that time

#### Scenario: A time the appender gave
- **WHEN** a person's `approval.recorded` comes with a time an hour earlier
- **THEN** the log holds the control plane's time instead

#### Scenario: A time that is not a timestamp
- **WHEN** an event has a `time` attribute that is a string
- **THEN** validation refuses it

#### Scenario: How long a wait lasted
- **WHEN** a plan enters `implementing-escalated` at 10:00 and the person's answer moves it back to implementing at 10:30
- **THEN** the wait's start is 10:00, its end is 10:30, from the times of the two `transition.fired`

### Requirement: [WAI-005] pumi status shows the cause of an open wait
`pumi status` SHALL show, for each plan whose last `transition.fired` has a wait cause, the cause in words and the time the wait started, and nothing in their place for a plan that does not wait.

#### Scenario: A plan that waits for approval
- **WHEN** a plan waits in `awaiting-approval`, entered at 2026-12-11T10:00:00Z
- **THEN** `pumi status` shows for it the cause approval and that time

#### Scenario: A plan that runs
- **WHEN** a plan is in implementing with its run going
- **THEN** `pumi status` shows no cause for it
