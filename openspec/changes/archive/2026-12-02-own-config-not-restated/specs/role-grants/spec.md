<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## REMOVED Requirements

### Requirement: [GRT-006] Pumi's own configuration holds its decided ceiling
**Reason**: It restates the values of `.pumi/pumi.txtpb`, which decisions 0310 and 0358 record (decision 0373).
**Migration**: None. The decision records hold the ceiling, and the tests that every role has a grant within the ceiling stay.

### Requirement: [GRT-010] Pumi's own planner grant
**Reason**: It restates the values of `.pumi/pumi.txtpb`, which decisions 0358 and 0360 record (decision 0373).
**Migration**: None. The decision records hold the grant.

### Requirement: [GRT-011] Pumi's own reviewer grants
**Reason**: It restates the values of `.pumi/pumi.txtpb`, which decisions 0358 and 0360 record (decision 0373).
**Migration**: None. The decision records hold the grants.

### Requirement: [GRT-012] Pumi's own implementer grant
**Reason**: It restates the values of `.pumi/pumi.txtpb`, and the implementer's command list it required was never read, because the implementing run gets the check commands and the plan's commands in place of it (decisions 0372 and 0373).
**Migration**: None. The decision records hold the grant.
