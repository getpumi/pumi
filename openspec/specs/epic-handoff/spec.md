# epic-handoff Specification

## Purpose

People groom an epic outside Pumi and hand it over as one document. Pumi accepts only a complete document, keeps it, and starts the epic's track with its refinement, so the story the people agreed on is what Pumi works from.

Agreed by Michael on 2026-11-28.

## Requirements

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

#### Scenario: A document with no background
- **WHEN** a person runs `pumi refine` on a document that has no `## Background` section
- **THEN** the command refuses it, names the background in the reason, and the log is unchanged

#### Scenario: A document with no sub-narratives
- **WHEN** a person runs `pumi refine` on a document whose `## Sub-narratives` section holds no `### <title>` heading
- **THEN** the command refuses it, names the sub-narratives in the reason, and the log is unchanged

### Requirement: [HND-003] A complete document starts a track
For a complete document, `pumi refine` SHALL keep the document in the log, as a person, and add a new track whose first plan is the refinement plan, which runs the refinement workflow. The track SHALL be the one that `--track` names, or else the file's base name without `.md`, and the plan SHALL be `refine-<track>`. A track that already has a plan SHALL be refused, with nothing appended. It SHALL commit nothing to the repository.

#### Scenario: Handing over a complete document
- **WHEN** a person hands over a complete document
- **THEN** the log holds the document and a new track with one refinement plan, and the repository has no new commit

#### Scenario: Naming the track
- **WHEN** a person runs `pumi refine` on the complete document `epic-15.md` with no `--track`
- **THEN** the new track is `epic-15` and its plan is `refine-epic-15`

#### Scenario: A track that already has a plan
- **WHEN** a person hands over a complete document for a track that already has a plan
- **THEN** the command refuses it, names the track in the reason, and the log is unchanged

### Requirement: [HND-004] The refinement workflow
Until the later plans of the epic add its other states, the refinement workflow SHALL start in the check of the narratives, go on to a waiting state `refining` when the check passes, from which a person's approval moves the plan to `refined`, and end in `refined` or `sent-back`, neither of which merges. It SHALL have no door state, since `pumi refine` is its door. A refinement plan SHALL start as soon as it is added and hold no slot of the parallelism setting, also while its check runs.

#### Scenario: A refinement plan waits
- **WHEN** a person hands over a complete document and the check passes the epic
- **THEN** the plan is in `refining`, and a person's cancel moves it to `sent-back` without a merge

#### Scenario: A refinement plan takes no slot
- **WHEN** the parallelism setting is 1, a plan of another track is running, and a person hands over a complete document
- **THEN** the refinement plan starts its check at once, and the running plan goes on
