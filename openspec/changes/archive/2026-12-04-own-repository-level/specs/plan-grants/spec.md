<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## REMOVED Requirements

### Requirement: [PGR-011] Pumi's own build workflow uses plan grants
**Reason**: Pumi's own runs move from the build workflow, which this change removes, onto Pumi's own full workflow, which is the first workflow up to merge approval and whose plan and review tasks treat commands as PGR-001 and PGR-010 say (own-level OWN-003).
**Migration**: None. OWN-003's test checks the states of Pumi's own full workflow against the first workflow, and its plan and review tasks.
