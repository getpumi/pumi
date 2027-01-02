<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Tests of the definition of done

Write each test first and run it with `go test ./internal/runner -run <name>` to see it fail because the fix is missing; record the failing run under the task.

- [x] 1.1 `internal/runner/git_test.go`: `TestACopyWhoseReceiverEndsEarlyFails` (`Verifies: RGT-001`). A test repository holds a commit with a file of 4 MiB of seeded random bytes, more than a pipe holds; `copyObjects` runs git pack-objects of that commit into a git index-pack whose `GIT_DIR` is a directory that does not exist. The test runs the copy in a goroutine and fails when it has not returned within 30 seconds (a guard of the test, which a passing run never waits out), and checks that the error names `git index-pack` and holds its standard error. The test cancels the commands' context when it ends, so a blocked pack-objects is killed. Without the fix it fails by the guard.
  Seen failing: go test ./internal/runner -run TestACopyWhoseReceiverEndsEarlyFails: TestACopyWhoseReceiverEndsEarlyFails
- [x] 1.2 `internal/runner/git_test.go`: `TestACopyWhoseSenderFailsNamesIt` (`Verifies: RGT-001`): git pack-objects asked for a commit name that the repository lacks, into a git index-pack of a new repository; the error names `git pack-objects` and holds its standard error.
- [x] 1.3 `internal/runner/git_test.go`: `TestACheckoutOfAFileLargerThanAPipe` (`Verifies: RGT-001`): a checkout of a tree with the 4 MiB file succeeds and the workspace's .git holds the tree.
- [x] 1.4 `internal/runner/git_test.go`: `TestReadingAFileOfACommit` (`Verifies: RGT-002`), with subtests: a commit name of the repository's object format that the repository lacks fails with an error that names it (fails without the fix: no file and no error); a commit that lacks the path gives no file and no error; the name of a tree fails with an error that names it; `.pumi/my parser.wasm` of a commit that holds it gives its content.
  Seen failing: go test ./internal/runner -run TestReadingAFileOfACommit: TestReadingAFileOfACommit/a_commit_the_repository_lacks, TestReadingAFileOfACommit/the_name_of_a_tree
- [x] 1.5 `internal/runner/evidence_test.go`: `TestAJudgeWhoseBaseCommitIsMissingFails` (`Verifies: RGT-002`): a judge fixture whose quote cites `go.mod`, with the configuration mapping `*.mod` to `.pumi/mod.wasm` and a base commit that the repository lacks; the invocation is `OUTCOME_FAILED` and the log names the base commit (without the fix it succeeds, with the quote reported as one that cannot be indexed).
  Seen failing: go test ./internal/runner -run TestAJudgeWhoseBaseCommitIsMissingFails: TestAJudgeWhoseBaseCommitIsMissingFails
- [x] 1.6 `internal/runner/update_test.go`: `TestAMissingConflictFileWithASpaceHasNoMarkers` (`Verifies: RGT-003`): `readMarkers` on `<tree>:a b.txt missing\n` followed by the entry of a blob that holds `<<<<<<<` gives no markers and no error for the first conflict, and markers for the second, read from the rest it returned (fails without the fix: "git cat-file printed the header").
  Seen failing: go test ./internal/runner -run TestAMissingConflictFileWithASpaceHasNoMarkers: TestAMissingConflictFileWithASpaceHasNoMarkers
- [x] 1.7 `internal/runner/update_test.go`: `TestAnUpdateWithTheSameLinesChangedInAPathWithASpace` (`Verifies: RGT-003`): `newUpdate` with the plan and the trunk changing the same last line of `a b.txt`; the update succeeds and lists the conflict of `a b.txt` with its markers and its three sides.

## 2. The work

- [x] 2.1 `internal/runner/git.go`: `copyObjects` joins the two programs with an `os.Pipe` that the runner closes on its side once both have started, waits for both, and returns the joined errors of index-pack and pack-objects that failed, each with the program's name and its standard error (design, "The copy").
- [x] 2.2 `internal/runner/git.go`: one reader of a `git cat-file --batch` entry, which takes a header that ends with ` missing` as a missing object and otherwise reads `<object> <type> <size>` and the content, and fails on any other header; `file` uses it.
- [x] 2.3 `internal/runner/git.go`: `objectType`, used by `checkTree` and by `file`, which refuses a name that is not a commit of the repository with an error that names it; the comments of `file` and of `quoteRules` in `internal/runner/quotes.go` say that a missing commit is an error and a commit without the module gives none.
- [x] 2.4 `internal/runner/update.go`: `readMarkers` uses the reader of 2.2, so a missing file gives no markers whatever its path holds; its comment says so.
- [x] 2.5 Run `make build`, `make test`, `make lint`, `make imports` and `make spdx`, and record that the tests of group 1 pass.

## 3. Rework of the code review

- [x] 3.1 `internal/runner/git_test.go`: every copy test runs through one helper that fails after 10 seconds (`runCopy`), and one helper makes the repository pair (`copyBetween`), which `makeTrunk` in `update_test.go` uses; the sender-fails test names git pack-objects before git index-pack; two new tests make a program fail to start (`TestACopyWhoseProgramCannotStartReturnsAtOnceAndNamesIt`). `copyObjects` starts index-pack only after pack-objects started, names the program in a start error, lists pack-objects first and sets `WaitDelay` on both (`Verifies: RGT-001`).
  Seen failing: go test ./internal/runner -run TestACopyWhose: TestACopyWhoseSenderFailsNamesItBeforeTheReceiver, TestACopyWhoseProgramCannotStartReturnsAtOnceAndNamesIt
- [x] 3.2 `internal/runner/git_test.go`: `TestAnEntryOfGitCatFileBatch` (malformed entries, the largest size, a missing name with spaces) and `TestTheTypeOfAnObject` (`Verifies: RGT-002`, `RGT-003`); `readBatchEntry` checks `size > len(after)-1` and the newline after the content.
  Seen failing: go test ./internal/runner -run TestAnEntryOfGitCatFileBatch: TestAnEntryOfGitCatFileBatch/a_content_followed_by_another_byte_is_an_error, TestAnEntryOfGitCatFileBatch/the_largest_size_is_an_error_and_no_overflow
- [x] 3.3 `internal/runner/git_test.go`, `git.go`: `file` says "is not a commit of the repository" for a tree and refuses a path with a newline (`Verifies: RGT-002`).
  Seen failing: go test ./internal/runner -run TestReadingAFileOfACommit: TestReadingAFileOfACommit/the_name_of_a_tree_is_an_error_that_says_it_is_not_a_commit, TestReadingAFileOfACommit/a_path_with_a_newline_is_an_error
- [x] 3.4 `internal/runner/update_test.go`, `update.go`: `readMarkers` says "for the file <path>" (`TestAMalformedConflictFileEntryNamesTheFile`); `a b.txt` is a base file only of the test that uses it (`newUpdateOf`); the redundant `missing` checks are removed; the tests are named for their outcomes; `absentCommit` replaces the literal name in `git_test.go`.
  Seen failing: go test ./internal/runner -run TestAMalformedConflictFileEntryNamesTheFile: TestAMalformedConflictFileEntryNamesTheFile
- [x] 3.5 `internal/runner/evidence_test.go`: `TestAJudgeWhoseBaseCommitIsMissingFails` also asserts that no evidence check and no output were reported.
- [x] 3.6 Run `make build`, `make test`, `make lint`, `make imports` and `make spdx`.
