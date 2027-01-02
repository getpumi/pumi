<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [MTR-010] The same at both levels
MTR-008 SHALL hold for a run whose lock chooses the public set's profile `default` and whose configuration names a metrics program, and for a run with Pumi's own configuration file, `.pumi/pumi.txtpb`, as it stands on trunk, whose level enforces a threshold for each metric that the `metrics` program it names reports.

#### Scenario: The default level
- **WHEN** the lock chooses the public set's profile `default`, and in turn the report's units are all under the thresholds and one unit gives `function.parameters` 9
- **THEN** the budgets gate passes by `gate.budgets`, and then passes with a warning by `gate.warn`

#### Scenario: Pumi's own level
- **WHEN** pumi reads `.pumi/pumi.txtpb`, and in turn the report's units are all at the level's thresholds and one unit gives `function.parameters` one over its threshold
- **THEN** the budgets gate passes by `gate.budgets`, and then denies the tree with no warning
