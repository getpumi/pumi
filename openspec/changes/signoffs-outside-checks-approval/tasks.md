<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## 1. Schema (MRG-002, MRG-003, MRG-004)

- [ ] 1.1 In `api/proto/pumi/events/v1alpha1/plans.proto`, add `string signed_off_by = 7` to `PlanAdded`: the sign-off of the person who added the plan, `Name <email>`, or empty; the plan's head commit carries it as its Signed-off-by line (MRG-001).
- [ ] 1.2 In `api/proto/pumi/harness/v1alpha1/harness.proto`, add a message `Commit` with `string name = 1` and `string text = 2` (the commit object's content, as `git cat-file commit` prints it), and `Commit head_commit = 6` to `Input`: the plan's head commit of the input tree, given only to a check whose state asks for it, empty for every other invocation.
- [ ] 1.3 In `api/proto/pumi/workflow/v1alpha1/workflow.proto`, add `bool head_commit = 15` to `Invoke`: whether the kernel gives the check the plan's head commit of the input tree; only a state that starts a check may set it. Make the workflow's validation (`internal/kernel/workflow`) refuse it on a state that does not start a check, as it refuses `metric_thresholds`. In the comment of `CheckingOutput` in `outputs.proto`, say that `pumi-checks` gives `dco_signed` for the task `check-dco`.
- [ ] 1.4 Run `make generate` and `make buf`.

## 2. Tests of the definition of done, written first (MRG-001 to MRG-012)

Write each test, run it, and record the failing run in a `Seen failing:` line under the task, as the earlier changes do.

- [ ] 2.1 In `internal/shared`, tests with a `Verifies:` line for MRG-001 of the function that writes the text of the plan's head commit: the tree, the one parent, the author and committer `Pumi <pumi@pumi.invalid>` with the given date, the message with and without a sign-off, and the commit name for the sha1 and sha256 object formats. In `cmd/pumi`, a test with a `Verifies:` line for MRG-001 on a git clone made by the test: the wiring writes the head commit, `git cat-file commit` prints its text, its committer date is the parent's, and writing it again, from a new wiring, gives the same name.
- [ ] 2.2 In `internal/cli`, tests with a `Verifies:` line for MRG-002: `pumi add --signoff` and `pumi confirm --signoff` record the git user's sign-off in each plan.added, none without the flag, and a git user with no name or no email is refused with nothing appended. With a `Verifies:` line for MRG-006: `pumi ingest` appends a check.ingested of the person for each of passed, failed and pending, and refuses another result, a commit that is not 40 or 64 lower-case hex digits and an empty check name. With a `Verifies:` line for MRG-011: `pumi branch` passes the plan, its track, its sign-off, its last tree and its base commit to the wiring, and prints the commit the wiring returns.
- [ ] 2.3 In `api/events/append_test.go`, a person may append check.ingested (MRG-006), beside the external action.
- [ ] 2.4 In `cmd/pumi-checks/main_test.go`, tests with a `Verifies:` line for MRG-003, covering each of its scenarios: signed off by a person (true), no Signed-off-by line (false, with a finding), signed off only as the author (false), a text that does not hash to the name (status failed), and no head commit in the input (status failed); the output's `dcoSigned` names the input's head commit.
- [ ] 2.5 In `internal/controlplane/projections`, tests of `dco.signed` (MRG-005): the `dco_signed` of the plan's last checking output of the head tree for the keys' head commit; missing for another commit, another tree, another plan and no head commit in the keys; a later run-checks output of the same tree with no `dco_signed` does not hide it. Tests of `outside.checks` with a `Verifies:` line for MRG-007: the checks whose last check.ingested for the head commit passed, sorted, once each; passed then failed is left out; another commit's results are not read; empty for a plan that exists with none; missing with no head commit. Add both facts to the table of `projections_test.go` that covers each registered projection.
- [ ] 2.6 In `api/policy/public/gates.tests.json`, cases: `gate.dco` allows with `dcoSigned` true and denies false under enforce; `gate.outsideChecks` allows when every enforced and warned check is in `outsideChecks`, and with none required; denied with an enforced check missing; `gate.outsideChecks.warned` allows with a warned check missing under the cap and denies at the cap; `gate.mergeApproval` allows with `approvedBy` not empty and denies with it empty; `gate.warn`, `gate.override` and `gate.approval` for the three gates.
- [ ] 2.7 In a new `internal/controlplane/merge_gates_test.go`, tests that decide with the public set's policies and the real projections over a log (as `scope_test.go` does), with `Verifies:` lines for MRG-005, MRG-008, MRG-009 and MRG-010: each scenario of those requirements, the warned decisions recorded with a `warning.raised` for the gate, the overrides with none, and the outsideChecks gate decided again after a check.ingested.
- [ ] 2.8 In a new `internal/kernel/merge_gates_test.go`, kernel tests with a `Verifies:` line for MRG-004: the dco state requests `check-dco` of the component `checks` with the plan's head commit of its input tree; the decisions of the dco and outsideChecks gates name that head commit; a plan with no base commit gets no head commit; the same after a restart. With a `Verifies:` line for MRG-005: a denied dco gate escalates and requests no implementing run. With a `Verifies:` line for MRG-008: a check.ingested that passes the last required check moves a plan in outside-checks-escalated to report-coverage.
- [ ] 2.9 In `internal/kernel/firstworkflow/firstworkflow_test.go`, walks: dco and archived-dco start the check, go on to the outside checks on the dco gate, and escalate on a denial, on cap_reached and after a failed check that has no attempts left.
- [ ] 2.10 In `cmd/pumi`, a test with a `Verifies:` line for MRG-012, beside `TestTheScopeGateHoldsAtTheLevelsAProjectRuns`: at the level of a lock that chooses the public set's profile `default` and at the level of `.pumi/pumi.txtpb`, the scenarios of MRG-012. A test with a `Verifies:` line for MRG-011 on a git clone made by the test: the commit that `pumi branch` writes is the head commit that the kernel's wiring writes for the same plan and tree.

## 3. The plan's head commit and the sign-off (MRG-001, MRG-002, MRG-011)

- [ ] 3.1 In `internal/shared`, add the identity `Pumi <pumi@pumi.invalid>`, a function that returns the text of the plan's head commit from the tree, the parent, the parent's committer date (`<seconds> <zone>`), the plan, the track and the sign-off, and a function that returns a commit's name from its text in the object format of the given name length.
- [ ] 3.2 In `cmd/pumi`, add the wiring that writes the plan's head commit in the clone: it reads the parent's committer date with `git cat-file --batch`, writes the text with `git hash-object -t commit -w --stdin`, and returns the name and the text, with constant git arguments. Give it to the kernel's configuration, and make `writeBranch` write the same commit and create the branch at it; the commit's message no longer names the invocation, which pumi branch still prints.
- [ ] 3.3 In `internal/cli`, add `--signoff` to `pumi add` and `pumi confirm`, with a wiring of `Env` that returns the clone's git user as `Name <email>`, and set `signed_off_by`. Give `cli.Branch` the plan, the track and the sign-off in place of the message, read from the plan's plan.added. Update the usage text.

## 4. The DCO check (MRG-003, MRG-004)

- [ ] 4.1 In `cmd/pumi-checks`, add the task `check-dco` in a new file `dco.go`: it needs the input's head commit, checks that its text hashes to its name, reads the author and the Signed-off-by lines, and reports `dco_signed` with the head commit and, when false, a finding. Update the package comment and the refusal of an unknown task.
- [ ] 4.2 In `internal/kernel`, add to `Config` the wiring of task 3.2; for a state whose invocation sets `head_commit`, put the plan's head commit of the input tree in the input, and name the plan's head commit of the head tree in each decision of the actions `dco` and `outsideChecks`. A plan with no base commit, or a wiring that gives none, has none.
- [ ] 4.3 In `internal/kernel/firstworkflow/workflow.txtpb`, make the dco and archived-dco states start the check of the component `checks` with the task `check-dco`, the output message `pumi.workflow.v1alpha1.CheckingOutput` and `head_commit`, go on to the outside checks on the dco gate, otherwise escalate, escalate on cap_reached, and run a failed check again on retry, otherwise escalate. Update the comments of the dco, outside checks and awaiting-approval states. Run `go test ./internal/kernel/firstworkflow -run TestTheGraphIsCurrent -update` and read the diff.

## 5. The facts and the gates (MRG-005 to MRG-010)

- [ ] 5.1 In `internal/controlplane/projections/checks.go`, add the projection of `dco.signed`, and in a new `outside.go` the projection of `outside.checks`; register both in `All()`.
- [ ] 5.2 In `api/events/append.go`, let a person append check.ingested until the forge adapter does (decision 0156 as changed by this change's answer).
- [ ] 5.3 In `api/policy/public/gates.cedar`, add the permits `gate.dco`, `gate.outsideChecks`, `gate.outsideChecks.warned` (with `@response("warn")`) and `gate.mergeApproval`, each with a comment that names its requirement. Run `make cedar`.
- [ ] 5.4 In `internal/cli`, add `pumi ingest <commit> <check> <passed|failed|pending>`, which appends the check.ingested as the person, and add it to the usage text.
- [ ] 5.5 In `api/policy/public/set.txtpb`, raise the set's version to `0.7.0`, and update the tests that name `0.6.0` in `api/policy/policy_test.go`, `internal/controlplane/policysets/policysets_test.go` and `internal/controlplane/policysets/responses_test.go`.

## 6. Golden cases (MRG-005, MRG-008, MRG-009)

- [ ] 6.1 In `cmd/pumi/golden_test.go` and `golden_play_test.go`, take out the `gateFacts` setting and its fixed facts; give the cases' kernel a fake wiring of the plan's head commit, and the cases that pass the dco state a DCO check output with `dco_signed` true. Update `sources.md` and `settings.json` of each case that set `gateFacts`.
- [ ] 6.2 Add the golden cases `first/dco-not-signed`, where the DCO check reports false and the plan escalates; `first/outside-check-failed`, where the level requires `ci` enforced, a check.ingested of `ci` failed keeps the plan escalated and a later one passed moves it on; and `first/approval-rejected`, where a rejection sends the plan back to implementing; each with `settings.json`, `sources.md` and the seed.
- [ ] 6.3 Run `go test ./cmd/pumi -run TestGoldenCases -update` to write every case again, since the policy set digest changes, and read the new cases' logs.

## 7. Checks

- [ ] 7.1 Run `make build`, `make test`, `make lint`, `make imports`, `make spdx`, `make cedar` and `make buf`.

## 8. For a person

- [ ] 8.1 In `AGENTS.md`, under "Layout", say that `cmd/pumi-checks` also has the task `check-dco`, which reports whether the plan's head commit is signed off; under "Commands", say that `pumi branch` writes the plan's head commit, by `Pumi <pumi@pumi.invalid>` with the plan's sign-off, and add `pumi add --signoff` and `pumi ingest`.
- [ ] 8.2 In `.pumi/agent-identities.json`, list `pumi@pumi.invalid` with its reason, so that CI's `dco` job asks a commit that `pumi branch` wrote for a person's sign-off.
