<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [SHD-008] Pumi's own runs compare with the public default
Pumi's own lock SHALL name the profile `default` of the public set as its shadow profile, beside the profile `self-development` of Pumi's own set, so that Pumi's own runs record what the public default rules would have decided. The own level's shadow settings SHALL be those of the public `default`, and the `pumi report` of a plan played with them SHALL show both profiles' decisions, counted once per attempt of each gate (change-report RPT-007), the plan's stops and its metrics.

#### Scenario: Pumi's own lock
- **WHEN** pumi reads the level of `.pumi/pumi.txtpb`
- **THEN** the lock chooses `self-development` of the set `pumi` and names `default` of the set `public` as its shadow profile, and the level has shadow settings

#### Scenario: The shadow settings are the public default's
- **WHEN** pumi reads the level of `.pumi/pumi.txtpb` and the level of a lock that chooses the profile `default` of the public set it pins
- **THEN** the shadow settings of the first are the settings of the second

#### Scenario: The report of a run compared with the public default
- **WHEN** a plan is played to its merge with the own level's shadow settings, waiting once for its approval, and `pumi report --json` reads its log
- **THEN** for each gate that the log decides, the report's counts of agreements, disagreements and not evaluated add up to the gate's enforced outcomes, one per attempt, and equal the log's shadow decisions compared once per attempt by RPT-007's rules; it lists a stop of the cause approval, and its tokens and attempts are those of the log
