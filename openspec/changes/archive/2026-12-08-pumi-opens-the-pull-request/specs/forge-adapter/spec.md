<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [FRG-002] The configuration names the forge adapter
The configuration file SHALL name the forge adapter in a `forge` section: its executable and SHA-256, its token's variable, the repository and, optionally, the forge's URL. pumi SHALL refuse a missing or malformed field, and a workflow that starts an external action without the section, also until merge approval, before it opens the log; one that starts none needs none. pumi SHALL still accept a file that sets `models.check_adapter` and use it for nothing.

#### Scenario: The replaced check adapter
- **WHEN** a configuration file names a workflow file that starts no external action, no `forge` section, and `models.check_adapter` set to a name that `models.adapters` does not list
- **THEN** pumi accepts the configuration, and the runner it configures has no forge adapter and starts no adapter for the check adapter's name

#### Scenario: Pumi's own configuration
- **WHEN** pumi reads Pumi's own configuration file, `.pumi/pumi.txtpb`, as this change leaves it
- **THEN** it reads the file without an error

#### Scenario: A malformed section
- **WHEN** a `forge` section has no executable, a SHA-256 that is not 64 lowercase hexadecimal digits, no token variable or one that is not a variable name, no repository, or a URL that is not an absolute http or https URL
- **THEN** pumi refuses the configuration, naming each such field

#### Scenario: A workflow that merges needs a forge adapter
- **WHEN** the configuration names the first workflow, which merges, and no `forge` section
- **THEN** pumi refuses the configuration before it opens the log, with a message that says to name a forge adapter in a `forge` section

#### Scenario: A workflow that pushes needs a forge adapter
- **WHEN** the configuration names the first workflow until merge approval, which pushes the plan's head commit, and no `forge` section
- **THEN** pumi refuses the configuration before it opens the log, with the same message

#### Scenario: A workflow that does not merge
- **WHEN** the configuration names a workflow file that neither merges nor starts any other external action, such as Pumi's spec-only workflow, `.pumi/workflows/spec/workflow.txtpb`, and no `forge` section
- **THEN** pumi accepts the configuration
