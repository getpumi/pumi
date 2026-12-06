// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package api

import (
	"encoding/json"
	"strings"
	"testing"

	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// askingOutputs are the agent output messages that can ask for commands
// (ASK-001, decision 0357).
var askingOutputs = []string{
	"pumi.workflow.v1alpha1.PlanningOutput",
	"pumi.workflow.v1alpha1.SecondOpinion",
	"pumi.workflow.v1alpha1.AnswerComparison",
	"pumi.workflow.v1alpha1.PlanReviewOutput",
	"pumi.workflow.v1alpha1.ImplementationOutput",
	"pumi.workflow.v1alpha1.RefinementCheckOutput",
	"pumi.workflow.v1alpha1.RefiningOutput",
	"pumi.events.v1alpha1.VerdictRecorded",
}

// Verifies: ASK-001, BSO-005
func TestEveryAgentOutputHasCommandRequests(t *testing.T) {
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
		if !f.IsList() || f.Kind() != protoreflect.MessageKind || f.Message().FullName() != "pumi.harness.v1alpha1.CommandRequest" {
			t.Errorf("%s.command_requests is not a list of pumi.harness.v1alpha1.CommandRequest", name)
		}
	}
}

// Verifies: ASK-001, BSO-005
func TestCommandRequestsInTheOutputSchemas(t *testing.T) {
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

// Verifies: ASK-001
func TestAnImplementationOutputThatAsks(t *testing.T) {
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
