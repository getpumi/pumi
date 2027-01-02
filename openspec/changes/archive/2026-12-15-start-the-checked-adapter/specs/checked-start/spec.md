<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

The runner starts exactly the program whose hash it checked, and no credential reaches a process that does not need it, including Pumi's own git commands.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-14.

## ADDED Requirements

### Requirement: [CST-001] The started program is the checked one
The runner SHALL start the bytes whose SHA-256 it checked against the pin, for every harness adapter, check program and forge adapter. It SHALL read the executable once, after following its links, into a copy that only the runner holds, hash what it copies and start that copy, with the configured path as the program's name. Replacing or rewriting the file at the configured path after the check SHALL change nothing that runs.

#### Scenario: The file is replaced during the wait
- **WHEN** the runner has checked the forge adapter of a read of the check results, and during the wait of the check interval the file at the adapter's path is replaced by another program
- **THEN** the checked forge adapter runs the read, the other program does not run, and the log names the pinned SHA-256

#### Scenario: The file is rewritten in place
- **WHEN** the runner has checked the harness adapter of an agent run, and before the adapter starts the file at its path is rewritten in place with another program
- **THEN** the checked adapter runs the agent run and the other program does not run

#### Scenario: The program's name
- **WHEN** the runner starts a checked adapter
- **THEN** the adapter's first argument is the path that the configuration names, and the log names that path

#### Scenario: A file that differs at the check
- **WHEN** the SHA-256 of the file at the adapter's path differs from the pin when the runner checks it
- **THEN** the runner starts nothing and fails the invocation, and the log names both SHA-256

#### Scenario: No copy is left
- **WHEN** an invocation ends, whether it succeeded, failed or never started its adapter
- **THEN** the runner holds no copy of the program open and its work directory holds none

### Requirement: [CST-002] One rule says which process gets each credential
One list SHALL name each credential of the runner's environment with the processes it is for: the variable of each provider API key, for no process that the runner starts, and the forge's token variable, for the forge adapter alone (decision 0232, forge-adapter FRG-004). The runner SHALL make every environment that it gives a process, its own git commands' included, the values it masks and the values it refuses in a result from that list.

#### Scenario: Each credential reaches only its process
- **WHEN** the runner's environment holds a provider API key and the forge's token, and the runner runs an agent run whose output cites a command as evidence, a check and an external action
- **THEN** the forge adapter has the token's variable and not the key's, and neither the harness adapter, the check program, the rerun of the command nor any git command of the runner has either variable

#### Scenario: Every other variable stays
- **WHEN** the runner's environment also holds a variable that holds no credential
- **THEN** every process that the runner starts has it

#### Scenario: The log masks each credential
- **WHEN** an adapter writes the provider API key's value and the token's value to its standard error
- **THEN** the log batches, the printed output and the stored full log hold the mask in place of each and never a value

### Requirement: [CST-003] pumi run's own git commands get no credential
Every git command that pumi run runs itself, to find the event log, read the person's identity and the level, check the trunk, and write the plan's trees and head commits, SHALL run with the environment that pumi run was given, without the variable of any provider API key and of the forge's token, by the list of CST-002. Every other variable of that environment SHALL reach it.

#### Scenario: A run with both credentials
- **WHEN** pumi run takes a plan through the first workflow to `merged` with an adapter on the API key path and a `forge` section, both variables set
- **THEN** no git command that pumi run ran itself had either variable in its environment

#### Scenario: The rest of the environment
- **WHEN** pumi run's environment holds a variable that holds no credential
- **THEN** every git command that pumi run runs itself has that variable with its value

### Requirement: [CST-004] An output that holds a provider API key is refused
The runner SHALL fail an invocation whose structured output, as the adapter wrote it or as parsed, or the path of one of whose output files, holds the value of a provider API key, as it fails one that holds the forge's token (forge-adapter FRG-005). Its result SHALL have no output, and its log SHALL name the variable and not the value.

#### Scenario: The structured output holds the key
- **WHEN** an adapter's structured output holds the value of a provider API key that the runner's environment holds
- **THEN** the invocation fails, its result has no output, and the log names the key's variable without the value

#### Scenario: The key appears only once parsed
- **WHEN** the structured output holds the key's value only in an escaped form that parses to it
- **THEN** the invocation fails the same way

#### Scenario: The path of an output file holds the key
- **WHEN** the path of an output file that the adapter reports holds the key's value
- **THEN** the invocation fails, with no output and no output files in its result

#### Scenario: The forge's token as before
- **WHEN** the structured output holds the forge's token
- **THEN** the invocation fails as forge-adapter FRG-005 says, by the same check
