<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Tests of the definition of done (EVD-009)

- [x] 1.1 In `internal/kernel/project_test.go`, add `TestTheNarrativesSayWhereAJudgeQuotesThemFrom` with a `Verifies: EVD-009` line, and change the narratives section that `TestTheNarrativesReachTheSecondOpinionPlanReviewAndTheAudit` expects.
  Seen failing: go test getpumi.dev/pumi/internal/kernel -run TestTheNarrativesSayWhereAJudgeQuotesThemFrom: the task of second-opinion, plan-review and conformance-audit does not say where to quote the narratives from

## 2. The code (EVD-009)

- [x] 2.1 In `internal/kernel/project.go`, in `narrativesSection`, add the sentences of EVD-009 after the one on the final authority.
- [x] 2.2 Update the golden cases of `cmd/pumi` with `-update`.

## 3. Checks

- [x] 3.1 Run `make build`, `make test`, `make lint`, `make imports` and `make spdx`.
