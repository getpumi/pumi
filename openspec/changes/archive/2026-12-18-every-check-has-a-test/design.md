<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Background

Epic [getpumi/pumi#182](https://github.com/getpumi/pumi/issues/182). Decisions of this grooming: [0673](https://github.com/getpumi/design/blob/main/decisions/0673-the-runner-fix-epic-works-from-a-fresh-review-at-main.md) to [0675](https://github.com/getpumi/design/blob/main/decisions/0675-six-runner-fix-plans-git-plumbing-first.md) (getpumi/design#253). Takes in getpumi/pumi#180, #181 and #322; #319 is out; #316 is closed; the API key leak was fixed by hand in getpumi/pumi#347.

- **Specification rule (0674).** Each plan is specified by the defects it fixes. The cleanup of the code a fix touches (one outcome decision, state returned rather than set inside steps, names that mean one thing, a rule written once, tests that can fail) is in the plan's design and tasks; the code review trial judges it. Cleanup that no fix touches, including moving files by purpose, waits for the refactor epics (0661).
- **Defects found by the full review of internal/runner at fb2a597**, by plan:
  - Git: copyObjects (git pack-objects piped into index-pack) blocks for good when index-pack ends early (reproduced); reading a file of a missing commit returns nothing and no error, so a quote uses no parser module (against QIX-003); readMarkers fails an update on a path with a space.
  - Lease and outcome: the report is sent after the keeper found the lease lost; one unreachable log batch at the report drops a known result and stops Run (both reproduced); an evidence rerun starts after the lease is lost (all against 0666). settle's outcome depends on how the adapter exits (an unpriced figure gives CAP_REACHED or CANCELLED instead of FAILED), and the meter-failure return drops the adapter's refusals (against 0249). A FAILED evidence check keeps output, output files and tree (against settle's rule and 0351). model_role.switched is recorded when no budget is left for the fallback run, which never runs; no decision covers it.
  - Evidence and quotes: quote resolution has no wall limit and is not counted in what the judge spent; a cancel during quotes keeps half-resolved output; usage seconds end at the adapter's exit, before quotes and reruns (0204's reading needs a decision).
  - Adapter start and credentials: #180, the adapter is hashed, then started by path, and the wait between them can last a whole check interval. Follow-ups of #347: the forge token and the credential variables are two implementations of one rule; pumi run's own git commands inherit its whole environment; outputOf refuses an output that holds the forge token but not one that holds a provider key.
  - Tests: #181's four tests; 37 of 109 removed guards left the tests passing; tests that wait out real time (about 25 s) or copy a 25 MB binary per test.
  - Spend: #322, a run's usage reaches only the log while it runs, and HeartbeatRequest carries no usage; a fix needs an api change and a decision.
- **First plan's build (0675)** also tries 0506 (update to main) and 0548 (follow-up proposals) on real GitHub: a comment-only review and a hand merge to main while the plan waits for approval.

## Rough definition of done

the mutation run on internal/runner finds no survivor in the guards listed; #181's four tests fail without their behavior; the package's test time does not grow.

## The guards the review found untested

The mutation run of the review (internal/runner at fb2a597, 2026-12-14) removed or broke each guard below and the package's tests still passed. The second location is where the same line is on main at 7660c9b, found by its text; "gone" means the line no longer exists there, usually because an earlier plan of the epic rewrote that code. The plan checks each guard again at its base commit: a guard that a test now catches, or that is gone, needs nothing more; every other guard gets a test that fails without it. Where the review marked a guard as equivalent or redundant, the plan either shows a test that can fail or removes the guard and says why no behavior changes.

Model role, fallback and maker
- run.go:580 (now :638) the kind condition on hasFallback: a check never falls back (#181).
- run.go:582 (now :640) a claim that says the role is switched is refused when the configuration has no fallback.
- run.go:601 (now :655) the fallback does not start when no budget is left.
- run.go:750 (now :885) `spent >= limit` in remaining: the boundary.
- run.go:694 (now :829) the kind condition in maker(): a check records no maker (#181).
- run.go:704 (now :839) the kind condition in model(): result.Model for a check.
- run.go:651 (now :742) only agent runs set result.Harness.
- run.go:676 (gone) `limited` excludes a cancelled run; marked probably equivalent.
- run.go:352 (now :365) validSHA256's character check: a pin that is not lowercase hex is refused when the configuration is read.

Lease
- lease.go:92 (now :94) a timeout in a heartbeat response replaces the claim's.
- lease.go:121 (now :123) no keeper starts after the lease is lost.

Supervision
- adapter.go:275 and :300 (now among :419, :444, :462) the order of a cap and a cancel that both arrive.
- adapter.go:313 (now :457) and :419 the two meter-failure guards; marked as covering each other.
- adapter.go:663 (gone) outcomeOf on a result with no status after a stop request.

Merge status
- merge.go:84, :129, :136 (same lines now) MergeStatus with a document that is not an external action, a forge adapter at its wall limit, and a result that is not completed.

Update of the trunk
- update.go:38, :40 (now :39, :41) the trunk commit and tree must be object names.
- update.go:76 (now :77) a head commit with two parents.
- update.go:106 (now :107) the trunk history is all there; marked probably redundant.
- update.go:132 (now :133) the merged tree check; marked redundant, the tree comes from merge-tree.
- update.go:207, :232 (now :208, :233) and :273 (gone) malformed merge-tree output, a path with a newline, a conflict on an object that is not a blob.

Evidence and quotes
- evidence.go:141 (now :205) a check with a judge output.
- evidence.go:284 (now :349) a judge's reruns are not recorded.
- evidence.go:321 (gone) the budget spent before a rerun starts.
- quotes.go:65 (now :67) a run granted pumi-quote when no pumi-quote program is configured.
- quotes.go:233 (now :238) a quote of a labelled "Done when:" line.

Reads and git
- reads.go:59 (same line now) a zero check interval; marked almost equivalent.
- reads.go:147 (gone) an attempt with a problem; marked equivalent.
- git.go:151 (now :181) and :158 (gone) checkTree with a name that is not an object name, or an object that is not a tree.
- git.go:523 (now :608) file() with a commit name that is not an object name.

## The tests of #181

getpumi/pumi#181: TestACheckDoesNotFallBack and TestACheckRecordsNoMaker give their check no model role and no check program, so it fails before the kind condition decides anything; the check cases need a model role that has a fallback and a maker, and a real check program, so that only the kind keeps the fallback and the maker away. TestAnInvalidResultFailsTheInvocation and TestAnInvocationThatFailsBeforeTheAdapterStartsStoresItsLog assert a log prefix that the runner always writes; they check the specific failure line instead.

## The slow tests

The review's test design pass found: the 25 MB test binary is copied per test (more than 1 GB per run of the package), and some tests wait out real product time, such as a grace period or a WaitDelay, about 25 s in all. The plan makes them fast without weakening what they check. If that needs a seam for time in the product code, or Grace split from WaitDelay, that is a question for Michael, not a choice the plan makes alone. The package's test time on main at the plan's base is the limit it does not grow past, measured the same way before and after.
