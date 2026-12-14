<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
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

the started program is the checked one (#180) with a test that swaps the file between check and start; the forge token and provider keys follow one rule; pumi run's own git commands get no credential; an adapter output that holds a provider key is refused.
