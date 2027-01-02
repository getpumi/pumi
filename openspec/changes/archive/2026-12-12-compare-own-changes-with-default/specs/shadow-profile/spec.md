<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [SHD-001] A lock may name one shadow profile
A lock MAY name one shadow profile with `shadow_profile` and `shadow_profile_set`, beside the profile in use. pumi SHALL check the lock and the shadow profile's settings as for the profile in use, and SHALL refuse a lock that sets only one of the two fields, names a set it does not pin, or a profile the set lacks or whose settings it would refuse. code-metrics MTR-005 SHALL apply to the profile in use only. A lock with no shadow profile SHALL load as before.

#### Scenario: A shadow profile from the public set
- **WHEN** a lock chooses the profile `strict` of a project's own set and names the profile `default` of the public set as its shadow profile
- **THEN** pumi loads the level with the settings of `strict` and, beside them, the settings of `default` as the shadow settings

#### Scenario: A set the lock does not pin
- **WHEN** a lock names a shadow profile of a set `other` that it does not pin
- **THEN** pumi refuses the lock, and the error names the set `other`

#### Scenario: A profile the set does not have
- **WHEN** a lock names the shadow profile `missing` of the public set
- **THEN** pumi refuses the lock, and the error names the profile `missing`

#### Scenario: One field without the other
- **WHEN** a lock sets `shadow_profile` and leaves `shadow_profile_set` empty
- **THEN** pumi refuses the lock, and the error says that both are needed

#### Scenario: A shadow profile with a refused setting
- **WHEN** the shadow profile gives the gate `spec` a reviewers setting
- **THEN** pumi refuses the lock, as it would for the profile in use, and the error names the shadow profile and the gate

#### Scenario: Shadow thresholds with no metrics adapter
- **WHEN** the configuration names the first workflow and no program for its measuring check `metrics`, the profile in use sets no metric threshold, and the lock names the public `default`, which sets metric thresholds, as its shadow profile
- **THEN** pumi loads the level with the shadow settings and does not refuse it under MTR-005

#### Scenario: No shadow profile
- **WHEN** a lock names no shadow profile
- **THEN** pumi loads the level with no shadow settings

### Requirement: [SHD-008] Pumi's own runs compare with the public default
Pumi's own lock SHALL name the profile `default` of the public set as its shadow profile, beside the profile `self-development` of Pumi's own set, so that Pumi's own runs record what the public default rules would have decided. The own level's shadow settings SHALL be those of the public `default`, and the `pumi report` of a plan played with them SHALL show both profiles' decisions, the plan's stops and its metrics.

#### Scenario: Pumi's own lock
- **WHEN** pumi reads the level of `.pumi/pumi.txtpb`
- **THEN** the lock chooses `self-development` of the set `pumi` and names `default` of the set `public` as its shadow profile, and the level has shadow settings

#### Scenario: The shadow settings are the public default's
- **WHEN** pumi reads the level of `.pumi/pumi.txtpb` and the level of a lock that chooses the profile `default` of the public set it pins
- **THEN** the shadow settings of the first are the settings of the second

#### Scenario: The report of a run compared with the public default
- **WHEN** a plan is played to its merge with the own level's shadow settings, waiting once for its approval, and `pumi report --json` reads its log
- **THEN** for each gate that the log decides, the report's counts of agreements, disagreements and not evaluated add up to the gate's enforced decisions, it lists a stop of the cause approval, and its tokens and attempts are those of the log
