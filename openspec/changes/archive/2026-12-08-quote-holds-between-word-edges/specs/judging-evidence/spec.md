<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [EVD-002] Pumi checks every quote
After a judge's run succeeds, the runner SHALL check each quote of its output in a fresh checkout of the run's trees: the path names a file there, its first and last line exist with the first not after the last, and the quote's text, apart from white space, is part of those lines that starts and ends at the edges of words. A handoff quote SHALL be found so in the part of the run's handoff document that it names. Each miss SHALL be a problem of the result's evidence check.

#### Scenario: A quote that holds
- **WHEN** a plan review's point quotes `go.mod` lines 1 to 1 with the text of part of that line
- **THEN** the result's evidence check counts one quote and has no problem

#### Scenario: A quote that is not on its lines
- **WHEN** the quoted text is in the file, but not on the lines the quote names
- **THEN** the evidence check has a problem that names the path and the lines

#### Scenario: A file that is not there
- **WHEN** a quote names a path that the tree does not hold, or a path outside the tree such as `../x`
- **THEN** the evidence check has a problem that names the path

#### Scenario: Lines that are not there
- **WHEN** a quote's last line is after the file's last line, or its first line is 0 or after its last line
- **THEN** the evidence check has a problem

#### Scenario: A handoff quote
- **WHEN** a refinement check's point quotes the epic narrative of the handoff document, once with text it holds and once with text it does not
- **THEN** the first quote holds and the second is a problem

#### Scenario: A quote that stops before punctuation
- **WHEN** a handoff quote ends with the words "open for it" and the part reads "open for it; a later head commit", or a quote of a file ends just before a closing parenthesis
- **THEN** the quote holds, as it does when it keeps the semicolon or the parenthesis

#### Scenario: A quote that cuts a word
- **WHEN** a quote's text is "lan that reaches" and the lines read "a plan that reaches", where the letter before the quote is part of its first word
- **THEN** the evidence check has a problem

#### Scenario: A quote with no word
- **WHEN** a quote's text is only punctuation, such as ";" or ",", which the lines hold
- **THEN** the evidence check has a problem
