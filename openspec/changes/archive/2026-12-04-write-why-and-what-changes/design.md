<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Background

- **Where it comes from.** Decision 0350 (2026-11-30, getpumi/design#145), issue getpumi/pumi#178. Michael chose in the Epic 10 closeout (2026-12-04) to build it before the next epic's refinement. The decision is to be evaluated in use.
- **What exists.** `internal/kernel/refinement/write-changes.md` is the task of the refining state; it asks for the `## Narrative` section, the epic narrative and the `Intended difference:` paragraph in `proposal.md`. `internal/cli/confirm.go`, `checkChange`, refuses a change whose narrative is not word for word or whose agreement line differs (PLN-012 in `openspec/specs/refinement-plans/spec.md`). PLN-008 lists the parts of a written change.
- **OpenSpec's rule.** OpenSpec 2.2.0's `show <change> --type change` refuses a change whose proposal has no `## Why` or no `## What Changes`, or either one empty ("Change must have a Why section"), and the spec check runs it. Decision 0275 read the source as also limiting the Why to 50 to 1,000 characters; checked on 2026-12-04, neither `validate --strict` nor `show` refuses a Why of any length, because that limit is in the schema that only `archive` uses, and there only to inform.
- **The golden cases of `cmd/pumi`.** The cases in `cmd/pumi/testdata/golden/tracks/refinement-*/` hold the document hash of the refining task's text, so a change to `internal/kernel/refinement/write-changes.md` fails them until `go test ./cmd/pumi -run TestGoldenCases -update` writes them again (seen in the first run of this plan on 2026-12-04, where four of them failed `make test`). The plan declares those paths.
- **Not in scope.** The door check (`check-narratives`) and the spec gate are unchanged.

## Decisions

- **An empty section is refused too, and the length of a Why is not checked** (Michael, 2026-12-04, in the build thread of #178, decision 0420). `pumi confirm` refuses a proposal whose `## Why` or `## What Changes` is missing or holds nothing but white space, as OpenSpec's spec check does. He first chose to refuse a Why outside 50 to 1,000 characters too, on the reading that OpenSpec refuses it; when a run of OpenSpec 2.2.0 showed that it does not, he chose to refuse only what the spec check refuses.

## Rough definition of done

A change that refinement writes holds `## Why` and `## What Changes`, and `pumi confirm` refuses one that lacks either section, naming the plan, with the log unchanged.
