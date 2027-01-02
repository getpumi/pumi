<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Tests (RVW-009, RVW-014, RVW-015, RVW-016)

No behavior changes, so no test can fail first: the tests that verify RVW-011's behaviors at main stay as they are, and only their `Verifies:` lines name the requirement whose behavior each checks. RVW-011 is removed, so no `Verifies:` line names it afterward.

- [x] 1.1 In `internal/kernel/reviews_test.go`, `TestTheFollowUpCommentMentionsNobody` and `TestAMentionInsideACodeSpanStaysAsItIs` say `// Verifies: RVW-015` in place of `RVW-011`.
- [x] 1.2 In `internal/kernel/reviews_test.go`, `TestTheProposalsArePostedOnce`, which checks the body, the comment action run again in doubt with the same body and the plan entering `merged`, says `// Verifies: RVW-010, RVW-014, RVW-016`.
- [x] 1.3 In `conformance/forge_test.go`, `TestRunForgePassesAGoodAdapter` and `TestRunForgeFailsOnlyTheScenarioOfTheFault`, whose scenario `forge-comment` checks that the adapter posts the body once and does not take another user's comment for its own (`faultPostsAgain`, `faultAnyAuthor`), add `RVW-016` to their `Verifies:` lines.
- [x] 1.4 In `internal/kernel/firstworkflow/firstworkflow_test.go`, `checkReviewTexts` says `// Verifies: RVW-001, RVW-009, RVW-010, RVW-014` and `TestTheReviewStates` says `// Verifies: RVW-001, RVW-007, RVW-009, RVW-010, RVW-012, RVW-014`: they check the task of `posting-follow-ups`, its comment action, its transition to `merged` and its escalation, which RVW-014 states.
- [x] 1.5 In `internal/runner/reviews_test.go`, `TestACommentWithNoIDFails`, which checks the output of the comment action, says `// Verifies: FRG-001, RVW-014`.

## 2. Code comments

- [x] 2.1 In `internal/kernel/reviews.go`, the package comment names "review-comments RVW-001 to RVW-010 and RVW-012 to RVW-016"; the comment of `followUpsBody` says that the forge adapter finds an earlier comment by its first line (requirement RVW-016) and that it mentions nobody (requirement RVW-015, decision 0574); the comment of `quietMentions` names requirement RVW-015 beside decision 0574.
- [x] 2.2 In `internal/kernel/run.go`, the comment of the field `review` names "review-comments RVW-001 to RVW-010 and RVW-012 to RVW-016", and the comment of `runsAgain` names "trunk-update UPD-002, review-comments RVW-009, RVW-014 and RVW-016", keeping `trunk-update UPD-002` as it is.
- [x] 2.3 In `internal/kernel/firstworkflow/workflow.txtpb`, the comment of state 14, posting follow-ups, names "review-comments RVW-014 and RVW-016" in place of RVW-011. Only the comment changes, not the parsed workflow.
- [x] 2.4 Search the repository outside `openspec/` for `RVW-011` and check that no place names it.

## 3. Checks

- [x] 3.1 Run `make build`, `make test`, `make lint`, `make imports` and `make spdx`, and check that they pass.
