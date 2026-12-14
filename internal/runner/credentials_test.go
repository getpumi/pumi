// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// providerValue is the value of a provider's API key in these tests, which
// nothing else holds by chance.
const providerValue = "provider-value-9b2e4d71c0a85f36"

// providerVariables counts the names that providerVariable has made.
var providerVariables atomic.Int64

// providerVariable returns a new name for the variable of a provider's API
// key, so that tests that run in parallel do not share one (decision 0587).
func providerVariable() string {
	return fmt.Sprintf("PUMI_TEST_PROVIDER_VARIABLE_%d", providerVariables.Add(1))
}

// withProviderKey puts a provider's API key, under the variable name, into
// the runner's given environment and names the variable in Credentials, as
// pumi run does for an adapter in the API key mode. The fake adapter in a
// forge token mode logs whether it has the variable.
func (f *fixture) withProviderKey(t *testing.T, name string) {
	t.Helper()
	f.cfg.Environ = append(os.Environ(), name+"="+providerValue)
	f.cfg.Credentials = []string{name}
	setFake(t, fakeForgeVariable, name)
}

// TestNoProcessTheRunnerStartsGetsAProviderAPIKey: the harness adapter, the
// rerun of a judge's evidence, a check program, the forge adapter and the
// runner's git commands all run without the variables of Credentials, which
// hold the provider API keys that only the gateway uses.
//
// Verifies: decision 0232 (the provider API key never reaches the adapter)
func TestNoProcessTheRunnerStartsGetsAProviderAPIKey(t *testing.T) {
	t.Parallel()
	t.Run("an agent run and the rerun of its evidence", agentRunWithAProviderKey)
	t.Run("a check", checkWithAProviderKey)
	t.Run("the forge adapter", forgeAdapterWithAProviderKey)
	t.Run("the runner's git commands", gitWithAProviderKey)
}

// agentRunWithAProviderKey: an agent run and the rerun of its evidence.
func agentRunWithAProviderKey(t *testing.T) {
	t.Parallel()
	variable := providerVariable()
	// printenv exits with status 1 when the variable is not set.
	f := judgeFixture(t, reviewWith(ran("printenv "+variable, 1, "")))
	setFake(t, fakeAdapterMode, forgeTokenMode)
	f.withProviderKey(t, variable)
	f.doc.Capabilities.Commands = []string{"printenv"}
	report := f.runOne(t)
	log := f.service.log()
	if !strings.Contains(log, heldBy(false, "")) {
		t.Errorf("the harness adapter had the provider's variable; the log is\n%s", log)
	}
	check := report.GetResult().GetEvidenceCheck()
	if check.GetCommands() != 1 || len(check.GetProblems()) != 0 {
		t.Errorf("the rerun had the provider's variable: the check is %v; the log is\n%s", check, log)
	}
}

// checkWithAProviderKey: a check.
func checkWithAProviderKey(t *testing.T) {
	t.Parallel()
	f, _ := newCheckFixture(t, forgeTokenMode)
	f.withProviderKey(t, providerVariable())
	f.runOne(t)
	if log := f.service.log(); !strings.Contains(log, heldBy(false, "")) {
		t.Errorf("the check program had the provider's variable; the log is\n%s", log)
	}
}

// forgeAdapterWithAProviderKey: the forge adapter.
func forgeAdapterWithAProviderKey(t *testing.T) {
	t.Parallel()
	f := newFixture(t, forgeTokenMode)
	f.withProviderKey(t, providerVariable())
	// The forge adapter reads no token in this test.
	unset := "PUMI_TEST_UNSET_FORGE_VARIABLE"
	f.cfg.Forge = &Forge{
		Path: copyAdapter(t, "forge-adapter"), SHA256: fakeAdapterHash(t), TokenEnv: unset,
		Repository: "o/r", URL: "http://forge.test",
	}
	f.externalAction()
	f.runOne(t)
	if log := f.service.log(); !strings.Contains(log, heldBy(false, "")) {
		t.Errorf("the forge adapter had the provider's variable; the log is\n%s", log)
	}
}

// gitWithAProviderKey: the runner's git commands.
func gitWithAProviderKey(t *testing.T) {
	t.Parallel()
	const variable = "PUMI_TEST_PROVIDER_GIT_VARIABLE"
	cfg := Config{Environ: append(os.Environ(), variable+"="+providerValue), Credentials: []string{variable}}
	g, err := openRepository(t.Context(), newTestRepo(t).dir, cfg.gitEnviron())
	if err != nil {
		t.Fatal(err)
	}
	// An alias that starts with ! runs in a shell with git's environment.
	got, err := g.run(exec.CommandContext(t.Context(), "git", "-c", "alias.pumienv=!env", "pumienv"), "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	ws := workspaceRepository{work: t.TempDir(), objectFormat: g.objectFormat, env: g.env}
	ws.gitDir = filepath.Join(ws.work, ".git")
	if _, err := ws.run(exec.CommandContext(t.Context(), "git", "init", "--quiet", "--template="), false, nil); err != nil {
		t.Fatal(err)
	}
	inWorkspace, err := ws.run(exec.CommandContext(t.Context(), "git", "-c", "alias.pumienv=!env", "pumienv"), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{"the project's repository": got, "a workspace's repository": inWorkspace} {
		if strings.Contains(out, variable+"=") {
			t.Errorf("a git command on %s has the provider's variable", name)
		}
	}
}

// TestTheLogMasksAProviderAPIKey: an adapter that writes the value of a
// provider's API key to its standard error, having got it some other way,
// leaves only the mask in the batches, in the output that pumi run prints
// and in the stored full log.
//
// Verifies: decision 0232 (the runner masks every credential value it holds)
func TestTheLogMasksAProviderAPIKey(t *testing.T) {
	t.Parallel()
	f := newFixture(t, forgeTokenMode)
	f.withProviderKey(t, providerVariable())
	// The fake logs the value of the variable that fakeForgeVariable names;
	// here that is a fake setting of its own with the key's value.
	setFake(t, "PUMI_TEST_ECHOED_VALUE", providerValue)
	setFake(t, fakeForgeVariable, "PUMI_TEST_ECHOED_VALUE")
	out := &syncBuffer{}
	f.cfg.Output = out
	report := f.runOne(t)
	for name, log := range map[string]string{
		"the batches": f.service.log(), "the output": out.buf.String(), "the stored log": f.blobs.stored()[report.GetResult().GetLogBlobHash()],
	} {
		if strings.Contains(log, providerValue) || !strings.Contains(log, "value "+maskedCredential) {
			t.Errorf("%s: want the mask in place of the key; they are\n%s", name, log)
		}
	}
}
