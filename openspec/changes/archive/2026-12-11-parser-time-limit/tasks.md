<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Tests of the definition of done

- [x] 1.1 `internal/runner/quote/quote_test.go`: a host lets a parser run for a minute (`Verifies: QIX-001`).
      Seen failing: `go test ./internal/runner/quote`: TestAParserMayRunForAMinute ("a host lets a parser run 10s, want a minute")

## 2. The work

- [x] 2.1 `internal/runner/quote`: the parser's time is a minute.
