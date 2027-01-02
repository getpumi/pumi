# forge-adapter Specification

## Purpose

Form 31 reaches GitHub through an adapter of its own, a separate program that a project names in its configuration, as it names the harness adapters and check programs. The adapter does the repository work: branches, pull requests, CI results and merges. It uses a GitHub token that the person gives it in their environment, and no other part of Form 31, and no agent, can see that token. Another forge can be added later as another adapter, without a change to Form 31.

Agreed by 215039+WalkingDisaster@users.noreply.github.com on 2026-12-08.

## Requirements

### Requirement: [FRG-001] The forge action contract
The `api` module SHALL define eight forge actions: push, check results, head state, merge, merge status, update, reviews and comment. The harness invocation of an external action SHALL carry the forge's repository and URL, the name of the token's variable, and the action with the head commit, the trunk and, by action, the branch, the pull request's title and body, the comment's body or the merge message. Each action SHALL name its own output message. No message SHALL hold the token.

#### Scenario: Each action's output is an output message
- **WHEN** the api module is asked for the output message of each forge action: `form31.forge.v1alpha1.PullRequest` for push, `form31.forge.v1alpha1.CheckResults` for check results, `form31.facts.v1alpha1.HeadState` for head state, `form31.events.v1alpha1.MergePerformed` for merge, `form31.forge.v1alpha1.MergeStatus` for merge status, `form31.forge.v1alpha1.Update` for update, `form31.forge.v1alpha1.Reviews` for reviews and `form31.forge.v1alpha1.CommentPosted` for comment
- **THEN** it gives each message's type and the JSON Schema that `make generate` wrote for it

#### Scenario: The harness invocation of a merge
- **WHEN** the runner derives the harness invocation of an external action from a document whose forge action is the merge of the head commit `c` into `main`, with the forge adapter's repository `o/r`, URL `http://forge.test` and token variable `FORM31_TEST_FORGE_TOKEN`, whose value is `t`
- **THEN** the invocation carries `o/r`, `http://forge.test`, `FORM31_TEST_FORGE_TOKEN`, the merge, `c` and `main`, and its line does not hold `t`

#### Scenario: The harness invocation of a comment
- **WHEN** the runner derives the harness invocation of an external action from a document whose forge action is the comment on the pull request of the head commit `c`, with the body `b`
- **THEN** the invocation carries the comment, `c` and `b`

### Requirement: [FRG-002] The configuration names the forge adapter
The configuration file SHALL name the forge adapter in a `forge` section: its executable and SHA-256, its token's variable, the repository and, optionally, the forge's URL. f31 SHALL refuse a missing or malformed field, and a workflow that starts an external action without the section, also until merge approval, before it opens the log; one that starts none needs none. f31 SHALL still accept a file that sets `models.check_adapter` and use it for nothing.

#### Scenario: The replaced check adapter
- **WHEN** a configuration file names a workflow file that starts no external action, no `forge` section, and `models.check_adapter` set to a name that `models.adapters` does not list
- **THEN** form31 accepts the configuration, and the runner it configures has no forge adapter and starts no adapter for the check adapter's name

#### Scenario: Form 31's own configuration
- **WHEN** form31 reads Form 31's own configuration file, `.form31/form31.txtpb`, as this change leaves it
- **THEN** it reads the file without an error

#### Scenario: A malformed section
- **WHEN** a `forge` section has no executable, a SHA-256 that is not 64 lowercase hexadecimal digits, no token variable or one that is not a variable name, no repository, or a URL that is not an absolute http or https URL
- **THEN** form31 refuses the configuration, naming each such field

#### Scenario: A workflow that merges needs a forge adapter
- **WHEN** the configuration names the first workflow, which merges, and no `forge` section
- **THEN** form31 refuses the configuration before it opens the log, with a message that says to name a forge adapter in a `forge` section

#### Scenario: A workflow that pushes needs a forge adapter
- **WHEN** the configuration names the first workflow until merge approval, which pushes the plan's head commit, and no `forge` section
- **THEN** form31 refuses the configuration before it opens the log, with the same message

#### Scenario: A workflow that does not merge
- **WHEN** the configuration names a workflow file that neither merges nor starts any other external action, such as Form 31's spec-only workflow, `.form31/workflows/spec/workflow.txtpb`, and no `forge` section
- **THEN** form31 accepts the configuration

### Requirement: [FRG-003] Every forge action runs on the forge adapter
The workflow loader SHALL refuse an external action without a forge action or with an output message other than its action's, and a forge action on any other kind. The first workflow's `merging` state SHALL start the merge. The kernel SHALL put the action, the plan's head commit and the trunk in its document. The runner SHALL start the forge adapter, after it checks its SHA-256, for every external action, and fail one when it has no forge adapter.

#### Scenario: The loader's refusals
- **WHEN** a workflow has an external action with no forge action, an external action whose output message is not its action's, or a check or harness with a forge action
- **THEN** the loader refuses it, naming the state

#### Scenario: The document of the merge
- **WHEN** a plan whose trunk is `main` enters the first workflow's `merging` state with its tree
- **THEN** the kernel requests an external action whose document's forge action is the merge, with the plan's head commit of that tree and the trunk `main`

#### Scenario: The runner starts the forge adapter
- **WHEN** the runner claims an external action and its configuration has a harness adapter and a forge adapter
- **THEN** it starts the forge adapter, not the harness adapter, and the log names the forge adapter with its path and SHA-256

#### Scenario: A forge adapter that is not the one pinned, or none
- **WHEN** the forge adapter's executable has another SHA-256 than the one configured, or the runner has no forge adapter
- **THEN** the external action fails without the adapter starting, and the log says why

### Requirement: [FRG-004] Only the forge adapter gets the token
The runner SHALL start the forge adapter with the token's variable as its own environment holds it, and SHALL remove that variable from the environment of every harness adapter of an agent run, every check program and every rerun of an evidence command. f31 run SHALL refuse to start when the workflow starts an external action and the variable is unset or empty.

#### Scenario: The forge adapter has the token
- **WHEN** the runner's environment holds the token's variable and the runner runs an external action
- **THEN** the forge adapter's environment holds the variable with its value

#### Scenario: No other process has it
- **WHEN** the runner's environment holds the token's variable and the runner runs an agent run whose output cites a command as evidence, and a check
- **THEN** neither the harness adapter, the check program nor the rerun of the command has the variable in its environment

#### Scenario: No token to give
- **WHEN** f31 run starts with the first workflow and a `forge` section whose token variable is unset or empty
- **THEN** form31 refuses to start, naming the variable and not opening the log

### Requirement: [FRG-005] The token appears in no event or log
The runner SHALL mask the token's value in the log of every invocation: the batches it sends, the output f31 run prints and the full log it stores. It SHALL fail an invocation whose structured output holds the value, with no output in its result. No invocation document, harness invocation or event SHALL hold the value.

#### Scenario: The adapter writes the token to its log
- **WHEN** the forge adapter writes the token's value to its standard error
- **THEN** the log batches, the printed output and the stored full log hold the mask in its place and never the value

#### Scenario: The adapter writes the token in its output
- **WHEN** the forge adapter's structured output holds the token's value
- **THEN** the invocation fails, its result has no output, and the log says that the output held the token without the value

#### Scenario: A run that merges
- **WHEN** f31 run takes a plan through the first workflow to `merged` with the token's variable set
- **THEN** neither the event log's files nor the output f31 printed hold the token's value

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

### Requirement: [FRG-007] The suite holds the adapter to the named token
The suite SHALL give the token only in a variable whose name it chooses anew for each run, and SHALL put other tokens in `GITHUB_TOKEN`, `GH_TOKEN` and gh's stored sign-in. It SHALL fail an adapter that sends the fake any other token, that calls the fake when the variable is empty instead of failing, or that writes the token to its standard output or standard error.

#### Scenario: The stored sign-in of gh
- **WHEN** a fake adapter sends the token of gh's stored sign-in, or of `GITHUB_TOKEN` or `GH_TOKEN`
- **THEN** the token scenario fails

#### Scenario: No token
- **WHEN** the named variable is empty and a fake adapter calls the fake GitHub, or completes the action
- **THEN** the token scenario fails

#### Scenario: The token printed
- **WHEN** a fake adapter writes the token to its standard error
- **THEN** the token scenario fails

### Requirement: [FRG-008] The GitHub adapter in its own repository
The repository form31/adapter-github SHALL hold the GitHub adapter, a program with the process contract of the other adapters whose tests run `RunForge`, and form31.dev SHALL serve its module path, so that a project can build it and name it in its `forge` section.

#### Scenario: The adapter passes the suite
- **WHEN** the tests of form31/adapter-github run `RunForge` with the adapter's executable
- **THEN** every scenario passes
