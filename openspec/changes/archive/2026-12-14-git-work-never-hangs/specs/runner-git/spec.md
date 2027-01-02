<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Purpose

The runner copies code between repositories with two git programs joined by a pipe; when one stops early the other can wait forever, and every checkout goes through it. After this plan a failed copy ends with an error naming what failed, and two smaller git faults (a missing commit read as "no file", a path with a space) are fixed.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-14.

## ADDED Requirements

### Requirement: [RGT-001] A copy of objects ends when either side ends
When the runner copies objects from one repository to another, with git pack-objects into git index-pack, as a checkout and an update do, the copy SHALL end when either program ends, without waiting for the other to be killed by the run's limits. A copy in which either program failed SHALL return an error that names each program that failed, with its standard error.

#### Scenario: The receiving side ends early
- **WHEN** git index-pack exits at once without reading its input, because it cannot open its repository, while git pack-objects still has more output than a pipe holds
- **THEN** the copy returns at once, with an error that names git index-pack and holds its standard error

#### Scenario: The sending side fails
- **WHEN** git pack-objects is asked for an object that its repository lacks
- **THEN** the copy returns an error that names git pack-objects and holds its standard error

#### Scenario: A copy that succeeds
- **WHEN** a workspace is checked out from a tree that holds a file larger than a pipe holds
- **THEN** the copy succeeds and the workspace's .git holds the tree

### Requirement: [RGT-002] Reading a file of a missing commit is an error
When the runner reads a file of a commit, as it reads a project's parser module from the plan's base commit (quote-index QIX-003), it SHALL fail with an error that names the commit when the repository holds no commit of that name. Only a commit that the repository holds and that has no file at the path SHALL give no file.

#### Scenario: A base commit that the repository lacks
- **WHEN** a judge's run has a base commit that the project's repository does not hold and the configuration maps `*.mod` to `.pumi/mod.wasm`
- **THEN** the run fails with an error that names the base commit, and no quote is resolved without its parser module

#### Scenario: A commit that lacks the file
- **WHEN** the runner reads `.pumi/mod.wasm` of a commit that the repository holds and that has no such file
- **THEN** it gives no file and no error, so every file the module would index is one that cannot be indexed

#### Scenario: A name that is not a commit
- **WHEN** the runner reads a file of a name that is a tree of the repository, not a commit
- **THEN** it fails with an error that names it

#### Scenario: A path with a space
- **WHEN** the runner reads the file `.pumi/my parser.wasm` of a commit that holds it
- **THEN** it gives the file's content

### Requirement: [RGT-003] A conflicting path with a space is read like any other
When the runner reads the merged file of a conflict to find its markers (trunk-update UPD-003), a path that holds spaces SHALL be read like any other path: a file that the merged tree does not hold SHALL be listed with no markers, and the update SHALL NOT fail because of the path.

#### Scenario: A merged tree without the file
- **WHEN** git cat-file reports `<tree>:a b.txt missing` for a conflict, followed by the entry of the next conflict's file
- **THEN** the first conflict has no markers, the next conflict's markers are read from its own entry, and there is no error

#### Scenario: The same lines changed in a file with a space
- **WHEN** the plan and the trunk change the same lines of `a b.txt`
- **THEN** the update succeeds and lists the conflict of `a b.txt` with its markers
