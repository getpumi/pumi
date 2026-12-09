// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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

// testFailedRead is the variable that names a directory in which the test
// adapter, as the forge adapter, counts its reads of the check results: when
// it is set, the first read reports ci pending, the second names another head
// commit, which the runner fails, and every later one reports ci passed.
const testFailedRead = "PUMI_TEST_FAILED_READ"

// readNumber returns the number of this read of the check results, from 1, of
// a test that sets testFailedRead, or 0 when it is not set, and records the
// read in the variable's directory.
func readNumber() int {
	dir, set := os.LookupEnv(testFailedRead)
	if !set {
		return 0
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		panic(err)
	}
	defer func() { _ = root.Close() }()
	for n := 1; ; n++ {
		name := fmt.Sprint("read-", n)
		if _, err := root.Stat(name); err == nil {
			continue
		}
		if err := root.WriteFile(name, nil, 0o600); err != nil {
			panic(err)
		}
		return n
	}
}

// checkResultsOutput returns the output of the test adapter as the forge
// adapter's read of the check results, ci passed or, on the first read of a
// test that sets testPendingReads, pending, for the head commit of its forge
// action, which it logs to standard error.
func checkResultsOutput(inv *harnessv1alpha1.Invocation) string {
	head := inv.GetForge().GetAction().GetHeadCommit().GetName()
	fmt.Fprintf(os.Stderr, "%sreads the check results of the head commit %s\n", testAdapterPrefix, head)
	result := "RESULT_PASSED"
	switch n := readNumber(); {
	case n == 2:
		return `{"headCommit":"another-commit","results":[]}`
	case n == 1 || firstRead():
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

// headStateOutput returns the output of the test adapter as the forge adapter's
// read of the head state: the head commit, up to date, at the input tree.
func headStateOutput(inv *harnessv1alpha1.Invocation) string {
	return fmt.Sprintf(`{"change":"1","value":{"commit":%q,"tree":%q,"upToDate":true}}`,
		inv.GetForge().GetAction().GetHeadCommit().GetName(), inv.GetInput().GetTree())
}

// firstWorkflowRun is the test adapter in the mode adapterFirstWorkflow: it
// logs whether its environment holds the forge's token, with the SHA-256 of
// its value and the value itself, and completes with the output that takes the
// plan on.
func firstWorkflowRun(inv *harnessv1alpha1.Invocation) int {
	value, held := os.LookupEnv(testForgeVariable)
	sum := sha256.Sum256([]byte(value))
	fmt.Fprintf(os.Stderr, "%sthe %v of %s holds the forge's token %t, sha256 %s, value %s\n",
		testAdapterPrefix, inv.GetComponent().GetKind(), inv.GetOutputSchema().GetMessage(), held, hex.EncodeToString(sum[:]), value)
	logPush(inv)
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
	proof := `"points":[{"point":"The work holds.","outcome":"OUTCOME_PASS","evidence":[{"quote":{"path":"go.mod","firstLine":1,"lastLine":1,"text":"module"}}]}]`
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
	t.Setenv(testKeyEnv, testProviderKey)
	p := fakeProvider(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv(testAdapterMode, adapterFirstWorkflow)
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
	go func() { r.done <- runEmbedded(ctx, c.dir, c.config, r.out, adjust) }()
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
	for name, set := range map[string]bool{"unset": false, "empty": true} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(testForgeVariable, "")
			c := newMergingClone(t, forgeSection(t))
			if !set {
				if err := os.Unsetenv(testForgeVariable); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(t.Context(), commandWait)
			defer cancel()
			var out syncBuffer
			err := execute(ctx, c.dir, []string{"run", "--config", c.config}, &out, &out)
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
	c := newMergingClone(t, "")
	ctx, cancel := context.WithTimeout(t.Context(), commandWait)
	defer cancel()
	var out syncBuffer
	err := execute(ctx, c.dir, []string{"run", "--config", c.config}, &out, &out)
	if err == nil || !strings.Contains(err.Error(), "name a forge adapter in a `forge` section") {
		t.Errorf("pumi run = %v, want an error that says to name a forge adapter in a `forge` section", err)
	}
	c.checkNoLog()
}

// TestARunThatMergesKeepsTheTokenToTheForgeAdapter: pumi run takes a plan
// through the first workflow to merged with the test adapter as the forge
// adapter, which has the token; no agent run or check has the variable, and
// neither the files of the log nor the output of pumi run hold the value.
//
// Verifies: FRG-003, FRG-004, FRG-005, AMG-010
func TestARunThatMergesKeepsTheTokenToTheForgeAdapter(t *testing.T) {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	token := "token-" + hex.EncodeToString(random)
	t.Setenv(testForgeVariable, token)
	c := newMergingClone(t, forgeSection(t))
	r := c.start()
	c.must("add", "--track", "a", "a1")
	c.waitState(r, "a1", "awaiting-approval")
	c.must("approve", "a1")
	c.waitState(r, "a1", "merged")
	r.stop(t)

	checkWhoHeldTheToken(t, r.out.String(), token)
	var merged bool
	for _, e := range ofType(c.log(), events.TypeInvocationResult) {
		var res eventsv1alpha1.InvocationResult
		if err := e.GetProtoData().UnmarshalTo(&res); err != nil {
			t.Fatal(err)
		}
		merged = merged || strings.Contains(res.GetOutput(), `"commit"`)
	}
	if !merged {
		t.Error("the log has no result of the merge")
	}
	checkNoFileHolds(t, filepath.Join(c.dir, ".git", "pumi"), token)
}

// TestARunMergesWithNoPersonButTheOneWhoApproves: pumi run with the first
// workflow takes a plan to merged with the test adapter as its forge adapter,
// with only pumi add and pumi approve, and the log holds the merge.performed of
// the merge commit, whose trailers start with the plan's sign-off and end with
// the five Pumi- trailers. The merge was given the decision that allowed it.
//
// Verifies: AMG-010, AMG-003, AMG-006, AMG-008
func TestARunMergesWithNoPersonButTheOneWhoApproves(t *testing.T) {
	t.Setenv(testForgeVariable, "test-forge-value")
	c := newMergingClone(t, forgeSection(t))
	git(t, c.dir, exec.CommandContext(t.Context(), "git", "config", "user.name", "Test Person"))
	r := c.start()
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
	t.Setenv(testForgeVariable, "test-forge-value")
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
	resolve := resolveMerge(runnerConfig(cfg, nil, blobs, c.dir, t.TempDir(), &out))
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

// TestARunToMergeApprovalPushesWithNoPerson: pumi run with the first workflow
// until merge approval and the test adapter as the forge adapter takes a plan to
// done. Before the plan entered the outside checks it asked the forge adapter
// to push the plan's head commit to pumi/a1, with the title and the body of the
// pull request. The person only adds and approves the plan; pumi status, which
// the test waits with, changes nothing.
//
// Verifies: PUL-006, PUL-002
func TestARunToMergeApprovalPushesWithNoPerson(t *testing.T) {
	t.Setenv(testForgeVariable, "test-forge-value")
	c := newFirstWorkflowClone(t, "until_merge_approval: true", forgeSection(t))
	r := c.start()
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
	want := fmt.Sprintf("pushes to the branch pumi/a1 the head commit %s with the title %q and the body %q", head, "Plan a1", push.GetBody())
	if !strings.Contains(r.out.String(), want) {
		t.Errorf("the forge adapter was not asked for the push: the output does not hold %q:\n%s", want, r.out.String())
	}
}

// TestARunToMergeApprovalReadsTheCheckResultsWithNoPerson: pumi run with the
// first workflow until merge approval, the test adapter as the forge adapter and
// a level that requires the outside check ci takes a plan to done on the results
// that the forge adapter reads, ci pending and then passed. The person only adds
// and approves the plan; pumi status, which the test waits with, changes
// nothing.
//
// Verifies: CIR-008, CIR-001, CIR-003, CIR-004
func TestARunToMergeApprovalReadsTheCheckResultsWithNoPerson(t *testing.T) {
	t.Setenv(testForgeVariable, "test-forge-value")
	t.Setenv(testPendingReads, t.TempDir())
	c := newFirstWorkflowClone(t, "until_merge_approval: true", forgeSection(t))
	r := c.startWith(func(plane *controlplane.Config) {
		plane.Settings.OutsideChecksEnforced = []string{"ci"}
	})
	c.must("add", "--track", "a", "a1")
	c.waitState(r, "a1", "awaiting-approval")
	c.must("approve", "a1")
	c.waitState(r, "a1", "done")
	r.stop(t)

	_, head := c.pushesBeforeTheOutsideChecks()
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

// TestAFailedReadAfterAPendingOneRunsAgain: a read that fails after a read
// that reported ci pending runs again, because reading again while a result is
// pending uses no attempt of the outsideChecks gate (decision 0525), and the
// plan reaches merge approval with no escalation.
//
// Verifies: CIR-001, CIR-004
func TestAFailedReadAfterAPendingOneRunsAgain(t *testing.T) {
	t.Setenv(testForgeVariable, "test-forge-value")
	t.Setenv(testFailedRead, t.TempDir())
	c := newFirstWorkflowClone(t, "until_merge_approval: true", forgeSection(t))
	r := c.startWith(func(plane *controlplane.Config) {
		plane.Settings.OutsideChecksEnforced = []string{"ci"}
		// Two attempts, as Pumi's own profile gives the gate: the entry and
		// the run again of the failed read.
		plane.Settings.MaxAttempts = maps.Clone(plane.Settings.MaxAttempts)
		plane.Settings.MaxAttempts["outsideChecks"] = 2
	})
	c.must("add", "--track", "a", "a1")
	c.waitState(r, "a1", "awaiting-approval")
	r.stop(t)
	if n := len(ofType(c.log(), events.TypeEscalationRaised)); n != 0 {
		t.Errorf("the plan escalated %d times, want never; the output:\n%s", n, r.out.String())
	}
	if n := strings.Count(r.out.String(), "reads the check results of the head commit"); n != 3 {
		t.Errorf("the forge adapter read the check results %d times, want 3", n)
	}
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
	// The forge adapter runs four times: the push, the read of the check
	// results, the read of the head state and the merge.
	if forge != 4 || others == 0 {
		t.Errorf("%d runs of the forge adapter and %d others logged the token, want 4 and some; the output:\n%s", forge, others, out)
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
