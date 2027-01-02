<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## ADDED Requirements

### Requirement: [WRN-014] A response this release does not know is refused
pumi SHALL refuse to load a level whose chosen profile gives any gate a `response` value that is none of the values this release knows, such as a value that a later release adds. The error SHALL name the gate, the value and the values this release knows. A profile whose gates have only known `response` values SHALL load as before, and no unknown value SHALL ever be read as enforce.

#### Scenario: An unknown response for a settable gate
- **WHEN** the lock chooses a profile that gives the scope gate the `response` value 3
- **THEN** pumi refuses to load the level, and the error names the gate scope, the value 3 and the values `RESPONSE_ENFORCE`, `RESPONSE_UNSPECIFIED` and `RESPONSE_WARN`

#### Scenario: An unknown response for the confirmation gate
- **WHEN** the lock chooses a profile that gives the confirmation gate the `response` value 3
- **THEN** pumi refuses to load the level, and the error names the gate confirmation and the value 3

#### Scenario: Known responses load as before
- **WHEN** the lock chooses a profile that gives the scope gate `RESPONSE_WARN`, the spec gate `RESPONSE_ENFORCE` and the budgets gate `RESPONSE_UNSPECIFIED`
- **THEN** the level loads, the scope gate's response is warn, the spec gate's is enforce, and the budgets gate has no response, so it enforces

#### Scenario: The public set's default profile
- **WHEN** the lock chooses the public set's profile `default`
- **THEN** the level loads with the responses that WRN-008 gives
