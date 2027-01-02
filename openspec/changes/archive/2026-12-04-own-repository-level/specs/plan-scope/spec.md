<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [SCP-007] The same at both levels
SCP-004 and SCP-005 SHALL hold for a run whose lock chooses the public set's profile `default`, which enforces the scope gate, and for a run with Pumi's own configuration file, `.pumi/pumi.txtpb`, at the level its lock chooses on trunk, which warns it.

#### Scenario: The default level
- **WHEN** the lock chooses the public set's profile `default`, and in turn the check reports `paths.outside` empty or holding `Makefile`
- **THEN** the scope gate passes by `gate.scope`, and is denied, in that order

#### Scenario: Pumi's own level
- **WHEN** pumi reads `.pumi/pumi.txtpb`, no warning is open, and in turn the check reports `paths.outside` empty or holding `Makefile`
- **THEN** the scope gate passes by `gate.scope` with no warning, and then passes by `gate.warn` with a `warning.raised` that names the scope gate
