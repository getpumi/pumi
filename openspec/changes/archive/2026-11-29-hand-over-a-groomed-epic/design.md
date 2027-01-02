<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# Design: hand-over-a-groomed-epic

The decisions that bind this change are in getpumi/design: 0302 to 0305, 0317, 0319, 0323 and 0324, made on 2026-11-27 and 2026-11-28 for getpumi/pumi#154 and #158. Decisions 0337 and 0338 were made on 2026-11-29 for this change. Read them, the decisions index and the AGENTS.md of this repository before planning. Decisions 0320 to 0322 belong to the later plans of the epic (E15.3 and E15.4); do not build them here.

## What this run builds, and what it does not

This run changes the code of getpumi/pumi only: `api/`, `internal/`, `cmd/` and `conformance/`. The files in `.pumi/` are protected paths; if Pumi's own runs need a change there, list it in the plan, and the thread that runs this plan makes it after the change merges.

- `pumi refine <file>` reads the handoff document of HND-001, refuses an incomplete one with the reason and appends nothing (HND-002), and otherwise appends, as the person, the events that keep the document in the log and add a track whose first plan is the refinement plan (HND-003). It commits nothing to the repository.
- The refinement plan runs the refinement workflow, not the workflow that the configuration names. Decision 0166 builds the workflow into the release; the refinement workflow is built in the same way. Until E15.3 and E15.4 add its other states, it holds only the final states refined and sent back.
- The refinement plan never merges (0319). Nothing in this change adds the epic's other plans; E15.4 does.
- A new event type counts against the budget of decision 0017 (25 event types), and a new fact against its 20 facts. Count before you add one. Decision 0156 names who may append each event type: a person appends what `pumi refine` appends, as `pumi add` does (decision 0198).

## The door check of the refinement plan

Decision 0318 makes a plan's first state a door check of the plan's change. A refinement plan has no change, and `pumi refine` refuses an incomplete document before the log changes, so the refinement workflow has no door state: `pumi refine`'s refusal is its door check (HND-003, decision 0337).

## Answers to the planning questions

The planner chooses the shapes, names and numbers of fields, messages, enums, event types, files and commands itself, within the decisions this file names. It asks a question only when the narrative or a recorded decision leaves the behavior open or conflicts with the work, and it records its other choices in the plan for plan review to judge.

Michael accepted the planner's answers to these questions on 2026-11-29. Plan with them and do not ask them again. Decisions 0337 and 0338 in getpumi/design record them (design pull request #138).

### Q1

What does the refinement workflow hold in this change, given that the workflow loader (decision 0168) refuses a state that the initial state cannot reach?

Answer: An initial wait state `refining` and the final states `refined` and `sent-back`, both with `merged: false`, so the refinement plan never merges (0319). From `refining`: on cancel.requested, to `sent-back` under `cancel`; on approval.recorded, to `refined` under `advance`, and otherwise back to `refining` under `escalate`. The approval transition is there only so that `refined` can be reached; E15.4 replaces it with the person's confirmation of the order. There is no door state and no state that invokes. HND-003 says this.

### Q2

Should a refinement plan hold a slot of the parallelism setting (decision 0189)?

Answer: No. A refinement plan starts as soon as it is added and does not count against the parallelism setting; the kernel's runningCount leaves it out (decision 0338). E15.3, which adds its agent states, decides whether those invocations count.

### Q3

What names the new track and the refinement plan?

Answer: `pumi refine [--track <track>] <file>`. The track defaults to the file's base name without `.md`, and the plan is `refine-<track>`. The control plane refuses a track that already has a plan, so the track is always new (decision 0337).

### Q-schema-version

Should the event schema version (api/events SchemaVersion, 0.1.0) be raised, given that plan.added gets new fields?

Answer: No. The fields are additive, and under decision 0334 only a breaking change raises the minor version under 0.y.z. Keep 0.1.0.

### Q-dependents

Should the control plane refuse a plain plan that depends_on a refinement plan, since a refinement plan never merges?

Answer: No, not in this change. E15.4 decides how the epic's other plans join the track and what they depend on.

## The requirements

The spec delta's requirements and scenarios were completed by an earlier planning pass of this plan, from the answers above, and are on the trunk. Check them and keep them unless they are wrong.
