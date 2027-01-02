<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# dco-not-signed

The plan goes through implementing and the checks, and the scope and budgets gates pass. The kernel writes the plan's head commit of the tree through the case's wiring, `commit-1`, and requests the DCO check `check-dco` of the component `checks` with it in the input (requirement MRG-004 of the change signoffs-outside-checks-approval). The check reports `dco.signed` false for `commit-1`, with a finding that no Signed-off-by line is from a person (MRG-003). The profile's response for the dco gate is enforce, so the gate is denied (MRG-005, MRG-010), and the dco state escalates for a person instead of running implementing again, since a sign-off is not something that an implementing run can add.
