<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## ADDED Requirements

### Requirement: [EVD-009] A judge is told where to quote a narrative from
The section of the narratives SHALL say that the change's narrative is in the change's `proposal.md` and a capability's in its `spec.md` under `openspec/specs/`, that the judge quotes a narrative from that file as a quote of a file of the judged tree, and that a narrative is not a part of a handoff document.

#### Scenario: The second opinion
- **WHEN** the second opinion's task holds the narratives
- **THEN** it says where each narrative is in the tree and that it is quoted from there, not as a part of a handoff document
