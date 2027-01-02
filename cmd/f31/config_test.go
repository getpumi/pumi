// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"fmt"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/kernel/firstworkflow"
	"form31.dev/form31/internal/runner"
)

// validSHA is a SHA-256 in the form that the model configuration takes.
var validSHA = strings.Repeat("0a", 32)

// writeTestConfig writes a configuration file with models, text format, as
// its model configuration, and returns its path.
func writeTestConfig(t *testing.T, models string) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "form31.txtpb", `workflow: "workflow.txtpb"
trunk: "main"
project { name: "case" }
`+models+"\n")
	return dir + "/form31.txtpb"
}

// adapterText returns an adapter entry named name, in text format, with
// the fields fields.
func adapterText(name, fields string) string {
	return `adapters { key: "` + name + `" value { ` + fields + ` } }`
}

// The parts of the model configurations of TestReadConfig.
var (
	signedIn    = adapterText("claude-code", `executable: "bin/adapter-claude-code" sha256: "`+validSHA+`" credential_mode: CREDENTIAL_MODE_SIGN_IN`)
	keyed       = adapterText("codex", `executable: "/opt/adapter-codex" sha256: "`+validSHA+`" credential_mode: CREDENTIAL_MODE_API_KEY api_key_env: "OPENAI_API_KEY" read_paths: "/home/someone/go"`)
	implementer = `roles { key: "implementer" value { adapter: "claude-code" model: "claude-opus-5-5" fallback { adapter: "codex" model: "astra" } } }`
)

// models returns a models block of parts.
func models(parts ...string) string {
	return "models { " + strings.Join(parts, " ") + " }"
}

// TestAFallbackOnTheSameAdapterIsTheGatewaysFallbackModel: a role whose
// fallback is on its own adapter gives the gateway its fallback model
// (decision 0233).
func TestAFallbackOnTheSameAdapterIsTheGatewaysFallbackModel(t *testing.T) {
	t.Parallel()
	same := `roles { key: "implementer" value { adapter: "claude-code" model: "claude-opus-5-5" fallback { adapter: "claude-code" model: "claude-sonnet-5-5" } } }`
	cfg, err := readConfig(writeTestConfig(t, models(signedIn, same)))
	if err != nil {
		t.Fatal(err)
	}
	if got := modelRoles(cfg)["implementer"]; got.Model != "claude-opus-5-5" || got.Fallback != "claude-sonnet-5-5" {
		t.Errorf("the gateway's role implementer is %+v, want claude-opus-5-5 falling back to claude-sonnet-5-5", got)
	}
}

// TestReadConfig: the configuration file has a model configuration apart
// from the profile settings, with adapters by name and a role on each, and
// a file that breaks its rules is refused when it is read, with an error
// that says why (decisions 0240, 0245 and 0253).
func TestReadConfig(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(writeTestConfig(t, models(signedIn, keyed, implementer)))
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	a := cfg.adapters()
	if got := a["claude-code"]; got.Path != cfg.dir+"/bin/adapter-claude-code" || got.SHA256 != validSHA || !got.SignIn {
		t.Errorf("the adapter claude-code is %+v, want the path in the file's directory, its SHA-256 and the sign-in mode", got)
	}
	if got := a["codex"]; got.Path != "/opt/adapter-codex" || got.SignIn || !slices.Equal(got.ReadPaths, []string{"/home/someone/go"}) {
		t.Errorf("the adapter codex is %+v, want its absolute path, the API key mode and its read path", got)
	}
	if got := cfg.roleAdapters(); len(got) != 1 || got["implementer"] != "claude-code" {
		t.Errorf("the roles' adapters are %v, want implementer on claude-code", got)
	}
	// The fallback is on another adapter, so the gateway has no fallback
	// model for the role (decision 0246).
	if got := modelRoles(cfg); len(got) != 1 || got["implementer"].Model != "claude-opus-5-5" || got["implementer"].Fallback != "" {
		t.Errorf("the gateway's roles are %+v, want implementer on claude-opus-5-5 with no fallback model", got)
	}

	for name, tc := range map[string]struct{ file, want string }{
		"no models":   {"", "models"},
		"no adapters": {models(implementer), "models.adapters"},
		"an unknown adapter": {
			models(signedIn, `roles { key: "implementer" value { adapter: "gemini" model: "m" } }`), `"gemini"`,
		},
		"a role without an adapter": {
			models(signedIn, `roles { key: "implementer" value { model: "claude-opus-5-5" } }`), `"implementer"`,
		},
		"a role without a model": {
			models(signedIn, `roles { key: "implementer" value { adapter: "claude-code" } }`), `"implementer"`,
		},
		"a fallback on an unknown adapter": {
			models(signedIn, `roles { key: "implementer" value { adapter: "claude-code" model: "a" fallback { adapter: "gemini" model: "b" } } }`), `"gemini"`,
		},
		"a fallback without a model": {
			models(signedIn, `roles { key: "implementer" value { adapter: "claude-code" model: "a" fallback { adapter: "claude-code" } } }`), "fallback",
		},
		"a fallback that is the role itself": {
			models(signedIn, `roles { key: "implementer" value { adapter: "claude-code" model: "a" fallback { adapter: "claude-code" model: "a" } } }`), "fallback",
		},
		"a default role without an adapter": {
			models(signedIn, `default_role { model: "claude-opus-5-5" }`), "default_role",
		},
		"a default role on an unknown adapter": {
			models(signedIn, `default_role { adapter: "gemini" model: "m" }`), `"gemini"`,
		},
		"a default role whose fallback is itself": {
			models(signedIn, `default_role { adapter: "claude-code" model: "a" fallback { adapter: "claude-code" model: "a" } }`), "default_role",
		},
		"a sign-in entry with a key variable": {
			models(adapterText("claude-code", `executable: "a" sha256: "`+validSHA+`" credential_mode: CREDENTIAL_MODE_SIGN_IN api_key_env: "ANTHROPIC_API_KEY"`)),
			"ANTHROPIC_API_KEY",
		},
		"an API key entry without a key variable": {
			models(adapterText("claude-code", `executable: "a" sha256: "`+validSHA+`" credential_mode: CREDENTIAL_MODE_API_KEY`)), "api_key_env",
		},
		"an entry without a credential mode": {
			models(adapterText("claude-code", `executable: "a" sha256: "`+validSHA+`"`)), "credential_mode",
		},
		"a read path that is not absolute": {
			models(adapterText("claude-code", `executable: "a" sha256: "`+validSHA+`" credential_mode: CREDENTIAL_MODE_SIGN_IN read_paths: "go/pkg"`)),
			`read path "go/pkg"`,
		},
		"an entry without an executable": {
			models(adapterText("claude-code", `sha256: "`+validSHA+`" credential_mode: CREDENTIAL_MODE_SIGN_IN`)), "executable",
		},
		"an entry without a SHA-256": {
			models(adapterText("claude-code", `executable: "a" credential_mode: CREDENTIAL_MODE_SIGN_IN`)), "sha256",
		},
		"an entry with an uppercase SHA-256": {
			models(adapterText("claude-code", `executable: "a" sha256: "`+strings.ToUpper(validSHA)+`" credential_mode: CREDENTIAL_MODE_SIGN_IN`)), "sha256",
		},
		"the replaced adapter field": {
			`adapter: "bin/adapter" ` + models(signedIn), "models",
		},
		"the replaced gateway section": {
			`gateway { api_key_env: "ANTHROPIC_API_KEY" } ` + models(signedIn), "models",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := readConfig(writeTestConfig(t, tc.file))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("readConfig = %v, want an error that names %s", err, tc.want)
			}
		})
	}
}

// firstWorkflowConfig writes a configuration file that names the first
// workflow as first, with rest after the project, and returns its path.
func firstWorkflowConfig(t *testing.T, first, rest string) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "form31.txtpb", "first_workflow { "+first+" }\ntrunk: \"main\"\nproject { name: \"case\" }\n"+rest+"\n")
	return dir + "/form31.txtpb"
}

// noExternalActionConfig writes a configuration file that names the workflow
// file of Form 31's own spec runs, which starts no external action, with rest after
// the project, and returns its path.
func noExternalActionConfig(t *testing.T, rest string) string {
	t.Helper()
	spec, err := filepath.Abs(filepath.Join(filepath.Dir(ownConfig), ownSpecWorkflow))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeFile(t, dir, "form31.txtpb", fmt.Sprintf("workflow: %q\ntrunk: \"main\"\nproject { name: \"case\" }\n%s\n", spec, rest))
	return dir + "/form31.txtpb"
}

// TestTheReplacedCheckAdapterIsUsedForNothing: a file with a workflow file that
// starts no external action, no forge section and models.check_adapter naming
// an adapter that models.adapters does not list is accepted, and the runner
// that f31 configures from it has no forge adapter and no adapter of that
// name.
//
// Verifies: FRG-002
func TestTheReplacedCheckAdapterIsUsedForNothing(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(noExternalActionConfig(t, models(signedIn, `check_adapter: "gemini"`)))
	if err != nil {
		t.Fatalf("readConfig = %v, want the file accepted", err)
	}
	wf, err := cfg.workflow()
	if err != nil {
		t.Fatal(err)
	}
	if err := checkForgeNamed(cfg, wf); err != nil {
		t.Errorf("checkForgeNamed = %v, want the workflow file accepted with no forge section", err)
	}
	rcfg := runnerConfig(cfg, nil, nil, "dir", "work", nil)
	if rcfg.Forge != nil {
		t.Errorf("the runner's forge adapter is %+v, want none", rcfg.Forge)
	}
	if _, ok := rcfg.Adapters["gemini"]; ok || len(rcfg.Adapters) != 1 {
		t.Errorf("the runner's adapters are %v, want only claude-code", rcfg.Adapters)
	}
}

// TestAForgeSection: the forge section gives the runner its forge adapter with
// an absolute path, and each missing or malformed field of it is refused,
// naming it.
//
// Verifies: FRG-002
func TestAForgeSection(t *testing.T) {
	t.Parallel()
	section := func(fields map[string]string) string {
		var b strings.Builder
		b.WriteString("forge { ")
		for _, name := range []string{"executable", "sha256", "token_env", "repository", "url"} {
			if v := fields[name]; v != "" {
				b.WriteString(name + `: "` + v + `" `)
			}
		}
		return b.String() + "}"
	}
	const variable = "FORM31_VARIABLE_1"
	good := map[string]string{"executable": "bin/forge", "sha256": validSHA, "token_env": variable, "repository": "o/r", "url": "https://forge.example.com"}
	cfg, err := readConfig(writeTestConfig(t, models(signedIn)+"\n"+section(good)))
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	want := runner.Forge{Path: cfg.dir + "/bin/forge", SHA256: validSHA, TokenEnv: variable, Repository: "o/r", URL: "https://forge.example.com"}
	if got := runnerConfig(cfg, nil, nil, "dir", "work", nil).Forge; got == nil || !reflect.DeepEqual(*got, want) {
		t.Errorf("the runner's forge adapter is %+v, want %+v", got, want)
	}
	for name, tc := range map[string]struct{ field, value string }{
		"no executable":           {"executable", ""},
		"no SHA-256":              {"sha256", ""},
		"an uppercase SHA-256":    {"sha256", strings.ToUpper(validSHA)},
		"a short SHA-256":         {"sha256", "0a"},
		"no token variable":       {"token_env", ""},
		"a name with a dash":      {"token_env", "FORM31-TOKEN"},
		"a name with an equals":   {"token_env", "A=B"},
		"a name that is a number": {"token_env", "1TOKEN"},
		"no repository":           {"repository", ""},
		"an adapter's key":        {"token_env", "OPENAI_API_KEY"},
		"a relative URL":          {"url", "forge.example.com/x"},
		"another scheme":          {"url", "ssh://forge.example.com"},
		"a URL with no host":      {"url", "https:///x"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fields := maps.Clone(good)
			fields[tc.field] = tc.value
			_, err := readConfig(writeTestConfig(t, models(signedIn, keyed)+"\n"+section(fields)))
			if err == nil || !strings.Contains(err.Error(), "forge."+tc.field) {
				t.Errorf("readConfig = %v, want an error that names forge.%s", err, tc.field)
			}
		})
	}
}

// TestTheReviewersOfTheForge: forge.reviewers gives the runner the person of
// each login, and an empty login or person is refused, naming it.
//
// Verifies: RVW-008
func TestTheReviewersOfTheForge(t *testing.T) {
	t.Parallel()
	const section = `forge { executable: "bin/forge" sha256: "%s" token_env: "FORM31_VARIABLE_1" repository: "o/r" %s }`
	read := func(reviewers string) (*config, error) {
		return readConfig(writeTestConfig(t, models(signedIn)+"\n"+fmt.Sprintf(section, validSHA, reviewers)))
	}
	cfg, err := read(`reviewers { key: "octo" value: "octo@example.com" }`)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	if got := runnerConfig(cfg, nil, nil, "dir", "work", nil).Forge.Reviewers; len(got) != 1 || got["octo"] != "octo@example.com" {
		t.Errorf("the runner's reviewers are %v", got)
	}
	for name, reviewers := range map[string]string{
		"an empty person": `reviewers { key: "octo" value: "" }`,
		"an empty login":  `reviewers { key: "" value: "octo@example.com" }`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := read(reviewers); err == nil || !strings.Contains(err.Error(), "forge.reviewers") {
				t.Errorf("readConfig = %v, want an error that names forge.reviewers", err)
			}
		})
	}
}

// TestTheIdentitiesOfTheForge: forge.identities gives the kernel the identity
// that Form 31 publishes for the person of each login, and an identity for a login
// that forge.reviewers does not map, a value that is not `Name <email>` and two
// identities of one person are refused.
//
// Verifies: MSG-005
func TestTheIdentitiesOfTheForge(t *testing.T) {
	t.Parallel()
	const section = `forge { executable: "bin/forge" sha256: "%s" token_env: "FORM31_VARIABLE_1" repository: "o/r" %s }`
	read := func(fields string) (*config, error) {
		return readConfig(writeTestConfig(t, models(signedIn)+"\n"+fmt.Sprintf(section, validSHA, fields)))
	}
	const octo = `reviewers { key: "octo" value: "octo@example.com" } `
	const identity = "Octo Cat <octo@users.noreply.example.com>"
	cfg, err := read(octo + `identities { key: "octo" value: "` + identity + `" }`)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	if got := kernelConfig(cfg, controlplane.Config{}).Identities; len(got) != 1 || got["octo@example.com"] != identity {
		t.Errorf("the kernel's identities are %v, want %s for octo@example.com", got, identity)
	}
	cfg, err = read(octo + `reviewers { key: "octo2" value: "octo@example.com" } identities { key: "octo" value: "` + identity + `" } ` +
		`identities { key: "octo2" value: "` + identity + `" }`)
	if err != nil {
		t.Fatalf("readConfig of two logins of one person with one identity = %v, want the file read", err)
	}
	if got := kernelConfig(cfg, controlplane.Config{}).Identities; len(got) != 1 || got["octo@example.com"] != identity {
		t.Errorf("the kernel's identities are %v, want %s for octo@example.com", got, identity)
	}
	for name, tc := range map[string]struct{ fields, want string }{
		"a login with no reviewer": {octo + `identities { key: "ghost" value: "` + identity + `" }`, "ghost"},
		"no name":                  {octo + `identities { key: "octo" value: "octo@users.noreply.example.com" }`, "octo"},
		"no address":               {octo + `identities { key: "octo" value: "Octo Cat" }`, "octo"},
		"one person, two identities": {
			octo + `reviewers { key: "octo2" value: "octo@example.com" } identities { key: "octo" value: "` + identity + `" } ` +
				`identities { key: "octo2" value: "Other <other@example.com>" }`, "octo2",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := read(tc.fields)
			if err == nil || !strings.Contains(err.Error(), "forge.identities") || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("readConfig = %v, want an error that names forge.identities and %s", err, tc.want)
			}
		})
	}
}

// TestTheCheckIntervalOfTheForge:the runner gets the forge section's
// check_interval, one minute when it is not set and none when it is zero, and a
// negative one is refused, naming it.
//
// Verifies: CIR-005
func TestTheCheckIntervalOfTheForge(t *testing.T) {
	t.Parallel()
	section := func(interval string) string {
		return models(signedIn) + "\n" + `forge { executable: "bin/forge" sha256: "` + validSHA +
			`" token_env: "FORM31_VARIABLE_1" repository: "o/r" ` + interval + ` }`
	}
	for name, tc := range map[string]struct {
		interval string
		want     time.Duration
	}{
		"not set":     {"", time.Minute},
		"zero":        {"check_interval {}", 0},
		"two seconds": {"check_interval { seconds: 2 }", 2 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg, err := readConfig(writeTestConfig(t, section(tc.interval)))
			if err != nil {
				t.Fatalf("readConfig = %v, want the file read", err)
			}
			if got := runnerConfig(cfg, nil, nil, "dir", "work", nil).CheckInterval; got != tc.want {
				t.Errorf("the runner's check interval is %v, want %v", got, tc.want)
			}
		})
	}
	for name, interval := range map[string]string{
		"negative seconds":     "check_interval { seconds: -1 }",
		"negative nanoseconds": "check_interval { nanos: -1 }",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := readConfig(writeTestConfig(t, section(interval)))
			if err == nil || !strings.Contains(err.Error(), "forge.check_interval") {
				t.Errorf("readConfig = %v, want an error that names forge.check_interval", err)
			}
		})
	}
}

// TestAForgeURLWithAUserIsRefused: a forge URL that holds a user name or a
// password is refused, since the token goes only in the variable that
// forge.token_env names, and the error does not repeat what the URL holds.
//
// Verifies: FRG-002
func TestAForgeURLWithAUserIsRefused(t *testing.T) {
	t.Parallel()
	const userInfo = "url-secret-5d2c"
	for name, u := range map[string]string{
		"a user and a password": "https://x-access-token:" + userInfo + "@forge.example.com",
		"a user only":           "https://" + userInfo + "@forge.example.com",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text := models(signedIn) + "\n" + `forge { executable: "bin/forge" sha256: "` + validSHA +
				`" token_env: "FORM31_VARIABLE_1" repository: "o/r" url: "` + u + `" }`
			_, err := readConfig(writeTestConfig(t, text))
			if err == nil || !strings.Contains(err.Error(), "forge.url") || strings.Contains(err.Error(), userInfo) {
				t.Errorf("readConfig = %v, want an error that names forge.url without what the URL holds", err)
			}
		})
	}
}

// TestAWorkflowThatStartsAnExternalActionNeedsAForge: the first workflow,
// which merges, and the first workflow until merge approval, which pushes, are
// refused with no forge section, saying to name a forge adapter, and a workflow
// file that starts no external action is accepted with none.
//
// Verifies: FRG-002
func TestAWorkflowThatStartsAnExternalActionNeedsAForge(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		path func(*testing.T) string
		want bool
	}{
		"until merge approval": {func(t *testing.T) string {
			t.Helper()
			return firstWorkflowConfig(t, "until_merge_approval: true", models(signedIn))
		}, true},
		"it merges": {func(t *testing.T) string {
			t.Helper()
			return firstWorkflowConfig(t, "", models(signedIn))
		}, true},
		"no external action": {func(t *testing.T) string {
			t.Helper()
			return noExternalActionConfig(t, models(signedIn))
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg, err := readConfig(tc.path(t))
			if err != nil {
				t.Fatal(err)
			}
			wf, err := cfg.workflow()
			if err != nil {
				t.Fatal(err)
			}
			err = checkForgeNamed(cfg, wf)
			if got := err != nil && strings.Contains(err.Error(), "name a forge adapter in a `forge` section"); got != tc.want || (err != nil) != tc.want {
				t.Errorf("checkForgeNamed = %v, want an error %t", err, tc.want)
			}
		})
	}
}

// TestTheConfigurationNamesOneWorkflow:a configuration file names a workflow
// file or the first workflow, not both and not neither, and first_workflow with
// nothing set is the first workflow as it is built in (own-workflow OWF-001).
//
// Verifies: OWF-001
func TestTheConfigurationNamesOneWorkflow(t *testing.T) {
	t.Parallel()
	write := func(t *testing.T, named string) string {
		t.Helper()
		dir := t.TempDir()
		writeFile(t, dir, "form31.txtpb", named+"\ntrunk: \"main\"\nproject { name: \"case\" }\n"+models(signedIn)+"\n")
		return dir + "/form31.txtpb"
	}
	for name, named := range map[string]string{
		"Both":    "workflow: \"workflow.txtpb\"\nfirst_workflow {}",
		"Neither": "",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := readConfig(write(t, named))
			// first_workflow holds the word workflow, so look for each apart.
			if err == nil || !strings.Contains(err.Error(), "first_workflow") ||
				!strings.Contains(strings.ReplaceAll(err.Error(), "first_workflow", ""), "workflow") {
				t.Errorf("readConfig = %v, want an error that names workflow and first_workflow", err)
			}
		})
	}
	t.Run("The first workflow as it is built in", func(t *testing.T) {
		t.Parallel()
		checkIsTheFirstWorkflow(t, write(t, "first_workflow {}"))
	})
}

// checkIsTheFirstWorkflow fails the test unless the configuration file at path
// gives the states, transitions and task texts of the first workflow.
func checkIsTheFirstWorkflow(t *testing.T, path string) {
	t.Helper()
	cfg, err := readConfig(path)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	got, err := cfg.workflow()
	if err != nil {
		t.Fatalf("workflow = %v", err)
	}
	want, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(got.Definition(), want.Definition()) {
		t.Errorf("the workflow is %v, want the first workflow", got.Definition())
	}
	for _, s := range want.Definition().GetStates() {
		id := s.GetInvoke().GetTask()
		gotText, gotOK := got.Task(id)
		if wantText, wantOK := want.Task(id); gotText != wantText || gotOK != wantOK {
			t.Errorf("the task %q is %q, want %q", id, gotText, wantText)
		}
	}
}

// TestTheRunnerHoldsTheProviderAPIKeysAsCredentials: the variable that the
// api_key_env of each adapter on the API key path names is a credential of
// the runner, which no process it starts gets, and an adapter on the sign-in
// path names none (decision 0232).
//
// Verifies: decision 0232 (the provider API key never reaches the adapter)
func TestTheRunnerHoldsTheProviderAPIKeysAsCredentials(t *testing.T) {
	t.Parallel()
	claude := adapterText("claude-code", `executable: "bin/adapter-claude-code" sha256: "`+validSHA+`" credential_mode: CREDENTIAL_MODE_API_KEY api_key_env: "FORM31_TEST_ANTHROPIC_KEY"`)
	cfg, err := readConfig(writeTestConfig(t, models(claude, keyed, defaultOnClaude)))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := runnerConfig(cfg, nil, nil, "dir", "work", nil).CredentialVariables, []string{"FORM31_TEST_ANTHROPIC_KEY", "OPENAI_API_KEY"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the runner's credential variables are %v, want %v, in the order of the adapters' names", got, want)
	}
	cfg, err = readConfig(writeTestConfig(t, models(signedIn)))
	if err != nil {
		t.Fatal(err)
	}
	if got := runnerConfig(cfg, nil, nil, "dir", "work", nil).CredentialVariables; len(got) != 0 {
		t.Errorf("the runner's credential variables with only the sign-in path are %v, want none", got)
	}
}
