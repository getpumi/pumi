// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	"getpumi.dev/pumi/internal/controlplane"
	"getpumi.dev/pumi/internal/controlplane/blobstore"
	"getpumi.dev/pumi/internal/kernel/firstworkflow"
	"getpumi.dev/pumi/internal/kernel/refinement"
	"getpumi.dev/pumi/internal/runner"
	"getpumi.dev/pumi/internal/shared"
)

// testForgeVariable is the variable of the forge's token in the forge section
// of the test clones.
const testForgeVariable = "PUMI_TEST_FORGE_VARIABLE"

// adapterFirstWorkflow is the mode of the test adapter in which it is every
// program of a plan on the first workflow: the agents' adapter, the spec and
// checks programs and the forge adapter. Each run logs whether it holds the
// forge's token.
const adapterFirstWorkflow = "first workflow"

// forgeSection returns a forge section, in text format, that names the test
// adapter as the forge adapter, with no wait before a read of the check results.
func forgeSection(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("forge { executable: \"/proc/self/exe\" sha256: %q token_env: %q repository: \"o/r\" check_interval {} }\n", testAdapterHash(t), testForgeVariable)
}

// testPendingReads is the variable that names a directory in which the test
// adapter, as the forge adapter, keeps that it has read the check results once:
// when it is set, the first read reports ci pending, and every later one passed.
const testPendingReads = "PUMI_TEST_PENDING_READS"

// firstRead reports whether this is the first read of the check results of a
// test that sets testPendingReads, and records that it was made.
func firstRead() bool {
	dir, set := os.LookupEnv(testPendingReads)
	if !set {
		return false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		panic(err)
	}
	defer func() { _ = root.Close() }()
	if _, err := root.Stat("read"); err == nil {
		return false
	}
	if err := root.WriteFile("read", nil, 0o600); err != nil {
		panic(err)
	}
	return true
}

// checkResultsOutput returns the output of the test adapter as the forge
// adapter's read of the check results, ci passed or, on the first read of a
// test that sets testPendingReads, pending, for the head commit of its forge
// action, which it logs to standard error.
func checkResultsOutput(inv *harnessv1alpha1.Invocation) string {
	head := inv.GetForge().GetAction().GetHeadCommit().GetName()
	fmt.Fprintf(os.Stderr, "%sreads the check results of the head commit %s\n", testAdapterPrefix, head)
	result := "RESULT_PASSED"
	if firstRead() {
		result = "RESULT_PENDING"
	}
	return fmt.Sprintf(`{"headCommit":%q,"results":[{"check":"ci","commit":%q,"result":%q}]}`, head, head, result)
}

// mergedCommit is the merge commit that the test adapter, as the forge adapter,
// reports.
const mergedCommit = "merge-commit-of-the-test-forge"

// mergeOutput returns the output of the test adapter as the forge adapter's
// merge: a merge commit and the trailers of its merge message.
func mergeOutput(inv *harnessv1alpha1.Invocation) string {
	out, err := protojson.Marshal(&eventsv1alpha1.MergePerformed{
		Commit: mergedCommit, Trailers: shared.Trailers(inv.GetForge().GetAction().GetMergeMessage()),
	})
	if err != nil {
		panic(err)
	}
	return string(out)
}

// The variables of a test whose trunk moved after its plan started: the clone
// that holds the trunk commit on its branch moved, and the trunk commit and its
// tree. The test adapter, as the forge adapter, reads the head state as behind
// until the head commit's parent is the trunk commit, and answers the update by
// fetching the trunk commit into the workspace's repository.
const (
	testTrunkSource = "PUMI_TEST_TRUNK_SOURCE"
	testTrunkCommit = "PUMI_TEST_TRUNK_COMMIT"
	testTrunkTree   = "PUMI_TEST_TRUNK_TREE"
)

// testReviews is the variable that names a directory of the reviews that the
// test adapter, as the forge adapter, reports: first.json holds the reviews, a
// JSON array, of the first read while the plan awaits approval, and after.json
// those of the read after the merge. Every other read reports none.
const testReviews = "PUMI_TEST_REVIEWS"

// reviewsOutput returns the output of the test adapter as the forge adapter's
// read of the reviews, which it logs to standard error. A read with no review
// takes a moment, so that a plan that waits does not read without pause.
func reviewsOutput(inv *harnessv1alpha1.Invocation) string {
	head := inv.GetForge().GetAction().GetHeadCommit().GetName()
	after := strings.Contains(inv.GetInput().GetTask(), "merged pull request")
	fmt.Fprintf(os.Stderr, "%sreads the reviews of the head commit %s\n", testAdapterPrefix, head)
	reviews := scriptedReviews(after)
	if reviews == "[]" {
		time.Sleep(300 * time.Millisecond)
	}
	return fmt.Sprintf(`{"headCommit":%q,"reviews":%s}`, head, reviews)
}

// scriptedReviews returns the reviews that the directory of testReviews holds
// for a read after the merge, when after is set, or for the first read before
// it, and no review otherwise.
func scriptedReviews(after bool) string {
	dir, set := os.LookupEnv(testReviews)
	if !set {
		return "[]"
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		panic(err)
	}
	defer func() { _ = root.Close() }()
	name := "after.json"
	if !after {
		name = "first.json"
		if _, err := root.Stat("first-taken"); err == nil {
			return "[]"
		}
	}
	data, err := root.ReadFile(name)
	if err != nil {
		return "[]"
	}
	if !after {
		if err := root.WriteFile("first-taken", nil, 0o600); err != nil {
			panic(err)
		}
	}
	return string(data)
}

// commentOutput returns the output of the test adapter as the forge adapter's
// comment, whose body it logs to standard error.
func commentOutput(inv *harnessv1alpha1.Invocation) string {
	fmt.Fprintf(os.Stderr, "%sposts the comment %q\n", testAdapterPrefix, inv.GetForge().GetAction().GetBody())
	return `{"id":"1"}`
}

// proposalsOutput returns the output of the test adapter as the harness adapter
// of a run that proposes follow-ups: nothing for each comment that its task
// lists.
func proposalsOutput(inv *harnessv1alpha1.Invocation) string {
	var proposals []string
	for line := range strings.Lines(inv.GetInput().GetTask()) {
		if rest, ok := strings.CutPrefix(line, "### Comment "); ok {
			id, _, _ := strings.Cut(rest, " by ")
			proposals = append(proposals, fmt.Sprintf(`{"comment":%q,"kind":"KIND_NOTHING","reason":"The code is clear."}`, id))
		}
	}
	return `{"proposals":[` + strings.Join(proposals, ",") + `]}`
}

// testPlanWrites is the variable that holds the content that the test adapter,
// in an implementing run, writes to testPlanFile.
const (
	testPlanWrites = "PUMI_TEST_PLAN_WRITES"
	testPlanFile   = "src/shared.txt"
)

// parentOf returns the parent that the text of a commit names.
func parentOf(text string) string {
	_, rest, _ := strings.Cut(text, "\nparent ")
	parent, _, _ := strings.Cut(rest, "\n")
	return parent
}

// headStateOutput returns the output of the test adapter as the forge adapter's
// read of the head state: the head commit at the input tree, up to date, or,
// for a test whose trunk moved, up to date when the head commit's parent is the
// trunk commit.
func headStateOutput(inv *harnessv1alpha1.Invocation) string {
	head := inv.GetForge().GetAction().GetHeadCommit()
	upToDate := true
	if trunk := os.Getenv(testTrunkCommit); trunk != "" {
		upToDate = parentOf(head.GetText()) == trunk
	}
	return fmt.Sprintf(`{"change":"1","value":{"commit":%q,"tree":%q,"upToDate":%t}}`,
		head.GetName(), inv.GetInput().GetTree(), upToDate)
}

// updateOutput returns the output of the test adapter as the forge adapter's
// update: it fetches the trunk commit that the test prepared, with its history,
// into the workspace's repository, and reports it and its tree.
func updateOutput(*harnessv1alpha1.Invocation) string {
	commit := os.Getenv(testTrunkCommit)
	if commit == "" {
		return `{}`
	}
	// The remote is a setting of the environment, so that every argument is constant.
	cmd := exec.CommandContext(context.Background(), "git", "fetch", "--quiet", "--no-tags", "moved", "refs/heads/moved")
	cmd.Env = append(os.Environ(), "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=remote.moved.url", "GIT_CONFIG_VALUE_0="+os.Getenv(testTrunkSource))
	if out, err := cmd.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "%sthe fetch of the trunk failed: %v: %s\n", testAdapterPrefix, err, out)
	}
	fmt.Fprintf(os.Stderr, "%sfetched the trunk commit %s\n", testAdapterPrefix, commit)
	return fmt.Sprintf(`{"trunkCommit":%q,"trunkTree":%q}`, commit, os.Getenv(testTrunkTree))
}

// writesThePlan writes the content that testPlanWrites holds to testPlanFile,
// in the run of an implementing agent.
func writesThePlan(inv *harnessv1alpha1.Invocation) {
	content, set := os.LookupEnv(testPlanWrites)
	if !set || inv.GetOutputSchema().GetMessage() != "pumi.workflow.v1alpha1.ImplementationOutput" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(testPlanFile), 0o750); err != nil {
		panic(err)
	}
	if err := os.WriteFile(testPlanFile, []byte(content), 0o600); err != nil {
		panic(err)
	}
}

// firstWorkflowRun is the test adapter in the mode adapterFirstWorkflow: it
// logs whether its environment holds the forge's token, with the SHA-256 of
// its value and the value itself, makes one model call when the run is an agent
// run, so that the plan's log has tokens, and completes with the output that
// takes the plan on.
func firstWorkflowRun(inv *harnessv1alpha1.Invocation) int {
	value, held := os.LookupEnv(testForgeVariable)
	sum := sha256.Sum256([]byte(value))
	fmt.Fprintf(os.Stderr, "%sthe %v of %s holds the forge's token %t, sha256 %s, value %s\n",
		testAdapterPrefix, inv.GetComponent().GetKind(), inv.GetOutputSchema().GetMessage(), held, hex.EncodeToString(sum[:]), value)
	logPush(inv)
	_, toolErr := exec.LookPath(testToolName)
	fmt.Fprintf(os.Stderr, "%sthe tool %s is found %t\n", testAdapterPrefix, testToolName, toolErr == nil)
	writesThePlan(inv)
	// An agent run calls the model once, so that the log of a plan has tokens for
	// pumi report to sum.
	if isAgentRun(inv) && !callOnce(inv, testOutputTokens) {
		return 9
	}
	// The implementing run of a service that the test holds waits, after its
	// call, until the runner closes its standard input, as a run that Pumi's stop
	// cuts off does (requirement SVC-009).
	if os.Getenv(testHold) != "" && inv.GetOutputSchema().GetMessage() == "pumi.workflow.v1alpha1.ImplementationOutput" {
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		return 0
	}
	return completes(firstWorkflowOutput(inv))
}

// logPush logs to standard error the branch, the head commit, the title and the
// body of inv when it is the forge adapter's push.
func logPush(inv *harnessv1alpha1.Invocation) {
	a := inv.GetForge().GetAction()
	if a.GetKind() != harnessv1alpha1.ForgeAction_KIND_PUSH {
		return
	}
	fmt.Fprintf(os.Stderr, "%spushes to the branch %s the head commit %s with the title %q and the body %q\n",
		testAdapterPrefix, a.GetBranch(), a.GetHeadCommit().GetName(), a.GetTitle(), a.GetBody())
}

// pushOutput returns the output of the test adapter as the forge adapter's
// push.
func pushOutput(inv *harnessv1alpha1.Invocation) string {
	a := inv.GetForge().GetAction()
	return fmt.Sprintf(`{"id":"1","branch":%q,"headCommit":%q}`, a.GetBranch(), a.GetHeadCommit().GetName())
}

// firstWorkflowOutput returns the output of the run of inv that takes its plan
// on.
func firstWorkflowOutput(inv *harnessv1alpha1.Invocation) string {
	tree, base := inv.GetInput().GetTree(), inv.GetInput().GetBaseTree()
	plan, _, _ := strings.Cut(inv.GetInvocation(), "/")
	proof := `"points":[{"point":"The work holds.","outcome":"OUTCOME_PASS","evidence":[{"quote":{"path":"go.mod","unit":"1"}}]}]`
	switch inv.GetOutputSchema().GetMessage() {
	case "pumi.workflow.v1alpha1.NarrativesCheckOutput":
		return fmt.Sprintf(`{"narrativesValid":{"tree":%q,"specAdapterVersion":"1","value":true},"changeNarrative":"A narrative."}`, tree)
	case "pumi.workflow.v1alpha1.PlanningOutput":
		return `{"plan":"Build it.","declaredPaths":["internal/**"]}`
	case "pumi.workflow.v1alpha1.SpecCheckOutput":
		return fmt.Sprintf(`{"specValid":{"tree":%q,"specAdapterVersion":"1","value":true},"changeNarrative":"A narrative."}`, tree)
	case "pumi.workflow.v1alpha1.PlanReviewOutput":
		return `{"verdict":"VERDICT_PASS","reason":"The plan serves the narrative.",` + proof + `}`
	case "pumi.workflow.v1alpha1.CheckingOutput":
		if head := inv.GetInput().GetHeadCommit(); head != nil {
			return fmt.Sprintf(`{"dcoSigned":{"headCommit":%q,"value":true}}`, head.GetName())
		}
		return fmt.Sprintf(`{"verifyPassed":{"tree":%q,"gateVersion":"1","value":true},"pathsProtected":{"baseTree":%q,"headTree":%q},"pathsOutside":{"plan":%q,"baseTree":%q,"headTree":%q}}`,
			tree, base, tree, plan, base, tree)
	case "pumi.workflow.v1alpha1.CoverageReport":
		return `{}`
	case "pumi.events.v1alpha1.VerdictRecorded":
		return `{"verdict":"VERDICT_PASS","reason":"The tree does what the change says.",` + proof + `}`
	case "pumi.events.v1alpha1.MergePerformed":
		return mergeOutput(inv)
	case "pumi.facts.v1alpha1.HeadState":
		return headStateOutput(inv)
	case "pumi.forge.v1alpha1.MergeStatus":
		return fmt.Sprintf(`{"merged":true,"commit":%q}`, mergedCommit)
	case "pumi.forge.v1alpha1.PullRequest":
		return pushOutput(inv)
	case "pumi.forge.v1alpha1.CheckResults":
		return checkResultsOutput(inv)
	case "pumi.forge.v1alpha1.Update":
		return updateOutput(inv)
	case "pumi.forge.v1alpha1.Reviews":
		return reviewsOutput(inv)
	case "pumi.forge.v1alpha1.CommentPosted":
		return commentOutput(inv)
	case "pumi.workflow.v1alpha1.FollowUpProposals":
		return proposalsOutput(inv)
	}
	return `{"summary":"Implemented the plan."}`
}

// newMergingClone returns a clone whose configuration file names the first
// workflow, which merges, with the test adapter as every program of it and
// forge as its forge section, which may be empty.
func newMergingClone(t *testing.T, forge string) *commandClone {
	t.Helper()
	return newFirstWorkflowClone(t, "", forge)
}

// newFirstWorkflowClone is newMergingClone with first as the first_workflow of
// the configuration file, such as "until_merge_approval: true".
func newFirstWorkflowClone(t *testing.T, first, forge string) *commandClone {
	t.Helper()
	setenv(t, testKeyEnv, testProviderKey)
	p := fakeProvider(t)
	setenv(t, testAdapterMode, adapterFirstWorkflow)
	dir := newClone(t)
	git(t, dir, exec.CommandContext(t.Context(), "git", "config", "user.email", testPerson))
	// The judges quote go.mod.
	writeFile(t, dir, "go.mod", "module example.com/x\n")
	git(t, dir, exec.CommandContext(t.Context(), "git", "add", "--all"))
	git(t, dir, exec.CommandContext(t.Context(), "git", "commit", "--quiet", "--message=module"))
	wf, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	refinementWf, err := refinement.Load()
	if err != nil {
		t.Fatal(err)
	}
	var grants strings.Builder
	for _, role := range workflowModelRoles(wf, refinementWf) {
		grants.WriteString(grantEntry(role, gatewayCapabilities))
	}
	programs := ""
	for _, name := range []string{"spec", "checks"} {
		programs += fmt.Sprintf("checks { key: %q value { executable: \"/proc/self/exe\" sha256: %q } }\n", name, testAdapterHash(t))
	}
	// Each gate needs its maxAttempts, or its decision denies (decision 0143).
	var attempts strings.Builder
	for _, gate := range []string{"door", "spec", "planReview", "ambiguity", "scope", "budgets", "conformance", "dco", "outsideChecks", "mergeApproval", "merge", "in-doubt"} {
		fmt.Fprintf(&attempts, "max_attempts { key: %q value: 1 } ", gate)
	}
	config := filepath.Join(t.TempDir(), "pumi.txtpb")
	writeFile(t, filepath.Dir(config), filepath.Base(config), fmt.Sprintf(`# The configuration of a clone of the first workflow.
first_workflow { %s }
trunk: "main"
base {
  component { name: "test-adapter" version: "1" }
  input { repo: "case" }
  capabilities { network { access: ACCESS_GATEWAY } }
  budget { seconds: 600 cost_microdollars: 5000000 }
}
project { name: "case" archive_step: ARCHIVE_STEP_OFF }
settings { parallelism: 1 %s}
models { %s default_role { adapter: %q model: %q } }
%s%s%s`, first, attempts.String(), adapterEntry(t, testAdapterName, "/proc/self/exe", apiKeyMode), testAdapterName, testModel, programs, grants.String(), forge))
	return &commandClone{t: t, dir: dir, config: config, provider: p}
}

// startWith starts pumi run as start does, with the control plane's
// configuration changed by adjust.
func (c *commandClone) startWith(adjust func(*controlplane.Config)) *running {
	c.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{out: &syncBuffer{}, cancel: cancel, done: make(chan error, 1)}
	go func() { r.done <- runEmbedded(ctx, c.environ(), c.dir, c.config, r.out, adjust) }()
	c.t.Cleanup(func() { r.stop(c.t) })
	c.waitServed(r)
	return r
}

// checkNoLog fails the test when the clone has an event log.
func (c *commandClone) checkNoLog() {
	c.t.Helper()
	if _, err := os.Stat(filepath.Join(c.dir, ".git", "pumi")); !os.IsNotExist(err) {
		c.t.Errorf("the clone has a pumi directory (%v), want no log opened", err)
	}
}

// TestPumiRunNeedsTheForgesToken: pumi run with the first workflow refuses to
// start, naming the variable and opening no log, when the variable of the
// forge's token is unset or empty.
//
// Verifies: FRG-004
func TestPumiRunNeedsTheForgesToken(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]bool{"unset": false, "empty": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			setenv(t, testForgeVariable, "")
			c := newMergingClone(t, forgeSection(t))
			if !set {
				unsetenv(t, testForgeVariable)
			}
			ctx, cancel := context.WithTimeout(t.Context(), commandWait)
			defer cancel()
			var out syncBuffer
			err := execute(ctx, c.environ(), c.dir, []string{"run", "--config", c.config}, &out, &out)
			if err == nil || !strings.Contains(err.Error(), testForgeVariable) {
				t.Errorf("pumi run = %v, want an error that names %s", err, testForgeVariable)
			}
			c.checkNoLog()
		})
	}
}

// TestPumiRunRefusesAWorkflowThatMergesWithNoForge: pumi run with the first
// workflow and no forge section refuses to start, before it opens the log,
// and says to name a forge adapter.
//
// Verifies: FRG-002
func TestPumiRunRefusesAWorkflowThatMergesWithNoForge(t *testing.T) {
	t.Parallel()
	c := newMergingClone(t, "")
	ctx, cancel := context.WithTimeout(t.Context(), commandWait)
	defer cancel()
	var out syncBuffer
	err := execute(ctx, c.environ(), c.dir, []string{"run", "--config", c.config}, &out, &out)
	if err == nil || !strings.Contains(err.Error(), "name a forge adapter in a `forge` section") {
		t.Errorf("pumi run = %v, want an error that says to name a forge adapter in a `forge` section", err)
	}
	c.checkNoLog()
}

// TestARunMergesWithNoPersonButTheOneWhoApproves: pumi run with the first
// workflow takes a plan to merged with the test adapter as its forge adapter,
// with only pumi add and pumi approve, and the log holds the merge.performed of
// the merge commit, whose trailers start with the plan's sign-off and end with
// the five Pumi- trailers. The merge was given the decision that allowed it.
// Only the forge adapter had the token: no agent run or check had the
// variable, and neither the files of the log nor the output of pumi run hold
// the value. Git's trace of every git process of the run records neither
// credential's variable, and that of each git command that pumi run runs itself
// records the variable that holds no credential; the traces of other git
// processes, such as a wrapper on the PATH or an adapter's, are checked only for
// the credentials. This is the one proof, on the whole flow, that pumi run's git
// commands get the environment of the runner's list; the rule is proved alone
// for each helper and for the configuration's clone in clone_test.go.
//
// It takes several seconds, because pumi run takes the plan through every
// state of the first workflow; it is the one test of that flow to merged, and
// the rules of the first workflow are proved alone in the kernel, the runner
// and the control plane (decisions 0582 and 0586).
//
// Verifies: AMG-010, AMG-003, AMG-006, AMG-008, FRG-003, FRG-004, FRG-005, CST-003
func TestARunMergesWithNoPersonButTheOneWhoApproves(t *testing.T) {
	t.Parallel()
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	token := "token-" + hex.EncodeToString(random)
	setenv(t, testForgeVariable, token)
	// A variable that holds no credential must reach every git command of pumi
	// run, and git's trace of each command records it, and records neither
	// credential's variable (requirement CST-003).
	traces := t.TempDir()
	setenv(t, testOtherVariable, testOtherValue)
	c := newMergingClone(t, forgeSection(t))
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "config", "user.name", "Test Person"))
	// Only pumi run traces: the other commands of the test have no
	// configuration file, so they know no credential and run git in the
	// environment as they were given it.
	traced := c.environ()
	traced.vars = append(traced.vars, "GIT_TRACE2_EVENT="+traces,
		"GIT_TRACE2_ENV_VARS="+strings.Join([]string{testForgeVariable, testKeyEnv, testOtherVariable}, ","))
	r := c.startIn(traced)
	c.must("add", "--track", "a", "--signoff", "a1")
	c.waitState(r, "a1", "awaiting-approval")
	c.must("approve", "a1")
	c.waitState(r, "a1", "merged")
	r.stop(t)

	performed := ofType(c.log(), events.TypeMergePerformed)
	if len(performed) != 1 {
		t.Fatalf("the log has %d merge.performed, want 1; the output:\n%s", len(performed), r.out.String())
	}
	merged := dataOf(t, performed[0], &eventsv1alpha1.MergePerformed{})
	if merged.GetCommit() != mergedCommit {
		t.Errorf("merge.performed names %q, want %q", merged.GetCommit(), mergedCommit)
	}
	var keys []string
	values := map[string]string{}
	for _, trailer := range merged.GetTrailers() {
		keys = append(keys, trailer.GetKey())
		values[trailer.GetKey()] = trailer.GetValue()
	}
	want := []string{"Signed-off-by", "Reviewed-by", "Pumi-Decision", "Pumi-Tree", "Pumi-Log-Head", "Pumi-Mode", "Pumi-Kernel"}
	if !slices.Equal(keys, want) {
		t.Fatalf("merge.performed has the trailers %q, want %q", keys, want)
	}
	if values["Reviewed-by"] != testPerson || values["Pumi-Mode"] != "enforced" || values["Pumi-Kernel"] == "" {
		t.Errorf("the trailers are %v", values)
	}
	checkTheDecisionOfTheMerge(t, c.log(), values)
	checkWhoHeldTheToken(t, r.out.String(), token)
	checkNoFileHolds(t, filepath.Join(c.dir, ".git", "pumi"), token)
	checkPumisGitCommands(t, traces, []string{testForgeVariable, testKeyEnv})
}

// testOtherVariable is a variable that holds no credential, and testOtherValue
// its value, in TestARunMergesWithNoPersonButTheOneWhoApproves.
const (
	testOtherVariable = "PUMI_TEST_OTHER_VARIABLE"
	testOtherValue    = "other-value-4e8c1d27"
)

// pumisGitCommands are the git commands that pumi run runs itself on the way to
// merged, each as the start of its arguments: it finds the log's directory,
// reads the person's identity, reads the committer date of the parent of each
// plan's head commit and writes the commit.
var pumisGitCommands = []string{
	"rev-parse --path-format=absolute --git-common-dir", "config --get user.email", "cat-file --batch", "hash-object",
}

// readTrace returns the git command that the trace data of one git process
// is of, without the name of git, and the variables that it records with their
// values.
func readTrace(data []byte) (command string, recorded map[string]string) {
	recorded = map[string]string{}
	for line := range strings.Lines(string(data)) {
		var event struct {
			Event, Param, Value string
			Argv                []string
		}
		if json.Unmarshal([]byte(line), &event) != nil {
			continue
		}
		switch {
		case event.Event == "start" && len(event.Argv) > 0:
			command = strings.Join(event.Argv[1:], " ")
		case event.Event == "def_param":
			recorded[event.Param] = event.Value
		}
	}
	return command, recorded
}

// checkRecorded fails the test when the trace of the git command records any of
// the variables credentials, and, for a command that the list commands names,
// unless it records testOtherVariable with its value.
func checkRecorded(t *testing.T, command string, recorded map[string]string, credentials, commands []string) {
	t.Helper()
	for _, name := range credentials {
		if _, held := recorded[name]; held {
			t.Errorf("the trace of git %q records the credential's variable %s", command, name)
		}
	}
	if !slices.ContainsFunc(commands, func(c string) bool { return strings.HasPrefix(command, c) }) {
		return
	}
	if got, ok := recorded[testOtherVariable]; !ok || got != testOtherValue {
		t.Errorf("the trace of git %q records %s as %q (%t), want %q", command, testOtherVariable, got, ok, testOtherValue)
	}
}

// checkPumisGitCommands reads the trace of each git process that wrote one in
// dir, with GIT_TRACE2_EVENT, for a test of pumi run, and checks them with
// checkGitTraces against pumisGitCommands.
func checkPumisGitCommands(t *testing.T, dir string, credentials []string) {
	t.Helper()
	checkGitTraces(t, dir, credentials, pumisGitCommands)
}

// checkGitTraces reads the trace of each git process that wrote one in dir, with
// GIT_TRACE2_EVENT, and fails the test unless the traces hold each of the git
// commands in commands, each of them records the variable testOtherVariable
// with its value, and no trace at all records any of the variables credentials.
// Any other git process, such as a wrapper on the PATH or an adapter's, is
// checked only for the credentials: it need not have the other variable. Git's
// trace records each variable that GIT_TRACE2_ENV_VARS names and the process
// has, as a def_param event, and its command line in the start event.
func checkGitTraces(t *testing.T, dir string, credentials, commands []string) {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	for _, entry := range entries {
		data, err := root.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		command, recorded := readTrace(data)
		seen = append(seen, command)
		checkRecorded(t, command, recorded, credentials, commands)
	}
	for _, want := range commands {
		if !slices.ContainsFunc(seen, func(c string) bool { return strings.HasPrefix(c, want) }) {
			t.Errorf("no trace holds the git command %q; the traces hold %q", want, seen)
		}
	}
}

// checkTheDecisionOfTheMerge fails the test unless the merge's forge action in
// the log evs holds the decision.made that the trailers name, an allow of the
// merge with the trailers' log head.
func checkTheDecisionOfTheMerge(t *testing.T, evs []*cloudeventsv1.CloudEvent, trailers map[string]string) {
	t.Helper()
	var published cloudeventsv1.CloudEvent
	for _, e := range ofType(evs, events.TypeInvocationRequested) {
		doc, err := events.Document(dataOf(t, e, &eventsv1alpha1.InvocationRequested{}))
		if err != nil {
			t.Fatal(err)
		}
		if a := doc.GetForgeAction(); a.GetKind() == harnessv1alpha1.ForgeAction_KIND_MERGE {
			if err := protojson.Unmarshal([]byte(a.GetDecision()), &published); err != nil {
				t.Fatalf("the merge's decision does not parse: %v", err)
			}
		}
	}
	made := dataOf(t, &published, &eventsv1alpha1.DecisionMade{})
	if published.GetId() != trailers["Pumi-Decision"] || made.GetAction() != "merge" ||
		made.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_ALLOW || made.GetLogHead() != trailers["Pumi-Log-Head"] ||
		made.GetPolicySetDigest() == "" || len(made.GetBasis().GetFacts()) == 0 {
		t.Errorf("the merge publishes %v with %v, want the allow of the merge that the trailers %v name", &published, made, trailers)
	}
}

// TestPumiRunsResolveAsksTheForgeAdapter: the Resolve that pumi run gives the
// kernel asks the forge adapter of the configuration for the merge status of a
// merge in doubt, and returns whether it merged and the merge commit.
//
// Verifies: AMG-009
func TestPumiRunsResolveAsksTheForgeAdapter(t *testing.T) {
	t.Parallel()
	setenv(t, testForgeVariable, "test-forge-value")
	c := newMergingClone(t, forgeSection(t))
	cfg, err := readConfig(c.config)
	if err != nil {
		t.Fatal(err)
	}
	wf, err := cfg.workflow()
	if err != nil {
		t.Fatal(err)
	}
	refinementWf, err := refinement.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := resolveRoles(cfg, wf, refinementWf); err != nil {
		t.Fatal(err)
	}
	blobs, err := blobstore.OpenLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blobs.Close() }()
	var out syncBuffer
	rcfg := runnerConfig(cfg, nil, blobs, c.dir, t.TempDir(), &out)
	rcfg.Environ = c.environ().vars
	resolve := resolveMerge(rcfg)
	happened, commit, err := resolve(t.Context(), &runnerv1alpha1.Invocation{
		Invocation: "a1/9", IdempotencyKey: "a1/9",
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_EXTERNAL_ACTION},
		Input:         &harnessv1alpha1.Input{Repo: "case", Tree: gitOutput(t, c.dir, exec.CommandContext(t.Context(), "git", "rev-parse", "main^{tree}"))},
		Role:          harnessv1alpha1.Role_ROLE_AGENT,
		OutputMessage: "pumi.events.v1alpha1.MergePerformed",
		ForgeAction: &harnessv1alpha1.ForgeAction{
			Kind: harnessv1alpha1.ForgeAction_KIND_MERGE, HeadCommit: &harnessv1alpha1.Commit{Name: "c"}, Trunk: "main",
		},
	})
	if err != nil || !happened || commit != mergedCommit {
		t.Errorf("Resolve = %v, %q, %v; want true and %q; the output:\n%s", happened, commit, err, mergedCommit, out.buf.String())
	}
}

// TestPumiRunsResolveAsksOnlyAboutAMerge: the Resolve that pumi run gives the
// kernel refuses an external action that is not a merge, without starting the
// forge adapter, because a merge is the only one the kernel asks about.
//
// Verifies: AMG-009
func TestPumiRunsResolveAsksOnlyAboutAMerge(t *testing.T) {
	t.Parallel()
	resolve := resolveMerge(runner.Config{})
	happened, commit, err := resolve(t.Context(), &runnerv1alpha1.Invocation{
		Invocation:  "a1/9",
		Component:   &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_EXTERNAL_ACTION},
		ForgeAction: &harnessv1alpha1.ForgeAction{Kind: harnessv1alpha1.ForgeAction_KIND_PUSH},
	})
	if err == nil || happened || commit != "" || !strings.Contains(err.Error(), "cannot say whether the action KIND_PUSH") {
		t.Errorf("Resolve of a push = %v, %q, %v; want the error that it is no merge", happened, commit, err)
	}
}

// TestARunToMergeApprovalPushesAndReadsTheCheckResultsWithNoPerson: pumi run
// with the first workflow until merge approval, the test adapter as the forge
// adapter and a level that requires the outside check ci takes a plan to done
// on the results that the forge adapter reads, ci pending and then passed.
// Before the plan entered the outside checks it asked the forge adapter to
// push the plan's head commit to pumi/a1, with the title and the body of the
// pull request. The person only adds and approves the plan; pumi status, which
// the test waits with, changes nothing.
//
// It takes several seconds, because pumi run takes the plan through the first
// workflow to done; it is the one test of that flow, and its rules are proved
// alone in the kernel, the runner and the control plane (decisions 0582 and
// 0586).
//
// Verifies: CIR-008, CIR-001, CIR-003, CIR-004, PUL-006, PUL-002
func TestARunToMergeApprovalPushesAndReadsTheCheckResultsWithNoPerson(t *testing.T) {
	t.Parallel()
	setenv(t, testForgeVariable, "test-forge-value")
	setenv(t, testPendingReads, t.TempDir())
	c := newFirstWorkflowClone(t, "until_merge_approval: true", forgeSection(t))
	r := c.startWith(func(plane *controlplane.Config) {
		plane.Settings.OutsideChecksEnforced = []string{"ci"}
	})
	c.must("add", "--track", "a", "a1")
	c.waitState(r, "a1", "awaiting-approval")
	c.must("approve", "a1")
	c.waitState(r, "a1", "done")
	r.stop(t)

	pushes, head := c.pushesBeforeTheOutsideChecks()
	if len(pushes) != 1 {
		t.Fatalf("the log has %d pushes before the outside checks, want 1; the output:\n%s", len(pushes), r.out.String())
	}
	push := pushes[0]
	if push.GetBranch() != "pumi/a1" || push.GetTitle() != "Plan a1" ||
		!strings.HasPrefix(push.GetBody(), "Implemented the plan.\n\n## Merge commit message\n\n```\nPlan a1\n\n") {
		t.Errorf("the push is %v, want the branch pumi/a1, the title Plan a1 and the implementation's summary", push)
	}
	if head == "" || push.GetHeadCommit().GetName() != head {
		t.Errorf("the push has the head commit %q, want the plan's head commit %q, which the DCO check had", push.GetHeadCommit().GetName(), head)
	}
	pushed := fmt.Sprintf("pushes to the branch pumi/a1 the head commit %s with the title %q and the body %q", head, "Plan a1", push.GetBody())
	if !strings.Contains(r.out.String(), pushed) {
		t.Errorf("the forge adapter was not asked for the push: the output does not hold %q:\n%s", pushed, r.out.String())
	}
	var got []string
	for _, e := range ofType(c.log(), events.TypeCheckIngested) {
		check := dataOf(t, e, &eventsv1alpha1.CheckIngested{})
		got = append(got, fmt.Sprintf("%s %s %s %v", e.GetSource(), check.GetCheck(), check.GetCommit(), check.GetResult()))
	}
	want := []string{"/runner ci " + head + " RESULT_PENDING", "/runner ci " + head + " RESULT_PASSED"}
	if head == "" || !slices.Equal(got, want) {
		t.Errorf("the log holds the check results %q, want %q; the output:\n%s", got, want, r.out.String())
	}
	if line := "reads the check results of the head commit " + head; strings.Count(r.out.String(), line) != 2 {
		t.Errorf("the forge adapter did not read the head commit twice: the output does not hold %q twice:\n%s", line, r.out.String())
	}
	if n := len(ofType(c.log(), events.TypeEscalationRaised)); n != 0 {
		t.Errorf("the plan escalated %d times, want never", n)
	}
}

// reviewsSection returns a forge section like forgeSection's that maps the
// forge login octo to the test's person, with the check interval.
func reviewsSection(t *testing.T, interval string) string {
	t.Helper()
	return strings.Replace(forgeSection(t), "check_interval {}",
		fmt.Sprintf("check_interval { %s } reviewers { key: \"octo\" value: %q }", interval, testPerson), 1)
}

// implementingTask returns the task of the clone's last implementing run, or
// "" before one holds want.
func (c *commandClone) waitImplementingTask(r *running, want ...string) {
	c.t.Helper()
	deadline := time.Now().Add(commandWait)
	for {
		for _, doc := range c.requestedDocuments() {
			task := doc.GetInput().GetTask()
			if doc.GetOutputMessage() != "pumi.workflow.v1alpha1.ImplementationOutput" {
				continue
			}
			if !slices.ContainsFunc(want, func(w string) bool { return !strings.Contains(task, w) }) {
				return
			}
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("no implementing run has a task that holds %q; the output of pumi run:\n%s", want, r.out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestARunSendsWorkBackAndPostsTheFollowUps: pumi run with the first workflow
// sends a plan whose first read of the reviews reports a review that requests
// changes back to implementing, and after pumi approve of its next tree takes
// it through the merge and the proposals for the other comments to merged, with
// only pumi add and pumi approve.
//
// It takes several seconds, because pumi run takes the plan through the first
// workflow twice, before and after the review sends it back, with the fake
// adapters as processes. It is the one test of that flow to merged through pumi
// run; the rules of the reviews are proved alone in the kernel, the runner and
// the control plane (decisions 0582 and 0586).
//
// Verifies: RVW-013, RVW-001
func TestARunSendsWorkBackAndPostsTheFollowUps(t *testing.T) {
	t.Parallel()
	setenv(t, testForgeVariable, "test-forge-value")
	dir := t.TempDir()
	setenv(t, testReviews, dir)
	requested := `{"id":"r1","login":"octo","state":"STATE_CHANGES_REQUESTED","body":"Split this",` +
		`"comments":[{"id":"c1","path":"a.go","line":12,"lines":"x := 1","body":"Too long","author":"octo"}]}`
	writeFile(t, dir, "first.json", "["+requested+"]")
	writeFile(t, dir, "after.json", "["+requested+`,{"id":"r2","login":"ana","state":"STATE_COMMENTED","body":"Maybe document it"}]`)
	c := newMergingClone(t, reviewsSection(t, ""))
	r := c.start()
	c.must("add", "--track", "a", "a1")
	c.waitImplementingTask(r, "## Rejections", "Split this", "a.go", "line 12", "x := 1", "Too long")
	c.waitFired(r, "awaiting-approval", 2)
	c.waitState(r, "a1", "awaiting-approval")
	c.must("approve", "a1")
	c.waitState(r, "a1", "merged")
	r.stop(t)

	log := c.log()
	rejections := 0
	for _, e := range ofType(log, events.TypeApprovalRecorded) {
		if dataOf(t, e, &eventsv1alpha1.ApprovalRecorded{}).GetAnswer() == eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED {
			rejections++
		}
	}
	if rejections != 1 || len(ofType(log, events.TypeMergePerformed)) != 1 {
		t.Errorf("the log has %d rejections and %d merges, want 1 and 1", rejections, len(ofType(log, events.TypeMergePerformed)))
	}
	var bodies []string
	for _, doc := range c.requestedDocuments() {
		if a := doc.GetForgeAction(); a.GetKind() == harnessv1alpha1.ForgeAction_KIND_COMMENT {
			bodies = append(bodies, a.GetBody())
		}
	}
	if len(bodies) != 1 || !strings.Contains(bodies[0], "Maybe document it") || !strings.Contains(bodies[0], "The code is clear.") ||
		strings.Contains(bodies[0], "Split this") {
		t.Errorf("the comment actions have the bodies %q, want one with the proposal for the comment", bodies)
	}
}

// TestAPersonRejectsAndAsksForAReadNow: with a check interval of one hour, pumi
// reject sends the plan back with the comment, and in awaiting-approval again
// pumi read-reviews starts the read before the hour. The check results are read
// after the same interval, so pumi run takes the plan to awaiting-approval with
// no interval and is started again with the hour. It takes several seconds,
// because it starts pumi run four times and runs the plan through the first
// workflow to awaiting-approval twice: the rule of each step is proved alone
// elsewhere, and this test proves that the steps work together across the
// restarts (decisions 0582 and 0586).
//
// Verifies: RVW-002, RVW-006, RVW-013
func TestAPersonRejectsAndAsksForAReadNow(t *testing.T) {
	t.Parallel()
	setenv(t, testForgeVariable, "test-forge-value")
	c := newMergingClone(t, reviewsSection(t, ""))
	hourly := func(on bool) {
		t.Helper()
		data, err := os.ReadFile(c.config)
		if err != nil {
			t.Fatal(err)
		}
		from, to := "check_interval {  }", "check_interval { seconds: 3600 }"
		if !on {
			from, to = to, from
		}
		writeFile(t, filepath.Dir(c.config), filepath.Base(c.config), strings.Replace(string(data), from, to, 1))
	}

	r := c.start()
	c.must("add", "--track", "a", "a1")
	c.waitState(r, "a1", "awaiting-approval")
	r.stop(t)
	hourly(true)
	r = c.start()
	c.must("reject", "a1", "Name the error")
	c.waitImplementingTask(r, "## Rejections", "Name the error", testPerson)
	r.stop(t)
	hourly(false)
	r = c.start()
	c.waitFired(r, "awaiting-approval", 2)
	r.stop(t)
	hourly(true)
	// The runner learns of pumi read-reviews from a heartbeat's response, and
	// sends a heartbeat each third of the lease's timeout; a short timeout
	// keeps the test from waiting ten seconds for it (decision 0583).
	r = c.startWith(func(plane *controlplane.Config) { plane.LeaseTimeout = shortLease })
	time.Sleep(time.Second)
	reads := func() int { return strings.Count(r.out.String(), "reads the reviews of the head commit") }
	if n := reads(); n != 0 {
		t.Fatalf("pumi run read the reviews %d times within the hour, want none", n)
	}
	c.must("read-reviews", "a1")
	deadline := time.Now().Add(commandWait)
	for reads() == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("no read of the reviews started; the output of pumi run:\n%s", r.out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	r.stop(t)
}

// pushesBeforeTheOutsideChecks returns the pushes that the clone's log
// requests before a plan first enters outside-checks, and the head commit that
// the DCO check was given.
func (c *commandClone) pushesBeforeTheOutsideChecks() (pushes []*harnessv1alpha1.ForgeAction, head string) {
	c.t.Helper()
	for _, e := range c.log() {
		switch e.GetType() {
		case events.TypeTransitionFired:
			if dataOf(c.t, e, &eventsv1alpha1.TransitionFired{}).GetToState() == "outside-checks" {
				return pushes, head
			}
		case events.TypeInvocationRequested:
			doc, err := events.Document(dataOf(c.t, e, &eventsv1alpha1.InvocationRequested{}))
			if err != nil {
				c.t.Fatal(err)
			}
			if commit := doc.GetInput().GetHeadCommit(); commit != nil {
				head = commit.GetName()
			}
			if a := doc.GetForgeAction(); a.GetKind() == harnessv1alpha1.ForgeAction_KIND_PUSH {
				pushes = append(pushes, a)
			}
		}
	}
	c.t.Fatal("the plan never entered outside-checks")
	return nil, ""
}

// checkWhoHeldTheToken fails the test unless the output of pumi run shows that
// the forge adapter had the token, that no other run did, and holds the mask
// in place of the value.
func checkWhoHeldTheToken(t *testing.T, out, token string) {
	t.Helper()
	sum := sha256.Sum256([]byte(token))
	var forge, others int
	for line := range strings.Lines(out) {
		if !strings.Contains(line, "holds the forge's token") {
			continue
		}
		switch {
		case !strings.Contains(line, "KIND_EXTERNAL_ACTION"):
			others++
			if !strings.Contains(line, "holds the forge's token false") {
				t.Errorf("a run that is not the forge adapter's had the token: %s", line)
			}
		case strings.Contains(line, "true, sha256 "+hex.EncodeToString(sum[:])+", value [masked]"):
			forge++
		default:
			t.Errorf("the forge adapter did not have the token, or its value is not masked: %s", line)
		}
	}
	// The forge adapter runs at least six times: the push, the read of the
	// check results, a read of the reviews, the read of the head state, the
	// merge and the read of the comments.
	if forge < 6 || others == 0 {
		t.Errorf("%d runs of the forge adapter and %d others logged the token, want 6 or more and some; the output:\n%s", forge, others, out)
	}
	if strings.Contains(out, token) {
		t.Error("the output of pumi run holds the token")
	}
}

// checkNoFileHolds fails the test when a regular file below dir holds value,
// or when there is none.
func checkNoFileHolds(t *testing.T, dir, value string) {
	t.Helper()
	root := os.DirFS(dir)
	read := 0
	err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		data, err := fs.ReadFile(root, path)
		if err != nil {
			return err
		}
		read++
		if strings.Contains(string(data), value) {
			t.Errorf("the file %s of the log's directory holds the token", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read == 0 {
		t.Errorf("%s holds no file", dir)
	}
}

// moveTheTrunk makes a commit on the branch moved of the clone, on the commit
// that the clone's main is at, with files, and leaves main where it was, as the
// trunk moving after the plan started does. The test adapter, as the forge
// adapter, takes that commit as the trunk's head.
func (c *commandClone) moveTheTrunk(files map[string]string) {
	c.t.Helper()
	git(c.t, c.dir, exec.CommandContext(c.t.Context(), "git", "checkout", "--quiet", "-b", "moved"))
	for name, content := range files {
		writeFile(c.t, c.dir, name, content)
	}
	git(c.t, c.dir, exec.CommandContext(c.t.Context(), "git", "add", "--all"))
	git(c.t, c.dir, exec.CommandContext(c.t.Context(), "git", "commit", "--quiet", "--message=the trunk moves"))
	commit := gitOutput(c.t, c.dir, exec.CommandContext(c.t.Context(), "git", "rev-parse", "HEAD"))
	tree := gitOutput(c.t, c.dir, exec.CommandContext(c.t.Context(), "git", "rev-parse", "HEAD^{tree}"))
	git(c.t, c.dir, exec.CommandContext(c.t.Context(), "git", "checkout", "--quiet", "main"))
	setenv(c.t, testTrunkSource, c.dir)
	setenv(c.t, testTrunkCommit, commit)
	setenv(c.t, testTrunkTree, tree)
}

// waitFired waits until the log has n transitions into state.
func (c *commandClone) waitFired(r *running, state string, n int) {
	c.t.Helper()
	deadline := time.Now().Add(commandWait)
	for {
		got := 0
		for _, e := range ofType(c.log(), events.TypeTransitionFired) {
			if dataOf(c.t, e, &eventsv1alpha1.TransitionFired{}).GetToState() == state {
				got++
			}
		}
		if got >= n {
			return
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("the log has %d transitions into %s after %s, want %d; the output of pumi run:\n%s", got, state, commandWait, n, r.out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// requestedDocuments returns the documents of the invocations that the log
// requests, in order.
func (c *commandClone) requestedDocuments() []*runnerv1alpha1.Invocation {
	c.t.Helper()
	var docs []*runnerv1alpha1.Invocation
	for _, e := range ofType(c.log(), events.TypeInvocationRequested) {
		doc, err := events.Document(dataOf(c.t, e, &eventsv1alpha1.InvocationRequested{}))
		if err != nil {
			c.t.Fatal(err)
		}
		docs = append(docs, doc)
	}
	return docs
}

// TestARunBringsAnApprovedPlanUpToDateAndMergesItAfterASecondApproval: the
// trunk moved after the plan started, so the head state read after the first
// approval reports the head behind. pumi run takes the plan through updating,
// the checks and awaiting approval again, waits there for a second pumi
// approve, and merges the new head commit, whose parent is the trunk commit and
// whose tree holds the trunk's change, with only pumi add and pumi approve.
//
// It takes several seconds, because pumi run takes the plan through the first
// workflow twice, before and after the update, with the fake adapters as
// processes. It is the one test of the update to merged through pumi run; the
// update's rules are proved alone in the kernel, the first workflow and the
// runner (decisions 0582 and 0586).
//
// Verifies: UPD-010, UPD-007, UPD-004, UPD-005
func TestARunBringsAnApprovedPlanUpToDateAndMergesItAfterASecondApproval(t *testing.T) {
	t.Parallel()
	setenv(t, testForgeVariable, "test-forge-value")
	c := newMergingClone(t, forgeSection(t))
	c.moveTheTrunk(map[string]string{"trunk.txt": "the trunk's change\n"})
	r := c.start()
	c.must("add", "--track", "a", "a1")
	c.waitState(r, "a1", "awaiting-approval")
	c.must("approve", "a1")
	c.waitFired(r, "updating", 1)
	c.waitFired(r, "awaiting-approval", 2)
	if row := c.waitState(r, "a1", "awaiting-approval"); row.state != "awaiting-approval" {
		t.Fatalf("the plan is in %s, want awaiting-approval", row.state)
	}
	// The plan waits for a second approval: it does not merge on the first.
	time.Sleep(200 * time.Millisecond)
	if row := c.status("--config", c.config)["a1"]; row.state != "awaiting-approval" {
		t.Fatalf("the plan is in %s after the update, want awaiting-approval until a second pumi approve", row.state)
	}
	c.must("approve", "a1")
	c.waitState(r, "a1", "merged")
	r.stop(t)

	trunk := getenv(t, testTrunkCommit)
	var pushes, merges []*harnessv1alpha1.ForgeAction
	for _, doc := range c.requestedDocuments() {
		switch a := doc.GetForgeAction(); a.GetKind() {
		case harnessv1alpha1.ForgeAction_KIND_PUSH:
			pushes = append(pushes, a)
		case harnessv1alpha1.ForgeAction_KIND_MERGE:
			merges = append(merges, a)
		case harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS, harnessv1alpha1.ForgeAction_KIND_HEAD_STATE,
			harnessv1alpha1.ForgeAction_KIND_MERGE_STATUS, harnessv1alpha1.ForgeAction_KIND_UPDATE,
			harnessv1alpha1.ForgeAction_KIND_REVIEWS, harnessv1alpha1.ForgeAction_KIND_COMMENT, harnessv1alpha1.ForgeAction_KIND_UNSPECIFIED:
		}
	}
	if len(pushes) != 2 || len(merges) != 1 {
		t.Fatalf("the log holds %d pushes and %d merges, want 2 and 1", len(pushes), len(merges))
	}
	if got := parentOf(pushes[0].GetHeadCommit().GetText()); got == trunk {
		t.Errorf("the first push is of a head commit whose parent is the trunk commit %s", trunk)
	}
	if got := parentOf(pushes[1].GetHeadCommit().GetText()); got != trunk {
		t.Errorf("the second push is of a head commit whose parent is %s, want the trunk commit %s", got, trunk)
	}
	if merges[0].GetHeadCommit().GetName() != pushes[1].GetHeadCommit().GetName() {
		t.Errorf("the merge is of the head commit %s, want the second push's, %s", merges[0].GetHeadCommit().GetName(), pushes[1].GetHeadCommit().GetName())
	}
	tree, _, _ := strings.Cut(strings.TrimPrefix(merges[0].GetHeadCommit().GetText(), "tree "), "\n")
	show := exec.CommandContext(t.Context(), "git", "cat-file", "--batch")
	show.Stdin = strings.NewReader(tree + ":trunk.txt\n")
	if _, content, _ := strings.Cut(gitOutput(t, c.dir, show), "\n"); content != "the trunk's change\n" {
		t.Errorf("trunk.txt of the merged tree holds %q, want the trunk's change", content)
	}
	if performed := ofType(c.log(), events.TypeMergePerformed); len(performed) != 1 {
		t.Errorf("the log has %d merge.performed, want 1", len(performed))
	}
}

// TestARunWhoseUpdateConflictsGoesBackToImplementing: the trunk commit changed
// the same line of a file as the plan, so the update lists the file as
// conflicting and the plan goes back to implementing, whose task names it.
//
// It takes a few seconds, because pumi run takes the plan through the first
// workflow to the update, with the fake adapters as processes. It is the one
// test that the conflict the runner finds reaches the task of the next run
// through pumi run; the conflict's rules are proved alone in the runner, the
// kernel and the first workflow (decisions 0582 and 0586).
//
// Verifies: UPD-010, UPD-006
func TestARunWhoseUpdateConflictsGoesBackToImplementing(t *testing.T) {
	t.Parallel()
	setenv(t, testForgeVariable, "test-forge-value")
	c := newMergingClone(t, forgeSection(t)).withWritePaths()
	writeFile(t, c.dir, testPlanFile, "one\ntwo\nthree\n")
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "add", "--all"))
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "commit", "--quiet", "--message=shared"))
	c.moveTheTrunk(map[string]string{testPlanFile: "one\ntrunk\nthree\n"})
	setenv(t, testPlanWrites, "one\nplan\nthree\n")
	r := c.start()
	c.must("add", "--track", "a", "a1")
	c.waitState(r, "a1", "awaiting-approval")
	c.must("approve", "a1")
	c.waitFired(r, "updating", 1)
	deadline := time.Now().Add(commandWait)
	for {
		for _, doc := range c.requestedDocuments() {
			task := doc.GetInput().GetTask()
			if doc.GetOutputMessage() == "pumi.workflow.v1alpha1.ImplementationOutput" &&
				strings.Contains(task, "## The merge of the trunk's conflicts") && strings.Contains(task, "`"+testPlanFile+"`") {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no implementing run after the update has a task that names %s; the output of pumi run:\n%s", testPlanFile, r.out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}
