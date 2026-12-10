# review-comments Specification

## Purpose

A reviewer can send a change back with comments, either by requesting changes on the pull request or with a Pumi command, and the agent gets those comments, with the lines they name, when it works on the change again. Comments that do not ask for changes do not hold the work up; after the merge an agent goes through each one and proposes whether it needs an issue or a documentation change, and a person decides what to file.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Requirements

### Requirement: [RVW-001] Reviews are read while the plan awaits approval
While a plan waits in a state whose wait sets `read_reviews`, the kernel SHALL request the forge action reviews with the task `read-reviews`, and again after each read ends, whatever its outcome, until the plan leaves the state or a person's approval of its tree is recorded; it SHALL then cancel a read still running. A read SHALL fire no transition and count no attempt of the state's gate. The first workflow's `awaiting-approval` SHALL set `read_reviews`.

#### Scenario: The document of a read
- **WHEN** the plan `a1`, whose trunk is `main`, enters `awaiting-approval` with the tree `t1`
- **THEN** the kernel requests an external action with the task `read-reviews`, the output `pumi.forge.v1alpha1.Reviews` and a document whose forge action is the reviews, with the plan's head commit of `t1` and the trunk `main`, and whose rejections name the plan `a1`

#### Scenario: The next read
- **WHEN** that read succeeds with no review, or fails
- **THEN** the kernel requests another read, fires no transition of `awaiting-approval`, and the attempts of the gate `mergeApproval` for the plan stay where they were

#### Scenario: An approval stops the reads
- **WHEN** a person runs `pumi approve` for `a1` while a read runs
- **THEN** the kernel appends the cancel of that read and requests no other read of the plan

#### Scenario: A read in doubt
- **WHEN** pumi run starts again while a read of a plan that still waits in `awaiting-approval` was requested and never finished
- **THEN** the kernel does not ask whether it happened, and requests the read again

### Requirement: [RVW-002] Reads are spaced, and a person can ask for one now
The runner SHALL wait the forge section's check interval before each read of the reviews whose document has rejections, as before a read of the check results, and SHALL end the wait when a heartbeat's response says that reviews are available. `pumi read-reviews <plan>` SHALL tell the control plane so, through a call that appends no event; the control plane SHALL say it in a heartbeat of the plan's waiting read.

#### Scenario: The wait
- **WHEN** the check interval is one hour and the runner claims a read of the reviews whose document has rejections
- **THEN** the forge adapter does not start until the hour has passed or a heartbeat's response says that reviews are available

#### Scenario: A person asks for a read now
- **WHEN** a person runs `pumi read-reviews a1` while the read of `a1` waits
- **THEN** the forge adapter starts before the check interval ends, and the log has no event that the command appended

#### Scenario: A read after the merge does not wait
- **WHEN** the runner claims a read of the reviews whose document has no rejections
- **THEN** it starts the forge adapter without waiting the check interval

### Requirement: [RVW-003] A review that requests changes is a rejection
For a read whose document has rejections, the runner SHALL report an `approval.recorded` with the answer rejected for each review that requests changes, whose login `forge.reviewers` maps to a person and whose id the document does not list as recorded: by that person, of the document's input tree, with the review's id, body and line comments and the read's invocation, whose subject is the plan. Any other review SHALL record nothing.

#### Scenario: A mapped review that requests changes
- **WHEN** `forge.reviewers` maps the login `octo` to `octo@example.com`, and the read of the plan `a1` at the tree `t1` reports the review `r1` of `octo` that requests changes, with the body "Split this" and a line comment on line 12 of `a.go`
- **THEN** the report holds an `approval.recorded` of `octo@example.com`, rejected, of `t1`, naming `r1` and the read, with "Split this" and the line comment, whose subject is `a1`

#### Scenario: Reviews that record nothing
- **WHEN** the read reports a review that only comments, one that approves, one that requests changes by a login that `forge.reviewers` does not map, one that is dismissed, and one whose id the document lists as recorded
- **THEN** the report holds no `approval.recorded`

#### Scenario: A read after the merge
- **WHEN** a read whose document has no rejections reports a mapped review that requests changes
- **THEN** the report holds no `approval.recorded`

### Requirement: [RVW-004] The runner checks a read of the reviews
The runner SHALL fail a read of the reviews whose output names another head commit than the document's, or holds a review with no id or no login, a review whose state is not requests changes, commented, approved or dismissed, or a line comment with no path or a line below 1, with no output and no events, and with a log line that says why.

#### Scenario: Another head commit
- **WHEN** the forge adapter reports the reviews of a head commit other than the document's
- **THEN** the read fails, its result has no output, and its report holds no event but its result and its end

#### Scenario: A malformed review
- **WHEN** the forge adapter reports a review with no id, one with no state, or a line comment with no path
- **THEN** the read fails with no output, and the log says which review

### Requirement: [RVW-005] Only a person or a runner rejects
The control plane SHALL decide the Cedar action `reject` before it appends an `approval.recorded` with the answer rejected, and `approve` before any other. A core policy SHALL permit `reject` to a person and a runner, and an invariant SHALL forbid it to the kernel and an agent. In a runner's report it SHALL refuse an `approval.recorded` that is not a rejection, by a read whose document has rejections, of that document's input tree, naming the read, with the document's plan as subject.

#### Scenario: A runner's rejection
- **WHEN** a runner reports a read of the reviews of the plan `a1` with an `approval.recorded` rejected of the read's input tree, naming the read, whose subject is `a1`
- **THEN** the control plane decides `reject` for `a1`, allows it, and appends the rejection

#### Scenario: A runner's approval
- **WHEN** a runner reports an `approval.recorded` with the answer approved, or a rejection of another tree, of another plan, or in the report of a read whose document has no rejections
- **THEN** the control plane refuses the report and appends none of its events

#### Scenario: The kernel rejects
- **WHEN** the control plane decides `reject` for the kernel, or `approve` for a runner
- **THEN** it denies it

### Requirement: [RVW-006] A person rejects with pumi
`pumi reject <plan> <comment>` SHALL append the person's `approval.recorded` with the answer rejected of the plan's current tree, with the comment. It SHALL refuse an empty comment, a plan that the log does not have and a plan that does not wait in a state with the gate `mergeApproval`. Approval SHALL stay with `pumi approve`: no review on the forge approves a plan.

#### Scenario: A rejection with a comment
- **WHEN** the plan `a1` waits in `awaiting-approval` with the tree `t1`, and a person runs `pumi reject a1 "Name the error"`
- **THEN** the log holds the person's `approval.recorded`, rejected, of `t1`, with the comment "Name the error", whose subject is `a1`

#### Scenario: Refused
- **WHEN** a person runs `pumi reject` with an empty comment, for a plan the log does not have, or for a plan that is in `implementing`
- **THEN** pumi refuses it and appends nothing

#### Scenario: A review that approves
- **WHEN** the read of the plan's reviews reports a review that approves its tree
- **THEN** the plan stays in `awaiting-approval` until a person runs `pumi approve`

### Requirement: [RVW-007] The comments reach the agent's next run
A rejection in `awaiting-approval` SHALL send the plan back to `implementing`, or to `archived-implementing` under the archive step after the conformance audit. The task of the plan's next run there SHALL have a section with each rejection of the tree that it was sent back from: the person, the comment, and each line comment with its path, its line or lines and the text of the lines it names.

#### Scenario: A review sends the plan back
- **WHEN** the plan `a1`, whose project archives after implementing, waits in `awaiting-approval` with the tree `t1`, and a read records the rejection of `t1` by `octo@example.com` with "Split this" and a line comment "Too long" on line 12 of `a.go`
- **THEN** the plan enters `implementing`, and the task of its next run has a section that names `octo@example.com`, "Split this", `a.go`, line 12, the text of that line and "Too long"

#### Scenario: Two reviews in one read
- **WHEN** one read records the rejections of `t1` by two people
- **THEN** the plan goes back once, and the section of its next task holds both rejections

#### Scenario: A person's rejection
- **WHEN** a person runs `pumi reject a1 "Name the error"` and the plan's project archives after the conformance audit
- **THEN** the plan enters `archived-implementing`, and the task of its next run has the section with the person and "Name the error"

### Requirement: [RVW-008] The configuration maps forge logins to people
The `forge` section SHALL map forge logins to people in `reviewers`. pumi SHALL refuse an empty login or an empty person, naming the field. The runner SHALL get the map, and a review by a login that it does not map SHALL be no rejection.

#### Scenario: The map
- **WHEN** the `forge` section has `reviewers { key: "octo" value: "octo@example.com" }`
- **THEN** pumi reads the configuration, and the runner it configures maps `octo` to `octo@example.com`

#### Scenario: An empty entry
- **WHEN** the `forge` section maps the login `octo` to an empty person, or an empty login to a person
- **THEN** pumi refuses the configuration, naming `forge.reviewers`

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

### Requirement: [RVW-010] An agent proposes a follow-up for each comment
`proposing-follow-ups` SHALL start an agent run of the model role `planner` with the task `propose-follow-ups`, which lists each comment to triage with its id and text, and whose output, `pumi.workflow.v1alpha1.FollowUpProposals`, proposes for each comment exactly once nothing, an issue or a documentation change, with a reason. The kernel SHALL fire failed for an output that does not, and SHALL never take the run's tree as the plan's.

#### Scenario: The task
- **WHEN** the plan enters `proposing-follow-ups` with the comments `c1` and `c2` to triage
- **THEN** the kernel requests an agent run of the model role `planner` with the output `pumi.workflow.v1alpha1.FollowUpProposals`, whose task has a section that lists `c1` and `c2` with their ids, authors, texts and the lines they name

#### Scenario: A proposal missing
- **WHEN** the run succeeds with a proposal for `c1` only, or with two for `c1`, or with one for a comment that is not to be triaged
- **THEN** the kernel fires failed, and the run runs again on retry, then escalates

#### Scenario: The run's tree
- **WHEN** the run succeeds with a tree other than the plan's
- **THEN** the plan's tree and its head commit stay those that merged

### Requirement: [RVW-012] The loader's rules for reviews
The workflow loader SHALL refuse, naming the state and the field, `read_reviews` on a wait that sets `tasks_for_a_person` or `exception_approval` or on a state with no gate; `triage` on a transition that is not on result of a state whose external action reads the reviews; and `review_comments` on a state that does not start a harness.

#### Scenario: Read reviews elsewhere
- **WHEN** a workflow sets `read_reviews` on a wait state that has no gate, or that also sets `tasks_for_a_person`
- **THEN** the loader refuses it, naming the state and `read_reviews`

#### Scenario: Triage and review comments elsewhere
- **WHEN** a workflow sets `triage` on a transition of a state whose external action reads the head state, or on a transition on `failed` of `reading-comments`, or `review_comments` on a state that starts a check
- **THEN** the loader refuses it, naming the state and the field

#### Scenario: The first workflow
- **WHEN** the loader reads the first workflow, and the first workflow until merge approval
- **THEN** it loads both, and the second has no state `reading-comments`, `proposing-follow-ups` or `posting-follow-ups`

### Requirement: [RVW-013] pumi run sends work back and posts the follow-ups
pumi run with the first workflow SHALL send a plan back to `implementing` on a review that requests changes by a mapped login, with the review's comments in its next task, and after `pumi approve` of its next tree take it through the merge and the proposals for the comments of the other reviews, posted on the pull request, to `merged`, with no `pumi` command but `add` and `approve`.

#### Scenario: A run with reviews
- **WHEN** pumi run takes a plan of the first workflow with the test adapter as its forge adapter, whose first read of the reviews reports a mapped review that requests changes and whose reads after the merge also report a review that only comments, and a person runs `pumi add` and then `pumi approve` once
- **THEN** the plan goes back to `implementing` once, whose task holds the review's comments, reaches `merged`, and the log holds the merge and the comment action whose body holds the proposal for the comment

#### Scenario: A person's rejection and a read now
- **WHEN** a plan waits in `awaiting-approval` with a check interval of one hour, and a person runs `pumi reject` with a comment, and later, in `awaiting-approval` again, `pumi read-reviews`
- **THEN** the plan goes back to `implementing` with the comment in its next task, and the read after `pumi read-reviews` starts before the hour has passed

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
