<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# outside-check-failed

The DCO check reports the head commit `commit-1` signed off, and the dco gate passes by `gate.dco`. The forge adapter pushes the head commit to `form31/plan-a` (pull-request PUL-001 and PUL-002), and the plan advances to the outside checks. The level requires the outside check `ci`, enforced, and no result of it is in the log, so the outsideChecks gate is denied and the plan escalates in outside-checks-escalated (requirement MRG-008 of the change signoffs-outside-checks-approval). A person brings in `ci` failed for `commit-1` (MRG-006), which the kernel takes as a trigger of the state: the gate is decided again, `outside.checks` leaves `ci` out (MRG-007), the gate is denied, and the plan stays escalated. Then a person brings in `ci` passed: the gate passes by `gate.outsideChecks`, and the plan goes on to the coverage report.
