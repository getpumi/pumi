<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Background

Epic [getpumi/pumi#182](https://github.com/getpumi/pumi/issues/182). Decisions of this grooming: [0673](https://github.com/getpumi/design/blob/main/decisions/0673-the-runner-fix-epic-works-from-a-fresh-review-at-main.md) to [0675](https://github.com/getpumi/design/blob/main/decisions/0675-six-runner-fix-plans-git-plumbing-first.md) (getpumi/design#253). Takes in getpumi/pumi#180, #181 and #322; #319 is out; #316 is closed; the API key leak was fixed by hand in getpumi/pumi#347.

- **Specification rule (0674).** Each plan is specified by the defects it fixes. The cleanup of the code a fix touches (one outcome decision, state returned rather than set inside steps, names that mean one thing, a rule written once, tests that can fail) is in the plan's design and tasks; the code review trial judges it. Cleanup that no fix touches, including moving files by purpose, waits for the refactor epics (0661).
- **Defects found by the full review of internal/runner at fb2a597**, by plan:
  - Git: copyObjects (git pack-objects piped into index-pack) blocks for good when index-pack ends early (reproduced); reading a file of a missing commit returns nothing and no error, so a quote uses no parser module (against QIX-003); readMarkers fails an update on a path with a space.
  - Lease and outcome: the report is sent after the keeper found the lease lost; one unreachable log batch at the report drops a known result and stops Run (both reproduced); an evidence rerun starts after the lease is lost (all against 0666). settle's outcome depends on how the adapter exits (an unpriced figure gives CAP_REACHED or CANCELLED instead of FAILED), and the meter-failure return drops the adapter's refusals (against 0249). A FAILED evidence check keeps output, output files and tree (against settle's rule and 0351). model_role.switched is recorded when no budget is left for the fallback run, which never runs; no decision covers it.
  - Evidence and quotes: quote resolution has no wall limit and is not counted in what the judge spent; a cancel during quotes keeps half-resolved output; usage seconds end at the adapter's exit, before quotes and reruns (0204's reading needs a decision).
  - Adapter start and credentials: #180, the adapter is hashed, then started by path, and the wait between them can last a whole check interval. Follow-ups of #347: the forge token and the credential variables are two implementations of one rule; pumi run's own git commands inherit its whole environment; outputOf refuses an output that holds the forge token but not one that holds a provider key.
  - Tests: #181's four tests; 37 of 109 removed guards left the tests passing; tests that wait out real time (about 25 s) or copy a 25 MB binary per test.
  - Spend: #322, a run's usage reaches only the log while it runs, and HeartbeatRequest carries no usage; a fix needs an api change and a decision.
- **First plan's build (0675)** also tries 0506 (update to main) and 0548 (follow-up proposals) on real GitHub: a comment-only review and a hand merge to main while the plan waits for approval.

## Rough definition of done

the started program is the checked one (#180) with a test that swaps the file between check and start; the forge token and provider keys follow one rule; pumi run's own git commands get no credential; an adapter output that holds a provider key is refused.

## Design

### The checked copy (CST-001)

`pickAdapter` no longer hashes a path that `execute` later starts. It returns a checked program: the runner follows the links of the configured path, opens the file once and copies it, hashing as it copies, into a new file of the invocation's directory, outside the workspace, refusing it on a mismatch as now. The descriptor that writes the copy is open only while `syscall.ForkLock` is held for writing, so that no process that another goroutine forks inherits it and makes the start fail with ETXTBSY. The runner then opens the copy read-only, closes the writer and, on Linux, removes the copy's name, so that no other process can open it by a path, and starts it as `/proc/self/fd/<n>` with the configured path as `Args[0]`. Elsewhere it starts the copy by its name, and the removal of the invocation's directory removes it. The checked program is closed when the adapter exits or when the invocation ends before the start, whatever the outcome. `hashFile` goes; the log line that names the path and SHA-256 stays as it is.

A copy is the one way the started bytes are the hashed bytes: starting from the descriptor of the configured file would stop a replacement but not a write in place into the same file. The copy costs one write of the program per invocation, beside the read that hashing already makes.

### One list of credentials (CST-002, CST-004)

`forge.go`'s two rules become one list in a new `internal/runner/credentials.go`: each entry is a variable and whether the forge adapter gets it, built from `CredentialVariables` (no process) and `Forge.TokenEnv` (the forge adapter). The environment of each process, the runner's git environment, the values the log masks (in `RunOne` and `MergeStatus`) and the values `outputOf` refuses all come from it; `forgeToken`, `holdsForgeToken`, `withoutCredentials` and `heldCredentials` go. `outputOf` refuses an output or an output file's path that holds the value of any entry, and names the entry's variable. The runner's git environment is exported as `Config.GitEnviron`, so that pumi run's own git commands use the same rule.

### pumi run's git commands (CST-003)

Every git command of `cmd/pumi` sets its environment explicitly, through the helpers `gitRun`, `gitBytes` and `gitConfig`, which take it; none inherits the process's. The environment is `runner.Config{Environ: env.vars, CredentialVariables: cfg.credentialVariables(), Forge: cfg.forge()}.GitEnviron()` for a command that has a configuration, as pumi run always has, and `env.vars` unchanged for one that has none, which knows no credential. The functions of `trees.go`, `verify.go`, `headcommit.go`, `branch.go`, `gituser.go` and `embedded.go` take a value that holds the clone's directory and that environment instead of the bare directory. `embeddedlog.Open` and `embeddedlog.DirOf` take an option `embeddedlog.Environ(env)` for their `git rev-parse`.

The test observes the environment with git's own trace: `GIT_TRACE2_EVENT` naming a directory gives one trace file per git process, and `GIT_TRACE2_ENV_VARS` lists the variables whose values each trace records.
