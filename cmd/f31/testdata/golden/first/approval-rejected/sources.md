<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
# approval-rejected

The plan goes through the checks, the DCO check, the coverage report and the conformance audit, which passes the tree, as in audit-passes, and waits in awaiting-approval. A person records a rejection of the tree. The mergeApproval gate is denied, since the person's last answer for the tree is a rejection, and the plan goes back to implementing, whose run is requested again (requirement MRG-009 of the change signoffs-outside-checks-approval).
