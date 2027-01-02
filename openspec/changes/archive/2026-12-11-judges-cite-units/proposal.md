<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Narrative

When a judge backs up a point by quoting the work, it no longer copies text or counts lines. It asks Pumi for the pieces of a file, such as a function, a statement, a heading or a paragraph, and names the pieces it means. Pumi finds those pieces again with the same code and records their exact text and lines. A judge that is right is no longer thrown out because it miscounted a line, and a project can teach Pumi to split any kind of file by adding a parser for it.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-11.

## Why

In the build of getpumi/pumi#297, the evidence check (EVD-002) threw out three verdicts that were right. Each time a judge quoted a whole Go function word for word but gave the line before the closing brace as its last line. About 4 of 437 quotes were off; a judge cites 20 to 30 quotes per verdict and one bad quote voids it, so about one verdict in five or six was thrown out, the retries and the arbitration were spent on verdicts that were right, and the plan went to the maintainer. A model cannot be relied on to handle structured text against a strict check the same way every time (getpumi/design#236).

## What Changes

- A parser is a WebAssembly module that splits one file into a tree of units. Pumi ships parsers for Go, Markdown and lines, and a project maps path globs to its own modules under a protected path, read from the plan's base tree (decision 0602).
- Every judge has `pumi-quote index <path>` and `pumi-quote show <path> <unit>` on its `PATH` and in its grant (decision 0603).
- A quote of a file names its path and a unit, or a first and last sibling unit, and nothing the judge types; the runner resolves it with the same code and writes the text, the lines, the parser and its hash, and the file's blob hash into the output (decisions 0604 to 0606).
- A unit that does not resolve is no verdict, and version 3 of the core judging text tells the judge to look up every unit with `pumi-quote show` before it answers (decision 0607).
- The handoff document is a read-only Markdown file beside the checkout, and its quotes, the refinement check's send-back quotes included, name its units (decision 0608).
