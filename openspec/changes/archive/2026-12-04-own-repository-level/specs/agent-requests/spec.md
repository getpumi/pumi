<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## REMOVED Requirements

### Requirement: [ASK-012] Pumi's own build workflow lets its agents ask
**Reason**: Pumi's own runs move from the build workflow, which this change removes, onto Pumi's own full workflow, which is the first workflow up to merge approval (own-level OWN-003), so its agent states have the transitions of ASK-005 that the first workflow has.
**Migration**: None. OWN-003's test checks Pumi's own full workflow against the first workflow.
