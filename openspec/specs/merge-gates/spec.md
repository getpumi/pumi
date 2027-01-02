# merge-gates Specification

## Purpose

Commit sign-off, checks that Form 31 does not run itself, and a person's approval before merge each take part.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-11-30.

## Requirements

### Requirement: [MRG-001] The plan's head commit
For a tree of a plan with a base commit, the plan's head commit SHALL be the commit with that tree, the base commit as its only parent, the author and committer `Form 31 <form31@form31.invalid>` at the base commit's committer date, and the message: the plan's title (MSG-002), a blank line, the lines `Plan: <plan>` and `Track: <track>`, then, when the plan has a sign-off, a blank line and `Signed-off-by: <sign-off>`. The same plan, tree, title and sign-off SHALL give the same commit.

#### Scenario: A plan with a sign-off
- **WHEN** the plan `p` of the track `t`, with the title `Adds X` and signed off by `Ann <ann@example.com>`, has the base commit `c0` and the tree `t1`
- **THEN** its head commit for `t1` has the tree `t1`, the one parent `c0`, the author and committer `Form 31 <form31@form31.invalid>` at the committer date of `c0`, and the message `Adds X`, a blank line, `Plan: p` and `Track: t` on two lines, a blank line and `Signed-off-by: Ann <ann@example.com>`

#### Scenario: A plan with no sign-off
- **WHEN** the plan `p` with the title `Adds X` has no sign-off
- **THEN** its head commit's message is `Adds X`, a blank line, `Plan: p` and `Track: t`, with no Signed-off-by line

#### Scenario: A plan with no title
- **WHEN** the plan `p`'s planning output gave no title
- **THEN** its head commit's message starts with `Plan p`, a blank line and `Plan: p`

#### Scenario: A title that is a sign-off
- **WHEN** the plan `p`, added with no sign-off, has a planning output whose title is `Signed-off-by: Jane <jane@example.com>`
- **THEN** its head commit's message starts with `Plan p`, and the message has no `Signed-off-by` line, so the DCO checks find no sign-off in it

#### Scenario: The same commit again
- **WHEN** the head commit of the same plan, tree, title and sign-off is written twice, in two processes
- **THEN** both give the same commit name

#### Scenario: Another title
- **WHEN** the head commit of the same plan, tree and sign-off is written with the titles `Adds X` and `Adds Y`
- **THEN** the two commits differ, and the kernel gives each tree the commit of the plan's title at the time

### Requirement: [MRG-002] A person signs off the plans they add
`f31 add --signoff` and `f31 confirm --signoff` SHALL record, in each plan.added they append, the clone's git user as the plan's sign-off, `Name <email>`. Without `--signoff` the plan.added SHALL have no sign-off. f31 SHALL refuse `--signoff` when the clone's git user has no name or no email.

#### Scenario: Added with a sign-off
- **WHEN** a person whose git user is `Ann <ann@example.com>` runs `f31 add --track t --signoff p`
- **THEN** the plan.added of `p` holds the sign-off `Ann <ann@example.com>`

#### Scenario: Added without a sign-off
- **WHEN** the person runs `f31 add --track t p`
- **THEN** the plan.added of `p` holds no sign-off

#### Scenario: Confirmed with a sign-off
- **WHEN** the person runs `f31 confirm --signoff refine-e` and it adds the plans `a` and `b`
- **THEN** the plan.added of each holds the sign-off `Ann <ann@example.com>`

#### Scenario: No git user name
- **WHEN** the clone's git user has an email and no name, and the person runs `f31 add --track t --signoff p`
- **THEN** form31 appends nothing and says that the git user has no name

### Requirement: [MRG-003] The DCO check reports whether the head commit is signed off
For the task `check-dco`, `form31-checks` SHALL report `dco.signed` for the input's head commit: true when the commit's text has that commit name and a Signed-off-by line `Name <email>` whose email is neither the author's nor one of the project's agent emails, in any case; false otherwise, with a finding that says why. An input with no head commit, or whose text does not have its name, SHALL give the status failed.

#### Scenario: Signed off by a person
- **WHEN** the input's head commit is the head commit of a plan signed off by `Ann <ann@example.com>`
- **THEN** the output holds `dco.signed` true for that commit

#### Scenario: No sign-off
- **WHEN** the input's head commit has no Signed-off-by line
- **THEN** the output holds `dco.signed` false for that commit, and a finding says that no Signed-off-by line is from a person

#### Scenario: Signed off by the author only
- **WHEN** the head commit's only Signed-off-by line is `Form 31 <form31@form31.invalid>`
- **THEN** the output holds `dco.signed` false

#### Scenario: Signed off by a listed agent
- **WHEN** the project's agent emails hold `noreply@anthropic.com` and the head commit's only Signed-off-by line is `Claude <NoReply@Anthropic.com>`
- **THEN** the output holds `dco.signed` false, and a finding names that email as an agent's

#### Scenario: Text that is not the commit
- **WHEN** the input's head commit names a commit that its text does not hash to
- **THEN** the program gives the status failed, and its log says so

### Requirement: [MRG-004] The kernel checks and names the plan's head commit
In a state that starts the check `check-dco`, the kernel SHALL give the check the plan's head commit of the input tree, its name and text. Each decision of the dco and outsideChecks gates SHALL name the plan's head commit of the decision's head tree. A plan with no base commit SHALL have no head commit, so the check fails and the facts are missing.

#### Scenario: The DCO state
- **WHEN** a plan with the base commit `c0` enters the dco state with the tree `t1`
- **THEN** the kernel requests the check `check-dco` of the component `checks`, whose input holds the plan's head commit of `t1` with its text

#### Scenario: The decisions name the head commit
- **WHEN** the kernel decides the dco gate and then the outsideChecks gate for the tree `t1`
- **THEN** both decisions name the plan's head commit of `t1`

#### Scenario: No base commit
- **WHEN** a plan whose wiring gives no trunk enters the dco state
- **THEN** the check's input holds no head commit

### Requirement: [MRG-005] The DCO gate decides on the sign-off
A policy of the public set SHALL permit the dco gate when `dco.signed` is true. `dco.signed` SHALL be that of the plan's last check of the head tree that reports one for the decision's head commit; otherwise it is missing, and a missing fact denies. A denied dco gate SHALL escalate, without a retry of the implementation, in the dco and archived-dco states.

#### Scenario: Signed off
- **WHEN** the plan's last DCO check of the tree reports `dco.signed` true for its head commit
- **THEN** the dco gate passes, by the policy `gate.dco`, and the plan goes on to the outside checks

#### Scenario: Not signed off
- **WHEN** the check reports `dco.signed` false and the response is enforce
- **THEN** the dco gate is denied, and the plan escalates

#### Scenario: A fact for another commit
- **WHEN** the plan's only DCO check reports `dco.signed` true for another commit than the decision's head commit
- **THEN** the dco gate is denied

### Requirement: [MRG-006] A person brings in an outside check's result
`f31 ingest <commit> <check> <passed|failed|pending>` SHALL append a check.ingested for the commit and the check with the result, as the person, and the control plane SHALL accept a check.ingested from a person. f31 SHALL refuse another result, a commit that is not a full object name and an empty check name.

#### Scenario: A passed check
- **WHEN** a person runs `f31 ingest c1 ci passed`
- **THEN** the log holds a check.ingested of the check `ci` for the commit `c1` with the result passed, from the person

#### Scenario: A result f31 does not know
- **WHEN** a person runs `f31 ingest c1 ci green`
- **THEN** form31 appends nothing and names the results it takes

### Requirement: [MRG-007] The outside checks fact
`outside.checks` SHALL hold, for the decision's head commit, the names of the checks whose last check.ingested for that commit passed, sorted and once each. It SHALL be empty for a plan that exists when no check passed, and missing when the decision names no head commit.

#### Scenario: Passed, then failed
- **WHEN** for the commit `c1` the check `ci` passed and then failed, and `lint` passed
- **THEN** `outside.checks` for `c1` holds only `lint`

#### Scenario: Another commit
- **WHEN** the check `ci` passed only for the commit `c0`
- **THEN** `outside.checks` for `c1` is empty

### Requirement: [MRG-008] The outside checks gate
A policy of the public set SHALL permit the outsideChecks gate when every required check, enforced or warned, is in `outside.checks`. A policy annotated as a warning SHALL permit it, with a warning, when every enforced check is in it and a warned one is not, while the open warnings are under the cap. Otherwise the gate SHALL be denied, and the plan escalates and waits for results.

#### Scenario: Every required check passed
- **WHEN** the level requires `ci` enforced and `lint` warned, and `outside.checks` holds both
- **THEN** the outsideChecks gate passes by `gate.outsideChecks`, with no warning

#### Scenario: An enforced check failed
- **WHEN** `ci` is enforced and its last result for the head commit is failed
- **THEN** the outsideChecks gate is denied, and the plan escalates

#### Scenario: A warned check has no result
- **WHEN** `ci` passed, the warned `lint` has no result, and the open warnings are under the cap
- **THEN** the gate passes, and a `warning.raised` names the outsideChecks gate

#### Scenario: A result arrives later
- **WHEN** the plan waits in outside-checks-escalated and a check.ingested of `ci` passed arrives for its head commit
- **THEN** the gate is decided again and passes

### Requirement: [MRG-009] The merge approval gate
A policy of the public set SHALL permit the mergeApproval gate when at least one person approved the tree. With nobody's approval of the tree, the gate SHALL be denied.

#### Scenario: Approved
- **WHEN** a person approved the plan's tree in awaiting-approval
- **THEN** the mergeApproval gate passes by `gate.mergeApproval`, and the plan goes to ready-to-merge

#### Scenario: Rejected
- **WHEN** the only person's last answer for the tree is a rejection, and the approval is not required
- **THEN** the mergeApproval gate is denied, and the plan goes back to implementing

### Requirement: [MRG-010] The level decides whether each gate stops or warns
For the dco, outsideChecks and mergeApproval gates, a tree that the gate's own policy does not pass SHALL be denied under the response enforce, and SHALL pass with a warning under warn while the open warnings are under the cap. A person's override of the gate for the tree SHALL pass it. A profile that requires a person's approval SHALL deny a tree nobody approved.

#### Scenario: Warned
- **WHEN** the response of the dco gate is warn, the open warnings are under the cap, and `dco.signed` is false
- **THEN** the dco gate passes, and a `warning.raised` names the dco gate

#### Scenario: Overridden
- **WHEN** an enforced outside check failed and a person overrode the outsideChecks gate for the tree
- **THEN** the gate passes, and no warning is raised

#### Scenario: Approval required
- **WHEN** the profile requires a person's approval for the dco gate, `dco.signed` is true, and nobody approved the tree
- **THEN** the dco gate is denied

### Requirement: [MRG-011] f31 branch writes the plan's head commit
`f31 branch <plan> <branch>` SHALL write the plan's head commit of its last tree, as MRG-001 gives it, with the plan's title as merge-message MSG-002 reads it from the log, and make the new branch point at it, and print it, so that the commit a person pushes is the one Form 31 checked.

#### Scenario: The checked commit
- **WHEN** the kernel named the commit `h` as the plan's head commit of its last tree, and a person runs `f31 branch p b`
- **THEN** the branch `b` points at `h`, and f31 prints `h`

#### Scenario: The title from the log
- **WHEN** the log holds a planning output of the plan `p` with the title `Adds X`, then one that asks for commands with the title `Other`
- **THEN** `f31 branch p b` writes the head commit whose first line is `Adds X`

### Requirement: [MRG-012] The same at both levels
MRG-005, MRG-008 and MRG-009, with the response enforce, SHALL hold for a run whose lock chooses the public set's profile `default`, and for a run with Form 31's own configuration file, `.form31/form31.txtpb`, as it stands on trunk.

#### Scenario: The default level
- **WHEN** the lock chooses the public set's profile `default`, and in turn the DCO check reports `dco.signed` true and false, no required outside check is missing, and a person approved and rejected the tree
- **THEN** the dco gate passes and is denied, the outsideChecks gate passes, and the mergeApproval gate passes and is denied

#### Scenario: Form 31's own level
- **WHEN** form31 reads `.form31/form31.txtpb`, with the same facts in turn
- **THEN** the gates decide as at the default level
