<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# door-valid

The first workflow's first state is the door (decisions 0318 and 0327). It runs the spec check program with the task `check-narratives`, and the OpenSpec adapter reports `narratives.valid` true for the plan's tree: the change exists and its narratives are there and well formed, with no requirements needed. The control plane projects the fact for the tree that the kernel names (decision 0300), the gate policy `gate.door` permits the door gate, and the plan goes on to planning.

Requirement PRQ-001, scenario "A change with only narratives passes the door check", of the change plans-write-their-requirements.
