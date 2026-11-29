<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Pumi Authors
-->
## Purpose

People groom an epic outside Pumi and hand it over as one document. Pumi accepts only a complete document, keeps it, and starts the epic's track with its refinement, so the story the people agreed on is what Pumi works from.

Agreed by Michael on 2026-11-28.

## ADDED Requirements

### Requirement: [HND-001] The handoff document
The handoff document SHALL be a Markdown file with a `## Epic narrative` section, a `## Background` section and a `## Sub-narratives` section, which holds one `### <title>` heading for each sub-narrative with its narrative, a `Done when:` paragraph and, where a person marks a difference from the epic narrative as intended, an `Intended difference:` paragraph. Other sections SHALL be kept and ignored.

#### Scenario: A complete document
- **WHEN** a Markdown file holds the three sections, with two sub-narratives that each have a `Done when:` paragraph, and one more section of its own
- **THEN** Pumi reads it as complete and keeps the extra section

### Requirement: [HND-002] Refusing a document that is missing a part
`pumi refine <file>` SHALL refuse a document that is missing a part, name the part in its reason, and SHALL then append nothing to the log.

#### Scenario: A sub-narrative with no rough definition of done
- **WHEN** a person runs `pumi refine` on a document in which one sub-narrative has no rough definition of done
- **THEN** the command refuses it, names that sub-narrative in the reason, and the log is unchanged

### Requirement: [HND-003] A complete document starts a track
For a complete document, `pumi refine` SHALL keep the document in the log, as a person, and add a new track whose first plan is the refinement plan, which runs the refinement workflow. It SHALL commit nothing to the repository.

#### Scenario: Handing over a complete document
- **WHEN** a person hands over a complete document
- **THEN** the log holds the document and a new track with one refinement plan, and the repository has no new commit

### Requirement: [HND-004] The refinement workflow
Until the later plans of the epic add its other states, the refinement workflow SHALL hold a waiting initial state `refining` and the final states `refined` and `sent-back`, neither of which merges, and no door state: `pumi refine`'s refusal of an incomplete document is the refinement plan's door check.

#### Scenario: A refinement plan waits
- **WHEN** a person hands over a complete document and the refinement plan starts
- **THEN** the plan is in `refining`, and a person's cancel moves it to `sent-back` without a merge
