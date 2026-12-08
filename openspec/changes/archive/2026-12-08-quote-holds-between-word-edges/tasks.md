<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## 1. Tests (EVD-002)

- [x] 1.1 In `internal/shared/evidence_test.go`, `TestAQuoteHoldsBetweenWordEdgesWhateverPunctuationIsBesideIt` and `TestTheQuotesOfTheE11RefinementHold`.
  Seen failing: `go test ./internal/shared -run 'TestAQuoteHoldsBetweenWordEdges|TestTheQuotesOfTheE11'`: `HoldsWords(text, "a plan that reaches its outside checks has its head commit pushed and a pull request open for it") = false, want true`, and each of the five quotes of refine-e11/3.

## 2. The rule

- [x] 2.1 `HoldsWords` in `internal/shared/evidence.go` matches the quote between word edges, white space aside.
- [x] 2.2 Run `go test ./internal/... ./cmd/...` and golangci-lint on the change.
