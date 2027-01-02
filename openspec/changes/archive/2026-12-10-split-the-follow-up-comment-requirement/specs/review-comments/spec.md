<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [RVW-009] After the merge the comments are read
After `merging`, the first workflow SHALL advance to `reading-comments`, which reads the reviews of the merged pull request. A comment to triage is the body, when not empty, and each line comment of a review that is not dismissed and whose id no `approval.recorded` of the plan names. With one, the plan SHALL advance to `proposing-follow-ups` on a transition marked `triage`; with none, to `merged`.

#### Scenario: Comments to triage
- **WHEN** the plan `a1` merged, and the read of `reading-comments` reports a review that only comments, with a body and a line comment, and the review `r1` that an `approval.recorded` of `a1` names
- **THEN** the plan enters `proposing-follow-ups`, and the comments to triage are the body and the line comment of the first review, not those of `r1`

#### Scenario: Nothing to triage
- **WHEN** the read reports no review, or only reviews that are dismissed, named by an `approval.recorded` of the plan, or with an empty body and no line comment
- **THEN** the kernel skips the transition marked `triage`, and the plan enters `merged`

#### Scenario: A read that fails
- **WHEN** the read of `reading-comments` fails, is in doubt, or reaches its cap
- **THEN** it runs again on retry, without asking the forge, and escalates to `reading-comments-escalated` when the retry is denied

## REMOVED Requirements

### Requirement: [RVW-011] Pumi posts the proposals on the merged pull request
**Reason**: Its text stated four behaviors in 687 characters, over OpenSpec's strict limit of 500. It is split into RVW-014 (posting the proposals, going on to `merged`, filing nothing, running again then escalating), RVW-015 (the body mentions nobody) and RVW-016 (the body is posted once), and each of its six scenarios moves unchanged to the one whose behavior it shows. A modified requirement keeps all its scenarios, so the split removes it and adds the three.
**Migration**: None. Pumi's behavior does not change; the tests and code comments that named RVW-011 name RVW-014, RVW-015 or RVW-016.

## ADDED Requirements

### Requirement: [RVW-014] Pumi posts the proposals on the merged pull request
`posting-follow-ups` SHALL start the forge action comment, whose body the kernel writes from each comment and its proposal, and advance to `merged`. Pumi SHALL file nothing in a project management tool. `proposing-follow-ups` and `posting-follow-ups` SHALL run again on failure or doubt, then escalate.

#### Scenario: The comment's body
- **WHEN** the proposals are nothing for `c1`, with a reason, and an issue for `c2`, with a title, a text and a reason
- **THEN** the forge action's body names `c1` with its author and a quote of its text, says that nothing is proposed and why, and names `c2` with the issue's title, text and reason for a person to file

#### Scenario: Merged
- **WHEN** the comment action succeeds
- **THEN** the plan enters `merged`, and the log has no event that files an issue or changes a document

### Requirement: [RVW-015] The follow-up comment mentions nobody
The body that the kernel writes for the comment action of `posting-follow-ups` SHALL put each @mention of a login or a team outside a code span in a code span, so that posting it notifies nobody, and SHALL leave text inside code spans as it is.

#### Scenario: Nobody is mentioned
- **WHEN** a comment's text or a proposal holds `@ana`, `@getpumi/core` and the email `x@y.dev`
- **THEN** the body holds `` `@ana` `` and `` `@getpumi/core` `` in code spans and the email as it is

#### Scenario: A mention already in a code span
- **WHEN** a comment's text holds `` `see @ana` ``
- **THEN** the body holds `` `see @ana` `` as it is

### Requirement: [RVW-016] The follow-up comment is posted once
The forge adapter SHALL post the body of the comment action of `posting-follow-ups` on the pull request of the head commit once, also when the action runs again. Only a comment by the user whose token the adapter holds SHALL count as one it posted before.

#### Scenario: Posted once
- **WHEN** the comment action is in doubt and runs again
- **THEN** the kernel does not ask the forge, the action runs again, and the pull request has one comment with the body

#### Scenario: Another user's comment
- **WHEN** another user has posted a comment with the body on the pull request
- **THEN** the forge adapter posts the body as its own comment
