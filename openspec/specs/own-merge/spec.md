# own-merge Specification

## Purpose

From this epic on, Pumi's own changes go all the way through Pumi, up to and including the merge, after Michael approves them. The project's CI still has to pass.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Requirements

### Requirement: [OMG-001] Pumi's own level requires the project's CI
The profile `self-development` of Pumi's own set SHALL enforce as its required outside checks exactly the names of the jobs of `.github/workflows/ci.yml`, which the `main` ruleset requires, and warn none, so that a plan of Pumi's own waits in its outside checks until the CI of its head commit has passed, and each merge decision reads those results.

#### Scenario: The required checks are the CI jobs
- **WHEN** pumi reads the level of `.pumi/pumi.txtpb`, and the job names of `.github/workflows/ci.yml` are read
- **THEN** the level's enforced outside checks are exactly those names, and it warns no outside check

#### Scenario: CI passed
- **WHEN** at Pumi's own level each required check is reported passed for the plan's head commit
- **THEN** the outsideChecks gate passes

#### Scenario: A CI job failed
- **WHEN** at Pumi's own level each required check but `test` is reported passed for the plan's head commit, and `test` failed
- **THEN** the outsideChecks gate is denied

### Requirement: [OMG-002] The maintainer's approval decides each merge
Pumi's own configuration SHALL name in its `forge` section the GitHub adapter, the token variable `PUMI_GITHUB_TOKEN` and the repository `getpumi/pumi`, and SHALL map the maintainer's login `WalkingDisaster` to the email that `pumi approve` records. Pumi's own level SHALL require a person's approval for the mergeApproval gate and SHALL NOT warn it, so that `pumi approve` replaces the thread approval of decision 0178.

#### Scenario: The forge section
- **WHEN** pumi reads `.pumi/pumi.txtpb`
- **THEN** its `forge` section names the executable `adapter-github`, the token variable `PUMI_GITHUB_TOKEN`, the repository `getpumi/pumi`, and the reviewer `WalkingDisaster` as `215039+WalkingDisaster@users.noreply.github.com`

#### Scenario: Approval required
- **WHEN** pumi reads the level of `.pumi/pumi.txtpb`
- **THEN** the mergeApproval gate requires a person's approval and its response is not warn

#### Scenario: Nobody approved
- **WHEN** at Pumi's own level the mergeApproval gate is decided for a tree that no person approved
- **THEN** it is denied

### Requirement: [OMG-003] Pumi merges one of its own changes
The first of Pumi's own changes run with `.pumi/pumi.txtpb` once this change is on the trunk SHALL reach `merged`, after the maintainer's `pumi approve`, with each required check read passed from the forge for the merged head commit, and a merge.performed with the maintainer's `Reviewed-by` and the five `Pumi-` trailers. `pumi verify` SHALL report that merge commit attested. A person makes the run and shows it on the epic's issue.

#### Scenario: A shown run that merges
- **WHEN** a person adds one of Pumi's own changes with `pumi add --signoff`, runs `pumi run --config .pumi/pumi.txtpb` in a clone of getpumi/pumi with `PUMI_GITHUB_TOKEN` set, approves the tree with `pumi approve`, and after the merge fetches `refs/pumi/start` and `refs/notes/pumi`
- **THEN** the plan's last state is `merged`, its log holds a check.ingested passed from the forge for each required check for the merged head commit, an approval of the tree by the maintainer and a merge.performed whose trailers hold `Reviewed-by: 215039+WalkingDisaster@users.noreply.github.com` and the five `Pumi-` trailers, and `pumi verify --config .pumi/pumi.txtpb` reports the merge commit attested

### Requirement: [OMG-004] Pumi's own configuration publishes the maintainer's identity
Pumi's own configuration SHALL map, in `forge.identities`, the maintainer's login `WalkingDisaster` to `WalkingDisaster <215039+WalkingDisaster@users.noreply.github.com>`, so that the `Reviewed-by` of each merge that the maintainer approves names that identity (merge-message MSG-005 and MSG-006, decision 0589).

#### Scenario: The identity
- **WHEN** pumi reads `.pumi/pumi.txtpb`
- **THEN** its `forge` section maps the reviewer `WalkingDisaster` to `215039+WalkingDisaster@users.noreply.github.com` and gives `WalkingDisaster` the identity `WalkingDisaster <215039+WalkingDisaster@users.noreply.github.com>`

#### Scenario: The maintainer's merge
- **WHEN** with the kernel configuration that pumi takes from `.pumi/pumi.txtpb`, a plan that `215039+WalkingDisaster@users.noreply.github.com` approved enters `merging`
- **THEN** its merge message has `Reviewed-by: WalkingDisaster <215039+WalkingDisaster@users.noreply.github.com>`

### Requirement: [OMG-005] Pumi merges this change after the maintainer's approval
Pumi SHALL merge this change, run with `.pumi/pumi.txtpb`, after the maintainer's `pumi approve`, with each CI job that Pumi's own level requires read passed from the forge for the merged head commit. A person makes the run and shows it on the change's issue.

#### Scenario: The shown merge
- **WHEN** a person adds this change with `pumi add --signoff`, runs `pumi run --config .pumi/pumi.txtpb` in a clone of getpumi/pumi with `PUMI_GITHUB_TOKEN` set, and approves the tree with `pumi approve`
- **THEN** the plan's last state is `merged`, and its log holds a check.ingested passed from the forge for each required check for the merged head commit and a merge.performed of the plan
