<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Background

- **Where it comes from.** Decision 0350 (2026-11-30, getpumi/design#145), issue getpumi/pumi#178. Michael chose in the Epic 10 closeout (2026-12-04) to build it before the next epic's refinement. The decision is to be evaluated in use.
- **What exists.** `internal/kernel/refinement/write-changes.md` is the task of the refining state; it asks for the `## Narrative` section, the epic narrative and the `Intended difference:` paragraph in `proposal.md`. `internal/cli/confirm.go`, `checkChange`, refuses a change whose narrative is not word for word or whose agreement line differs (PLN-012 in `openspec/specs/refinement-plans/spec.md`). PLN-008 lists the parts of a written change.
- **OpenSpec's rule.** OpenSpec 2.2.0's strict validation refuses a change without a `## Why` section of 50 to 1,000 characters or without a `## What Changes` section (decision 0275).
- **The golden cases of `cmd/pumi`.** The cases in `cmd/pumi/testdata/golden/tracks/refinement-*/` hold the document hash of the refining task's text, so a change to `internal/kernel/refinement/write-changes.md` fails them until `go test ./cmd/pumi -run TestGoldenCases -update` writes them again (seen in the first run of this plan on 2026-12-04, where four of them failed `make test`). The plan declares those paths.
- **Not in scope.** The door check (`check-narratives`) and the spec gate are unchanged.

## Decisions

- **An empty section and a Why of the wrong length are refused too** (Michael, 2026-12-04, in the build thread of #178, choosing the answer that planning drafted in the first run). `pumi confirm` refuses a proposal whose `## Why` or `## What Changes` is missing or empty, and one whose `## Why` holds fewer than 50 or more than 1,000 characters, counted as Unicode characters after trimming the white space at its start and end, as OpenSpec 2.2.0's strict validation counts them (decision 0275). `openspec/changes/*/proposal.md` is a protected path, so no agent could fix a Why of the wrong length after `pumi confirm`.

## Rough definition of done

A change that refinement writes holds `## Why` and `## What Changes`, and `pumi confirm` refuses one that lacks either section, naming the plan, with the log unchanged.
