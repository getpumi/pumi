<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [LIM-003] The section says each limit in plain words
The section SHALL say that a command is allowed when it begins with one of the listed entries, and that an entry with NAME=value assignments allows a command only with exactly those assignments. It SHALL name each kind of tool and the network access in words. A list that is empty SHALL be shown as none, and with neither the tool for running commands nor the tool for reading files the run SHALL be told that it may run no commands.

#### Scenario: The rule of the entries
- **WHEN** the run's capabilities hold at least one command and the tool for running commands
- **THEN** the section says that a command is allowed when it begins with a listed entry, and that an entry with assignments allows the command only with exactly those assignments

#### Scenario: The kinds of tool
- **WHEN** the run's tools are reading, editing and running commands
- **THEN** the section lists reading files, editing files and running the commands above, and not using the web

#### Scenario: The network access
- **WHEN** the run's network access is none, the models only, or the models and listed hosts
- **THEN** the section says, in turn, that the run may reach no network, only its models, or its models and each listed host

#### Scenario: Empty lists
- **WHEN** the run's capabilities hold no commands, no write paths and no tools
- **THEN** the section says none for each of them, that the run may run no commands, and that the run may reach no network when the access is unspecified

#### Scenario: Commands without the tool to run them
- **WHEN** the run's capabilities list commands and the tools for reading and editing files, but not the tool for running commands
- **THEN** the section lists no command, and tells the run what LIM-005 says

## ADDED Requirements

### Requirement: [LIM-005] A run that reads may read through a shell
When the run's tools hold the tool for reading files and not the tool for running commands, the section SHALL tell the run that it has no tool for running commands, and that if it reads files through a shell, it runs only commands that read, such as `cat`, `sed -n`, `grep`, `ls`, `find`, `git show` and `git diff`, and no other command. It SHALL NOT tell such a run that it may run no commands, because some harnesses, such as Codex, read files only through a shell.

#### Scenario: A judge that only reads
- **WHEN** the run's tools are only reading files
- **THEN** the section says that the run has no tool for running commands and may read through a shell with commands that only read, and does not say that it may run no commands

#### Scenario: A run that neither reads nor runs commands
- **WHEN** the run's tools are only editing files
- **THEN** the section says that the run may run no commands, and says nothing of reading through a shell

#### Scenario: A run that runs commands
- **WHEN** the run's tools hold the tool for running commands
- **THEN** the section says neither sentence
