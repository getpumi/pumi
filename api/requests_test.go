// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package api

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// askingOutputs are the agent output messages that can ask for commands
// (ASK-001, decision 0357).
var askingOutputs = []string{
	"form31.workflow.v1alpha1.PlanningOutput",
	"form31.workflow.v1alpha1.SecondOpinion",
	"form31.workflow.v1alpha1.AnswerComparison",
	"form31.workflow.v1alpha1.PlanReviewOutput",
	"form31.workflow.v1alpha1.ImplementationOutput",
	"form31.workflow.v1alpha1.RefinementCheckOutput",
	"form31.workflow.v1alpha1.RefiningOutput",
	"form31.events.v1alpha1.VerdictRecorded",
}

// Verifies: ASK-001, BSO-005
func TestEveryAgentOutputHasCommandRequests(t *testing.T) {
	t.Parallel()
	for _, name := range askingOutputs {
		mt, _, err := Output(name)
		if err != nil {
			t.Errorf("Output(%q): %v", name, err)
			continue
		}
		f := mt.Descriptor().Fields().ByName("command_requests")
		if f == nil {
			t.Errorf("%s has no field command_requests", name)
			continue
		}
		if !f.IsList() || f.Kind() != protoreflect.MessageKind || f.Message().FullName() != "form31.harness.v1alpha1.CommandRequest" {
			t.Errorf("%s.command_requests is not a list of form31.harness.v1alpha1.CommandRequest", name)
		}
	}
}

// Verifies: ASK-001, BSO-005
func TestCommandRequestsInTheOutputSchemas(t *testing.T) {
	t.Parallel()
	for _, name := range askingOutputs {
		_, schema, err := Output(name)
		if err != nil {
			t.Errorf("Output(%q): %v", name, err)
			continue
		}
		var bundle struct {
			Defs map[string]struct {
				Properties map[string]struct {
					Items struct {
						Ref string `json:"$ref"`
					} `json:"items"`
				} `json:"properties"`
			} `json:"$defs"`
		}
		if err := json.Unmarshal([]byte(schema), &bundle); err != nil {
			t.Errorf("the JSON Schema of %s: %v", name, err)
			continue
		}
		prop, ok := bundle.Defs[name+".jsonschema.json"].Properties["commandRequests"]
		if !ok {
			t.Errorf("the JSON Schema of %s has no property commandRequests", name)
			continue
		}
		item := bundle.Defs[strings.TrimPrefix(prop.Items.Ref, "#/$defs/")]
		for _, want := range []string{"command", "reason", "task"} {
			if _, ok := item.Properties[want]; !ok {
				t.Errorf("the items of commandRequests in the JSON Schema of %s have no property %s", name, want)
			}
		}
	}
}

// Verifies: EXC-001
func TestAnExceptionRequestHasItsFields(t *testing.T) {
	t.Parallel()
	req := (&harnessv1alpha1.ExceptionRequest{}).ProtoReflect().Descriptor()
	names := func(md protoreflect.MessageDescriptor) []string {
		var out []string
		for i := range md.Fields().Len() {
			out = append(out, string(md.Fields().Get(i).Name()))
		}
		slices.Sort(out)
		return out
	}
	if got, want := names(req), []string{"deferred", "entries", "kind", "points", "reason", "rule", "task"}; !slices.Equal(got, want) {
		t.Fatalf("ExceptionRequest has %q, want %q (decision 0434)", got, want)
	}
	kind := req.Fields().ByName("kind")
	if kind.Enum() == nil {
		t.Fatal("ExceptionRequest.kind is not an enum")
	}
	var values []string
	for i := range kind.Enum().Values().Len() {
		values = append(values, string(kind.Enum().Values().Get(i).Name()))
	}
	for _, want := range []string{"KIND_DEFERRAL", "KIND_LICENSE_EXCEPTION", "KIND_ALLOWLIST_ADDITION", "KIND_AGENT_IDENTITY", "KIND_LOOSENING"} {
		if !slices.Contains(values, want) {
			t.Errorf("ExceptionRequest.Kind has no value %s", want)
		}
	}
	points := req.Fields().ByName("points")
	if !points.IsList() || points.Message() == nil || points.Message().FullName() != "form31.harness.v1alpha1.Point" {
		t.Errorf("ExceptionRequest.points is not a list of Point")
	}
	entries := req.Fields().ByName("entries")
	if !entries.IsList() || entries.Message() == nil || entries.Message().FullName() != "form31.harness.v1alpha1.ExceptionRequest.Entry" {
		t.Fatalf("ExceptionRequest.entries is not a list of ExceptionRequest.Entry")
	}
	if got, want := names(entries.Message()), []string{"content", "path"}; !slices.Equal(got, want) {
		t.Errorf("ExceptionRequest.Entry has %q, want %q", got, want)
	}
	if f := req.Fields().ByName("deferred"); f == nil || f.Kind() != protoreflect.StringKind {
		t.Errorf("ExceptionRequest.deferred is not a string")
	}
}

// Verifies: EXC-001
func TestTheOutputsCanAskForAnException(t *testing.T) {
	t.Parallel()
	for _, name := range askingOutputs {
		mt, schema, err := Output(name)
		if err != nil {
			t.Errorf("Output(%q): %v", name, err)
			continue
		}
		f := mt.Descriptor().Fields().ByName("exception_request")
		if f == nil || f.Message() == nil || f.Message().FullName() != "form31.harness.v1alpha1.ExceptionRequest" {
			t.Errorf("%s has no field exception_request of ExceptionRequest", name)
		}
		var bundle struct {
			Defs map[string]struct {
				Properties map[string]struct {
					Ref string `json:"$ref"`
				} `json:"properties"`
			} `json:"$defs"`
		}
		if err := json.Unmarshal([]byte(schema), &bundle); err != nil {
			t.Errorf("the JSON Schema of %s: %v", name, err)
			continue
		}
		prop, ok := bundle.Defs[name+".jsonschema.json"].Properties["exceptionRequest"]
		if !ok {
			t.Errorf("the JSON Schema of %s has no property exceptionRequest", name)
			continue
		}
		item := bundle.Defs[strings.TrimPrefix(prop.Ref, "#/$defs/")]
		for _, want := range []string{"kind", "rule", "reason", "task", "points", "deferred", "entries"} {
			if _, ok := item.Properties[want]; !ok {
				t.Errorf("exceptionRequest in the JSON Schema of %s has no property %s", name, want)
			}
		}
	}
}

// Verifies: EXC-001
func TestAnImplementationOutputThatAsksForAnException(t *testing.T) {
	t.Parallel()
	out := `{"summary": "", "exceptionRequest": {"kind": "KIND_LICENSE_EXCEPTION", "rule": "0078", "reason": "the module is MPL-2.0", "task": "3.1",
		"points": [{"point": "the license is allowed", "outcome": "OUTCOME_PASS"}],
		"entries": [{"path": ".form31/license-exceptions.json", "content": "{}"}]}}`
	var got workflowv1alpha1.ImplementationOutput
	if err := protojson.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("the output does not parse into ImplementationOutput: %v", err)
	}
	r := got.GetExceptionRequest()
	if r.GetKind() != harnessv1alpha1.ExceptionRequest_KIND_LICENSE_EXCEPTION || r.GetRule() != "0078" || r.GetTask() != "3.1" ||
		len(r.GetPoints()) != 1 || len(r.GetEntries()) != 1 || r.GetEntries()[0].GetPath() != ".form31/license-exceptions.json" {
		t.Errorf("the output holds the request %v", r)
	}
}

// Verifies: ASK-001
func TestAnImplementationOutputThatAsks(t *testing.T) {
	t.Parallel()
	out := `{"summary": "", "commandRequests": [{"command": "make license", "reason": "the change adds a module", "task": "3.1"}]}`
	var got workflowv1alpha1.ImplementationOutput
	if err := protojson.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("the output does not parse into ImplementationOutput: %v", err)
	}
	list := got.ProtoReflect().Descriptor().Fields().ByName("command_requests")
	if list == nil {
		t.Fatal("ImplementationOutput has no field command_requests")
	}
	requests := got.ProtoReflect().Get(list).List()
	if requests.Len() != 1 {
		t.Fatalf("the output holds %d command requests, want 1", requests.Len())
	}
	r := requests.Get(0).Message()
	for field, want := range map[protoreflect.Name]string{"command": "make license", "reason": "the change adds a module", "task": "3.1"} {
		if v := r.Get(r.Descriptor().Fields().ByName(field)).String(); v != want {
			t.Errorf("the command request's %s is %q, want %q", field, v, want)
		}
	}
}
