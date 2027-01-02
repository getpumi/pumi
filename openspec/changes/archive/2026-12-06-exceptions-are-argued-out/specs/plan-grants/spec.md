<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [PGR-005] A person answers a grant request yes or no
`pumi grant <plan> yes [reason]` SHALL append `grant.allowed`, and `pumi grant <plan> no <reason>` `grant.refused`, as the person, for the plan's open grant request: its last `grant.requested`, unanswered and not taken to arbitration (EXC-005); an older one is never open (decision 0365). Each SHALL name the plan, the request, the person and the reason; a no SHALL need a reason. The command SHALL refuse a plan with no open request, and the control plane either event from anyone but a person.

#### Scenario: A yes
- **WHEN** the plan p1 has an open grant request and a person runs `pumi grant p1 yes`
- **THEN** the log holds a `grant.allowed` from that person that names p1 and the request

#### Scenario: A no with a reason
- **WHEN** a person runs `pumi grant p1 no make license is not needed for a schema change`
- **THEN** the log holds a `grant.refused` that names p1, the request and that reason

#### Scenario: A no without a reason
- **WHEN** a person runs `pumi grant p1 no`
- **THEN** the command fails with an error that asks for a reason, and appends nothing

#### Scenario: No open request
- **WHEN** a person runs `pumi grant p1 yes` and p1 has no `grant.requested`, or its last one is answered
- **THEN** the command fails with an error that says p1 has no open grant request

#### Scenario: A request in arbitration
- **WHEN** p1's last `grant.requested` lists only commands within the ceiling and p1 went to `request-advocating` for it
- **THEN** `pumi grant p1 yes` fails with an error that says p1 has no open grant request, and `pumi status` shows no grant request of p1

#### Scenario: Not a person
- **WHEN** the kernel or a runner appends a `grant.allowed` or a `grant.refused`
- **THEN** the control plane refuses the append with permission denied
