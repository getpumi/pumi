<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [HND-004] The refinement workflow
Until the later plans of the epic add its other states, the refinement workflow SHALL start in the check of the narratives, go on to a waiting state `refining` when the check passes, from which a person's approval moves the plan to `refined`, and end in `refined` or `sent-back`, neither of which merges. It SHALL have no door state, since `pumi refine` is its door. A refinement plan SHALL start as soon as it is added and hold no slot of the parallelism setting, also while its check runs.

#### Scenario: A refinement plan waits
- **WHEN** a person hands over a complete document and the check passes the epic
- **THEN** the plan is in `refining`, and a person's cancel moves it to `sent-back` without a merge

#### Scenario: A refinement plan takes no slot
- **WHEN** the parallelism setting is 1, a plan of another track is running, and a person hands over a complete document
- **THEN** the refinement plan starts its check at once, and the running plan goes on
