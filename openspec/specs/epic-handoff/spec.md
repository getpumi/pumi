# epic-handoff Specification

## Purpose

People groom an epic outside Form 31 and hand it over as one document. Form 31 accepts only a complete document, keeps it, and starts the epic's track with its refinement, so the story the people agreed on is what Form 31 works from.

Agreed by Michael on 2026-11-28.

## Requirements

### Requirement: [HND-001] The handoff document
The handoff document SHALL be a Markdown file with a `## Epic narrative` section, a `## Background` section and a `## Sub-narratives` section, which holds one `### <title>` heading for each sub-narrative with its narrative, a `Done when:` paragraph and, where a person marks a difference from the epic narrative as intended, an `Intended difference:` paragraph. Other sections SHALL be kept and ignored.

#### Scenario: A complete document
- **WHEN** a Markdown file holds the three sections, with two sub-narratives that each have a `Done when:` paragraph, and one more section of its own
- **THEN** Form 31 reads it as complete and keeps the extra section

### Requirement: [HND-002] Refusing a document that is missing a part
`f31 refine <file>` SHALL refuse a document that is missing a part, name the part in its reason, and SHALL then append nothing to the log.

#### Scenario: A sub-narrative with no rough definition of done
- **WHEN** a person runs `f31 refine` on a document in which one sub-narrative has no rough definition of done
- **THEN** the command refuses it, names that sub-narrative in the reason, and the log is unchanged

#### Scenario: A document with no background
- **WHEN** a person runs `f31 refine` on a document that has no `## Background` section
- **THEN** the command refuses it, names the background in the reason, and the log is unchanged

#### Scenario: A document with no sub-narratives
- **WHEN** a person runs `f31 refine` on a document whose `## Sub-narratives` section holds no `### <title>` heading
- **THEN** the command refuses it, names the sub-narratives in the reason, and the log is unchanged

### Requirement: [HND-003] A complete document starts a track
For a complete document, `f31 refine` SHALL keep the document in the log, as a person, and add a new track whose first plan is the refinement plan, which runs the refinement workflow. The track SHALL be the one that `--track` names, or else the file's base name without `.md`, and the plan SHALL be `refine-<track>`. A track that already has a plan SHALL be refused, with nothing appended. It SHALL commit nothing to the repository.

#### Scenario: Handing over a complete document
- **WHEN** a person hands over a complete document
- **THEN** the log holds the document and a new track with one refinement plan, and the repository has no new commit

#### Scenario: Naming the track
- **WHEN** a person runs `f31 refine` on the complete document `epic-15.md` with no `--track`
- **THEN** the new track is `epic-15` and its plan is `refine-epic-15`

#### Scenario: A track that already has a plan
- **WHEN** a person hands over a complete document for a track that already has a plan
- **THEN** the command refuses it, names the track in the reason, and the log is unchanged

### Requirement: [HND-004] The refinement workflow
The refinement workflow SHALL start in the check of the narratives, go on to `refining` when the check passes, in which an agent writes the plans' changes and proposes their order, then wait in `confirming` until a person's confirmation moves the plan to `refined`, and end in `refined` or `sent-back`, neither of which merges. A refinement plan SHALL hold no slot of the parallelism setting, also while its check or its writing runs.

#### Scenario: A refinement plan waits
- **WHEN** a person hands over a complete document, the check passes the epic and the writing reports its plans
- **THEN** the plan is in `confirming`, and a person's cancel moves it to `sent-back` without a merge, with no other plan added

#### Scenario: A refinement plan takes no slot
- **WHEN** the parallelism setting is 1, a plan of another track is running, and a person hands over a complete document
- **THEN** the refinement plan starts its check at once, and the running plan goes on

#### Scenario: The writing takes no slot
- **WHEN** the parallelism setting is 1, a plan of another track is running, and a refinement plan's check passes
- **THEN** the refinement plan's writing starts at once, and the running plan goes on

#### Scenario: A confirmed refinement plan
- **WHEN** a refinement plan waits in `confirming` and a person confirms its plans
- **THEN** the plan is in `refined`, and it has not merged

### Requirement: [HND-005] A refinement plan starts at once
The refinement workflow SHALL have no door state, since `f31 refine` is its door, and a refinement plan SHALL start as soon as it is added.

#### Scenario: No door check before the check
- **WHEN** a person hands over a complete document
- **THEN** the refinement plan's first invocation is its check of the narratives, with no door check before it

### Requirement: [HND-006] The writing escalates
When the writing of the changes is in doubt, fails with no attempts left or reaches a cap, the refinement plan SHALL wait for a person in `confirming-escalated`, and a person's answer there SHALL run the writing again in `refining`.

#### Scenario: The writing escalates
- **WHEN** the writing of a refinement plan fails and has no attempts left
- **THEN** the plan waits for a person in `confirming-escalated`, and a person's answer runs the writing again
