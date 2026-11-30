<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## 1. Schema

- [ ] 1.1 Add `api/proto/pumi/policy/v1alpha1/policy.proto` with `PolicySet` (name, version, the policy files of the set's directory, its profiles, and for a project set the public set it uses), `SetRef` (name, version, digest, directory), `Profile`, `GateSettings` (maxAttempts, reviewers, usage budget) and `Lock` (the profile, the set that holds it, the pinned sets), and `policy_lock` (field 11) on `pumi.config.v1alpha1.Config`; run `make generate` and add the new package to the file lists of `api/output.go` and `api/jsonschema_test.go`.

## 2. The public set (LVL-001)

- [ ] 2.1 Move `api/policy/gates.cedar` and `gates.tests.json` into `api/policy/public/`, beside `set.txtpb` with the name `public`, the version `0.1.0`, the policy file `gates.cedar` and the profile `default` with the values of answer q3 in design.md.
- [ ] 2.2 Embed the directory in `api/policy` as `Public` in place of `Gates`; stop the control plane from adding `gates.cedar` itself, and show that with only the invariants and the core policies the spec gate denies.

## 3. Loading a level (LVL-002, LVL-003, LVL-009)

- [ ] 3.1 Add `internal/controlplane/policysets`: parse a lock and sets through a file reader, compute each set's digest over `set.txtpb` and its policy files, check the pins, that the public set is pinned, the chosen profile, the gate names of a profile, forbid-only project sets and the public set they name.
- [ ] 3.2 Turn the chosen profile into `controlplane.Settings`, with maxAttempts, reviewers and the usage budget by gate, and the policy files of the pinned sets, each named by its set.

## 4. Reading from trunk (LVL-004, LVL-005, LVL-010)

- [ ] 4.1 In `cmd/pumi`, read the lock and the project's sets from the trunk's commit with `git cat-file`, for `pumi run` and for a person's command that opens the log itself.
- [ ] 4.2 Refuse a configuration file that names a lock and has a `settings` section; keep the `settings` section and the bundled public set's policies for a file with no lock.
- [ ] 4.3 Take parallelism for the kernel and the settings for the control plane from the level.

## 5. Judged by the old rules (LVL-006, LVL-007, LVL-008)

- [ ] 5.1 Make the policy set digest of `decision.made` cover the lock, and show with runs on a clone that a plan whose tree loosens or tightens the level is judged by the trunk's level, and that the next run after the change is on trunk uses the new one.

## 6. Tests and checks

- [ ] 6.1 Update the tests and the golden cases that relied on `gates.cedar` being added by the control plane (`go test ./cmd/pumi -run TestGoldenCases -update` where the digest changes, with a diff that changes only the digests).
- [ ] 6.2 Run `make build`, `make test`, `make lint`, `make imports`, `make spdx`, `make cedar` and `make buf`.
