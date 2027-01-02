<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# Design: check-the-narratives

The decisions that bind this change are in getpumi/design: 0302 to 0305, 0317, 0319, 0322 to 0324, 0337 and 0338, made from 2026-11-27 to 2026-11-29 for getpumi/pumi#154, #158 and #159. Read them, the decisions index and the AGENTS.md of this repository before planning. Decision 0320 (plan.added names the plan's change tree) and the creation of the epic's other plans and the confirmation of their order belong to the last plan of the epic (E15.4); do not build them here.

## What this run builds, and what it does not

This run changes the code of getpumi/pumi only: `api/`, `internal/`, `cmd/` and `conformance/`. The files in `.pumi/` are protected paths; if Pumi's own runs need a change there, such as a model role for the check in `.pumi/pumi.txtpb`, list it in the plan, and the thread that runs this plan makes it in a pull request of its own after this change merges. The adapters at the commits that `.pumi/pumi.txtpb` pins read the harness invocation with protojson's default options and fail on a field they do not know (see the Facts in AGENTS.md), so give the check what it reads through the task text, as the kernel does for the narratives today, and add no field to a message that the runner passes to adapters.

- The refinement workflow (`internal/kernel/refinement`), which E15.2 built with a waiting initial state `refining` and the final states `refined` and `sent-back` (HND-004, decision 0337), gains the check of this change: an agent invocation that reads the handoff document that `pumi refine` kept in the log (`PlanAdded.handoff`) against the standard of decision 0322, and returns a verdict, send-back findings with their evidence, and notes for planning (NCK-001 to NCK-004).
- A send-back ends the refinement plan in `sent-back`, and a person can read the findings (NCK-005).
- A pass leaves the refinement plan where E15.4 can add the creation of the plans and the person's confirmation of their order. Until then, keep the person's approval that moves the plan to `refined` (decision 0337).
- The refinement workflow is built into the release (decisions 0166 and 0337); the check's task text is a file beside its workflow file, as the first workflow's task texts are.
- A new event type counts against the budget of decision 0017 (25 event types), and a new fact against its 20 facts. Count before you add one. Gates are code: a verdict that moves a plan is read from a fact by a gate, as plan review's is.

## Answers to the planning questions

The planner chooses the shapes, names and numbers of fields, messages, enums, event types, files and commands itself, within the decisions this file names. It asks a question only when the narrative or a recorded decision leaves the behavior open or conflicts with the work, and it records its other choices in the plan for plan review to judge.

These questions were put to Michael on 2026-11-29, Q1 and Q2 before planning and Q3 and Q4 by the first planning pass. He chose the answers below, and decisions 0339 to 0341 in getpumi/design record them (design pull request #139). Plan with them and do not ask them again.

### Q1

Decision 0338 leaves open whether the agent invocations that later plans of E15 add to the refinement workflow count against the parallelism setting. Does the check count?

Answer: No. The refinement plan takes no slot of the parallelism setting, also while its check runs.

### Q2

Which model role runs the check?

Answer: A model role of its own, `refinement-checker`, which the configuration maps to a model like any other role. In Pumi's own runs it is on Opus; the thread adds it to `.pumi/pumi.txtpb` after this change merges.

## The requirements

The spec delta's requirements and scenarios were written by hand in the refinement of E15 and agreed by Michael. Planning completes them where the work needs it (decision 0304), and lists each change it made.

### Q3 (the planner's q1-last-fact)

The check's verdict needs a fact that a gate reads. The catalog holds 19 facts and the budget of decision 0017 is 20. Should the check add a new fact, or reuse an existing one such as plan.review?

Answer: Add `refinement.check`, keyed by plan and invocation. The catalog is then at its budget of 20; E15.4's confirmation of the order of the plans is a person's approval, which approved.by already gives.

### Q4 (the planner's q2-role-resolution)

Should `pumi run` refuse a configuration that neither lists the refinement workflow's model role `refinement-checker` nor sets a default role?

Answer: Yes. Resolve the refinement workflow's roles in the same way as the first workflow's (decision 0257). The thread adds the role, and `max_attempts` for the check's gate, to `.pumi/pumi.txtpb` in a commit of its own in the same pull request, so that Pumi's own runs keep working.

## The planner's changes to the definition of done

An earlier planning pass of this plan completed the spec deltas: an added scenario under NCK-002, a scenario under NCK-005 for `pumi status`, NCK-006 to NCK-008 and the MODIFIED HND-004; the thread shortened HND-004 and split NCK-007 into NCK-007 and NCK-008, because strict validation refuses a requirement text over 500 characters. They are on the trunk. Check them and keep them unless they are wrong, and list them as your changes.
