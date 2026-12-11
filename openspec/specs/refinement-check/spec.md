# refinement-check Specification

## Purpose

Before any plan exists, a model that was not in the grooming conversation reads the epic's narratives for their spirit and confirms that they can be used. It sends the epic back only when they cannot, with findings that show why.

Agreed by Michael on 2026-11-28.

## Requirements

### Requirement: [NCK-001] The check reads the narratives for their spirit
The refinement plan SHALL run an agent task that reads the handoff document and judges whether each sub-narrative is consistent with the epic narrative and whether together they serve all of its purpose, reading for the spirit of the epic and not as instructions.

#### Scenario: Added detail in the spirit of the epic
- **WHEN** a sub-narrative adds a detail that the epic narrative does not mention and that does not contradict it
- **THEN** the check does not send the epic back for it

### Requirement: [NCK-002] Reasons to send an epic back
The check SHALL send an epic back only for a contradiction, a gap in the epic narrative's purpose, or a sub-narrative that serves a goal outside the epic, and each such finding SHALL quote the parts involved and say what a plan could not do because of them.

#### Scenario: A contradiction
- **WHEN** a sub-narrative says plans start without waiting for a person and the epic narrative says a person confirms the order before any plan starts
- **THEN** the check sends the epic back with a finding that quotes both parts

#### Scenario: A gap
- **WHEN** no sub-narrative serves a part of the epic narrative's purpose
- **THEN** the check sends the epic back with a finding that quotes that part

#### Scenario: A goal outside the epic
- **WHEN** a sub-narrative serves a goal that the epic narrative does not have
- **THEN** the check sends the epic back with a finding that quotes that sub-narrative

### Requirement: [NCK-003] Notes for planning
The check SHALL report everything else it notices as notes for planning, and the notes SHALL NOT change its verdict.

#### Scenario: A consistent epic with notes
- **WHEN** the check finds no reason to send back but notices an undefined term
- **THEN** the epic passes and the term is reported as a note

### Requirement: [NCK-004] A difference marked as intended
A difference between a sub-narrative and the epic narrative that the sub-narrative's `Intended difference:` paragraph names SHALL NOT be a reason to send the epic back.

#### Scenario: A marked difference
- **WHEN** a sub-narrative contradicts the epic narrative and its `Intended difference:` paragraph names that difference
- **THEN** the check does not send the epic back for it

### Requirement: [NCK-005] Sent back
When the check sends an epic back, the refinement plan SHALL end in the final state sent back, and a person SHALL be able to read the findings.

#### Scenario: An epic is sent back
- **WHEN** the check sends an epic back
- **THEN** the refinement plan ends as sent back, no other plan is added, and a person can read the findings

#### Scenario: A person reads the findings
- **WHEN** the check of a refinement plan has reported its verdict and a person runs `pumi status`
- **THEN** the output shows the verdict and, for each finding, its kind, each part it quotes with where the part is from, and what a plan could not do, followed by the notes for planning

### Requirement: [NCK-006] What the check reads
The check SHALL run as an agent invocation in the gate role under the model role `refinement-checker`, which the configuration maps to a model like any other model role. Its task SHALL hold, from the handoff document that the log keeps, the epic narrative, the background and each sub-narrative with its title, its narrative, its rough definition of done and its `Intended difference:` paragraph or none, and SHALL NOT hold the document's other sections.

#### Scenario: The check's invocation
- **WHEN** a person hands over a complete document that has a section of its own, and the refinement plan starts
- **THEN** the plan's first invocation asks for the model role `refinement-checker` in the gate role, and its task holds the epic narrative, the background and each sub-narrative with its parts, and not the text of the extra section

#### Scenario: A configuration with no model for the check
- **WHEN** a person runs `pumi run` with a configuration that neither lists the model role `refinement-checker` nor sets a default role
- **THEN** the command refuses the configuration and names the model role `refinement-checker` in its reason

### Requirement: [NCK-007] A send-back that holds
The refinement plan SHALL end as sent back only for a send-back verdict that has at least one finding, in which every finding names its kind, quotes at least one unit of the handoff document that the runner resolved and wrote with the part it is in (judging-evidence EVD-002), the part's text holding the quote's text word for word apart from white space, and says what a plan could not do.

#### Scenario: A finding that quotes what the document does not hold
- **WHEN** the check sends an epic back with a finding whose quote's text is not in the handoff document
- **THEN** the refinement plan does not end, and it waits for a person with an open escalation

#### Scenario: A quote that names the wrong part
- **WHEN** the output of a send-back that the projections read has a quote of the background with the part epic narrative
- **THEN** the refinement plan does not end, and it waits for a person with an open escalation

#### Scenario: A resolved quote
- **WHEN** the check sends an epic back with a contradiction that quotes a unit of the epic narrative, which the runner resolved, and says what a plan could not do
- **THEN** the refinement plan ends as sent back

#### Scenario: A quote with other white space
- **WHEN** the output of a send-back that the projections read has a contradiction whose quote is a sentence of the epic narrative with its line breaks replaced by spaces, and says what a plan could not do
- **THEN** the refinement plan ends as sent back

### Requirement: [NCK-008] A verdict that does not hold
The refinement plan SHALL pass the check only for a pass verdict with no findings, or when a person overrides the check. Any other verdict that NCK-007 does not take as a send-back SHALL escalate the refinement plan to a person, who can answer, which runs the check again, or cancel the plan.

#### Scenario: No verdict
- **WHEN** the check reports neither a pass nor a send-back
- **THEN** the refinement plan does not end, and it waits for a person with an open escalation

#### Scenario: A pass with a finding
- **WHEN** the check reports a pass verdict that holds a finding
- **THEN** the refinement plan does not go to `refining`, and it waits for a person with an open escalation

#### Scenario: A person answers
- **WHEN** the refinement plan waits for a person with an open escalation from its check, and the person answers it
- **THEN** the check runs again as a new invocation of the plan

#### Scenario: A person overrides the check
- **WHEN** the refinement plan waits for a person with an open escalation from its check, and the person overrides the check
- **THEN** the refinement plan goes to `refining`
