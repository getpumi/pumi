<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [JRL-006] Pumi's own judges follow the rules
With Pumi's own full workflow, the one that `.pumi/pumi.txtpb` names with Pumi's own task texts in `.pumi/workflows/full` (OWF-004), and the refinement workflow, the task of every state whose run is a judge by JRL-001 SHALL hold the core section, and the task of every other agent run SHALL NOT, so that Pumi's own changes are judged this way (decision 0433).

#### Scenario: Pumi's own full workflow
- **WHEN** the kernel runs Pumi's own full workflow and asks for each state's agent run
- **THEN** plan review, the second opinion and the conformance audit have the core section, and planning and implementing do not
