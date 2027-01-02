// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

// providerValue is the value of a provider's API key in these tests, which
// nothing else holds by chance.
const providerValue = "provider-value-9b2e4d71c0a85f36"

// otherValue is the value of a variable that holds no credential.
const otherValue = "other-value-3d7a15c8e2f94b60"

// providerVariables counts the names that providerVariable has made.
var providerVariables atomic.Int64

// providerVariable returns a new name for the variable of a provider's API
// key, so that tests that run in parallel do not share one (decision 0587).
func providerVariable() string {
	return fmt.Sprintf("FORM31_TEST_PROVIDER_VARIABLE_%d", providerVariables.Add(1))
}

// withProviderKey gives the runner the environment of the test process as it
// is now, with two providers' API keys added: one under the variable name,
// which the fake adapter in a forge token mode logs whether it has, and one
// under a second name, which the fake must not have either. It names both
// variables in CredentialVariables, as f31 run does for two adapters on the
// API key path. A test that also has a forge calls withForge first, which sets
// the token's variable in the test process.
func (f *fixture) withProviderKey(t *testing.T, name string) {
	t.Helper()
	second := providerVariable()
	f.cfg.Environ = append(f.cfg.environ(), second+"="+providerValue, name+"="+providerValue)
	f.cfg.CredentialVariables = []string{second, name}
	setFake(t, fakeForgeVariable, name)
}

// credentialVariables are the variables of one cell of the table of
// TestEachCredentialReachesOnlyTheProcessesItIsFor.
type credentialVariables struct{ provider, secondProvider, forge, other string }

// newCredentialVariables returns names that no other test shares.
func newCredentialVariables() credentialVariables {
	return credentialVariables{providerVariable(), providerVariable(), providerVariable(), providerVariable()}
}

// with gives the fixture a runner whose environment holds the variables: two
// providers' API keys, which are credentials of no process, the forge's token,
// a credential of the forge adapter alone, and a variable that holds no
// credential. The forge adapter is the test binary, which is as good as a copy
// where no test needs a path of its own.
func (f *fixture) with(t *testing.T, v credentialVariables) {
	t.Helper()
	f.withForgeAt(t, "/proc/self/exe", v.forge)
	f.cfg.Environ = append(f.cfg.Environ, v.provider+"="+providerValue, v.secondProvider+"="+providerValue, v.other+"="+otherValue)
	f.cfg.CredentialVariables = []string{v.provider, v.secondProvider}
}

// credentialRow is a variable of the runner's environment and the processes
// that it reaches.
type credentialRow struct {
	name string
	// of picks the row's variable and its value of a cell's variables.
	of func(credentialVariables) (variable, value string)
	// harness, rerun, check, forge and git say whether the harness adapter of
	// an agent run, the rerun of a command that its output cites, a check
	// program, the forge adapter of an external action and the runner's git
	// commands get the variable.
	harness, rerun, check, forge, git bool
}

// holds returns what the fake adapter logs about a variable that its process
// has or has not.
func holds(has bool, value string) string {
	if !has {
		value = ""
	}
	return heldBy(has, value)
}

// TestEachCredentialReachesOnlyTheProcessesItIsFor: a provider API key reaches
// no process the runner starts, the forge's token only the forge adapter, and
// a variable that holds no credential every one.
//
// Verifies: CST-002
func TestEachCredentialReachesOnlyTheProcessesItIsFor(t *testing.T) {
	t.Parallel()
	for _, row := range []credentialRow{
		{name: "a provider API key", of: func(v credentialVariables) (string, string) { return v.provider, providerValue }},
		{name: "a second provider API key", of: func(v credentialVariables) (string, string) { return v.secondProvider, providerValue }},
		{name: "the forge's token", of: func(v credentialVariables) (string, string) { return v.forge, forgeValue }, forge: true},
		{
			name: "a variable that holds no credential", of: func(v credentialVariables) (string, string) { return v.other, otherValue },
			harness: true, rerun: true, check: true, forge: true, git: true,
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			for _, process := range []struct {
				name  string
				check func(*testing.T)
			}{
				{"an agent run and the rerun of its command", row.agentRun},
				{"a check", row.checkProgram},
				{"an external action", row.externalAction},
				{"the runner's git commands", row.gitCommands},
			} {
				t.Run(process.name, func(t *testing.T) {
					t.Parallel()
					process.check(t)
				})
			}
		})
	}
}

// agentRun checks the harness adapter of an agent run whose output cites a
// command that prints the variable, and the rerun of the command.
func (row credentialRow) agentRun(t *testing.T) {
	t.Helper()
	v := newCredentialVariables()
	variable, value := row.of(v)
	// printenv exits with status 1 when the variable is not set.
	status := int32(1)
	if row.rerun {
		status = 0
	}
	f := judgeFixture(t, reviewWith(ran("printenv "+variable, status, "")))
	setFake(t, fakeAdapterMode, forgeTokenMode)
	f.with(t, v)
	setFake(t, fakeForgeVariable, variable)
	f.doc.Capabilities.Commands = []string{"printenv"}
	report := f.runOne(t)
	log := f.service.log()
	if want := holds(row.harness, value); !strings.Contains(log, want) {
		t.Errorf("the harness adapter: want %q; the log is\n%s", want, log)
	}
	if check := report.GetResult().GetEvidenceCheck(); check.GetCommands() != 1 || len(check.GetProblems()) != 0 {
		t.Errorf("the rerun did not %s the variable: the check is %v; the log is\n%s", map[bool]string{true: "have", false: "lack"}[row.rerun], check, log)
	}
}

// checkProgram checks a check program.
func (row credentialRow) checkProgram(t *testing.T) {
	t.Helper()
	v := newCredentialVariables()
	variable, value := row.of(v)
	f, _ := newCheckFixture(t, forgeTokenMode)
	f.with(t, v)
	setFake(t, fakeForgeVariable, variable)
	f.runOne(t)
	if log, want := f.service.log(), holds(row.check, value); !strings.Contains(log, want) {
		t.Errorf("the check program: want %q; the log is\n%s", want, log)
	}
}

// externalAction checks the forge adapter of an external action.
func (row credentialRow) externalAction(t *testing.T) {
	t.Helper()
	v := newCredentialVariables()
	variable, value := row.of(v)
	f := newFixture(t, forgeTokenMode)
	f.with(t, v)
	setFake(t, fakeForgeVariable, variable)
	f.externalAction()
	f.runOne(t)
	if log, want := f.service.log(), holds(row.forge, value); !strings.Contains(log, want) {
		t.Errorf("the forge adapter: want %q; the log is\n%s", want, log)
	}
}

// gitCommands checks the git commands that the runner runs on the project's
// repository and on a workspace's.
func (row credentialRow) gitCommands(t *testing.T) {
	t.Helper()
	v := newCredentialVariables()
	variable, _ := row.of(v)
	var f fixture
	f.with(t, v)
	g, err := openRepository(t.Context(), newTestRepo(t).dir, f.cfg.GitEnviron())
	if err != nil {
		t.Fatal(err)
	}
	// An alias that starts with ! runs in a shell with git's environment.
	got, err := g.run(exec.CommandContext(t.Context(), "git", "-c", "alias.form31env=!env", "form31env"), "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	ws := workspaceRepository{work: t.TempDir(), objectFormat: g.objectFormat, env: g.env}
	ws.gitDir = filepath.Join(ws.work, ".git")
	if _, err := ws.run(exec.CommandContext(t.Context(), "git", "init", "--quiet", "--template="), false, nil); err != nil {
		t.Fatal(err)
	}
	inWorkspace, err := ws.run(exec.CommandContext(t.Context(), "git", "-c", "alias.form31env=!env", "form31env"), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{"the project's repository": got, "a workspace's repository": inWorkspace} {
		if !strings.Contains(out, "PATH=") {
			t.Fatalf("the git alias on %s printed no environment: %q", name, out)
		}
		// The check is on the variable's name: other tests in this process put
		// their values into the process's environment under their own names.
		has := slices.ContainsFunc(strings.Split(out, "\n"), func(line string) bool { return strings.HasPrefix(line, variable+"=") })
		if has != row.git {
			t.Errorf("a git command on %s: has the variable %t, want %t", name, has, row.git)
		}
	}
}

// TestTheLogMasksAProviderAPIKey: an adapter that writes the value of a
// provider's API key and the forge's token to its standard error, having got
// them some other way, leaves only the mask in the batches, in the output that
// f31 run prints and in the stored full log.
//
// Verifies: CST-002, decision 0232 (the runner masks every credential value it holds)
func TestTheLogMasksAProviderAPIKey(t *testing.T) {
	t.Parallel()
	f := newFixture(t, forgeTokenMode)
	f.withForge(t)
	f.withProviderKey(t, providerVariable())
	// The fake logs the value of the variable that fakeForgeVariable names;
	// here that is a fake setting of its own that holds both values.
	setFake(t, "FORM31_TEST_ECHOED_VALUE", providerValue+" and "+forgeValue)
	setFake(t, fakeForgeVariable, "FORM31_TEST_ECHOED_VALUE")
	out := &syncBuffer{}
	f.cfg.Output = out
	report := f.runOne(t)
	for name, log := range map[string]string{
		"the batches": f.service.log(), "the output": out.buf.String(), "the stored log": f.blobs.stored()[report.GetResult().GetLogBlobHash()],
	} {
		if strings.Contains(log, providerValue) || strings.Contains(log, forgeValue) || !strings.Contains(log, "value "+maskedCredential+" and "+maskedCredential) {
			t.Errorf("%s: want the mask in place of the key and of the token; they are\n%s", name, log)
		}
	}
}

// TestMergeStatusMasksAProviderAPIKey: the log of the forge adapter's run
// that reads a merge status masks a provider's API key, as the log of an
// invocation does.
//
// Verifies: CST-002, decision 0232 (the runner masks every credential value it holds)
func TestMergeStatusMasksAProviderAPIKey(t *testing.T) {
	t.Parallel()
	f := newFixture(t, forgeTokenMode)
	f.withForge(t)
	f.externalAction()
	f.withProviderKey(t, providerVariable())
	setFake(t, "FORM31_TEST_ECHOED_VALUE", providerValue)
	setFake(t, fakeForgeVariable, "FORM31_TEST_ECHOED_VALUE")
	out := &syncBuffer{}
	f.cfg.Output = out
	if _, _, err := MergeStatus(t.Context(), f.cfg, f.doc); err != nil {
		t.Fatalf("MergeStatus: %v; the log is\n%s", err, out.buf.String())
	}
	if log := out.buf.String(); strings.Contains(log, providerValue) || !strings.Contains(log, "value "+maskedCredential) {
		t.Errorf("the log of the merge status does not mask the key; it is\n%s", log)
	}
}

// TestEveryValueOfACredentialIsHeld: an environment that sets a credential's
// variable twice holds both values, and the log masks each, whichever one a
// reader of the environment takes.
//
// Verifies: decision 0232 (the runner masks every credential value it holds)
func TestEveryValueOfACredentialIsHeld(t *testing.T) {
	t.Parallel()
	cfg := Config{Environ: []string{"KEY=first", "OTHER=x", "KEY=second", "EMPTY="}, CredentialVariables: []string{"KEY", "EMPTY", "UNSET"}}
	if got, want := cfg.heldValues(), []string{"first", "second"}; !slices.Equal(got, want) {
		t.Errorf("heldValues = %q, want %q", got, want)
	}
}

// The modes of the fake adapter that write the value of a provider's API key,
// which its fake settings hold under providerKeyValue since its environment
// has no key, into a structured output, one that holds it only as JSON
// escapes, and the path of an output file.
const (
	providerKeyValue     = "FORM31_TEST_PROVIDER_KEY_VALUE"
	providerKeyMode      = "provider key in output"
	providerKeyEscaped   = "provider key in output as escapes"
	providerKeyFileModes = "provider key in an output file's path"
)

// providerKeyModes acts in the modes that write the provider's key, and
// reports whether mode is one of them.
func providerKeyModes(mode string, usage *harnessv1alpha1.Usage) (int, bool) {
	value := os.Getenv(providerKeyValue)
	switch mode {
	case providerKeyMode:
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: `{"summary":"` + value + `"}`, Usage: usage}), true
	case providerKeyEscaped:
		var escaped strings.Builder
		for _, r := range value {
			fmt.Fprintf(&escaped, `\u%04x`, r)
		}
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: `{"summary":"` + escaped.String() + `"}`, Usage: usage}), true
	case providerKeyFileModes:
		return result(&harnessv1alpha1.Result{
			Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: `{"summary":"done"}`, OutputFiles: []string{"out/" + value + ".txt"}, Usage: usage,
		}), true
	}
	return 0, false
}

// TestAnOutputThatHoldsAProviderAPIKeyFails: an invocation whose structured
// output holds the value of a provider's API key, as written or only once
// parsed, or whose output file's path holds it, fails with no output and no
// output files, and the log names the key's variable and not its value.
//
// Verifies: CST-004
func TestAnOutputThatHoldsAProviderAPIKeyFails(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, mode string }{
		{"the structured output holds the key", providerKeyMode},
		{"the key appears only once parsed", providerKeyEscaped},
		{"the path of an output file holds the key", providerKeyFileModes},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, tc.mode)
			setFake(t, providerKeyValue, providerValue)
			variable := providerVariable()
			f.cfg.Environ = append(os.Environ(), variable+"="+providerValue)
			f.cfg.CredentialVariables = []string{variable}
			report := f.runOne(t)
			log := f.service.log()
			res := report.GetResult()
			if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED || res.GetOutput() != "" || len(res.GetOutputFiles()) != 0 {
				t.Errorf("the outcome is %v with the output %q and the output files %v, want failed with none; the log is\n%s",
					report.GetOutcome(), res.GetOutput(), res.GetOutputFiles(), log)
			}
			if !strings.Contains(log, variable) || strings.Contains(log, providerValue) {
				t.Errorf("the log does not name the variable %s, or holds the value; it is\n%s", variable, log)
			}
		})
	}
}
