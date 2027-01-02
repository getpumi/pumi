<!--
SPDX-License-Identifier: Apache-2.0
SPDX-FileCopyrightText: The Form 31 Authors
-->
## MODIFIED Requirements

### Requirement: [FRG-001] The forge action contract
The `api` module SHALL define eight forge actions: push, check results, head state, merge, merge status, update, reviews and comment. The harness invocation of an external action SHALL carry the forge's repository and URL, the name of the token's variable, and the action with the head commit, the trunk and, by action, the branch, the pull request's title and body, the comment's body or the merge message. Each action SHALL name its own output message. No message SHALL hold the token.

#### Scenario: Each action's output is an output message
- **WHEN** the api module is asked for the output message of each forge action: `pumi.forge.v1alpha1.PullRequest` for push, `pumi.forge.v1alpha1.CheckResults` for check results, `pumi.facts.v1alpha1.HeadState` for head state, `pumi.events.v1alpha1.MergePerformed` for merge, `pumi.forge.v1alpha1.MergeStatus` for merge status, `pumi.forge.v1alpha1.Update` for update, `pumi.forge.v1alpha1.Reviews` for reviews and `pumi.forge.v1alpha1.CommentPosted` for comment
- **THEN** it gives each message's type and the JSON Schema that `make generate` wrote for it

#### Scenario: The harness invocation of a merge
- **WHEN** the runner derives the harness invocation of an external action from a document whose forge action is the merge of the head commit `c` into `main`, with the forge adapter's repository `o/r`, URL `http://forge.test` and token variable `PUMI_TEST_FORGE_TOKEN`, whose value is `t`
- **THEN** the invocation carries `o/r`, `http://forge.test`, `PUMI_TEST_FORGE_TOKEN`, the merge, `c` and `main`, and its line does not hold `t`

#### Scenario: The harness invocation of a comment
- **WHEN** the runner derives the harness invocation of an external action from a document whose forge action is the comment on the pull request of the head commit `c`, with the body `b`
- **THEN** the invocation carries the comment, `c` and `b`

### Requirement: [FRG-006] A conformance suite for forge adapters
The `conformance` module SHALL have a suite, `RunForge`, that a forge adapter's tests run with its executable against a fake GitHub that the suite starts, with a git remote and the REST API that the actions need. It SHALL check the process contract and each action: the push and the one pull request it opens or updates, the check results, the head state, the merge of exactly the approved head commit, the merge status, the update, the reviews and the one comment it posts.

#### Scenario: An adapter that keeps the contract
- **WHEN** the suite runs a fake forge adapter that does each action as the fake GitHub expects
- **THEN** every scenario of the suite passes

#### Scenario: Push and pull request
- **WHEN** a fake adapter does not push the head commit to the branch, or opens a second pull request for a branch that has one
- **THEN** the push scenario fails

#### Scenario: Check results and head state
- **WHEN** a fake adapter reports a failed check run as passed or a pending one as passed, or reports a head that is behind the trunk as up to date
- **THEN** the scenario of the check results, or of the head state, fails

#### Scenario: Merge
- **WHEN** a fake adapter merges without passing the approved head commit, or reports a merge after the forge refused it because the head moved
- **THEN** the merge scenario fails

#### Scenario: Merge status
- **WHEN** a fake adapter answers that a merge happened when the pull request is not merged, or that it did not when it is
- **THEN** the scenario of the merge status fails

#### Scenario: Update
- **WHEN** a fake adapter reports a trunk commit other than the forge's, or leaves the commit, its history or its tree out of the workspace's repository
- **THEN** the update scenario fails

#### Scenario: Reviews
- **WHEN** a fake adapter reports a dismissed review as requesting changes, a review that requests changes as commented, leaves out a review or a line comment, or reports a line comment without its path, line or the text of its lines
- **THEN** the reviews scenario fails, and only it

#### Scenario: Comment
- **WHEN** a fake adapter posts the comment on another pull request, posts it with another body, posts it a second time when the action runs again, or takes another user's comment with the body for its own
- **THEN** the comment scenario fails, and only it

#### Scenario: The process contract
- **WHEN** a fake adapter exits with a non-zero status, writes no result, or writes an output that does not parse as its action's message
- **THEN** the scenario fails, naming the rule
