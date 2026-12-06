# model-judgment Specification

## Purpose

The audit after implementing, the second opinion on unclear requirements, and the number of judges a check needs all take part. An implementation that did nothing is caught.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Requirements

### Requirement: [JDG-001] The conformance audit's verdicts are a fact
The control plane SHALL project `conformance.audit` for the plan and the head tree from the plan's last audit round: the conformance audit runs requested since the plan last entered the audit's state whose input tree is the head tree, each with a result counted once. A pass verdict counts as passing, a fail as failing, any other as neither, and `models` holds each counted run's model role. A retry SHALL get the fact only in the audit's state.

#### Scenario: One passing audit
- **WHEN** the plan's audit round has one run on the head tree whose output's verdict is pass, with the model role `auditor`
- **THEN** `conformance.audit` for the plan and the head tree has pass 1, fail 0 and models `auditor`

#### Scenario: A failing audit
- **WHEN** the round's only run reports the verdict fail
- **THEN** `conformance.audit` has pass 0 and fail 1

#### Scenario: No verdict
- **WHEN** the round's only run reports no verdict
- **THEN** `conformance.audit` has pass 0 and fail 0

#### Scenario: An earlier round does not count
- **WHEN** an audit of the same tree failed in an earlier round, and the plan's last round has one passing run
- **THEN** `conformance.audit` has pass 1 and fail 0

#### Scenario: A retry from another state
- **WHEN** the plan is in `ready-to-merge` and its last run is the conformance audit
- **THEN** the retry's context has no `conformanceAudit`

### Requirement: [JDG-002] The conformance gate decides on the audit
The public policy set SHALL permit the conformance gate when `conformance.audit` has at least one passing verdict, at least as many as the gate's reviewers setting, and no failing one. A gate denied with a failing verdict SHALL send the plan back to implementing while it has attempts left; a gate denied with no retry allowed SHALL go to arbitration (ARB-001), and escalate when arbitration is denied.

#### Scenario: The audit passes the tree
- **WHEN** the audit round has one passing verdict, the reviewers setting is 1 and the project archives after implementing
- **THEN** the conformance gate passes and the plan goes on to awaiting approval

#### Scenario: The audit fails the tree
- **WHEN** the audit round has a failing verdict and the conformance gate has attempts left
- **THEN** the gate is denied and the plan goes back to implementing

#### Scenario: No attempts left
- **WHEN** the audit round has a failing verdict and the conformance gate has no attempts left
- **THEN** the plan goes to arbitration, and escalates when `arbitrate` is denied

#### Scenario: No verdict
- **WHEN** the audit round's run reports no verdict
- **THEN** the gate is denied, the retry is denied, and the plan goes to arbitration, or escalates when `arbitrate` is denied

#### Scenario: Fewer passing verdicts than the reviewers
- **WHEN** the reviewers setting is 2 and the round's counted verdicts are one pass
- **THEN** the conformance gate is denied

### Requirement: [JDG-003] The implementer is told why the audit failed
The auditor's output SHALL carry the reason for its verdict. After the conformance gate denied the plan's tree, the task of each implementing run SHALL have a section `## The conformance audit's findings` with the reason of each failing verdict of the plan's last audit round, until a later audit round passes the plan's tree. Any other task SHALL have no such section.

#### Scenario: The retry after a failing audit
- **WHEN** the audit failed the tree with the reason "FOO-002 has no code" and the plan goes back to implementing
- **THEN** the implementing task has the section `## The conformance audit's findings` with that reason

#### Scenario: The first implementing run
- **WHEN** the plan's first implementing run is requested
- **THEN** its task has no section `## The conformance audit's findings`

### Requirement: [JDG-004] The second opinion sees the questions
The task of the second opinion SHALL have a section `## The open questions` that lists each open question of the plan's last planning output with its id and its text, and with the planning agent's own answer only when the profile shows the answers (blind-second-opinion BSO-002). The second opinion's output SHALL give, for each question by its id, its own answer with its evidence.

#### Scenario: Two questions
- **WHEN** the plan's last planning output has the questions `q1` and `q2`, each with the agent's answer, and the plan goes to a second opinion at a level that does not show the answers
- **THEN** the second opinion's task has a section `## The open questions` that lists `q1` and `q2` with their texts and without the agent's answers

#### Scenario: Two questions, shown
- **WHEN** the same planning output goes to a second opinion at a level that shows the answers
- **THEN** the section lists `q1` and `q2` with their texts and the agent's answers

### Requirement: [JDG-005] The second opinion's answers are a fact
The control plane SHALL project `ambiguity.opinions` for the plan and the named compare run: the number of open questions of the plan's last planning output before the run; the ids of those that the run did not report as agreeing or that the plan's last second opinion before it did not answer, or all of them when either lists a gaming point, sorted; and the model roles of that second opinion and the run. It SHALL be missing for any other run.

#### Scenario: Every answer agrees
- **WHEN** the planning output has the questions `q1` and `q2`, the second opinion answers both, and the compare run reports with evidence that the answers to both agree
- **THEN** `ambiguity.opinions` has questions 2 and no disagreed question

#### Scenario: One answer disagrees and one is missing
- **WHEN** the planning output has the questions `q1`, `q2` and `q3`, the second opinion does not answer `q3`, and the compare run reports that the answers to `q1` agree and to `q2` differ
- **THEN** `ambiguity.opinions` has questions 3 and the disagreed questions `q2` and `q3`

#### Scenario: A gaming point
- **WHEN** the second opinion lists a gaming point, and the compare run reports with evidence that every answer agrees
- **THEN** `ambiguity.opinions` holds every question as disagreed

#### Scenario: Not a second opinion
- **WHEN** the named run is a plan review
- **THEN** `ambiguity.opinions` is missing

#### Scenario: Not a compare run
- **WHEN** the named run is a second opinion
- **THEN** `ambiguity.opinions` is missing

### Requirement: [JDG-006] The ambiguity gate decides on the opinions
The public policy set SHALL permit the ambiguity gate when `ambiguity.opinions` counts at least one question and no question that the compare run did not report as agreeing. The plan SHALL then go back to planning; otherwise it SHALL go to arbitration (ARB-001), and when arbitration is denied or gives no ruling it SHALL escalate to a person, whose answer sends it back to planning or whose override passes the gate.

#### Scenario: The opinions agree
- **WHEN** the compare run reports that the planning agent's and the second opinion's answers agree on every open question
- **THEN** the ambiguity gate passes and the plan goes back to planning

#### Scenario: The opinions disagree
- **WHEN** the compare run reports that the answers to one question differ
- **THEN** the ambiguity gate is denied and the plan goes to `comparing-advocating`, or escalates when `arbitrate` is denied

#### Scenario: A person overrides
- **WHEN** the plan escalated from the compare run and a person overrides the ambiguity gate for the tree
- **THEN** the plan goes back to planning

### Requirement: [JDG-007] Planning gets the second opinion's answers
When the plan's last compare run has a result later than its last planning output, the task of the next planning run SHALL have a section `## The second opinion` that lists each question with the planning agent's answer, the second opinion's answer and whether the compare run found that they agree. Any other task SHALL have no such section.

#### Scenario: Planning after the second opinion
- **WHEN** the ambiguity gate passed and the plan goes back to planning
- **THEN** the planning task has the section `## The second opinion` with each question, both answers and whether they agree

#### Scenario: The first planning run
- **WHEN** the plan's first planning run is requested
- **THEN** its task has no section `## The second opinion`

### Requirement: [JDG-008] As many judges as the reviewers setting
For a state whose gate is judged by an agent run in the gate role, the kernel SHALL request the state's runs one after another, each on the same input tree, until the round has as many results as the gate's reviewers setting, at least one, and SHALL fire the state's result transition only on the last. A run that fails, reaches a cap, is in doubt or asks SHALL fire its own trigger at once, and a new entry into the state starts a new round.

#### Scenario: Two reviewers
- **WHEN** the reviewers setting of `planReview` is 2 and the plan enters plan review
- **THEN** the kernel requests one review, requests a second review caused by the first review's result, and decides the planReview gate only after the second review's result

#### Scenario: No reviewers setting
- **WHEN** the profile gives the conformance gate no reviewers setting
- **THEN** the kernel requests one audit run and decides the gate on its result

#### Scenario: A restart in the middle of a round
- **WHEN** the reviewers setting is 2, the round's first review has a result, and the kernel restarts
- **THEN** the kernel requests no other review than the second one, and fires no transition before its result

#### Scenario: A review fails
- **WHEN** the reviewers setting is 2 and the round's first review fails
- **THEN** the kernel fires the state's transition on failed, and requests no second review in that round

### Requirement: [JDG-009] Plan review counts its round
`plan.review` SHALL count the verdicts of the plan's last plan review round as JDG-001 counts the audit's, and `plan.changes` SHALL hold a listed change as disagreed when any review of that round gave it no agreement that agrees.

#### Scenario: Two passing reviews
- **WHEN** the round of plan review has two runs on the head tree that both pass the plan
- **THEN** `plan.review` has pass 2 and fail 0, and the planReview gate passes with the reviewers setting 2

#### Scenario: One review disagrees with a change
- **WHEN** both reviews pass the plan, one agrees with the change `c1` and the other does not
- **THEN** `plan.changes` holds `c1` as disagreed

### Requirement: [JDG-010] Only plan review and the audit count judges
pumi SHALL refuse to start with a profile that gives the reviewers setting to a gate other than `planReview` and `conformance`, naming the gate. The configuration file's `settings` section has no reviewers field, so without a lock every gate has the default of one judge.

#### Scenario: Reviewers for the refinement check
- **WHEN** the lock chooses a profile that gives the gate `refinementCheck` 2 reviewers
- **THEN** pumi run refuses to start, naming `refinementCheck`

### Requirement: [JDG-011] An implementation that changes nothing does not pass
For `run-checks`, the check program SHALL report `verify.passed` false, with a finding that the implementation changes nothing, when every path that differs between the input's base tree and input tree is under `openspec/changes/<change>/` of the plan's change that the input names, or is left out as its archive (BAS-003). The kernel SHALL name the plan's change in the input of every check that asks for the project's checks.

#### Scenario: Only the change's tasks are ticked
- **WHEN** the input names the change `c`, the input tree changes only `openspec/changes/c/tasks.md`, and every check command exits with status 0
- **THEN** `verify.passed` is false, and a finding says that the implementation changes nothing outside the plan's change

#### Scenario: Only the archive step's work
- **WHEN** the input names `c` as archived and the input tree only moves `openspec/changes/c/` to `openspec/changes/archive/2026-12-02-c/` and changes the living specs that the archived folder has deltas for
- **THEN** `verify.passed` is false

#### Scenario: No change at all
- **WHEN** the input names no change and the input tree is the base tree
- **THEN** `verify.passed` is false

#### Scenario: Code changed
- **WHEN** the input names `c` and the input tree changes `openspec/changes/c/tasks.md` and `internal/kernel/run.go`, and every check command exits with status 0
- **THEN** `verify.passed` is true

#### Scenario: The kernel names the change
- **WHEN** the checking state of the plan `c` starts its check
- **THEN** the check's input names `c` as the plan's change

#### Scenario: The plan stops at the checks gate
- **WHEN** the implementing run of a plan changes nothing outside its change and the checks gate has attempts left
- **THEN** the checks gate is denied by `invariant.verify`, and the plan goes back to implementing with the finding

### Requirement: [JDG-012] The same at both levels
JDG-002, JDG-006, JDG-008 and JDG-011 SHALL hold for a run whose lock chooses the public set's profile `default`, and for a run with Pumi's own configuration file, `.pumi/pumi.txtpb`, at the level its lock chooses on trunk, which warns the conformance gate: there an audit that fails the tree or gives no verdict SHALL pass the gate with a warning while the open warnings are under the cap.

#### Scenario: The default level
- **WHEN** the lock chooses the public set's profile `default`, and in turn the audit passes, the audit fails, the second opinion agrees, the second opinion disagrees, and the implementation changes nothing
- **THEN** the conformance gate passes, the plan goes back to implementing, the ambiguity gate passes, the plan escalates, and the checks gate is denied

#### Scenario: Pumi's own level
- **WHEN** pumi reads `.pumi/pumi.txtpb`, no warning is open, and in turn the audit passes, the audit fails, the audit gives no verdict, the second opinion agrees, the second opinion disagrees, and the implementation changes nothing
- **THEN** the conformance gate passes with no warning, passes by `gate.warn` with a warning, and passes by `gate.warn` with a warning, the ambiguity gate passes, the plan escalates, and the checks gate is denied
