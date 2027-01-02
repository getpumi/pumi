// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"strings"
	"testing"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// The values of the fields that only the runner needs, chosen so that they
// cannot appear in a harness invocation by chance.
const (
	handleA     = "handle-a-7f3c1e"
	handleB     = "handle-b-92d40a"
	imageDigest = "sha256:5b1e0c0ffee5b1e0c0ffee5b1e0c0ffee5b1e0c0ffee5b1e0c0ffee5b1e0c0f"
)

// document returns an invocation document with every field set.
func document() *runnerv1alpha1.Invocation {
	return &runnerv1alpha1.Invocation{
		Invocation:     "inv-1",
		IdempotencyKey: "key-1",
		Component: &harnessv1alpha1.Component{
			Kind: harnessv1alpha1.Component_KIND_AGENT_RUN, Name: "implement", Version: "1.2.3",
		},
		Input:       &harnessv1alpha1.Input{Repo: "form31/form31", Tree: "4b825dc6", Task: "Add the test."},
		ImageDigest: imageDigest,
		Role:        harnessv1alpha1.Role_ROLE_AGENT,
		Capabilities: &harnessv1alpha1.Capabilities{
			WritePaths: []string{"internal/runner/**"},
			Commands:   []string{"go test"},
			Network:    &harnessv1alpha1.Capabilities_Network{Access: harnessv1alpha1.Capabilities_Network_ACCESS_GATEWAY},
			Tools:      []harnessv1alpha1.Capabilities_ToolKind{harnessv1alpha1.Capabilities_TOOL_KIND_READ, harnessv1alpha1.Capabilities_TOOL_KIND_EDIT},
		},
		Budget:            &harnessv1alpha1.Usage{Tokens: 100000, CostMicrodollars: 2000000, Seconds: 600},
		OutputMessage:     "form31.events.v1alpha1.VerdictRecorded",
		Isolation:         runnerv1alpha1.Invocation_ISOLATION_MICRO_VM,
		CredentialHandles: []string{handleA, handleB},
		ModelRole:         "frontier",
	}
}

// resolved returns what the runner resolved for document.
func resolved() Resolved {
	return Resolved{
		Workspace:  "/work/inv-1",
		Gateway:    &harnessv1alpha1.Gateway{BaseUrl: "http://127.0.0.1:7070", Token: "short-lived"},
		JSONSchema: `{"type":"object"}`,
	}
}

func TestAHarnessInvocationCarriesNoRunnerOnlyField(t *testing.T) {
	t.Parallel()
	inv, err := HarnessInvocation(document(), resolved())
	if err != nil {
		t.Fatal(err)
	}
	binary, err := proto.Marshal(inv)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"protojson": []byte(protojson.Format(inv)),
		"binary":    binary,
	} {
		for _, value := range []string{handleA, handleB, imageDigest, "MICRO_VM", "MicroVm"} {
			if strings.Contains(string(data), value) {
				t.Errorf("the %s harness invocation holds %q, which only the runner needs (decision 0158)", name, value)
			}
		}
	}
}

func TestAHarnessInvocationCarriesTheRest(t *testing.T) {
	t.Parallel()
	doc, r := document(), resolved()
	got, err := HarnessInvocation(doc, r)
	if err != nil {
		t.Fatal(err)
	}
	want := &harnessv1alpha1.Invocation{
		Invocation:     doc.GetInvocation(),
		IdempotencyKey: doc.GetIdempotencyKey(),
		Component:      doc.GetComponent(),
		Input:          doc.GetInput(),
		Role:           doc.GetRole(),
		Capabilities:   doc.GetCapabilities(),
		Budget:         doc.GetBudget(),
		Workspace:      r.Workspace,
		Gateway:        r.Gateway,
		OutputSchema:   &harnessv1alpha1.OutputSchema{Message: doc.GetOutputMessage(), JsonSchema: r.JSONSchema},
		ModelRole:      doc.GetModelRole(),
	}
	if !proto.Equal(got, want) {
		t.Errorf("HarnessInvocation =\n%v\nwant\n%v", protojson.Format(got), protojson.Format(want))
	}
}

// Verifies: MTR-002
func TestAHarnessInvocationCarriesNoMetricThreshold(t *testing.T) {
	t.Parallel()
	doc := document()
	doc.MetricThresholds = map[string]int64{"function.parameters": 7}
	inv, err := HarnessInvocation(doc, resolved())
	if err != nil {
		t.Fatal(err)
	}
	// The harness invocation has no field for a threshold, and the line that
	// the runner writes to the adapter names none.
	line, err := protojson.Marshal(inv)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"metricThresholds", "metric_thresholds", "function.parameters"} {
		if strings.Contains(string(line), name) {
			t.Errorf("the line written to the adapter holds %q, but the adapter only measures and gets no threshold: %s", name, line)
		}
	}
	if !proto.Equal(inv.GetInput(), doc.GetInput()) {
		t.Errorf("the input is %v, want the document's %v", inv.GetInput(), doc.GetInput())
	}
}

func TestAHarnessInvocationSharesNothingWithTheDocument(t *testing.T) {
	t.Parallel()
	doc := document()
	inv, err := HarnessInvocation(doc, resolved())
	if err != nil {
		t.Fatal(err)
	}
	inv.GetCapabilities().WritePaths[0] = "**"
	inv.GetInput().Task = "something else"
	if !proto.Equal(doc, document()) {
		t.Error("changing the harness invocation changed the invocation document")
	}
}

func TestHarnessInvocationRefuses(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		change func(*runnerv1alpha1.Invocation, *Resolved)
	}{
		{"no document", nil},
		{"no workspace", func(_ *runnerv1alpha1.Invocation, r *Resolved) { r.Workspace = "" }},
		{"a relative workspace", func(_ *runnerv1alpha1.Invocation, r *Resolved) { r.Workspace = "work/inv-1" }},
		{"an output message without a JSON Schema", func(_ *runnerv1alpha1.Invocation, r *Resolved) { r.JSONSchema = "" }},
		{"a JSON Schema without an output message", func(d *runnerv1alpha1.Invocation, _ *Resolved) { d.OutputMessage = "" }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			doc, r := document(), resolved()
			if c.change == nil {
				doc = nil
			} else {
				c.change(doc, &r)
			}
			if inv, err := HarnessInvocation(doc, r); err == nil {
				t.Errorf("HarnessInvocation = %v, want an error", inv)
			}
		})
	}
}

func TestHarnessInvocationWithoutAnOutput(t *testing.T) {
	t.Parallel()
	doc, r := document(), resolved()
	doc.OutputMessage, r.JSONSchema = "", ""
	inv, err := HarnessInvocation(doc, r)
	if err != nil {
		t.Fatal(err)
	}
	if inv.GetOutputSchema() != nil {
		t.Errorf("the output schema is %v, want none for an invocation without structured output", inv.GetOutputSchema())
	}
}

func TestAnAgentRunNeedsAGatewayAndNetworkAccess(t *testing.T) {
	t.Parallel()
	// From E7 every agent run goes through the gateway and reaches at least
	// the gateway (decision 0226).
	for _, c := range []struct {
		name    string
		gateway *harnessv1alpha1.Gateway
		access  harnessv1alpha1.Capabilities_Network_Access
		ok      bool
	}{
		{"the gateway", &harnessv1alpha1.Gateway{BaseUrl: "http://127.0.0.1:7070", Token: "short-lived"}, harnessv1alpha1.Capabilities_Network_ACCESS_GATEWAY, true},
		{"the listed hosts", &harnessv1alpha1.Gateway{BaseUrl: "http://127.0.0.1:7070", Token: "short-lived", KeepsSignIn: true}, harnessv1alpha1.Capabilities_Network_ACCESS_HOSTS, true},
		{"no gateway", nil, harnessv1alpha1.Capabilities_Network_ACCESS_GATEWAY, false},
		{"no network", &harnessv1alpha1.Gateway{BaseUrl: "http://127.0.0.1:7070", Token: "short-lived"}, harnessv1alpha1.Capabilities_Network_ACCESS_NONE, false},
		{"unspecified access", &harnessv1alpha1.Gateway{BaseUrl: "http://127.0.0.1:7070", Token: "short-lived"}, harnessv1alpha1.Capabilities_Network_ACCESS_UNSPECIFIED, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			doc, r := document(), resolved()
			doc.Capabilities.Network.Access = c.access
			r.Gateway = c.gateway
			inv, err := HarnessInvocation(doc, r)
			if !c.ok {
				if err == nil || !strings.Contains(err.Error(), "0226") {
					t.Errorf("HarnessInvocation = %v, %v; want an error that names decision 0226", inv, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !proto.Equal(inv.GetGateway(), c.gateway) {
				t.Errorf("the gateway is %v, want %v", inv.GetGateway(), c.gateway)
			}
		})
	}
}

func TestACheckMayHaveNoGateway(t *testing.T) {
	t.Parallel()
	for _, kind := range []harnessv1alpha1.Component_Kind{harnessv1alpha1.Component_KIND_CHECK, harnessv1alpha1.Component_KIND_EXTERNAL_ACTION} {
		t.Run(kind.String(), func(t *testing.T) {
			t.Parallel()
			doc, r := document(), resolved()
			doc.Component.Kind = kind
			doc.Capabilities.Network.Access = harnessv1alpha1.Capabilities_Network_ACCESS_NONE
			r.Gateway = nil
			inv, err := HarnessInvocation(doc, r)
			if err != nil {
				t.Fatal(err)
			}
			if inv.Gateway != nil {
				t.Errorf("the gateway is %v, want it left out", inv.GetGateway())
			}
		})
	}
}

// TestAHarnessInvocationOfAnExternalActionCarriesTheForge: it carries the
// forge adapter's repository, URL and token variable with the document's
// action, and its line does not hold the variable's value; the harness
// invocation of an agent run and of a check has no forge.
//
// Verifies: FRG-001
func TestAHarnessInvocationOfAnExternalActionCarriesTheForge(t *testing.T) {
	t.Parallel()
	const value = "value-of-the-token-8d2f"
	variable := tokenVariable(t)
	forge := &Forge{Repository: "o/r", URL: "http://forge.test", TokenEnv: variable}
	action := &harnessv1alpha1.ForgeAction{
		Kind: harnessv1alpha1.ForgeAction_KIND_MERGE, HeadCommit: &harnessv1alpha1.Commit{Name: "c"}, Trunk: "main",
	}
	doc, r := document(), resolved()
	doc.Component.Kind, doc.ForgeAction, r.Gateway, r.Forge = harnessv1alpha1.Component_KIND_EXTERNAL_ACTION, action, nil, forge
	inv, err := HarnessInvocation(doc, r)
	if err != nil {
		t.Fatal(err)
	}
	want := &harnessv1alpha1.Forge{Repository: "o/r", Url: "http://forge.test", TokenEnv: variable, Action: action}
	if !proto.Equal(inv.GetForge(), want) {
		t.Errorf("the forge is %v, want %v", inv.GetForge(), want)
	}
	line, err := protojson.Marshal(inv)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(line), value) {
		t.Errorf("the line written to the adapter holds the token's value: %s", line)
	}
	for _, kind := range []harnessv1alpha1.Component_Kind{harnessv1alpha1.Component_KIND_AGENT_RUN, harnessv1alpha1.Component_KIND_CHECK} {
		doc, r := document(), resolved()
		doc.Component.Kind, doc.ForgeAction, r.Forge = kind, action, forge
		inv, err := HarnessInvocation(doc, r)
		if err != nil {
			t.Fatal(err)
		}
		if inv.GetForge() != nil {
			t.Errorf("the harness invocation of %v has the forge %v, want none", kind, inv.GetForge())
		}
	}
}

// signInResolved returns what the runner resolves for document when its
// adapter is in the sign-in mode: no gateway, and the models of its model
// role (decisions 0240 and 0254).
func signInResolved() Resolved {
	r := resolved()
	r.Gateway, r.SignIn, r.Model, r.FallbackModel = nil, true, "claude-opus-5-5", "claude-sonnet-5-5"
	return r
}

func TestASignInRunHasTheModelsAndNoGateway(t *testing.T) {
	t.Parallel()
	inv, err := HarnessInvocation(document(), signInResolved())
	if err != nil {
		t.Fatal(err)
	}
	if inv.Gateway != nil {
		t.Errorf("the gateway is %v, want none on the sign-in path (decision 0240)", inv.GetGateway())
	}
	if inv.GetModel() != "claude-opus-5-5" || inv.GetFallbackModel() != "claude-sonnet-5-5" || inv.GetModelRole() != "frontier" {
		t.Errorf("the model, fallback model and model role are %q, %q and %q; want the role's models and the role (decision 0254)",
			inv.GetModel(), inv.GetFallbackModel(), inv.GetModelRole())
	}
}

func TestHarnessInvocationRefusesTheWrongPath(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		change func(*runnerv1alpha1.Invocation, *Resolved)
		reason string
	}{
		{"a gateway on the sign-in path", func(_ *runnerv1alpha1.Invocation, r *Resolved) {
			r.Gateway = &harnessv1alpha1.Gateway{BaseUrl: "http://127.0.0.1:7070", Token: "short-lived"}
		}, "0240"},
		{"no model on the sign-in path", func(_ *runnerv1alpha1.Invocation, r *Resolved) { r.Model = "" }, "0254"},
		{"no network on the sign-in path", func(d *runnerv1alpha1.Invocation, _ *Resolved) {
			d.Capabilities.Network.Access = harnessv1alpha1.Capabilities_Network_ACCESS_NONE
		}, "ACCESS_NONE"},
		{"a model beside the gateway", func(_ *runnerv1alpha1.Invocation, r *Resolved) {
			r.SignIn = false
			r.Gateway = &harnessv1alpha1.Gateway{BaseUrl: "http://127.0.0.1:7070", Token: "short-lived"}
		}, "0254"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			doc, r := document(), signInResolved()
			c.change(doc, &r)
			if inv, err := HarnessInvocation(doc, r); err == nil || !strings.Contains(err.Error(), c.reason) {
				t.Errorf("HarnessInvocation = %v, %v; want an error that says %q", inv, err, c.reason)
			}
		})
	}
}
