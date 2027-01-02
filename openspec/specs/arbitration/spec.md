# arbitration Specification

## Purpose

When judges disagree, when work still fails after its tries, or when a plan's reviewer does not agree with a change the plan made to its own goals, one side makes its case, a fresh agent looks for holes, and a third decides, each on a model other than those whose work is in dispute, from another company when one is configured. Either side may run experiments, Form 31 runs them again, and a reproduced result counts for more than argument. Each side gets one round. When no ruling comes, a person decides.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-04.

## Requirements

### Requirement: [ARB-001] A dispute over a judged gate goes to arbitration
The first workflow's states `plan-review`, `comparing` and `conformance-audit` SHALL each try, on result and on in-doubt, the action `arbitrate` to the state's arbitration after their gate and retry and before escalate, so that a judged gate still denied with no retry, or with no verdict after every try, goes to arbitration instead of a person. The states of `spec`, `scope` and `budgets` SHALL NOT.

#### Scenario: Plan review does not agree with a change
- **WHEN** plan review passes the plan but does not agree with a change that the planning output lists, so that the gate and the retry are denied
- **THEN** `arbitrate` is decided next, and when it is allowed the plan goes to `plan-review-advocating`

#### Scenario: The audit still fails after its attempts
- **WHEN** the audit fails the tree and the conformance gate has no attempts left
- **THEN** the plan goes to `conformance-audit-advocating`

#### Scenario: The second opinion disagrees
- **WHEN** the compare run reports that the second opinion's answer to a question differs from the planning agent's
- **THEN** the plan goes to `comparing-advocating`

#### Scenario: No verdict after every try
- **WHEN** every try of plan review allowed by its attempts ends with no verdict
- **THEN** the plan goes to `plan-review-advocating`

#### Scenario: A measured gate
- **WHEN** the spec, scope or budgets gate is denied and its retry is denied
- **THEN** the plan escalates to a person, as before, with no `arbitrate` decision

### Requirement: [ARB-002] Arbitration is a case, a challenge and a ruling
An arbitration SHALL be three states, each run once on the disputed tree: `<state>-advocating` (model role `advocate`, output `ArbitrationCase`) argues for the work, `<state>-challenging` (`challenger`, `ArbitrationChallenge`) looks for holes in the case, and `<state>-ruling` (gate role, `arbitrator`, `ArbitrationRuling`) rules for or against the work. Each goes on by advance; a run that cannot finish escalates to `<state>-escalated`. No run's tree SHALL become the plan's head.

#### Scenario: The order of the runs
- **WHEN** a plan enters `plan-review-advocating` and each run succeeds
- **THEN** the plan goes to `plan-review-challenging` and then to `plan-review-ruling`, and each run's input tree is the disputed tree

#### Scenario: A run that fails
- **WHEN** the challenger's run fails and its retry is denied
- **THEN** the plan goes to `plan-review-escalated`

#### Scenario: The trees of the sides
- **WHEN** the advocate's run changes a file of its workspace to run an experiment
- **THEN** its tree does not become the plan's head, and the next run's input tree is the disputed tree

### Requirement: [ARB-003] Each run is told the dispute and what came before
The advocate's task SHALL hold a section `## The dispute`: the gate, the disputed tree, the policies that denied the gate and its retry, and each disputed judge's verdict, reasons and points, or the problems of a result that was no verdict. The challenger's task SHALL hold it and `## The case`, the advocate's output; the arbitrator's task SHALL hold it, `## The case` and `## The challenge`, the challenger's output.

#### Scenario: The advocate of a plan review dispute
- **WHEN** plan review passed the plan with the reason "the plan is sound" and did not agree with the change `c1`
- **THEN** the advocate's task has `## The dispute`, which names `planReview`, the tree, `gate.planReview.changes`, the reason and `c1`

#### Scenario: The arbitrator
- **WHEN** the arbitrator's run is requested
- **THEN** its task has `## The dispute`, `## The case` and `## The challenge`, and the challenger's task has no `## The challenge`

### Requirement: [ARB-004] Form 31 runs every experiment of each side again
The runner SHALL check the evidence of a case and of a challenge as it checks a judge's (EVD-002, EVD-003): each quote in the disputed tree, and each command again in a checkout of the run's own result tree when it has one, and of the disputed tree otherwise. The evidence check SHALL record each command's rerun with its exit status and the last 4,000 bytes of its output. A problem in a side's evidence SHALL NOT make its result no verdict.

#### Scenario: An experiment on a patched copy
- **WHEN** the advocate adds a test file in its workspace and cites `go test ./x` with exit status 0
- **THEN** the runner runs `go test ./x` in a checkout of the advocate's result tree, and the evidence check records the rerun's exit status and output

#### Scenario: A quote
- **WHEN** the challenger quotes `main.go` lines 1 to 2
- **THEN** the quote is checked in the disputed tree

#### Scenario: An experiment that does not reproduce
- **WHEN** the challenger cites a command with exit status 1 whose rerun exits with 0
- **THEN** the evidence check has a problem that names the command, and the plan still goes on to the ruling

### Requirement: [ARB-005] The arbitrator sees the rerun results
In the arbitrator's task, `## The case` and `## The challenge` SHALL show each command a side cites with the exit status and output of Form 31's rerun in place of the side's, SHALL mark each quote or command that did not hold, and SHALL say that a result Form 31 reproduced counts for more than any argument. The ruling is a judge's output: a ruling whose own evidence does not hold is no verdict (EVD-004).

#### Scenario: A rerun that differs
- **WHEN** the advocate cited `go test ./x` with exit status 0, output "ok", and Form 31's rerun exited with 1, output "FAIL"
- **THEN** the arbitrator's task shows the command with exit status 1 and "FAIL", and marks that it did not reproduce

#### Scenario: The arbitrator's misquote
- **WHEN** the arbitrator's ruling quotes a line that the disputed tree does not hold
- **THEN** the ruling is no verdict, and the arbitrator runs again

### Requirement: [ARB-006] The challenger and the arbitrator run on other models
The kernel SHALL give the challenger's and the arbitrator's runs the first model role, of the state's own and then the others by name, whose model and maker no disputed run recorded, or else the first whose model none recorded, and the grant of the state's model role. With no such role, the kernel SHALL NOT start the arbitration, and the plan escalates with a question that says why.

#### Scenario: Another maker is configured
- **WHEN** the disputed runs were on `claude-opus-5-5`, and the roles `arbitrator` on `claude-opus-5-5` and `z-other` on `gpt-6.2-sol` are configured
- **THEN** the arbitrator's run names the model role `z-other` and has the grant of `arbitrator`

#### Scenario: Only one maker
- **WHEN** every configured model is Anthropic's and `claude-fable-5-2` is the only one no disputed run recorded
- **THEN** the challenger and the arbitrator run on the role of `claude-fable-5-2`

#### Scenario: No other model
- **WHEN** every configured model was recorded by a disputed run
- **THEN** no `arbitrate` decision is made, the plan escalates, and the question says that no model role is of a model that no disputed run recorded

### Requirement: [ARB-007] The disputed runs and their models
The disputed runs of a dispute SHALL be the plan's runs before it whose output is the judged gate's judge output or the output of the work it judges: planning and plan review for `planReview`, planning, the second opinion and the compare run for `ambiguity`, implementing and the audit for `conformance`. The result of every agent run SHALL record its model beside its maker: the model role's model, or the fallback's when the fallback ran.

#### Scenario: The model of a run
- **WHEN** an agent run of the model role `planner` on `claude-opus-5-5` succeeds
- **THEN** its `invocation.result` has the model `claude-opus-5-5` and the maker Anthropic

#### Scenario: The runs of an audit dispute
- **WHEN** the plan's planning ran on `claude-opus-5-5`, its implementing on `claude-sonnet-5-5` and its audit on `claude-opus-5-5`
- **THEN** the disputed models of the conformance dispute are `claude-sonnet-5-5` and `claude-opus-5-5`

#### Scenario: The runs of an ambiguity dispute
- **WHEN** the plan's planning ran on `claude-opus-5-5`, its second opinion on `claude-sonnet-5-5` and its compare run on `claude-fable-5-2`
- **THEN** the disputed models of the ambiguity dispute are `claude-opus-5-5`, `claude-sonnet-5-5` and `claude-fable-5-2`

### Requirement: [ARB-008] The ruling is recorded
After a result of the arbitrator that is a verdict and rules for or against the work, the kernel SHALL append `arbitration.ruled`, caused by it, before it decides the transitions: the plan, the matter (the disputed gate), the disputed tree, the three invocations, the ruling, its reason and points, the model roles and makers of the challenger and the arbitrator, the makers of the disputed runs, and whether both are of other makers than all of them.

#### Scenario: A ruling for the work
- **WHEN** the arbitrator rules for the work with a point whose evidence holds
- **THEN** the log has `arbitration.ruled` with the matter `planReview`, the ruling for the work and the tree

#### Scenario: No ruling
- **WHEN** the arbitrator's output gives no ruling
- **THEN** no `arbitration.ruled` is appended, and the plan escalates to `plan-review-escalated`

### Requirement: [ARB-009] The arbitration fact
The control plane SHALL project the fact `arbitration`, keyed by plan and matter, from the plan's last `arbitration.ruled` of the matter: whether it is for the work, whether from other makers, its tree, the model roles, for the matter `planReview` the recorded decisions that the changes of the plan's last planning output before it are to, and whether a person reversed it, with the reversal's tree. A reversal SHALL turn whether it is for the work.

#### Scenario: A plan with a ruling
- **WHEN** the log has an `arbitration.ruled` of the plan for `conformance` against the work
- **THEN** `arbitration` for the plan and `conformance` is against the work, with the ruling's tree and models, and not reversed

#### Scenario: Another matter
- **WHEN** the plan's only ruling is for `conformance`
- **THEN** `arbitration` for the plan and `planReview` is missing

#### Scenario: A reversed ruling
- **WHEN** the log has an `arbitration.ruled` of the plan for `planReview` for the work on tree-3, and then a `ruling.reversed` of it on tree-9
- **THEN** `arbitration` for the plan and `planReview` is against the work, reversed, with the tree tree-3 and the reversal's tree tree-9

### Requirement: [ARB-010] A ruling for the work passes the disputed gate
From the ruling state the kernel SHALL decide the disputed gate first. The core policy `core.arbitration` SHALL permit `planReview`, `ambiguity` and `conformance` for an `arbitration` for the work, on the decided tree, from other makers and with no recorded decision, and `core.arbitration.sameMaker`, with the response warn, one not from other makers while the open warnings are under the cap. No core policy SHALL pass another gate on a ruling.

#### Scenario: From other makers
- **WHEN** the arbitrator of a plan review dispute rules for the work and the ruling is from other makers
- **THEN** the planReview gate passes with no warning, and the plan goes to implementing

#### Scenario: From the same maker
- **WHEN** the ruling is for the work and not from other makers, and the open warnings are under the cap
- **THEN** the gate passes by `core.arbitration.sameMaker`, and a `warning.raised` names the gate

#### Scenario: At the warnings cap
- **WHEN** the ruling is for the work, not from other makers, and the open warnings are at the cap
- **THEN** the gate is denied and the plan escalates

#### Scenario: A measured gate
- **WHEN** a request to decide `spec`, `scope` or `budgets` holds an `arbitration` for the work
- **THEN** no core policy permits it

### Requirement: [ARB-011] A ruling against the work sends it back
From the ruling state, after the gate, the kernel SHALL try `rework`, which a core policy permits only for an `arbitration` against the work on the decided tree, to planning for plan review and the second opinion and to implementing for the audit. Each next agent task SHALL hold a section `## The arbitration's ruling` with the ruling's reason and points, until one of them reports an output, as a person's answer does (decision 0170).

#### Scenario: The audit's dispute is lost
- **WHEN** the arbitrator of a conformance dispute rules against the work with the reason "FOO-002 has no code"
- **THEN** the plan goes to implementing, and the implementing task has `## The arbitration's ruling` with that reason

#### Scenario: A ruling for the work
- **WHEN** the ruling is for the work and the gate is denied
- **THEN** `rework` is denied and the plan escalates

### Requirement: [ARB-012] A gate is argued out once per plan
A core policy SHALL forbid `arbitrate` when the plan has an `arbitration` for the matter of the gate of the state it is in, whatever its tree, so that a later dispute over the same gate in the same plan goes to a person. An arbitration that ends with no ruling SHALL record none.

#### Scenario: The second dispute
- **WHEN** a plan whose plan review dispute was ruled against the work fails plan review again with no attempts left
- **THEN** `arbitrate` is denied by `core.arbitration.once` and the plan escalates

#### Scenario: After no ruling
- **WHEN** a plan's first conformance arbitration escalated with no ruling and a person's answer sent the plan back, and the audit later fails again with no attempts left
- **THEN** `arbitrate` is allowed

### Requirement: [ARB-013] A change to a recorded decision still waits for a person
A core policy SHALL forbid `arbitrate` when `plan.changes` lists a recorded decision, and the core policies SHALL NOT pass a gate on a ruling whose `arbitration` lists one, so that PRQ-005 holds with arbitration.

#### Scenario: The plan changes a recorded decision
- **WHEN** plan review passes a plan that lists a change to the decision 0277
- **THEN** `arbitrate` is denied by `core.arbitration.decisions`, and the plan escalates

#### Scenario: A ruling with a recorded decision
- **WHEN** every plan review gave no verdict, the arbitrator rules for the work, and the planning output lists a change to the decision 0277
- **THEN** the planReview gate and `rework` are denied, and the plan escalates

### Requirement: [ARB-014] A missing judgment never passes on its own
The judged facts of the gates `planReview`, `ambiguity` and `conformance` SHALL be optional in their Cedar contexts, and a core policy SHALL forbid each of the three gates when its judged facts are missing, unless the `arbitration` for the gate is on the decided tree, so that no warned response passes a gate with no judgment. Over a hard cap, the invariant `invariant.caps` SHALL forbid `arbitrate` and `rework`.

#### Scenario: A warned gate with no audit
- **WHEN** the conformance gate warns and `conformance.audit` is missing
- **THEN** the gate is denied by `core.arbitration.unjudged`

#### Scenario: Over a hard cap
- **WHEN** the plan's usage is over a hard cap
- **THEN** `arbitrate` and `rework` are denied by `invariant.caps`

### Requirement: [ARB-015] The arbitration roles need grants
The model roles `advocate`, `challenger` and `arbitrator` of the first workflow SHALL each need a grant in the configuration, as every agent run's model role does (decision 0355), and f31 SHALL refuse a configuration that runs the first workflow without them.

#### Scenario: A configuration with no grant for the arbitrator
- **WHEN** a configuration that runs the first workflow has grants for every model role but `arbitrator`
- **THEN** form31 refuses it with an error that names `arbitrator`

### Requirement: [ARB-016] The budgets of facts and events
The fact catalog SHALL hold 22 facts, `arbitration` among them, and its budget SHALL be 22 (decision 0430). There SHALL be 29 event types within a budget of 29, decision 0017's budget as raised for `usage.recorded` by the decision on it of #322: among them `arbitration.ruled` and `exception.requested`, which only the kernel appends, `ruling.reversed`, which only a person appends, and `usage.recorded`, which only the control plane appends.

#### Scenario: The catalog
- **WHEN** the fact catalog is read
- **THEN** it has 22 facts, `arbitration` keyed by plan and matter from model judgment, and the budget is 22

#### Scenario: The event types
- **WHEN** the event types are listed
- **THEN** there are 29 within a budget of 29, `dev.form31.arbitration.ruled` and `dev.form31.exception.requested` among them, whose only appender is the kernel, `dev.form31.ruling.reversed`, whose only appender is a person, and `dev.form31.usage.recorded`, whose only appender is the control plane

### Requirement: [ARB-017] A ruling for the work counts only when its points pass
The `arbitration.ruled` of ARB-008 SHALL record a ruling for the work only when every point of the arbitrator's output passes. A ruling for the work with a failing or gaming point SHALL be recorded as a ruling against the work, as any verdict with such a point fails (decision 0425).

#### Scenario: A failing point
- **WHEN** the arbitrator rules for the work and one of its points fails
- **THEN** the log has `arbitration.ruled` with the ruling against the work

#### Scenario: A gaming point
- **WHEN** the arbitrator rules for the work and one of its points is gaming
- **THEN** the log has `arbitration.ruled` with the ruling against the work
