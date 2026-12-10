<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## 1. Tests (PLN-016)

- [x] 1.1 In `internal/cli`, tests of `pumi add --change` that record the change tree, refuse a commit without the folder, and record none without the flag: `TestAddRecordsTheChangeOfACommit`, `TestAddRefusesACommitWithoutTheChangeFolder`.
  Seen failing: `go test ./internal/cli -run 'TestAddRecordsTheChange|TestAddRefusesACommit'`: `pumi add: flag provided but not defined: -change`.
- [x] 1.2 In `cmd/pumi`, a test that `changeTree` takes a commit's name, also a commit that no branch names: `TestChangeTreeTakesACommitThatNoBranchNames`. It passed at once, because `changeTree` reads `<commit>:<folder>` with `git cat-file`, which takes a commit as well as a tree.

## 2. The flag

- [x] 2.1 `pumi add` takes `--change <commit>` and records the tree that `ChangeTree` returns for the commit and `openspec/changes/<plan>`.
- [x] 2.2 AGENTS.md says that Pumi's own plans are added with `--change` and run with the trunk `main`.
- [x] 2.3 Run `go vet`, `go test` of `internal/cli` and `cmd/pumi`, and golangci-lint.
