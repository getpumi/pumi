<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# door-not-valid

The OpenSpec adapter reports `narratives.valid` false for the plan's tree, as for a change whose proposal has no narrative: the door gate denies, and the plan escalates to door-escalated, for a person to fix the change or override the gate (decisions 0318 and 0327).

Requirement PRQ-001, scenario "A change without a narrative fails the door check", of the change plans-write-their-requirements.
