<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [NCK-007] A send-back that holds
The refinement plan SHALL end as sent back only for a send-back verdict that has at least one finding, in which every finding names its kind, quotes at least one unit of the handoff document that the runner resolved and wrote with the part it is in (judging-evidence EVD-002), the part's text holding the quote's text word for word apart from white space, and says what a plan could not do.

#### Scenario: A finding that quotes what the document does not hold
- **WHEN** the check sends an epic back with a finding whose quote's text is not in the handoff document
- **THEN** the refinement plan does not end, and it waits for a person with an open escalation

#### Scenario: A quote that names the wrong part
- **WHEN** the output of a send-back that the projections read has a quote of the background with the part epic narrative
- **THEN** the refinement plan does not end, and it waits for a person with an open escalation

#### Scenario: A resolved quote
- **WHEN** the check sends an epic back with a contradiction that quotes a unit of the epic narrative, which the runner resolved, and says what a plan could not do
- **THEN** the refinement plan ends as sent back

#### Scenario: A quote with other white space
- **WHEN** the output of a send-back that the projections read has a contradiction whose quote is a sentence of the epic narrative with its line breaks replaced by spaces, and says what a plan could not do
- **THEN** the refinement plan ends as sent back
