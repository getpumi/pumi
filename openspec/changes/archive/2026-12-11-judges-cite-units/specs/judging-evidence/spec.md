<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## REMOVED Requirements

### Requirement: [EVD-002] Pumi checks every quote
**Reason**: Judges no longer type quoted text or lines; a quote names units that Pumi resolves (decisions 0604 to 0608).
**Migration**: The runner resolves each quote as EVD-010 and EVD-011 say.

## ADDED Requirements

### Requirement: [EVD-010] Pumi resolves every quote
After a judge's run succeeds, the runner SHALL resolve each quote of its output in a fresh checkout of the run's trees: the path names a file there, or the quote names the handoff document, and the quote names a unit of its index (quote-index QIX-004), or a first and a last unit with the same parent, the first before the last. Each quote that does not resolve SHALL be a problem of the result's evidence check.

#### Scenario: A quote that holds
- **WHEN** a plan review's point quotes the unit `1` of `go.mod`
- **THEN** the result's evidence check counts one quote and has no problem

#### Scenario: A unit that is not there
- **WHEN** a quote names a unit that the file's index does not have, or a first and last unit that are not siblings in that order
- **THEN** the evidence check has a problem that names the path and the unit

#### Scenario: A file that is not there
- **WHEN** a quote names a path that the tree does not hold, or a path outside the tree such as `../x`
- **THEN** the evidence check has a problem that names the path

### Requirement: [EVD-011] Pumi writes what a quote holds
For each quote that resolves, the runner SHALL write into the output it reports the text and the first and last line of the unit, or of the run from the first unit to the last, the parser and its SHA-256 and, for a file, its git blob in the judged tree, replacing whatever the judge gave in those fields. For a quote of the handoff document it SHALL write the part and sub-narrative the text is in, and a quote whose text is in no part SHALL be a problem.

#### Scenario: A file's unit
- **WHEN** a plan review's point quotes the unit `1` of a `go.mod` of one line
- **THEN** the reported quote holds that line's text, line 1 to 1, the parser `lines` with its SHA-256 and the blob of `go.mod`

#### Scenario: A run of units
- **WHEN** a quote names `changedPaths/2` to `changedPaths/3` of a Go file
- **THEN** the reported quote holds the text from the start of the second statement to the end of the third, and their lines

#### Scenario: Text the judge typed
- **WHEN** a quote names a unit that resolves and also gives text and lines that are not the unit's
- **THEN** the quote holds, and the reported quote holds the unit's text and lines

#### Scenario: A handoff quote
- **WHEN** a refinement check's point quotes the first paragraph under the handoff document's `Epic narrative` heading, and another quotes the heading itself
- **THEN** the first holds, with the part epic narrative, and the second is a problem
