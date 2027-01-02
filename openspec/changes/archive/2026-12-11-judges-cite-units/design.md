<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Background

Design: [getpumi/design#236](https://github.com/getpumi/design/issues/236), decisions [0602](https://github.com/getpumi/design/blob/main/decisions/0602-parsers-are-webassembly-modules-the-configuration-chooses.md) to [0608](https://github.com/getpumi/design/blob/main/decisions/0608-handoff-quotes-are-units-of-the-handoff-document.md) ([getpumi/design#238](https://github.com/getpumi/design/pull/238)). At getpumi/pumi main:

- **Evidence.** `pumi.harness.v1alpha1.Evidence` holds a `Quote` (path, first and last line, text), a `Command` or a `HandoffQuote` (part, sub-narrative, text). `RefinementCheckOutput.Quote` (part, sub-narrative, text) is a send-back finding's quote, which the projections check against `PlanAdded.Handoff` (NCK-007).
- **The check.** `internal/runner/evidence.go` checks every quote in a fresh checkout of the run's trees and reruns every command, and records an `EvidenceCheck` on the result; it does not change the output. `internal/shared/evidence.go` holds `HoldsWords` (decision 0511) and `HandoffParts`.
- **Grants.** The kernel gives a run's document its capabilities; `planGrants` and `grantRole` in `internal/kernel` add commands. The core judging text is `internal/kernel/judging.go`, version 2 (JRL-007).
- **Imports.** `internal/shared` imports only the standard library and the `api` module, so the WebAssembly runtime goes in a subpackage of the runner, `internal/runner/quote`, which `cmd/pumi-quote` imports. The runtime is `github.com/tetratelabs/wazero` v1.12.0 (Apache-2.0, pure Go, requires `golang.org/x/sys`), a new module on the runner's allowlist.
- **Protected paths.** `.pumi/` is protected; a change to `.pumi/workflows/full` or `.pumi/pumi.txtpb` is a task for a person (decision 0470).

## The parser module

A parser is a WASI preview 1 command module. It reads the file's bytes on standard input and writes, on standard output, the JSON `{"units":[{"name":..., "start":..., "end":..., "units":[...]}]}`: byte offsets, `end` after the last byte, children inside their parent and siblings in order without overlap. It gets no arguments, no environment, no files, no network, wazero's fixed clock and random source, at most 256 MiB of memory and 10 seconds. Any other exit, output or range is a file that cannot be indexed. The built-in modules are built from `internal/runner/quote/parsers/<name>` with `GOOS=wasip1 GOARCH=wasm` and committed, and a test fails when the committed module is not what the build gives.

A unit's ID is its name when the parser gives one that is not empty, holds no `/` and no other sibling has, and otherwise its position among its siblings, from 1; the IDs from the top down are joined with `/`. A unit's lines are those that its first and last byte are on.

## Rough definition of done

A judge of plan review, of the conformance audit, of the refinement check and of an arbitration runs `pumi-quote index` and `pumi-quote show` within its grant, and cites only units. The runner resolves each cited unit with the same code in the fresh checkout, writes the text, the lines, the parser and its SHA-256 and the file's blob into the output it reports, and records a problem for a unit that does not resolve. A project's parser from its configuration is used, and one from the judged tree is not. Tests show each of these with the Go, Markdown and line parsers and a test module, and Pumi's own task texts ask for units.
