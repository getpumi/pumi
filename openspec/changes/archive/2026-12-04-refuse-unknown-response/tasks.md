<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## 1. Tests of the definition of done (WRN-014)

Write these first and run each to see it fail. Record each failing run in a `Seen failing:` line under its task, as the earlier changes do.

- [x] 1.1 In `internal/controlplane/policysets/responses_test.go`, add `TestAResponseValueThisReleaseDoesNotKnowIsRefused` with a `Verifies: WRN-014` line, using `withOwnGates` and `load` as `TestAnOtherMakerValueThisReleaseDoesNotKnowIsRefused` in `makers_test.go` does. One subtest per scenario of WRN-014: `gates { key: "scope" value { max_attempts: 2 response: 3 } }` is refused with an error that contains `scope`, `response value 3`, `RESPONSE_ENFORCE`, `RESPONSE_UNSPECIFIED` and `RESPONSE_WARN`; `gates { key: "confirmation" value { max_attempts: 2 response: 3 } }` is refused with an error that contains `confirmation` and `response value 3`; a profile with scope `RESPONSE_WARN`, spec `RESPONSE_ENFORCE` and budgets `RESPONSE_UNSPECIFIED` loads, with `Responses` scope `warn`, spec `enforce` and no entry for budgets; and `lockOfDefault` loads with no error.
  Seen failing: go test getpumi.dev/pumi/internal/controlplane/policysets -run TestAResponseValueThisReleaseDoesNotKnowIsRefused: TestAResponseValueThisReleaseDoesNotKnowIsRefused/a_settable_gate (load = nil, want a refusal), TestAResponseValueThisReleaseDoesNotKnowIsRefused/the_confirmation_gate (error lacks "response value 3")

## 2. The code (WRN-014)

- [x] 2.1 In `internal/controlplane/policysets/policysets.go`, in `refusedSetting`, refuse a `response` value that is not a key of `policyv1alpha1.Response_name`, before the other checks of the gate so that the error names the value also for a gate that takes no response, with the error `the gate %q has the response value %d, which is none of <the sorted names of Response_name joined by ", ">`, as the `other_maker` check beside it does. Update the comments of `refusedSetting` and `responseOf` to name WRN-014, and remove nothing else from `responseOf`: its switch then sees only known values.
- [x] 2.2 Run the test of task 1.1 and the other tests of `internal/controlplane/policysets`; all pass.

## 3. Checks

- [x] 3.1 Run `make build`, `make test`, `make lint`, `make imports` and `make spdx`. No policy file changes, so the golden cases of `cmd/pumi` need no `-update`.
