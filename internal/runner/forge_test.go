// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

// fakeForgeVariable is the fake's setting that names the variable of the
// forge's token of its test. Each test has a variable of its own, so that a
// test that runs in parallel does not see another's token (decision 0587).
const fakeForgeVariable = "FORM31_FAKE_ADAPTER_TOKEN_VARIABLE"

// tokenVariables counts the variables that tokenVariable has made.
var tokenVariables atomic.Int64

// tokenVariable returns the variable of the forge's token of the test t, made
// the first time, and gives its name to the fake. The token is in the
// environment that the test gives the runner, never in the test process's own.
func tokenVariable(t *testing.T) string {
	t.Helper()
	s := settingsOf(t)
	s.mu.Lock()
	name, made := s.values[fakeForgeVariable]
	s.mu.Unlock()
	if made {
		return name
	}
	name = fmt.Sprintf("FORM31_TEST_FORGE_VARIABLE_%d", tokenVariables.Add(1))
	setFake(t, fakeForgeVariable, name)
	return name
}

// forgeValue is its value, which nothing else holds by chance.
const forgeValue = "forge-value-6c1f0b9e2a7d4455"

// The modes of the fake adapter that look at the forge's token: it logs
// whether its environment holds the variable, and its value, and completes
// with an output that does not hold the token, or one that does.
const (
	forgeTokenMode   = "forge token"
	forgeLeakMode    = "forge token in output"
	forgeRefusedMode = "forge token in a refusal"
	forgeFileMode    = "forge token in an output file's path"
)

// forgeReadMode is the mode of the fake forge adapter that reads the check
// results: it logs when it started and completes with the output that
// fakeAdapterOutput holds.
const forgeReadMode = "forge read"

// startedAt starts the line in which the fake forge adapter logs when it
// started, in nanoseconds since the Unix epoch.
const startedAt = fakeAdapterPrefix + "started at "

// forgeModes acts in the modes of the forge adapter's tests and reports
// whether mode is one of them.
func forgeModes(mode string, inv *harnessv1alpha1.Invocation, done string) (int, bool) {
	if mode == forgeUpdateMode {
		fetchTrunk()
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: os.Getenv(fakeAdapterOutput)}), true
	}
	if mode == forgeReadMode {
		fmt.Fprintf(os.Stderr, "%s%d\n", startedAt, time.Now().UnixNano())
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: os.Getenv(fakeAdapterOutput)}), true
	}
	if mode != forgeTokenMode && mode != forgeLeakMode && mode != forgeRefusedMode && mode != forgeFileMode {
		return 0, false
	}
	value, set := os.LookupEnv(os.Getenv(fakeForgeVariable))
	sum := sha256.Sum256([]byte(value))
	fmt.Fprintf(os.Stderr, "%sholds the token's variable %t, sha256 %s, value %s\n", fakeAdapterPrefix, set, hex.EncodeToString(sum[:]), value)
	output := done
	switch inv.GetComponent().GetKind() {
	case harnessv1alpha1.Component_KIND_EXTERNAL_ACTION:
		commit := "c0ffee"
		if mode == forgeLeakMode {
			commit = value
		}
		output = `{"commit":"` + commit + `"}`
	case harnessv1alpha1.Component_KIND_CHECK:
		output = specCheckOutput
	case harnessv1alpha1.Component_KIND_AGENT_RUN:
		if out := os.Getenv(fakeAdapterOutput); out != "" {
			output = out
		}
	case harnessv1alpha1.Component_KIND_UNSPECIFIED:
	}
	res := &harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: output}
	switch mode {
	case forgeRefusedMode:
		res.Refusals = []*harnessv1alpha1.Refusal{{
			Tool: harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS, Asked: &harnessv1alpha1.Refusal_Command{Command: "curl -H 'Authorization: Bearer " + value + "'"},
		}}
	case forgeFileMode:
		res.OutputFiles = []string{"out/" + value + ".txt"}
	}
	return result(res), true
}

// heldBy is what the fake adapter logs about the token's variable.
func heldBy(set bool, value string) string {
	sum := sha256.Sum256([]byte(value))
	return fmt.Sprintf("%sholds the token's variable %t, sha256 %s", fakeAdapterPrefix, set, hex.EncodeToString(sum[:]))
}

// forgeSection returns the forge section of the configuration of every test:
// the adapter at path, whose token is in variable.
func forgeSection(t *testing.T, path, variable string) *Forge {
	t.Helper()
	return &Forge{Path: path, SHA256: fakeAdapterHash(t), TokenEnv: variable, Repository: "o/r", URL: "http://forge.test"}
}

// withForgeAt gives the fixture the forge adapter at path, and puts the token
// in the runner's environment, Config.Environ, under variable.
func (f *fixture) withForgeAt(t *testing.T, path, variable string) {
	t.Helper()
	f.cfg.Forge = forgeSection(t, path, variable)
	f.cfg.Environ = append(f.cfg.environ(), variable+"="+forgeValue)
}

// withForge gives the fixture a forge adapter, a copy of the test binary,
// puts the token in the runner's environment and returns the adapter's path.
func (f *fixture) withForge(t *testing.T) string {
	t.Helper()
	adapter := copyAdapter(t, "forge-adapter")
	f.withForgeAt(t, adapter, tokenVariable(t))
	return adapter
}

// externalAction makes the fixture's invocation the merge, an external action.
func (f *fixture) externalAction() {
	doc := f.service.claim.Invocation
	doc.Component = &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_EXTERNAL_ACTION, Name: "forge"}
	doc.OutputMessage = "form31.events.v1alpha1.MergePerformed"
	doc.ModelRole = ""
	doc.ForgeAction = &harnessv1alpha1.ForgeAction{
		Kind: harnessv1alpha1.ForgeAction_KIND_MERGE, HeadCommit: &harnessv1alpha1.Commit{Name: "c"}, Trunk: "main",
	}
}

// TestAnExternalActionStartsTheForgeAdapter: the runner starts the forge
// adapter for an external action, not the harness adapter, names it in the
// log with its path and SHA-256 and gives it the forge and the action.
//
// The adapter is started as its configured path, though the runner starts a
// copy of it.
//
// Verifies: FRG-003, FRG-001, CST-001
func TestAnExternalActionStartsTheForgeAdapter(t *testing.T) {
	t.Parallel()
	f := newFixture(t, forgeTokenMode)
	adapter := f.withForge(t)
	f.externalAction()
	report := f.runOne(t)
	log := f.service.log()
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Fatalf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), log)
	}
	if got := startedPath(t, log); got != adapter {
		t.Errorf("the runner started %s, want the forge adapter %s", got, adapter)
	}
	want := runnerPrefix + "the forge adapter (" + adapter + ", SHA-256 " + fakeAdapterHash(t) + ") runs the invocation plan-1/1"
	if !strings.Contains(log, want) {
		t.Errorf("the log does not hold %q; it is\n%s", want, log)
	}
	forge := sentInvocation(t, log).GetForge()
	if forge.GetRepository() != "o/r" || forge.GetUrl() != "http://forge.test" || forge.GetTokenEnv() != tokenVariable(t) ||
		forge.GetAction().GetKind() != harnessv1alpha1.ForgeAction_KIND_MERGE {
		t.Errorf("the forge adapter got the forge %v", forge)
	}
}

// TestTheHarnessInvocationOfACommentCarriesTheBody: the forge adapter of a
// comment gets the action, the head commit and the body.
//
// Verifies: FRG-001
func TestTheHarnessInvocationOfACommentCarriesTheBody(t *testing.T) {
	t.Parallel()
	f := newFixture(t, forgeTokenMode)
	f.withForge(t)
	f.externalAction()
	f.doc.ForgeAction.Kind, f.doc.ForgeAction.Body = harnessv1alpha1.ForgeAction_KIND_COMMENT, "b"
	f.runOne(t)
	action := sentInvocation(t, f.service.log()).GetForge().GetAction()
	if action.GetKind() != harnessv1alpha1.ForgeAction_KIND_COMMENT || action.GetHeadCommit().GetName() != "c" || action.GetBody() != "b" {
		t.Errorf("the forge adapter got the action %v", action)
	}
}

// TestAForgeAdapterThatIsNotThePinnedOneOrNoneIsNotStarted:an external action
// fails, with the reason in the log, without a start, when the forge adapter
// has another SHA-256 than the configured one or there is none.
//
// Verifies: FRG-003, CST-001
func TestAForgeAdapterThatIsNotThePinnedOneOrNoneIsNotStarted(t *testing.T) {
	t.Parallel()
	pinned := strings.Repeat("0", 64)
	for name, tc := range map[string]struct {
		change func(*Config)
		want   []string
	}{
		"another SHA-256": {func(c *Config) { c.Forge.SHA256 = pinned }, []string{"forge adapter", pinned}},
		"none":            {func(c *Config) { c.Forge = nil }, []string{"no forge adapter"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, forgeTokenMode)
			f.withForge(t)
			tc.change(&f.cfg)
			f.externalAction()
			report := f.runOne(t)
			if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
				t.Errorf("the outcome is %v, want failed", report.GetOutcome())
			}
			for _, want := range tc.want {
				if log := f.service.log(); !strings.Contains(log, want) {
					t.Errorf("the log does not hold %q; it is\n%s", want, log)
				}
			}
			f.checkNotStarted(t)
		})
	}
}

// TestAnExternalActionWithNoHeadCommitIsNotStarted: the runner fails an
// external action whose forge action names no head commit without starting
// the forge adapter, since the forge would act on whatever the branch holds
// (decision 0009; forge-adapter FRG-003).
//
// Verifies: FRG-003
func TestAnExternalActionWithNoHeadCommitIsNotStarted(t *testing.T) {
	t.Parallel()
	for name, head := range map[string]*harnessv1alpha1.Commit{
		"no head commit":         nil,
		"a head commit, no name": {Text: "tree t"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, forgeTokenMode)
			f.withForge(t)
			f.externalAction()
			f.service.claim.Invocation.ForgeAction.HeadCommit = head
			report := f.runOne(t)
			if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
				t.Errorf("the outcome is %v, want failed", report.GetOutcome())
			}
			if log := f.service.log(); !strings.Contains(log, "no head commit") {
				t.Errorf("the log does not say that the action has no head commit; it is\n%s", log)
			}
			f.checkNotStarted(t)
		})
	}
}

// TestABadForgeAdapterIsRefused: the runner refuses a configuration with a
// forge adapter whose path is not absolute or whose SHA-256 is malformed,
// before it claims anything.
//
// Verifies: FRG-003
func TestABadForgeAdapterIsRefused(t *testing.T) {
	t.Parallel()
	for name, forge := range map[string]Forge{
		"relative path": {Path: "forge", SHA256: strings.Repeat("a", 64)},
		"bad hash":      {Path: "/opt/forge", SHA256: "ABC"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, forgeTokenMode)
			f.cfg.Forge = &forge
			ran, err := RunOne(t.Context(), f.cfg)
			if err == nil || !strings.Contains(err.Error(), "forge adapter") {
				t.Errorf("RunOne = %v, %v; want an error that names the forge adapter", ran, err)
			}
			if f.service.claim == nil {
				t.Error("the runner claimed the invocation, want no claim")
			}
		})
	}
}

// TestTheLogMasksATokenOnlyTheGivenEnvironmentHolds: the runner masks the token
// that its given environment, Config.Environ, holds, though the test process's
// own environment holds none. Which process gets the token is the table of
// TestEachCredentialReachesOnlyTheProcessesItIsFor.
//
// Verifies: FRG-005
func TestTheLogMasksATokenOnlyTheGivenEnvironmentHolds(t *testing.T) {
	t.Parallel()
	const variable, value = "FORM31_TEST_GIVEN_FORGE_VARIABLE", "given-forge-token"
	f := newFixture(t, forgeTokenMode)
	f.withForge(t)
	f.cfg.Forge.TokenEnv = variable
	setFake(t, fakeForgeVariable, variable)
	f.cfg.Environ = append(f.cfg.Environ, variable+"="+value)
	f.externalAction()
	f.runOne(t)
	if log := f.service.log(); strings.Contains(log, value) || !strings.Contains(log, "value "+maskedCredential) {
		t.Errorf("the log does not mask the given environment's token; it is\n%s", log)
	}
}

// TestTheLogMasksTheToken: a forge adapter that writes the token to its
// standard error leaves only the mask in the batches, in the output that form31
// run prints and in the stored full log.
//
// Verifies: FRG-005, CST-002
func TestTheLogMasksTheToken(t *testing.T) {
	t.Parallel()
	f := newFixture(t, forgeTokenMode)
	f.withForge(t)
	f.externalAction()
	out := &syncBuffer{}
	f.cfg.Output = out
	report := f.runOne(t)
	for name, log := range map[string]string{
		"the batches": f.service.log(), "the output": out.buf.String(), "the stored log": f.blobs.stored()[report.GetResult().GetLogBlobHash()],
	} {
		if strings.Contains(log, forgeValue) || !strings.Contains(log, "value "+maskedCredential) {
			t.Errorf("%s: want the mask in place of the token; they are\n%s", name, log)
		}
	}
}

// TestAnOutputThatHoldsTheTokenFails: an invocation whose structured output
// holds the token fails with no output in its result, and the log says so
// without the value.
//
// Verifies: FRG-005, CST-004
func TestAnOutputThatHoldsTheTokenFails(t *testing.T) {
	t.Parallel()
	f := newFixture(t, forgeLeakMode)
	f.withForge(t)
	f.externalAction()
	report := f.runOne(t)
	log := f.service.log()
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED || report.GetResult().GetOutput() != "" {
		t.Errorf("the outcome is %v with the output %q, want failed with none; the log is\n%s",
			report.GetOutcome(), report.GetResult().GetOutput(), log)
	}
	if !strings.Contains(log, "the structured output holds the forge's token") || strings.Contains(log, forgeValue) {
		t.Errorf("the log does not say that the output held the token, or holds it; it is\n%s", log)
	}
}

// TestAnAgentRunWhoseOutputHoldsTheTokenFails: the token is refused in the
// output of every invocation, not only the forge adapter's, which an agent
// could have read elsewhere.
//
// Verifies: FRG-005, CST-004
func TestAnAgentRunWhoseOutputHoldsTheTokenFails(t *testing.T) {
	t.Parallel()
	f := newFixture(t, forgeTokenMode)
	setFake(t, fakeAdapterOutput, `{"summary":"`+forgeValue+`"}`)
	f.withForge(t)
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED || report.GetResult().GetOutput() != "" {
		t.Errorf("the outcome is %v with the output %q, want failed with none; the log is\n%s",
			report.GetOutcome(), report.GetResult().GetOutput(), f.service.log())
	}
}

// TestARefusalThatHoldsTheTokenIsMasked: a refusal of the forge adapter whose
// command holds the token reaches the result with the mask in place of the
// value.
//
// Verifies: FRG-005
func TestARefusalThatHoldsTheTokenIsMasked(t *testing.T) {
	t.Parallel()
	f := newFixture(t, forgeRefusedMode)
	f.withForge(t)
	f.externalAction()
	report := f.runOne(t)
	refusals := report.GetResult().GetRefusals()
	if len(refusals) != 1 {
		t.Fatalf("the result has the refusals %v, want one; the log is\n%s", refusals, f.service.log())
	}
	if got := refusals[0].GetCommand(); strings.Contains(got, forgeValue) || !strings.Contains(got, maskedCredential) {
		t.Errorf("the refusal's command is %q, want the mask in place of the token", got)
	}
}

// TestAnOutputFileWhosePathHoldsTheTokenFails: a forge adapter that names an
// output file whose path holds the token fails with no output files.
//
// Verifies: FRG-005, CST-004
func TestAnOutputFileWhosePathHoldsTheTokenFails(t *testing.T) {
	t.Parallel()
	f := newFixture(t, forgeFileMode)
	f.withForge(t)
	f.externalAction()
	report := f.runOne(t)
	log := f.service.log()
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED || len(report.GetResult().GetOutputFiles()) != 0 {
		t.Errorf("the outcome is %v with the output files %v, want failed with none; the log is\n%s",
			report.GetOutcome(), report.GetResult().GetOutputFiles(), log)
	}
	if !strings.Contains(log, "the path of an output file holds the forge's token") || strings.Contains(log, forgeValue) {
		t.Errorf("the log does not say that an output file's path held the token, or holds it; it is\n%s", log)
	}
}
