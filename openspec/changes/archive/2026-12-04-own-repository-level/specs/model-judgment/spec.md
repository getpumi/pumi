<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [JDG-012] The same at both levels
JDG-002, JDG-006, JDG-008 and JDG-011 SHALL hold for a run whose lock chooses the public set's profile `default`, and for a run with Pumi's own configuration file, `.pumi/pumi.txtpb`, at the level its lock chooses on trunk, which warns the conformance gate: there an audit that fails the tree or gives no verdict SHALL pass the gate with a warning while the open warnings are under the cap.

#### Scenario: The default level
- **WHEN** the lock chooses the public set's profile `default`, and in turn the audit passes, the audit fails, the second opinion agrees, the second opinion disagrees, and the implementation changes nothing
- **THEN** the conformance gate passes, the plan goes back to implementing, the ambiguity gate passes, the plan escalates, and the checks gate is denied

#### Scenario: Pumi's own level
- **WHEN** pumi reads `.pumi/pumi.txtpb`, no warning is open, and in turn the audit passes, the audit fails, the audit gives no verdict, the second opinion agrees, the second opinion disagrees, and the implementation changes nothing
- **THEN** the conformance gate passes with no warning, passes by `gate.warn` with a warning, and passes by `gate.warn` with a warning, the ambiguity gate passes, the plan escalates, and the checks gate is denied
