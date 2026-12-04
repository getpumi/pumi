<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Background

- **Where it comes from.** Decision 0350 (2026-11-30, getpumi/design#145), issue getpumi/pumi#178. Michael chose in the Epic 10 closeout (2026-12-04) to build it before the next epic's refinement. The decision is to be evaluated in use.
- **What exists.** `internal/kernel/refinement/write-changes.md` is the task of the refining state; it asks for the `## Narrative` section, the epic narrative and the `Intended difference:` paragraph in `proposal.md`. `internal/cli/confirm.go`, `checkChange`, refuses a change whose narrative is not word for word or whose agreement line differs (PLN-012 in `openspec/specs/refinement-plans/spec.md`). PLN-008 lists the parts of a written change.
- **OpenSpec's rule.** OpenSpec 2.2.0's strict validation refuses a change without a `## Why` section of 50 to 1,000 characters or without a `## What Changes` section (decision 0275).
- **Not in scope.** The door check (`check-narratives`) and the spec gate are unchanged.

## Rough definition of done

A change that refinement writes holds `## Why` and `## What Changes`, and `pumi confirm` refuses one that lacks either section, naming the plan, with the log unchanged.
