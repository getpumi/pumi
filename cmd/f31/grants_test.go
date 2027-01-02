// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	"form31.dev/form31/internal/kernel/firstworkflow"
	"form31.dev/form31/internal/kernel/refinement"
	"form31.dev/form31/internal/kernel/workflow"
)

// gatewayCapabilities is the capabilities, in text format, of the test
// clones' ceiling and of each of their grants: the models only.
const gatewayCapabilities = `network { access: ACCESS_GATEWAY }`

const (
	grantRead = "tools: TOOL_KIND_READ "
	grantNet  = gatewayCapabilities
)

// modelRolesOf returns the model roles of the agent runs of the workflow at
// path and of the refinement workflow, sorted, which f31 run needs a grant
// for (decision 0355).
func modelRolesOf(t *testing.T, path string) []string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	wf, err := workflow.Load(os.DirFS(filepath.Dir(abs)), filepath.Base(abs))
	if err != nil {
		t.Fatal(err)
	}
	refinementWf, err := refinement.Load()
	if err != nil {
		t.Fatal(err)
	}
	return workflowModelRoles(wf, refinementWf)
}

// grantsText returns a grant, in text format, with the capabilities caps for
// each model role of the workflow at path and of the refinement workflow,
// one line each.
func grantsText(t *testing.T, path, caps string) string {
	t.Helper()
	var b strings.Builder
	for _, role := range modelRolesOf(t, path) {
		b.WriteString(grantEntry(role, caps))
	}
	return b.String()
}

// grantsMap returns the grants of the model roles of the workflow at path
// and of the refinement workflow, each a copy of caps.
func grantsMap(t *testing.T, path string, caps *harnessv1alpha1.Capabilities) map[string]*harnessv1alpha1.Capabilities {
	t.Helper()
	grants := map[string]*harnessv1alpha1.Capabilities{}
	for _, role := range modelRolesOf(t, path) {
		grants[role] = proto.CloneOf(caps)
	}
	return grants
}

// withGrantsWritePath adds the write path to every grant of the
// configuration text that grantsText wrote, as the tests add it to the
// ceiling, and fails the test when the text has no such grant.
func withGrantsWritePath(t *testing.T, text, path string) string {
	t.Helper()
	out := strings.ReplaceAll(text, "value { network", fmt.Sprintf("value { write_paths: %q network", path))
	if out == text {
		t.Fatal("the configuration file has no grants to add write paths to")
	}
	return out
}

// grantEntry returns the text of the grant of role with the capabilities
// caps, ended by a newline.
func grantEntry(role, caps string) string {
	return fmt.Sprintf("grants { key: %q value { %s } }\n", role, caps)
}

// grantsConfig returns a configuration file with a valid model
// configuration, the ceiling base and the grants.
func grantsConfig(t *testing.T, base, grants string, extra ...string) string {
	t.Helper()
	return writeTestConfig(t, models(slices.Concat([]string{signedIn, keyed, implementer}, extra)...)+"\nbase { capabilities { "+base+" } }\n"+grants)
}

// Verifies: GRT-001
func TestReadConfigReadsTheCeilingAndEachGrantAsWritten(t *testing.T) {
	t.Parallel()
	path := grantsConfig(t, `commands: "make test" commands: "go test" `+grantRead+grantNet,
		grantEntry("planner", `commands: "go test" `+grantRead+grantNet)+
			grantEntry("implementer", `commands: "make test" `+grantRead+grantNet)+
			// No workflow has an agent run of auditor.
			grantEntry("auditor", grantRead+grantNet))
	cfg, err := readConfig(path)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	g := cfg.file.GetGrants()
	if got := g["planner"].GetCommands(); !slices.Equal(got, []string{"go test"}) {
		t.Errorf("the grant of planner holds the commands %q, want only go test", got)
	}
	if got := g["implementer"].GetCommands(); !slices.Equal(got, []string{"make test"}) {
		t.Errorf("the grant of implementer holds the commands %q, want only make test", got)
	}
	if _, ok := g["auditor"]; !ok {
		t.Error("the grant of auditor, a role that no workflow uses, was not read")
	}
}

// Verifies: GRT-004, GRT-007, GRT-008, GRT-009, GRT-005
func TestReadConfigRefusesAGrantBeyondTheCeiling(t *testing.T) {
	t.Parallel()
	hosts := `network { access: ACCESS_HOSTS hosts: "proxy.golang.org" }`
	cases := map[string]struct {
		ceiling string
		grant   string // the grant of implementer
		want    []string
		refused bool
	}{
		"one error names every item beyond the ceiling": {
			ceiling: `commands: "make test" write_paths: "internal/**" ` + grantRead + grantNet,
			grant:   `commands: "make license" write_paths: "cmd/**" tools: TOOL_KIND_READ tools: TOOL_KIND_WEB ` + grantNet,
			want:    []string{"implementer", "make license", "cmd/**", "using the web"}, refused: true,
		},
		"a narrower command": {
			ceiling: `commands: "go test" ` + grantRead + grantNet,
			grant:   `commands: "go test ./internal/..." commands: "go test" ` + grantRead + grantNet,
		},
		"a command beyond the ceiling": {
			ceiling: `commands: "make test" commands: "go test" ` + grantRead + grantNet,
			grant:   `commands: "make license" commands: "GOWORK=off go test" ` + grantRead + grantNet,
			want:    []string{"implementer", "make license", "GOWORK=off go test"}, refused: true,
		},
		"a shorter command is broader": {
			ceiling: `commands: "make test" ` + grantRead + grantNet, grant: `commands: "make" ` + grantRead + grantNet,
			want: []string{"implementer", `"make"`}, refused: true,
		},
		"a command with other assignments": {
			ceiling: `commands: "GOWORK=off go test" ` + grantRead + grantNet, grant: `commands: "go test" ` + grantRead + grantNet,
			want: []string{`"go test"`}, refused: true,
		},
		"a command that continues a word": {
			ceiling: `commands: "go test" ` + grantRead + grantNet, grant: `commands: "go testing" ` + grantRead + grantNet,
			want: []string{`"go testing"`}, refused: true,
		},
		"write paths within the ceiling": {
			ceiling: `write_paths: "openspec/**" write_paths: "go.mod" ` + grantRead + grantNet,
			grant:   `write_paths: "openspec/changes/**" write_paths: "openspec/changes/a/specs/x/spec.md" write_paths: "go.mod" ` + grantRead + grantNet,
		},
		"write paths beyond the ceiling": {
			ceiling: `write_paths: "internal/**" ` + grantRead + grantNet, grant: `write_paths: "**" write_paths: "cmd/**" ` + grantRead + grantNet,
			want: []string{"implementer", `"**"`, "cmd/**"}, refused: true,
		},
		"a wildcard the ceiling does not cover": {
			ceiling: `write_paths: "openspec/*/x.md" ` + grantRead + grantNet, grant: `write_paths: "openspec/**/x.md" ` + grantRead + grantNet,
			want: []string{"openspec/**/x.md"}, refused: true,
		},
		"a last ** of the ceiling does not cover its directory": {
			ceiling: `write_paths: "openspec/**" ` + grantRead + grantNet, grant: `write_paths: "openspec" ` + grantRead + grantNet,
			want: []string{`"openspec"`}, refused: true,
		},
		"a write path that the runner refuses": {
			ceiling: `write_paths: "internal/**" ` + grantRead + grantNet, grant: `write_paths: "internal/../cmd/**" ` + grantRead + grantNet,
			want: []string{"internal/../cmd/**", "the runner refuses"}, refused: true,
		},
		"a wildcard that the ceiling's pattern matches as text": {
			ceiling: `write_paths: "openspec/a?" ` + grantRead + grantNet, grant: `write_paths: "openspec/a*" ` + grantRead + grantNet,
			want: []string{"openspec/a*"}, refused: true,
		},
		"a path below a file of the ceiling": {
			ceiling: `write_paths: "go.mod" ` + grantRead + grantNet, grant: `write_paths: "go.mod/x" ` + grantRead + grantNet,
			want: []string{"go.mod/x"}, refused: true,
		},
		"a ceiling entry of assignments only": {
			ceiling: `commands: "GOWORK=off" ` + grantRead + grantNet, grant: `commands: "GOWORK=off rm -rf ." ` + grantRead + grantNet,
			want: []string{"GOWORK=off rm -rf ."}, refused: true,
		},
		"a star covers a segment": {
			ceiling: `write_paths: "openspec/*/x.md" ` + grantRead + grantNet, grant: `write_paths: "openspec/a/x.md" ` + grantRead + grantNet,
		},
		"a tool beyond the ceiling": {
			ceiling: `tools: TOOL_KIND_READ tools: TOOL_KIND_EDIT ` + grantNet, grant: `tools: TOOL_KIND_READ tools: TOOL_KIND_WEB ` + grantNet,
			want: []string{"implementer", "using the web"}, refused: true,
		},
		"network access beyond the ceiling": {
			ceiling: grantRead + grantNet, grant: grantRead + hosts,
			want: []string{"implementer", "network access"}, refused: true,
		},
		"a host beyond the ceiling": {
			ceiling: grantRead + hosts,
			grant:   grantRead + `network { access: ACCESS_HOSTS hosts: "proxy.golang.org" hosts: "example.com" }`,
			want:    []string{"implementer", "example.com"}, refused: true,
		},
		"narrower network access": {ceiling: grantRead + hosts, grant: grantRead + grantNet},
		"a grant with no network": {
			ceiling: grantRead + grantNet, grant: grantRead,
			want: []string{"implementer", "network access"}, refused: true,
		},
		"a grant whose network access is none": {
			ceiling: grantRead + grantNet, grant: grantRead + `network { access: ACCESS_NONE }`,
			want: []string{"implementer", "network access"}, refused: true,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := readConfig(grantsConfig(t, tc.ceiling, grantEntry("implementer", tc.grant)))
			checkRefusal(t, err, tc.refused, tc.want)
		})
	}
}

// checkRefusal fails the test unless err is a refusal that names each of
// want, when refused, or nil.
func checkRefusal(t *testing.T, err error, refused bool, want []string) {
	t.Helper()
	if !refused {
		if err != nil {
			t.Fatalf("readConfig = %v, want the file read", err)
		}
		return
	}
	if err == nil {
		t.Fatal("readConfig read the file, want a refusal")
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("the error does not name %q: %v", w, err)
		}
	}
}

// Verifies: GRT-005
func TestReadConfigRefusesAGrantThatCannotReachItsModels(t *testing.T) {
	t.Parallel()
	_, err := readConfig(grantsConfig(t, grantRead+grantNet, grantEntry("plan-reviewer", grantRead)))
	if err == nil || !strings.Contains(err.Error(), "plan-reviewer") || !strings.Contains(err.Error(), "network access") {
		t.Errorf("readConfig = %v, want a refusal that names plan-reviewer and its network access", err)
	}
}

// Verifies: GRT-003, ARB-015, BSO-008
func TestCheckGrantsRefusesAWorkflowWithARoleThatHasNoGrant(t *testing.T) {
	t.Parallel()
	wf, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	refinementWf, err := refinement.Load()
	if err != nil {
		t.Fatal(err)
	}
	all := workflowModelRoles(wf, refinementWf)
	for _, role := range []string{"plan-reviewer", "refinement-checker", "implementer"} {
		if !slices.Contains(all, role) {
			t.Fatalf("the workflows have no agent run of %s", role)
		}
	}
	for name, without := range map[string]string{
		"the plan reviewer":              "plan-reviewer",
		"the refinement workflow's role": "refinement-checker",
		"a role with only a default":     "implementer",
		"the arbitrator":                 "arbitrator",
		"the compare run":                "comparer",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := checkGrants(configWithGrantsFor(t, all, without), wf, refinementWf)
			if err == nil {
				t.Fatal("checkGrants = nil, want a refusal")
			}
			if !strings.Contains(err.Error(), strconv.Quote(without)) || !strings.Contains(err.Error(), "0355") {
				t.Errorf("the error does not name %s and decision 0355: %v", without, err)
			}
		})
	}
	if err := checkGrants(configWithGrantsFor(t, all, ""), wf, refinementWf); err != nil {
		t.Errorf("checkGrants with a grant for every role = %v, want nil", err)
	}
}

// configWithGrantsFor reads a configuration file with a grant for each of
// roles but without, and only a default role in its model configuration,
// which is no grant.
func configWithGrantsFor(t *testing.T, roles []string, without string) *config {
	t.Helper()
	var grants strings.Builder
	for _, r := range roles {
		if r != without {
			grants.WriteString(grantEntry(r, grantRead+grantNet))
		}
	}
	// No models.roles entry, so every role, implementer included, has only
	// the default role.
	defaultRole := `default_role { adapter: "claude-code" model: "claude-opus-5-5" }`
	path := writeTestConfig(t, models(signedIn, keyed, defaultRole)+"\nbase { capabilities { "+grantRead+grantNet+" } }\n"+grants.String())
	cfg, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// Verifies: GRT-003
func TestRunWithAMissingGrantFailsBeforeItRequestsAnything(t *testing.T) {
	t.Parallel()
	// refinement-checker is a role of the refinement workflow only.
	for _, role := range []string{"implementer", "refinement-checker"} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			c := newCommandClone(t, "tracks", adapterWaits)
			c.must("add", "--config", c.config, "--track", "a", "a1")
			before := len(ofType(c.log(), events.TypeInvocationRequested))
			b, err := os.ReadFile(c.config)
			if err != nil {
				t.Fatal(err)
			}
			line := grantEntry(role, gatewayCapabilities)
			text := strings.Replace(string(b), line, "", 1)
			if text == string(b) {
				t.Fatalf("the configuration file of the test clone has no grant of %s to remove", role)
			}
			writeFile(t, filepath.Dir(c.config), filepath.Base(c.config), text)
			ctx, cancel := context.WithTimeout(t.Context(), commandWait)
			defer cancel()
			var out bytes.Buffer
			err = execute(ctx, c.environ(), c.dir, []string{"run", "--config", c.config}, &out, &out)
			// The refusal comes from the check before the log opens, not from
			// the kernel's request of the plan's first invocation.
			if err == nil || !strings.Contains(err.Error(), strconv.Quote(role)) || !strings.Contains(err.Error(), "the workflows have agent runs") {
				t.Fatalf("f31 run = %v; want the refusal of the grants check that names %s; its output:\n%s", err, role, out.String())
			}
			if got := len(ofType(c.log(), events.TypeInvocationRequested)); got != before {
				t.Errorf("the log has %d invocation.requested events after the refused run, want the %d before it", got, before)
			}
		})
	}
}
