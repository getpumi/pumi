# own-merge Specification

## Purpose

From this epic on, Form 31's own changes go all the way through Form 31, up to and including the merge, after Michael approves them. The project's CI still has to pass.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Requirements

### Requirement: [OMG-001] Form 31's own level requires the project's CI
The profile `self-development` of Form 31's own set SHALL enforce as its required outside checks exactly the names of the jobs of `.github/workflows/ci.yml`, which the `main` ruleset requires, and warn none, so that a plan of Form 31's own waits in its outside checks until the CI of its head commit has passed, and each merge decision reads those results.

#### Scenario: The required checks are the CI jobs
- **WHEN** form31 reads the level of `.form31/form31.txtpb`, and the job names of `.github/workflows/ci.yml` are read
- **THEN** the level's enforced outside checks are exactly those names, and it warns no outside check

#### Scenario: CI passed
- **WHEN** at Form 31's own level each required check is reported passed for the plan's head commit
- **THEN** the outsideChecks gate passes

#### Scenario: A CI job failed
- **WHEN** at Form 31's own level each required check but `test` is reported passed for the plan's head commit, and `test` failed
- **THEN** the outsideChecks gate is denied

### Requirement: [OMG-002] The maintainer's approval decides each merge
Form 31's own configuration SHALL name in its `forge` section the GitHub adapter, the token variable `FORM31_GITHUB_TOKEN` and the repository `form31/form31`, and SHALL map the maintainer's login `WalkingDisaster` to the email that `f31 approve` records. Form 31's own level SHALL require a person's approval for the mergeApproval gate and SHALL NOT warn it, so that `f31 approve` replaces the thread approval of decision 0178.

#### Scenario: The forge section
- **WHEN** form31 reads `.form31/form31.txtpb`
- **THEN** its `forge` section names the executable `adapter-github`, the token variable `FORM31_GITHUB_TOKEN`, the repository `form31/form31`, and the reviewer `WalkingDisaster` as `215039+WalkingDisaster@users.noreply.github.com`

#### Scenario: Approval required
- **WHEN** form31 reads the level of `.form31/form31.txtpb`
- **THEN** the mergeApproval gate requires a person's approval and its response is not warn

#### Scenario: Nobody approved
- **WHEN** at Form 31's own level the mergeApproval gate is decided for a tree that no person approved
- **THEN** it is denied

### Requirement: [OMG-003] Form 31 merges one of its own changes
The first of Form 31's own changes run with `.form31/form31.txtpb` once this change is on the trunk SHALL reach `merged`, after the maintainer's `f31 approve`, with each required check read passed from the forge for the merged head commit, and a merge.performed with the maintainer's `Reviewed-by` and the five `Form 31-` trailers. `f31 verify` SHALL report that merge commit attested. A person makes the run and shows it on the epic's issue.

#### Scenario: A shown run that merges
- **WHEN** a person adds one of Form 31's own changes with `f31 add --signoff`, runs `f31 run --config .form31/form31.txtpb` in a clone of form31/form31 with `FORM31_GITHUB_TOKEN` set, approves the tree with `f31 approve`, and after the merge fetches `refs/form31/start` and `refs/notes/form31`
- **THEN** the plan's last state is `merged`, its log holds a check.ingested passed from the forge for each required check for the merged head commit, an approval of the tree by the maintainer and a merge.performed whose trailers hold `Reviewed-by: 215039+WalkingDisaster@users.noreply.github.com` and the five `Form 31-` trailers, and `f31 verify --config .form31/form31.txtpb` reports the merge commit attested

### Requirement: [OMG-004] Form 31's own configuration publishes the maintainer's identity
Form 31's own configuration SHALL map, in `forge.identities`, the maintainer's login `WalkingDisaster` to `WalkingDisaster <215039+WalkingDisaster@users.noreply.github.com>`, so that the `Reviewed-by` of each merge that the maintainer approves names that identity (merge-message MSG-005 and MSG-006, decision 0589).

#### Scenario: The identity
- **WHEN** form31 reads `.form31/form31.txtpb`
- **THEN** its `forge` section maps the reviewer `WalkingDisaster` to `215039+WalkingDisaster@users.noreply.github.com` and gives `WalkingDisaster` the identity `WalkingDisaster <215039+WalkingDisaster@users.noreply.github.com>`

#### Scenario: The maintainer's merge
- **WHEN** with the kernel configuration that f31 takes from `.form31/form31.txtpb`, a plan that `215039+WalkingDisaster@users.noreply.github.com` approved enters `merging`
- **THEN** its merge message has `Reviewed-by: WalkingDisaster <215039+WalkingDisaster@users.noreply.github.com>`

### Requirement: [OMG-005] Form 31 merges this change after the maintainer's approval
Form 31 SHALL merge this change, run with `.form31/form31.txtpb`, after the maintainer's `f31 approve`, with each CI job that Form 31's own level requires read passed from the forge for the merged head commit. A person makes the run and shows it on the change's issue.

#### Scenario: The shown merge
- **WHEN** a person adds this change with `f31 add --signoff`, runs `f31 run --config .form31/form31.txtpb` in a clone of form31/form31 with `FORM31_GITHUB_TOKEN` set, and approves the tree with `f31 approve`
- **THEN** the plan's last state is `merged`, and its log holds a check.ingested passed from the forge for each required check for the merged head commit and a merge.performed of the plan
