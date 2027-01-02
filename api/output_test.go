// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package api

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	metricsv1alpha1 "form31.dev/form31/api/gen/form31/metrics/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func TestOutputOfEveryTopLevelMessage(t *testing.T) {
	t.Parallel()
	schemas := os.DirFS(jsonSchemaDir)
	for _, name := range topLevelMessages(t) {
		mt, schema, err := Output(name)
		if err != nil {
			t.Errorf("Output(%q): %v", name, err)
			continue
		}
		if got := mt.Descriptor().FullName(); got != protoreflect.FullName(name) {
			t.Errorf("Output(%q) gives the type of %s", name, got)
		}
		want, err := fs.ReadFile(schemas, name+".jsonschema.bundle.json")
		if err != nil {
			t.Fatal(err)
		}
		if schema != string(want) {
			t.Errorf("Output(%q) gives a JSON Schema other than the one make generate wrote", name)
		}
	}
}

// Verifies: MTR-001
func TestTheMetricsReportIsAnOutputMessage(t *testing.T) {
	t.Parallel()
	const name = "form31.metrics.v1alpha1.Report"
	mt, schema, err := Output(name)
	if err != nil {
		t.Fatalf("Output(%q): %v", name, err)
	}
	if got := mt.Descriptor().FullName(); got != name {
		t.Errorf("Output(%q) gives the type of %s", name, got)
	}
	want, err := os.ReadFile(filepath.Join(jsonSchemaDir, name+".jsonschema.bundle.json"))
	if err != nil {
		t.Fatal(err)
	}
	if schema != string(want) {
		t.Errorf("Output(%q) gives a JSON Schema other than the one make generate wrote", name)
	}
}

// Verifies: MTR-001
func TestAMetricsReportOfSeveralLanguagesReadsBackUnchanged(t *testing.T) {
	t.Parallel()
	report := &metricsv1alpha1.Report{
		Tree:           "tree-1",
		Adapter:        "lizard",
		AdapterVersion: "1.0.0",
		Files:          []string{"lib/b.rs", "src/a.py"},
		Units: []*metricsv1alpha1.Unit{
			{File: "src/a.py", Line: 3, Name: "f", Values: map[string]int64{"function.cyclomatic_complexity": 4, "function.parameters": 2}},
			{File: "lib/b.rs", Line: 10, Name: "g", Values: map[string]int64{"function.cyclomatic_complexity": 1, "function.parameters": 0}},
		},
	}
	raw, err := protojson.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var back metricsv1alpha1.Report
	if err := protojson.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(report, &back) {
		t.Errorf("the report reads back as %v, want %v", &back, report)
	}
}

func TestOutputRefuses(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"",
		"form31.workflow.v1alpha1.NoSuchMessage",
		// A message from outside the api module.
		"google.protobuf.Duration",
		// A nested message, for which make generate writes no JSON Schema.
		"form31.events.v1alpha1.InvocationResult.Usage",
		"../jsonschema/form31.workflow.v1alpha1.ImplementationOutput",
		"form31.workflow.v1alpha1.ImplementationOutput.jsonschema.bundle",
	} {
		if mt, _, err := Output(name); err == nil {
			t.Errorf("Output(%q) = %v, want an error", name, mt.Descriptor().FullName())
		}
	}
}
