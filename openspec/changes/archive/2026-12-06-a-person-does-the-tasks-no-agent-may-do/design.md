<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## Background

- Decision 0470 (getpumi/design) records this change. Tasks for a person on protected paths are decision 0371; Pumi's own full workflow matches the first workflow up to merge approval (decisions 0347 and 0412).
- The kernel decides from the log alone whether the plan waits: the last planning output's tasks for a person and whether the plan has waited before. A replay therefore takes the same transitions.
- The protected-path check is an invariant (decision 0142). It still runs on every path; it trusts only a path whose object is the one a person's answer brought, and a later change by an agent to the same path is checked as before.
- The check program that Pumi's own runs use is pinned in `.pumi/pumi.txtpb`. A check program built before this change fails on the unknown field `personChanges`, so Pumi's own runs pin one built from a commit that has this change before a person answers the wait with a tree.

## Rough definition of done

A plan whose planning output lists tasks for a person waits for them once after implementing, a person answers with a commit that holds them, and the checks run on that tree without counting the person's paths as protected or outside the declared paths; a plan with no such tasks goes from implementing to the checks as before.
