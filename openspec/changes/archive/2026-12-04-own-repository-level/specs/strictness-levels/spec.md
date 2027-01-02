<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [LVL-010] A configuration file with no lock
pumi SHALL accept a configuration file that names no lock, read its `settings` section as before, and decide with the policies of the public set that the release bundles. Pumi's own configuration file names a lock (own-level OWN-001).

#### Scenario: A file with no lock
- **WHEN** pumi reads a configuration file that names no lock and whose `settings` section gives parallelism 2 and the spec gate 4 attempts
- **THEN** it reads the file, takes maxAttempts and parallelism from its `settings` section, and decides with the public set's policies and no lock

#### Scenario: Pumi's own configuration file
- **WHEN** pumi reads `.pumi/pumi.txtpb`, which names the lock `.pumi/pumi.lock.txtpb` and has no `settings` section
- **THEN** it does not read it as a file with no lock: it decides with the level that the lock chooses (own-level OWN-001)
