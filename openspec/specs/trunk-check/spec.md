# trunk-check Specification

## Purpose

Anyone with a copy of the repository can check each merge: that the code that landed is the code that was approved, and that the published decision allowed it. Form 31 runs the same check whenever it looks at the main branch, and records any commit that reached it without going through Form 31.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Requirements

### Requirement: [TRK-001] The trunk report
The `api` module SHALL define `form31.attestation.v1alpha1.TrunkReport`: the trunk branch, its head commit, the start, the profile as `<profile>@<version>`, the counts of attested, unattested and before-Form 31 commits, and each commit of the trunk's first-parent history, newest first, with its committer date, its status, the reason when it is unattested, and its `Form31-Decision` when it is attested.

#### Scenario: The report of a trunk
- **WHEN** the trunk `main` at `c3` has the first-parent history `c3`, `c2`, `c1`, the start is `c1`, `c2` is attested by the decision `d2` and `c3` is unattested
- **THEN** the report names `main`, `c3` and the start `c1`, counts one attested, one unattested and one before-Form 31 commit, and lists `c3` unattested with its reason, `c2` attested with `d2`, then `c1` before Form 31, each with its committer date

#### Scenario: The profile
- **WHEN** the lock on the trunk's head commit chooses the profile `self-development` of a set at version `1.2.0`
- **THEN** the report's profile is `self-development@1.2.0`

### Requirement: [TRK-002] The start of the trunk check
The trunk check SHALL take as its start the commit that `refs/form31/start` names, report the start and each commit before it on the trunk's first-parent history as before Form 31, and check each later commit. It SHALL fail, naming the ref, when the repository has no `refs/form31/start` or the start is not on the trunk's first-parent history.

#### Scenario: Commits before the start
- **WHEN** `refs/form31/start` names `c2` and the trunk's first-parent history is `c4`, `c3`, `c2`, `c1`
- **THEN** `c2` and `c1` are before Form 31, and only `c4` and `c3` are checked

#### Scenario: No start
- **WHEN** the repository has no `refs/form31/start`
- **THEN** the trunk check fails with an error that names `refs/form31/start`, and gives no report

#### Scenario: A start off the trunk
- **WHEN** `refs/form31/start` names a commit that is not on the trunk's first-parent history
- **THEN** the trunk check fails with an error that names the ref and the commit

### Requirement: [TRK-003] What attests a commit
A checked commit SHALL be attested only when its message ends with a trailer block that holds the five `Form 31-` trailers, its tree is `Form31-Tree`, and its note in `refs/notes/form31` is a decision.made CloudEvent whose id, log head and mode are those of the trailers, whose action is merge and outcome allow, and which is allowed again (TRK-004). Any other checked commit SHALL be unattested, with the reason of the first of these that fails.

#### Scenario: A merge by Form 31
- **WHEN** the commit `m` carries the five `Form 31-` trailers, its tree is its `Form31-Tree`, and its note is the decision.made named by its `Form31-Decision`, which allowed merge and is allowed again
- **THEN** `m` is attested, with that `Form31-Decision`

#### Scenario: A commit merged by hand
- **WHEN** the commit `h` has no `Form 31-` trailers
- **THEN** `h` is unattested, with a reason that says it has no attestation trailers

#### Scenario: Another tree
- **WHEN** the commit's tree is not its `Form31-Tree`
- **THEN** it is unattested, with a reason that names both trees

#### Scenario: No note or another decision
- **WHEN** the commit has no note in `refs/notes/form31`, or its note is a decision.made with another id, log head or mode than its trailers, or a deny, or of another action than merge
- **THEN** it is unattested, with a reason that names what differs

### Requirement: [TRK-004] The published decision is evaluated again
The check SHALL evaluate the decision again with the level of the first commit, from the checked commit's first parent back along the first-parent history, whose policy set digest is the decision's, and with the configuration file of that commit, for the kernel, the plan's tree `Form31-Tree` and the facts of the decision's basis. A commit for which no level matches, or whose evaluation denies, SHALL be unattested.

#### Scenario: The level changed after the merge
- **WHEN** the decision of the merge `m` has the digest of the level at `m`'s first parent `p`, and the level at `m` itself is another
- **THEN** the decision is evaluated with the level at `p`, and `m` is attested

#### Scenario: The level changed before the merge
- **WHEN** the level at `m`'s first parent `p` has another digest, and the level at `p`'s first parent has the decision's digest
- **THEN** the decision is evaluated with the level at `p`'s first parent

#### Scenario: No level matches
- **WHEN** no commit from `m`'s first parent back has a level with the decision's digest
- **THEN** `m` is unattested, with a reason that names the digest

#### Scenario: A basis that does not allow it
- **WHEN** the decision's basis holds `verify.passed` false for the tree `Form31-Tree`
- **THEN** the evaluation denies, and `m` is unattested, with a reason that names the denying policies

### Requirement: [TRK-005] f31 verify
`f31 verify --config <file>` SHALL run the trunk check on the clone's trunk from the repository alone, reading neither the log nor the forge, and print the protojson of the TrunkReport. It SHALL exit with status 1 after printing when any commit is unattested, and with status 0 otherwise. A check that fails SHALL print no report and exit with status 1 with the error.

#### Scenario: Every checked commit attested
- **WHEN** a person runs `f31 verify` in a clone whose checked trunk commits are all attested
- **THEN** it prints the report, which parses as a TrunkReport, and exits with status 0

#### Scenario: A commit merged by hand
- **WHEN** a commit after the start was merged by hand
- **THEN** it prints the report, which lists that commit unattested, and exits with status 1

#### Scenario: A clone with no log
- **WHEN** the clone has no log of Form 31 and no f31 run serves it
- **THEN** `f31 verify` checks the trunk all the same

### Requirement: [TRK-006] f31 run checks the trunk
In embedded mode the kernel SHALL run the trunk check on the clone's trunk when it starts, before it starts a plan from the trunk, and after each merge.performed, and SHALL check only the commits that it has not checked since it started. f31 run SHALL fetch nothing and SHALL NOT reach the forge for the check. A failed trunk check SHALL stop neither f31 run nor a plan: f31 run SHALL print its error, and the next check SHALL check those commits.

#### Scenario: A trunk check that fails
- **WHEN** the trunk check fails when f31 run starts, such as for a clone with no trunk branch
- **THEN** f31 run prints the error and goes on, and the next trunk check checks the commits that the failed one did not

#### Scenario: When f31 run starts
- **WHEN** f31 run starts on a clone whose trunk has a commit after the start
- **THEN** the kernel checks that commit before it starts any plan

#### Scenario: Before a plan starts
- **WHEN** a commit reaches the clone's trunk while f31 run runs, and a plan then starts from the trunk
- **THEN** the kernel checks that commit before the plan's first invocation is requested

#### Scenario: After a merge
- **WHEN** the log gets a merge.performed
- **THEN** the kernel runs the trunk check again, and checks no commit that it checked before

### Requirement: [TRK-007] An unattested commit is recorded
For each unattested commit that no trunk.unattested of the log names, the kernel SHALL append a trunk.unattested with the commit and the reason, whose subject is the commit. The kernel SHALL be an appender of trunk.unattested, and SHALL NOT append a second one for a commit, also after a restart.

#### Scenario: A commit merged by hand
- **WHEN** the trunk check of f31 run reports the commit `h` unattested
- **THEN** the log holds one trunk.unattested of `h` with its reason, appended by the kernel

#### Scenario: After a restart
- **WHEN** f31 run starts again and its trunk check reports `h` unattested again
- **THEN** the kernel appends no second trunk.unattested of `h`

### Requirement: [TRK-008] The start is kept on the forge
When the clone has no `refs/form31/start` at f31 run's first trunk check, f31 run SHALL write it in the clone at the trunk's head commit. The kernel SHALL give the start in the field `start` of the forge action of each push and merge, and the forge adapter SHALL create `refs/form31/start` on the forge at that commit when the forge has none, and SHALL never move it.

#### Scenario: The first check
- **WHEN** f31 run starts on a clone with no `refs/form31/start`, whose trunk is at `c1`
- **THEN** the clone's `refs/form31/start` names `c1`, and `c1` is before Form 31

#### Scenario: The forge action
- **WHEN** a plan enters `pushing` or `merging` in a clone whose `refs/form31/start` names `c1`
- **THEN** the forge action's `start` is `c1`

### Requirement: [TRK-009] f31 run takes a decision it lacks from the log
When the clone has no note of a checked commit in `refs/notes/form31`, the kernel's trunk check SHALL take the commit's decision from the log: the decision.made whose id is the `Form31-Decision` of a merge.performed of that commit. `f31 verify` SHALL take decisions only from the notes.

#### Scenario: A merge whose note was not fetched
- **WHEN** the clone's trunk holds Form 31's merge `m` without its note, and the log holds the merge.performed of `m` and the decision.made it names
- **THEN** f31 run's trunk check reports `m` attested, and `f31 verify` in that clone reports it unattested for its missing note

### Requirement: [TRK-010] The suite checks the start
`RunForge` SHALL check, in its push and merge scenarios, that the adapter leaves `refs/form31/start` on the fake forge at the start given when the forge had none, and where it was when the forge had one. It SHALL fail an adapter that creates no such ref, creates it at another commit, or moves it.

#### Scenario: An adapter that keeps the start
- **WHEN** `RunForge` runs a fake forge adapter that creates `refs/form31/start` at the start given only when the forge has none
- **THEN** the push and merge scenarios pass

#### Scenario: An adapter that loses or moves the start
- **WHEN** a fake adapter creates no `refs/form31/start`, creates it at another commit, or moves one that the forge had
- **THEN** the scenario of that action fails

### Requirement: [TRK-011] A commit merged by hand is reported by both
f31 run with the first workflow SHALL append a trunk.unattested for a commit that a person adds to the clone's trunk, and `f31 verify` in that clone SHALL report the same commit unattested, and Form 31's own merge, with its note, attested.

#### Scenario: A merge by hand beside a merge by Form 31
- **WHEN** f31 run merges a plan with the test adapter as its forge adapter, the clone's trunk then gets that merge commit with its note, and a person adds a commit to the trunk by hand
- **THEN** the log holds a trunk.unattested of the person's commit, and `f31 verify` reports Form 31's merge attested and the person's commit unattested
