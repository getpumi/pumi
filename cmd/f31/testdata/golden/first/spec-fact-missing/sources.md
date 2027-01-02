<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# spec-fact-missing

The spec check after planning gives no `spec.valid`: the fact cannot be read, so the spec gate denies (decision 0143, openspec PEX-059), and the plan goes back to planning, whose task says that the gate gave no findings (decisions 0318 and 0331).

Requirement PRQ-002 of the change plans-write-their-requirements.
