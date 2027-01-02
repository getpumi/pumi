<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Background

- No new decision: BSO-005 (decision 0473) gave `AnswerComparison` the field `command_requests`, and `askingOutputs` in `api/requests_test.go` already lists all eight messages. Only the wording of ASK-001 changes.

## Rough definition of done

ASK-001 names the eight messages, as EXC-001 does, and `openspec validate --specs --strict` passes.
