// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package conformance is the adapter conformance suite (decision 0244). An
// adapter's tests call Run with the adapter's executable and a small piece
// of the adapter's own code, Adapter.Turn, that turns each step of a
// scenario into its harness's tool calls. The suite then plays the runner:
// it makes a workspace with one commit of the input, starts the adapter in
// it, writes the harness invocation as one line on its standard input and
// reads the lines of its standard output (decisions 0158 and 0252). It also
// serves a fake provider, for Anthropic's Messages API or OpenAI's
// Responses API, which scripts the model's side of every call, so no call
// reaches a real provider.
//
// The scenarios are written without any harness in mind. They check the
// process contract (the result, the exit status, the output schema and
// stopping when standard input closes); that each item of the capability
// list is refused when the list leaves it out (paths, commands, network
// and kinds of tool), with path rules anchored to the workspace (regime
// PEX-007) and commands with assignments (decision 0248); that a run with
// only the read kind of tool reads a file of the workspace and runs nothing
// that changes it (SEE-001, SEE-002, decision 0440); that the adapter
// runs where its harness's nested-session guard would see a session (regime
// PEX-042); the token and model of every call; the usage on the sign-in
// path (decision 0241); and the limit status and the refusals (decision
// 0249) where the adapter says its harness reports them.
//
// Each scenario is a subtest of Run, named after the scenario, so that an
// adapter's tests can run one with go test -run.
//
// A metrics adapter, a check program that measures the files of its
// workspace and reports each measured unit (decision 0103, metrics MTR-002),
// runs RunMetrics instead, with its executable, sample files, the files among
// them it says it measures and the metrics it reports. RunMetrics starts the
// adapter as the runner starts a check, with a harness invocation of a check
// in the gate role whose output schema is form31.metrics.v1alpha1.Report, and
// has three scenarios, each a subtest: the shape of the report (a completed
// result for the input tree, the adapter's name and version, sorted files
// each once, at least one unit, and for each unit a listed file, a name, a
// line from 1 and a value from 0 for exactly the adapter's metrics), the
// unchanged workspace, and the files measured, exactly the files the adapter
// says it measures. The suite assumes no language.
//
// A forge adapter, which does the repository work of the external actions
// (form31.harness.v1alpha1.ForgeAction), runs RunForge instead, with its
// executable. RunForge starts the adapter as the runner starts an external
// action, against a fake GitHub that it starts: a git remote at
// <url>/<owner>/<repo>.git and the part of GitHub's REST API that the actions
// need at <url>/api/v3, so an adapter that is given a URL uses those, as for
// GitHub Enterprise Server. It has a scenario for each action, forge-push,
// forge-check-results, forge-head-state, forge-merge,
// forge-merge-head-moved, forge-merge-status, forge-update, forge-reviews and
// forge-comment. forge-reviews wants every review of the pull request, with its
// state, body and line comments and the text of the lines they name, and
// forge-comment one comment with the body on the pull request of the head
// commit, also when the action runs again. forge-update
// moves the fake's trunk by two commits and wants the adapter to report the
// trunk's head commit and its tree, to leave that commit, its history back to
// the head commit's parent and their objects in the workspace's repository, and
// to change no branch or pull request of the forge (trunk-update UPD-002 and
// UPD-009). forge-merge wants the head
// commit's tree on the trunk with the merge message, in a squash commit or a
// merge commit, and the decision of the action, byte for byte, as the note of
// that commit in refs/notes/form31, pushed to the forge (approved-merge AMG-006
// and AMG-007). forge-push and forge-merge give the action a start of the
// trunk check and run on a fake forge with no refs/form31/start, where they want
// the adapter to create it at that commit, and on one that has it at another
// commit, where they want it left as it is (trunk-check TRK-008 and TRK-010).
// It also has forge-token, which holds
// the adapter to the token of the variable that the invocation names: it
// gives other tokens in GITHUB_TOKEN, GH_TOKEN and gh's stored sign-in, and
// fails an adapter that sends one of them, that calls the forge or completes
// with the variable empty, or that writes the token to its standard output or
// standard error (forge-adapter FRG-006 and FRG-007).
package conformance
