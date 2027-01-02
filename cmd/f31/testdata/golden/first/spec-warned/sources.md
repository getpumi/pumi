<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# spec-warned

The profile sets the spec gate's response to warn. The spec adapter reports the change not valid, so `gate.spec` does not permit the gate, but `gate.warn` does, because the open warnings are under the cap. The control plane appends the decision and, after it, the `warning.raised` of the spec gate for the plan's tree, and the plan goes on to plan review (decision 0352).

Requirements WRN-001 and WRN-002, scenario "A warned gate whose check fails", of the change warn-instead-of-stop.
