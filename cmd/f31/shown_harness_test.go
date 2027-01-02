// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
)

// writeAdapter writes a file that stands for an adapter and returns its
// absolute path.
func writeAdapter(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, dir, "adapter", "adapter")
	return filepath.Join(dir, "adapter")
}

// lookup returns a getenv of the environment vars, so that a test gives the
// shown runs' helpers an environment of its own (decision 0587).
func lookup(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestTheShownHarnessIsClaudeCodeByDefault(t *testing.T) {
	t.Parallel()
	h, err := shownHarnessOf(lookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	if h.name != "claude-code" || h.binary != "adapter-claude-code" || h.process != "claude" {
		t.Errorf("shownHarnessOf() = %+v, want Claude Code", h)
	}
}

func TestTheShownHarnessRefusesAHarnessItDoesNotKnow(t *testing.T) {
	t.Parallel()
	if h, err := shownHarnessOf(lookup(map[string]string{envHarness: "gemini"})); err == nil {
		t.Errorf("shownHarnessOf() = %+v, want an error", h)
	}
}

// TestTheShownCodexRunsUseTheCodexAdapterAndOpenAIModels: with
// FORM31_SHOWN_HARNESS=codex, the model configuration of the shown runs names
// the Codex adapter for the role and its fallback, with OpenAI's models, in the API key mode when FORM31_SHOWN_API_KEY_ENV names
// the key's variable (decisions 0243 and 0245).
func TestTheShownCodexRunsUseTheCodexAdapterAndOpenAIModels(t *testing.T) {
	t.Parallel()
	path := writeAdapter(t)
	m, err := shownModels(t.Context(), path, lookup(map[string]string{envHarness: "codex", envProviderVariable: "FORM31_OPENAI_KEY"}))
	if err != nil {
		t.Fatal(err)
	}
	a := m.GetAdapters()["codex"]
	if len(m.GetAdapters()) != 1 || a.GetExecutable() != path || a.GetSha256() == "" {
		t.Fatalf("the adapters are %v, want codex at %s with its hash", m.GetAdapters(), path)
	}
	if a.GetCredentialMode() != configv1alpha1.Adapter_CREDENTIAL_MODE_API_KEY || a.GetApiKeyEnv() != "FORM31_OPENAI_KEY" {
		t.Errorf("codex is in %v with the key in %q, want the API key mode with FORM31_OPENAI_KEY", a.GetCredentialMode(), a.GetApiKeyEnv())
	}
	r := m.GetRoles()[shownRole]
	if r.GetAdapter() != "codex" || r.GetModel() != "gpt-6.2-sol" ||
		r.GetFallback().GetAdapter() != "codex" || r.GetFallback().GetModel() != "gpt-6.1-sol" {
		t.Errorf("the role %s is %v, want codex with gpt-6.2-sol and the fallback gpt-6.1-sol", shownRole, r)
	}
}

func TestTheShownCodexRunsOnASignInHaveNoKey(t *testing.T) {
	t.Parallel()
	m, err := shownModels(t.Context(), writeAdapter(t), lookup(map[string]string{envHarness: "codex"}))
	if err != nil {
		t.Fatal(err)
	}
	a := m.GetAdapters()["codex"]
	if a.GetCredentialMode() != configv1alpha1.Adapter_CREDENTIAL_MODE_SIGN_IN || a.GetApiKeyEnv() != "" {
		t.Errorf("codex is in %v with the key in %q, want the sign-in mode with no key", a.GetCredentialMode(), a.GetApiKeyEnv())
	}
}

// TestTheGatewayTokenIsFoundInTheHarnessEnvironment: the shown runs find
// the invocation token where each adapter gives it to its harness: claude
// sends it as its bearer token on the API key path, and codex always in
// the header X-Form31-Token, from the adapter's variable.
func TestTheGatewayTokenIsFoundInTheHarnessEnvironment(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		harness, environ string
		want             gatewayToken
	}{
		"claude bearer": {"claude-code", "HOME=/h\x00ANTHROPIC_AUTH_TOKEN=tok-1\x00", gatewayToken{value: "tok-1"}},
		"claude header": {"claude-code", "ANTHROPIC_CUSTOM_HEADERS=X-Form31-Token: tok-2\x00", gatewayToken{value: "tok-2", header: true}},
		"codex header":  {"codex", "PATH=/bin\x00FORM31_CODEX_GATEWAY_HEADER=tok-3\x00", gatewayToken{value: "tok-3", header: true}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, err := shownHarnessOf(lookup(map[string]string{envHarness: c.harness}))
			if err != nil {
				t.Fatal(err)
			}
			got, ok := h.tokenIn([]byte(c.environ))
			if !ok || got != c.want {
				t.Errorf("tokenIn = %+v, %v, want %+v", got, ok, c.want)
			}
		})
	}
	h, err := shownHarnessOf(lookup(map[string]string{envHarness: "codex"}))
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := h.tokenIn([]byte("ANTHROPIC_AUTH_TOKEN=tok-1\x00")); ok {
		t.Errorf("tokenIn of codex found %+v in claude's variable", got)
	}
}

// TestOnlyTheAPIKeyModeHasAKeyPathToCheck: the Codex adapter gives codex
// the token in a header while the gateway holds the key, and Claude Code's
// adapter gives claude the token as its bearer token.
func TestOnlyTheAPIKeyModeHasAKeyPathToCheck(t *testing.T) {
	t.Parallel()
	for harness, want := range map[string]bool{"claude-code": false, "codex": true} {
		h, err := shownHarnessOf(lookup(map[string]string{envHarness: harness}))
		if err != nil {
			t.Fatal(err)
		}
		if h.keyPathHeader != want {
			t.Errorf("%s: keyPathHeader = %v, want %v", harness, h.keyPathHeader, want)
		}
	}
}

// TestTheShownRunsLetCommandsReadGo: the adapter of the shown runs lists
// Go's root and module cache as read paths, so that a harness that runs
// commands in a sandbox can run the go test commands of the plan with the
// toolchain and modules of the machine (decision 0269).
func TestTheShownRunsLetCommandsReadGo(t *testing.T) {
	t.Parallel()
	m, err := shownModels(t.Context(), writeAdapter(t), lookup(nil))
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), "go", "env", "GOROOT", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Fields(string(out))
	for _, a := range m.GetAdapters() {
		if !slices.Equal(a.GetReadPaths(), want) {
			t.Errorf("the read paths are %q, want Go's root and module cache %q", a.GetReadPaths(), want)
		}
	}
}
