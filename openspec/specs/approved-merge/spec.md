# approved-merge Specification

## Purpose

After a person approves the result, Form 31 merges exactly that code. The merge carries a short record of which decision allowed it, and the decision itself is published in the repository beside it. If Form 31 is stopped in the middle of a merge, it finds out afterwards whether the merge happened instead of merging twice.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Requirements

### Requirement: [AMG-001] The head state is read before the merge decision
The first workflow's `ready-to-merge` state SHALL start an external action with the forge action head state, the task `read-head` and the output `form31.facts.v1alpha1.HeadState`, and SHALL decide the merge gate on its result, to `merging`, and otherwise as before. A read that fails or is in doubt SHALL run again, then escalate, and the kernel SHALL NOT ask whether it happened. The runner SHALL fail a read whose state names another commit than the head commit.

#### Scenario: After the approval
- **WHEN** the mergeApproval gate passes the plan's tree in `awaiting-approval`
- **THEN** the plan enters `ready-to-merge`, which starts an external action with the forge action head state, the task `read-head` and the output `form31.facts.v1alpha1.HeadState`, and on its result decides merge

#### Scenario: A read that fails
- **WHEN** the read of the head state fails and the retry is denied
- **THEN** the plan waits in `ready-to-merge-escalated`

#### Scenario: A read in doubt
- **WHEN** f31 run starts again while the read of the head state was requested and never finished
- **THEN** the kernel does not ask whether the read happened, and `ready-to-merge` reads again as a new invocation

#### Scenario: Another commit
- **WHEN** the forge adapter's output for the head commit `h2` is the state of the commit `h1`
- **THEN** the read fails and its result has no output

### Requirement: [AMG-002] The merge decision reads head.state
The control plane SHALL project `head.state` from the output of the plan's last head state read that succeeded for the head commit that the decision's keys name, and leave it missing otherwise. The kernel SHALL name the plan's head commit in the keys of each merge decision. A core policy SHALL permit merge to the kernel, so that the invariants, among them the approved head, decide it.

#### Scenario: Up to date at the plan's tree
- **WHEN** the plan's last head state read reports its head commit up to date with the tree `t1`, and the merge is decided for the tree `t1` with VERIFY passed and no protected path changed
- **THEN** the merge is allowed, and its basis holds `head.state` with that value

#### Scenario: Behind the trunk
- **WHEN** the read reports the head commit not up to date
- **THEN** the merge is denied by `invariant.approved-head`, and the plan goes to `updating`, which brings it up to date with the trunk (trunk-update UPD-001)

#### Scenario: No read
- **WHEN** the merge is decided for a head commit that no head state read of the plan reported
- **THEN** `head.state` is missing and the merge is denied

### Requirement: [AMG-003] The merge message and its trailers
The kernel SHALL give the merge's forge action a merge message whose parts each follow a blank line: the head commit's title, the plan's last implementation summary, the living specs line, if any (MSG-004), and one block of trailers, in order: the plan's `Signed-off-by`, if any, an `Assisted-by` for each harness and model that wrote code, a `Reviewed-by` for each person who approved the tree, `Form31-Decision`, `Form31-Tree`, `Form31-Log-Head`, `Form31-Mode` and `Form31-Kernel`.

#### Scenario: The message of a merge
- **WHEN** the plan `a1` with the title `Adds X`, added with the sign-off `Jane <jane@example.com>`, whose implementing run of the harness `claude-code` and the model `m1` wrote its tree, and which `jane@example.com` approved, enters `merging` with a tree that changes no living spec, and the configuration gives no identity for `jane@example.com`
- **THEN** the merge message is `Adds X`, the summary, and the trailers `Signed-off-by: Jane <jane@example.com>`, `Assisted-by: claude-code (m1)`, `Reviewed-by: jane@example.com`, then the five `Form 31-` trailers, in that order

#### Scenario: No sign-off
- **WHEN** the plan was added without a sign-off
- **THEN** the trailers start with the `Assisted-by` trailers

#### Scenario: After the archive step
- **WHEN** the plan enters `merging` with an archived tree that changes `openspec/specs/a/spec.md` against its base tree
- **THEN** the merge message is the title, the summary, the line `Living specs changed by the archive step: openspec/specs/a/spec.md` and the trailers, each part after a blank line

### Requirement: [AMG-004] The values of the trailers
`Form31-Decision` SHALL be the id of the decision.made that allowed the merge, `Form31-Tree` the approved tree, `Form31-Log-Head` that decision's log head, `Form31-Mode` its mode, `enforced` or `shadow`, and `Form31-Kernel` the kernel's version, which the wiring gives. An agent run wrote code when its result's tree became the plan's tree. The runner SHALL record in each agent run's result the name of the harness adapter that ran it.

#### Scenario: The Form 31 trailers
- **WHEN** the decision.made `d1`, made at the log head `l1` in the enforced mode, allowed the merge of the tree `t1`, and the wiring gives the kernel the version `v1`
- **THEN** the trailers are `Form31-Decision: d1`, `Form31-Tree: t1`, `Form31-Log-Head: l1`, `Form31-Mode: enforced` and `Form31-Kernel: v1`

#### Scenario: Two harnesses wrote code
- **WHEN** an implementing run of `claude-code` with `m1` and a later one of `codex` with `m2` each moved the plan's tree, and a judge of `codex` with `m3` moved none
- **THEN** the message has `Assisted-by: claude-code (m1)` and `Assisted-by: codex (m2)`, once each, in that order, and none for `m3`

#### Scenario: The harness is recorded
- **WHEN** the runner reports an agent run of the adapter named `claude-code`
- **THEN** the run's invocation.result names the harness `claude-code`

### Requirement: [AMG-005] The pull request shows the merge message
The body of each push SHALL end with a section `## Merge commit message` that holds, in a fenced block, the merge message as it stands at the push, with `<set at merge>` as the value of one `Reviewed-by`, of `Form31-Decision` and of `Form31-Log-Head`, which only the approval and the merge decision give. A person thus sees the message before approving.

#### Scenario: The body of a push
- **WHEN** the plan `a1` with the title `Adds X` enters `pushing` with the tree `t1`
- **THEN** the push's body ends with `## Merge commit message` and a fenced block that holds the title `Adds X`, the summary, the plan's `Signed-off-by` and `Assisted-by` trailers, `Reviewed-by: <set at merge>`, `Form31-Decision: <set at merge>`, `Form31-Tree: t1`, `Form31-Log-Head: <set at merge>`, `Form31-Mode` and `Form31-Kernel`

### Requirement: [AMG-006] The merge decision is published with the merge
The kernel SHALL give the merge's forge action, in a field `decision`, the decision.made that allowed the merge, as the protojson of its CloudEvent, which holds the policy set digest, the facts read with their values, the log head and the plan. The forge adapter SHALL write it as the git note of the merge commit in `refs/notes/form31` and push that ref. `RunForge` SHALL fail an adapter that leaves no such note or another content.

#### Scenario: The document of the merge
- **WHEN** the decision.made `d1` allowed the merge of the plan `a1` and the plan enters `merging`
- **THEN** the merge's forge action holds the protojson of the CloudEvent `d1`, and parsing it gives the event with its basis and log head

#### Scenario: The note
- **WHEN** `RunForge` runs a fake forge adapter that merges and writes no note, or a note with other content
- **THEN** the merge scenario fails, and it passes an adapter whose note on the merge commit in `refs/notes/form31` of the fake's repository is exactly the decision given

### Requirement: [AMG-007] Exactly the approved code is merged
The merge's forge action SHALL name the plan's head commit of the approved tree, which the forge adapter passes to the forge so that the forge refuses the merge when the head moved. `RunForge` SHALL fail an adapter whose merge commit's tree is not the head commit's tree, or whose message is not the merge message given; a squash commit and a merge commit SHALL both pass.

#### Scenario: Another tree or message
- **WHEN** `RunForge` runs a fake forge adapter whose merge commit has another tree than the head commit, or a message other than the merge message
- **THEN** the merge scenario fails

#### Scenario: The head commit of the approved tree
- **WHEN** the plan's tree `t1` was approved and the plan enters `merging`
- **THEN** the merge's forge action names the plan's head commit of `t1`

### Requirement: [AMG-008] The merge is recorded in the log
For a merge that succeeds, the runner's report SHALL append `merge.performed` with the merge commit and its trailers, whose subject is the invocation, before the merge's invocation.finished. The runner SHALL fail a merge whose output has no commit, or trailers other than those of the merge message, in order, and append no merge.performed then.

#### Scenario: A merge
- **WHEN** the forge adapter's merge reports the commit `m` with the trailers of the merge message
- **THEN** the log holds a merge.performed of `m` with those trailers, appended by the runner's report of the merge, before its invocation.finished

#### Scenario: Other trailers
- **WHEN** the merge's output has no commit, or leaves out `Form31-Decision`
- **THEN** the merge fails, no merge.performed is appended, and the log says why

### Requirement: [AMG-009] A merge in doubt is resolved by asking the forge
For a merge in doubt, the kernel SHALL ask the forge adapter, with the forge action merge status, whether the merge happened, through the Resolve that f31 run wires to the runner's forge adapter. When it did, the kernel SHALL append merge.performed with the merge commit and the merge message's trailers, then invocation.finished resolved on recovery, and the plan SHALL go on to `merged`; otherwise the merge SHALL run again.

#### Scenario: The merge happened
- **WHEN** f31 run starts again while the merge of a plan was requested and never finished, and the forge adapter's merge status reports it merged as `m`
- **THEN** the kernel appends merge.performed of `m` and the merge's invocation.finished resolved on recovery, and the plan enters `merged` with no second merge

#### Scenario: The merge did not happen
- **WHEN** the merge status reports the pull request not merged
- **THEN** the kernel appends neither, and `merging` retries the merge as a new invocation

#### Scenario: f31 run asks the forge adapter
- **WHEN** the Resolve that f31 run gives the kernel is called for a merge in doubt
- **THEN** it starts the forge adapter, after checking its SHA-256 and with the token's variable, with the forge action merge status for the merge's head commit, and returns what its `form31.forge.v1alpha1.MergeStatus` says

### Requirement: [AMG-010] No person merges
f31 run with the first workflow SHALL take a plan to `merged` after `f31 approve`, with the forge adapter's head state and merge, no projection or policy that a test adds, and no `f31` command other than `add` and `approve`; the log SHALL hold the merge.performed of the merge commit.

#### Scenario: A run that merges
- **WHEN** f31 run takes a plan of the first workflow with the test adapter as its forge adapter, whose head state reports the plan's head commit up to date at its tree, and a person runs `f31 add` and `f31 approve`
- **THEN** the plan reaches `merged`, and the log holds a merge.performed whose trailers start with the plan's `Signed-off-by` or `Assisted-by` and end with the five `Form 31-` trailers
