<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# Design: create-the-plans

The decisions that bind this change are in getpumi/design: 0302 to 0305, 0317, 0319, 0320, 0322 to 0324, 0337 to 0341, and 0342 to 0345, which Michael made for this change, made from 2026-11-27 to 2026-11-29 for getpumi/pumi#154 and #157 to #160. Read them, the decisions index and the AGENTS.md of this repository before planning. This is the last plan of epic E15: after it, a handed-over epic goes from `pumi refine` to plans that run in its track, with no step by hand.

## What this run builds, and what it does not

This run changes the code of getpumi/pumi only: `api/`, `internal/`, `cmd/` and `conformance/`. The files in `.pumi/` are protected paths; if Pumi's own runs need a change there, such as a model role, list it in the plan, and the thread that runs this plan makes it in the same pull request. The adapters at the commits that `.pumi/pumi.txtpb` pins read the harness invocation with protojson's default options and fail on a field they do not know (see the Facts in AGENTS.md), so give an agent what it reads through the task text, as the kernel does for the check, and add no field to a message that the runner passes to adapters.

- The refinement workflow (`internal/kernel/refinement`), which E15.2 and E15.3 built, checks the narratives and, on a pass, waits in `refining`, from which a person's approval moves the plan to `refined` (decision 0337). This change replaces that approval with the creation of the plans: one change per sub-narrative (PLN-001), the proposed order (PLN-002), the person's confirmation or change of the order, `plan.added` for each plan with its change tree (PLN-003), and the end in `refined` (PLN-005).
- The kernel adds a plan's change folder to the trunk's tree when the plan starts (decision 0320, PLN-004). Today `PlanAdded` has no field for the change tree, and a plan's first input tree is the trunk's tree (decisions 0209 and 0315).
- The refinement plan takes no slot of the parallelism setting from its start until it is final (decisions 0338 and 0339).
- Decision 0341 says that the person's confirmation of the order is an approval, which `approved.by` already records, so the fact catalog stays at its budget of 20. Checked at getpumi/pumi `958d022`: no `pumi` command records an approval today, and no core policy permits a person's `approve` action (`api/policy/core.cedar`; `invariant.people-decide` only forbids it for others). The confirmation must work end to end through a `pumi` command in this change, with a test through `pumi run`, because the plan of E15.3 could not show its override end to end for the same reason.
- A new event type counts against the budget of decision 0017 (25 event types), and a new fact against its 20 facts, which are all used. Count before you add one. Gates are code: a verdict that moves a plan is read from a fact by a gate.
- A written change must pass the door check of the plan that starts from it (decisions 0318 and 0327, `check-narratives` of the OpenSpec adapter): its proposal has a `## Narrative` that is a narrative in the form of decision 0276, with an agreement line, and any delta for a new capability has a `## Purpose`. A change with no deltas passes the door check; the plan's own planning writes its requirements (decision 0304).
- The plan's name is its change's name (decision 0283).

## Answers to the planning questions

The planner chooses the shapes, names and numbers of fields, messages, enums, event types, files and internal details itself, within the decisions this file names. It asks a question only when the narrative or a recorded decision leaves the behavior open or conflicts with the work, or for a name that people use, such as a command, a flag or a model role, and it records its other choices in the plan for plan review to judge.

These questions were put to Michael on 2026-11-29 by the first planning pass. The answers below are the ones recommended to him; plan with them and do not ask them again.

### Q1 (the planner's q1)

What are the name and form of the command with which a person confirms or changes the proposed order?

Answer: `pumi confirm [--config <file>] [--depends-on <plan>=[<plan>,...]]... <refinement plan>`. Each `--depends-on` replaces one proposed plan's dependencies, and `<plan>=` with nothing after it removes them all. A plan that no flag names keeps its proposed dependencies. The command records the approval and adds the plans in one append, and `pumi status` prints the command under the proposal.

### Q2 (the planner's q2)

Which model role runs the agent that writes the changes and proposes the order?

Answer: the existing `planner` role.

### Q3 (the planner's q3)

Should a plan's base tree be the trunk's tree with the change folder?

Answer: Yes. The base tree is the trunk's tree with the change folder, and the base commit stays the trunk's commit. A new decision record changes decision 0320 for this.

### Q4 (the planner's q4)

What does a person do when the written changes or the proposed order cannot be confirmed?

Answer: as the planner proposed: `pumi confirm` refuses it with the reason and appends nothing (PLN-007); the person can cancel the refinement plan and hand the epic over again, and an answer in `confirming-escalated` runs the writer again. No separate reject command.

### Q5 (the second planning pass's q2)

How does a plan reach `confirming-escalated`?

Answer: the planner's own answer, a detail of the workflow: it is where the writing escalates on its way to `confirming`, when the writer is in doubt, fails after its retries or reaches a cap, and an answer there goes back to `refining` on resume. Nothing in `confirming` escalates; a person who cannot confirm the proposal cancels the refinement plan and hands the epic over again.

### Q6 (the plan review gate, twice)

Plan review passed the plan twice, and the planReview gate stopped it for a person because the plan named changes to the recorded decisions 0320, 0337 and 0141. Michael decided each of them, and getpumi/design records them: 0343 (the base tree holds the change folder; changes 0320), 0344 (`refining` is the agent run that writes the changes, and the plan waits in `confirming`; changes 0337) and 0345 (the gate action `confirmation`, which permits when `approved.by` is not empty, and the core policy `core.person-approve`; changes 0141).

Answer: the plan follows these recorded decisions and changes none. Leave the decision field of every change in the planning output empty: a change that names a decision stops the plan for a person again.

### Q7 (the fourth planning pass's q1)

Whose name and which date go in the agreement line of each written proposal's `## Narrative`, and how does `pumi confirm` check it?

Answer: the person who handed the document over, as the log names them (the `/person/<id>` source of the refinement plan's `plan.added`), and the UTC date of that `plan.added`: `Agreed by <person> on <YYYY-MM-DD>.` The kernel puts this exact line in the writing's task. `pumi confirm` checks that the `## Narrative` holds the sub-narrative word for word and then that line. The door check of each plan still judges the form.

## The requirements

The spec delta's requirements and scenarios were written by hand in the refinement of E15 and agreed by Michael. Planning completes them where the work needs it (decision 0304), and lists each change it made.

## The planner's changes to the definition of done

The first planning pass completed the spec deltas: PLN-001 to PLN-005 as changed, PLN-006 and PLN-007, and the MODIFIED HND-004 of `epic-handoff` (its changes c1 to c6). The second planning pass could not write the files, because the harness refused its edits, so it gave the split of HND-004, PLN-001 and PLN-007 that the spec gate asked for as text, and the thread wrote it to the deltas: PLN-001 is split into PLN-001, PLN-008 and PLN-009; PLN-007 into PLN-007, PLN-010, PLN-011 and PLN-012; and HND-005 is added beside HND-004. OpenSpec refuses a MODIFIED requirement that drops a scenario of the living one, so HND-004 keeps the no-slot rule and its scenario, and HND-005 holds only the missing door state. They are on the trunk, and `openspec validate --strict` passes. Check them and keep them unless they are wrong, and list them as your changes.

The planning of the fifth attempt added the agreement line (Q7) to the deltas, and its next pass, whose edits the harness refused again, gave the split of HND-006 out of HND-004 and PLN-013 out of PLN-009 that the spec gate asked for; the thread wrote them as given.
