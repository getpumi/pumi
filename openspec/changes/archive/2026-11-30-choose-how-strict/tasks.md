<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Schema

- [x] 1.1 Add `api/proto/pumi/policy/v1alpha1/policy.proto` with `PolicySet` (name, version, the policy files of the set's directory, its profiles by name, and for a project set the public set it uses as a `SetRef`), `SetRef` (name, version, digest, directory), `Profile` (parallelism, warnings cap, in-doubt maxAttempts, the required outside checks enforced and warned, and `GateSettings` by gate), `GateSettings` (maxAttempts, reviewers, usage budget as `pumi.harness.v1alpha1.Usage`) and `Lock` (the profile, the set that holds it, the pinned sets), and `policy_lock` (field 11) on `pumi.config.v1alpha1.Config`; run `make generate` and add the new package to the file lists of `api/output.go` and `api/jsonschema_test.go`.

## 2. The public set (LVL-001)

- [x] 2.1 Move `api/policy/gates.cedar` and `gates.tests.json` into `api/policy/public/`, the tests' `entities` naming `../core.entities.json`, beside `set.txtpb` with the name `public`, the version `0.1.0`, the policy file `gates.cedar` and the profile `default` with the values of answer q3 in design.md, for every gate of `policy.Gates()`.
- [x] 2.2 Embed `set.txtpb` and the `.cedar` files of the directory in `api/policy` as `Public` in place of `Gates`, and add `policy.Gates()`, the gate actions that a profile may set, which a test of the control plane checks against the schema's actions that read maxAttempts, other than retry; stop the control plane from adding `gates.cedar` itself, and show that with only the invariants and the core policies the spec gate denies.

## 3. Loading a level (LVL-002, LVL-003, LVL-009)

- [x] 3.1 Add `internal/controlplane/policysets`: parse a lock and sets through a file reader, compute each set's digest (`sha256:` over the name and content of `set.txtpb` and of each policy file it lists, sorted by name), check the pins, that the public set is pinned at the release's version and digest, the chosen profile, the gate names of a profile, that each set's policies parse and validate with the invariants and the core policies, forbid-only project sets and the public set they name. Each refusal names the set, and the version and digest that pumi found.
- [x] 3.2 Turn the chosen profile into `controlplane.Settings`, with maxAttempts, reviewers and the usage budget by gate (reviewers and usage budget become maps by gate), and the policy files of the pinned sets, each named `<set>/<file>`, the public set first.

## 4. Reading from trunk (LVL-004, LVL-005, LVL-010)

- [x] 4.1 In `cmd/pumi`, read the lock and the project's sets from the trunk's commit with `git cat-file --batch` and constant arguments, for `pumi run` and for a person's command that opens the log itself; a file that the commit does not hold is a refusal that names it and the trunk.
- [x] 4.2 Refuse a configuration file that names a lock and has a `settings` section; keep the `settings` section and the bundled public set's policies for a file with no lock.
- [x] 4.3 Take parallelism for the kernel and the settings for the control plane from the level, computed once per start.

## 5. Judged by the old rules (LVL-006, LVL-007, LVL-008)

- [x] 5.1 Make the policy set digest of `decision.made` cover the lock, and show with runs on a command clone that a plan whose tree loosens or tightens the level is judged by the trunk's level, and that the next run after the change is on trunk uses the new one.

## 6. Tests and checks

- [x] 6.1 Update the tests and the golden cases that relied on `gates.cedar` being added by the control plane: the wiring of the golden cases and the shown runs adds the public set's policies, and `go test ./cmd/pumi -run TestGoldenCases -update` writes the cases again, with a diff that changes only the digests.
- [x] 6.2 Run `make build`, `make test`, `make lint`, `make imports`, `make spdx`, `make cedar` and `make buf`.
