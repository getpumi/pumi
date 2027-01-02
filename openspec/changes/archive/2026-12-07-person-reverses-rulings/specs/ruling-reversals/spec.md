<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

Before a person approves the work, they see every ruling made along the way, and may reverse any ruling with a reason. No agent can appeal a ruling.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## ADDED Requirements

### Requirement: [RVS-001] Final approval lists every ruling of the plan
For a plan in a state of the mergeApproval gate, `pumi status` SHALL list under `Rulings: <plan>` each `arbitration.ruled` of the plan in log order: its event id, matter (the gate, or the request), for or against the work, reason, whether from other makers, and any reversal with its person and reason. It SHALL say how to reverse one with `pumi reverse`, and list `- none` for a plan with no ruling.

#### Scenario: A plan with a granted deferral and a plan review ruling
- **WHEN** p1 waits in `awaiting-approval`, an arbitration ruled for its plan review dispute from other makers, and another ruled for its deferral of "the Windows build" with the rule `0092` from the same maker
- **THEN** `pumi status` shows `Rulings: p1` with both rulings in log order, each with its event id, matter, "for the work" and reason, the second marked as not from other makers, and the line on `pumi reverse p1 <ruling> <reason>`

#### Scenario: A plan with no ruling
- **WHEN** p2 waits in `awaiting-approval` and the log has no `arbitration.ruled` of p2
- **THEN** `pumi status` shows `Rulings: p2` and `- none`

#### Scenario: A plan in another state
- **WHEN** p3 has a ruling and is in `implementing`
- **THEN** `pumi status` shows no `Rulings: p3`

#### Scenario: A reversed ruling
- **WHEN** a person reversed a ruling of p1 with the reason "the plan misses FOO-002"
- **THEN** that ruling's entry says it was reversed, by whom, with that reason

### Requirement: [RVS-002] A person reverses a ruling with a reason
`pumi reverse <plan> <ruling> <reason>...` SHALL append `ruling.reversed` with the plan, the ruling's event id, the person, the reason and the plan's current tree. It SHALL refuse, appending nothing, an empty reason, a plan not in a state of the mergeApproval gate, an id that is no ruling of the plan, a ruling already reversed on that tree, and a ruling for an exception with entries, which a person's own answer decided (EXC-010).

#### Scenario: A reversal
- **WHEN** p1 waits in `awaiting-approval` on tree-9, and a person runs `pumi reverse p1 <ruling> the plan misses FOO-002`
- **THEN** the log holds a `ruling.reversed` that names p1, the ruling, the person, the reason "the plan misses FOO-002" and tree-9

#### Scenario: No reason
- **WHEN** a person runs `pumi reverse p1 <ruling>` with no reason
- **THEN** the command fails with an error that says a reversal needs a reason, and appends nothing

#### Scenario: Before final approval
- **WHEN** p1 is in `implementing`
- **THEN** `pumi reverse p1 <ruling> why` fails with an error that says a ruling is reversed at final approval, and appends nothing

#### Scenario: Reversed already
- **WHEN** the ruling was reversed before on the tree that waits
- **THEN** `pumi reverse` fails and appends nothing

#### Scenario: Reversed on an earlier tree
- **WHEN** the ruling was reversed on tree-8, which the kernel denied, and p1 now waits on tree-9
- **THEN** `pumi reverse p1 <ruling> why` appends a `ruling.reversed` on tree-9

### Requirement: [RVS-003] Only a person reverses a ruling
The event type `dev.getpumi.ruling.reversed`, whose data is `pumi.events.v1alpha1.RulingReversed`, SHALL be appended only by a person, and the control plane SHALL decide `approve` for the plan before it appends one, so that `invariant.people-decide` denies any other principal. No agent output SHALL reopen a ruling: a reversed ruling still counts for ARB-012, EXC-003 and EXC-008.

#### Scenario: Who appends it
- **WHEN** the event types and their appenders are listed
- **THEN** `dev.getpumi.ruling.reversed` is among them, and its only appender is a person

#### Scenario: The kernel tries to append one
- **WHEN** the kernel or a runner appends a `ruling.reversed`
- **THEN** the control plane refuses the append

#### Scenario: A later dispute of a reversed matter
- **WHEN** a person reversed the plan's ruling for its plan review dispute, and plan review later fails again with no attempts left
- **THEN** `arbitrate` is denied by `core.arbitration.once` and the plan escalates to a person

#### Scenario: Asked again after a reversal
- **WHEN** a person reversed the ruling that granted a deferral with the rule `0092`, and a later implementing run asks for a deferral with the rule `0092`
- **THEN** the kernel appends no `exception.requested` and fires `failed`, as for any refused exception

### Requirement: [RVS-004] A reversal is bound to the tree
From the state of the mergeApproval gate, on `ruling.reversed`, the kernel SHALL try `reverse` before escalate. The core policy `core.reverse` SHALL permit `reverse` only when the `arbitration` of the reversed ruling's matter is reversed and its reversal tree is the decided tree, and `invariant.caps` SHALL forbid `reverse` over a hard cap. A reversal on any other tree SHALL change nothing but its record.

#### Scenario: On the tree to approve
- **WHEN** p1 waits in `awaiting-approval` on tree-9 and a person reverses a ruling of p1 on tree-9
- **THEN** `reverse` is allowed by `core.reverse` and the plan leaves `awaiting-approval`

#### Scenario: On another tree
- **WHEN** the `ruling.reversed` names tree-8 while the plan's tree is tree-9
- **THEN** `reverse` is denied and the plan goes to `awaiting-approval-escalated`

#### Scenario: Over a hard cap
- **WHEN** the plan's usage is over a hard cap when the reversal comes
- **THEN** `reverse` is denied by `invariant.caps` and the plan escalates

### Requirement: [RVS-005] The work goes back to where the ruling's work is done
The workflow schema SHALL let a transition hold for a reversal only: the kernel skips it unless its target is the reversed ruling's return state, the target of the `rework` transition of the state that ruled for a dispute, or the state that asked for a request. Under the archive step after the conformance audit, the plan SHALL go to `archived-implementing` instead, as a rejected approval does (decision 0380).

#### Scenario: A plan review ruling
- **WHEN** a person reverses the ruling of `plan-review-ruling` that passed p1's plan review
- **THEN** p1 goes from `awaiting-approval` to `planning` by `reverse`, and every other reversal transition is skipped

#### Scenario: An audit ruling
- **WHEN** a person reverses the ruling of `conformance-audit-ruling`
- **THEN** p1 goes to `implementing`

#### Scenario: A request ruling
- **WHEN** a person reverses the ruling on a deferral that an implementing run asked for
- **THEN** p1 goes to `implementing`

#### Scenario: After the conformance audit's archive step
- **WHEN** the project archives after the conformance audit and a person reverses any ruling of p1
- **THEN** p1 goes to `archived-implementing`

### Requirement: [RVS-006] The next task carries the reversal
After the kernel fires `reverse`, each next agent task of the plan SHALL hold `## A person's reversal of a ruling` with the ruling's matter, whether it was for or against the work, its reason and points, and the person's reason, and SHALL say that the person's reversal stands in place of the ruling and cannot be appealed, until one of the plan's agent runs reports an output, as a person's answer does (decision 0170).

#### Scenario: A plan review ruling reversed
- **WHEN** a person reversed the ruling for p1's plan with the reason "the plan misses FOO-002"
- **THEN** the next planning task has `## A person's reversal of a ruling` with the matter `planReview`, "for the work", the ruling's reason and "the plan misses FOO-002"

#### Scenario: After an output
- **WHEN** the planning run after the reversal reports an output, and plan review runs next
- **THEN** the plan review task has no `## A person's reversal of a ruling`

### Requirement: [RVS-007] A reversed exception ruling
After a reversal of a ruling on an exception request, a granted deferral SHALL be refused and a refused one granted, in `## Granted exceptions` and `## Refused exceptions` with the person's reason. A refused exception with entries SHALL be granted: the reversal SHALL carry the plan's current tree with each entry's content at its path, which the kernel takes as the plan's head, its paths as a person's changes (EXC-011).

#### Scenario: A granted deferral reversed
- **WHEN** an arbitration granted p1's deferral of "the Windows build", and a person reverses it with the reason "build it now"
- **THEN** p1 goes to `implementing`, whose task lists the deferral under `## Refused exceptions` with "build it now" and not under `## Granted exceptions`

#### Scenario: A refused license exception reversed
- **WHEN** an arbitration refused p1's license exception whose entry is `.pumi/license-exceptions.json`, and a person reverses it on tree-9
- **THEN** the `ruling.reversed` holds a tree that differs from tree-9 only at that path, holding the entry's content, with the path and its object, and the next implementing run starts from that tree

### Requirement: [RVS-008] A reversed command ruling
After the reversal of a ruling on a grant request, the request's commands SHALL be refused to the model role that asked, with the person's reason, when the ruling granted them, as ASK-009 refuses a person's no, and granted to it when the ruling refused them, as ASK-007 grants a person's yes.

#### Scenario: A granted command reversed
- **WHEN** an arbitration granted the implementer `go test ./internal/kernel/...`, and a person reverses it with the reason "make test runs it"
- **THEN** the next implementing task does not have the command and holds `## Refused commands` with it and "make test runs it"

#### Scenario: A refused command reversed
- **WHEN** an arbitration refused it, and a person reverses that ruling
- **THEN** the next implementing run has the command
