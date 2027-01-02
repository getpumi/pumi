<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [MKR-009] The same at both levels
For a run whose lock chooses the public set's profile `default`, and for a run with Pumi's own configuration file, `.pumi/pumi.txtpb`, at the level its lock chooses on trunk, a plan review, an audit or a second opinion from the same maker as the work SHALL pass its gate with a warning, and one from another maker with none.

#### Scenario: The default level
- **WHEN** the lock chooses the public set's profile `default`, and in turn a plan review, an audit and a second opinion each agree with the work, first from the work's maker and then from another maker
- **THEN** each gate passes, with a warning the first time and with none the second time

#### Scenario: Pumi's own level
- **WHEN** pumi reads `.pumi/pumi.txtpb`, and the same plan reviews, audits and second opinions are given
- **THEN** each gate passes, with a warning the first time and with none the second time
