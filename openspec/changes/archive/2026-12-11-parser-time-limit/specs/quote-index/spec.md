<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [QIX-001] A parser is a WebAssembly module
Pumi SHALL index a file by running a parser, a WASI preview 1 command module, with the file's bytes on standard input and no arguments, environment, files or network, a fixed clock and random source, at most 256 MiB of memory and one minute. It SHALL write `{"units":[...]}`, each unit with a `name`, `start` and `end` byte offsets and its own `units`, children inside their parent and siblings in order; anything else SHALL make the file one that cannot be indexed.

#### Scenario: The same file twice
- **WHEN** a parser indexes the same bytes twice
- **THEN** both indexes are the same

#### Scenario: A module that misbehaves
- **WHEN** a test module exits with status 1, writes text that is not JSON, gives a child outside its parent, or runs past its time, a minute unless a test sets it
- **THEN** the file cannot be indexed, and the error says why
