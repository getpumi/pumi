<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [OWN-004] The door, spec, plan review and refinement check at both levels
For a run whose lock chooses the public set's profile `default` and for Pumi's own level, the door, spec and refinementCheck gates SHALL pass a tree that their check passes and deny one it fails, and a plan review that fails the plan SHALL deny planReview with no warning. Pumi's own level SHALL set the response of planReview and conformance to enforce, so that a failure after their attempts goes to arbitration, and SHALL warn the scope gate (decision 0493).

#### Scenario: The default level
- **WHEN** the lock chooses the public set's profile `default`, and in turn the narratives, the spec and the refinement check pass and fail, and a plan review passes and fails the plan
- **THEN** the door, spec, refinementCheck and planReview gates each pass the first and deny the second, with no warning

#### Scenario: Pumi's own level
- **WHEN** pumi reads `.pumi/pumi.txtpb`, and in turn the same facts are given
- **THEN** the door, spec, refinementCheck and planReview gates each pass the first and deny the second, with no warning

#### Scenario: Pumi's own responses
- **WHEN** pumi reads the level of `.pumi/pumi.txtpb`
- **THEN** the responses of planReview and conformance enforce, and the response of scope warns
