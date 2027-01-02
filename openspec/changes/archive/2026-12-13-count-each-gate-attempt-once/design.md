<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Background

- **Where it comes from.** Issue getpumi/pumi#327, found in the E12.4 friction walk (2026-12-12). Decision 0667 (getpumi/design, 2026-12-13). The report is E12.3's change `report-what-each-change-cost` (living spec `openspec/specs/change-report/spec.md`, RPT-001 and RPT-003).
- **What happens on main.** In the state `outside-checks` of the first workflow, each result of the read of the checks makes an enforced `outsideChecks` decision, and the shadow decision it causes, and while a check is pending the plan fires `advance` back into `outside-checks` with `checks_pending` set. `shared.Attempts.Counts` does not count a transition with `checks_pending`, so one wait on CI is one attempt. `internal/cli/report_fold.go` counts each enforced decision of a gate in `readDecision` and each shadow decision in `(*planAcc).compare`.
- **The E12.4 numbers.** Plan `compare-own-changes-with-default` (pumi #326): outsideChecks agree 2, disagree 30, not evaluated 0, every disagreement deny under the profile in use and allow under the shadow profile while CI ran, over two waits on CI.
- **Not in scope.** The kernel's decisions, the events and the attempts fact are unchanged; only how the report counts them.

## Decisions

- **One shadow comparison per attempt, a disagreement when any decision differed** (Michael, 2026-12-13, decision 0667). The report lists a disagreement once per attempt, with the first pair of decisions that differed and its missing facts.
- **One enforced outcome per attempt, the outcome of its last decision** (Michael, 2026-12-13, decision 0667).
- **The last decision that allowed or denied** (a person's answer to the implementing run's question, 2026-12-13, decision 0671). An attempt counts in the enforced outcomes with the outcome of its last decision that allowed or denied, any other outcome being skipped; a deny then an allow from the escalated state, with no transition that the attempts fact counts between them, is one attempt that counts as 1 allow and, with shadow allows, 1 disagreement.
- **Not evaluated** (the thread's reading of 0667, for the planner to confirm or ask): an attempt is a disagreement when any of its shadow decisions differed from its enforced decision; otherwise it is not evaluated when any of its shadow decisions was not evaluated, listed once with the first one; otherwise it is an agreement. An attempt still open at the end of the log counts with the decisions it has so far.

## Rough definition of done

On a log where one attempt of a gate makes many decisions, as a wait on CI does, the report counts that attempt once in the gate's enforced outcomes and once in its shadow comparison, by the rules above; a gate with one decision per attempt counts as before; text and JSON agree.
