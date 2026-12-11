<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## 1. Tests of the definition of done

Each test was written first and run to see it fail, or not compile, because the behavior was missing.

- [x] 1.1 `internal/runner/quote/unit`, `lines`, `golang` and `markdown`: the units of a file as the built-in parsers find them, nested, with their names (`Verifies: QIX-002`).
      Seen failing: `go test ./internal/runner/quote/...`: setup failed and build failed (the packages did not exist)
- [x] 1.2 `internal/runner/quote/quote_test.go`: the built module indexes a file as the package does, unit IDs are names and then positions, a quote resolves one unit or a run of siblings, the first matching glob chooses the parser and a module that misbehaves cannot index (`Verifies: QIX-001, QIX-002, QIX-003, QIX-004`).
      Seen failing: `go test ./internal/runner/quote`: build failed (undefined: quote.NewHost, quote.Builtin)
- [x] 1.3 `internal/runner/quote/command_test.go`: `pumi-quote index` and `show` print the index and a unit, of a file and of the handoff document, and exit with status 1 for a unit that does not resolve (`Verifies: QIX-006, QIX-007`).
      Seen failing: `go test ./internal/runner/quote`: build failed (undefined: quote.WriteDir, quote.Setup, quote.Main)
- [x] 1.4 `api/evidence_test.go`: the quotes name units and hold the fields that Pumi writes (`Verifies: EVD-010, EVD-011, NCK-007`).
      Seen failing: `go test getpumi.dev/pumi/api`: TestAQuoteNamesUnitsAndHoldsWhatPumiResolved
- [x] 1.5 `cmd/pumi/project_test.go`: the configuration's quote parsers reach the runner, and pumi refuses a bad glob and a module outside the protected paths (`Verifies: QIX-003`).
      Seen failing: `go vet ./cmd/pumi`: runner.Config has no field QuoteParsers
- [x] 1.6 `internal/runner/evidence_test.go`: the runner resolves each quote, writes what it holds, reads a project's parser from the plan's base commit, and a judge runs `pumi-quote` from its `PATH` (`Verifies: EVD-010, EVD-011, QIX-003, QIX-005, QIX-006`).
      Seen failing: `go test ./internal/runner`: TestTheRunnerResolvesEachQuote, TestTheRunnerWritesWhatAQuoteHolds, TestAJudgeRunsPumiQuoteFromItsPath
      TestTheRunnerWritesWhatAQuoteHolds was later split into three tests for the lint's complexity limit.
- [x] 1.7 `internal/shared/evidence_test.go`: a problem belongs to the quote whose path and units it names (`Verifies: EVD-010, ARB-005`).
      Seen failing: `go test ./internal/shared`: TestAProblemBelongsToTheQuoteItNames
- [x] 1.8 `internal/kernel`: every judge and every side of an arbitration may run `pumi-quote`, the core text is version 3, and the arbitrator sees which unit did not resolve (`Verifies: QIX-005, JRL-001, JRL-008, ARB-005`).
      Seen failing: `go test ./internal/kernel`: TestEveryJudgeMayRunPumiQuote, TestVersionThreeAsksForUnitsFromPumiQuote, TestTheArbitratorSeesWhichQuotesDidNotHold
      TestEveryJudgeMayRunPumiQuote was later split into four tests for the lint's complexity limit.
- [x] 1.9 `internal/checks/spdx`: a `.wasm` file is exempt.
      Seen failing: `go test ./internal/checks/spdx`: TestClassify

## 2. The work

- [x] 2.1 The protobuf schema: `unit`, `last_unit`, `parser`, `parser_sha256` and `blob` on the quotes, and `quote_parsers` in the project section; `make generate`.
- [x] 2.2 The built-in parsers and their modules, built and committed with `make parsers`, run with wazero.
- [x] 2.3 `pumi-quote`, the runner's quote directory and `PATH`, and the evidence check that resolves the quotes and writes them into the output.
- [x] 2.4 The kernel's grant of `pumi-quote` and version 3 of the core text; the refinement check's and the compare run's task texts.

## 3. Protected files

Michael chose, on 2026-12-11, that these be made in the pull request.

- [x] 3.1 In `.pumi/imports.json`, add `github.com/tetratelabs/wazero` to the runner's modules, with its reason.
- [x] 3.2 In `.pumi/workflows/full/compare-answers.md`, change "a quote of the lines" to "a quote of units of a file".
