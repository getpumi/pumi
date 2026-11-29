<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## MODIFIED Requirements

### Requirement: [HND-004] The refinement workflow
The refinement workflow SHALL start in the check of the narratives, go on to `refining` when the check passes, in which an agent writes the plans' changes and proposes their order, then wait in `confirming` until a person's confirmation moves the plan to `refined`, and end in `refined` or `sent-back`, neither of which merges. A refinement plan SHALL hold no slot of the parallelism setting, also while its check or its writing runs.

#### Scenario: A refinement plan waits
- **WHEN** a person hands over a complete document, the check passes the epic and the writing reports its plans
- **THEN** the plan is in `confirming`, and a person's cancel moves it to `sent-back` without a merge, with no other plan added

#### Scenario: A refinement plan takes no slot
- **WHEN** the parallelism setting is 1, a plan of another track is running, and a person hands over a complete document
- **THEN** the refinement plan starts its check at once, and the running plan goes on

#### Scenario: The writing takes no slot
- **WHEN** the parallelism setting is 1, a plan of another track is running, and a refinement plan's check passes
- **THEN** the refinement plan's writing starts at once, and the running plan goes on

#### Scenario: A confirmed refinement plan
- **WHEN** a refinement plan waits in `confirming` and a person confirms its plans
- **THEN** the plan is in `refined`, and it has not merged

## ADDED Requirements

### Requirement: [HND-005] A refinement plan starts at once
The refinement workflow SHALL have no door state, since `pumi refine` is its door, and a refinement plan SHALL start as soon as it is added.

#### Scenario: No door check before the check
- **WHEN** a person hands over a complete document
- **THEN** the refinement plan's first invocation is its check of the narratives, with no door check before it
