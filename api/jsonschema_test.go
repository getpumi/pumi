// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package api

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	attestationv1alpha1 "getpumi.dev/pumi/api/gen/pumi/attestation/v1alpha1"
	configv1alpha1 "getpumi.dev/pumi/api/gen/pumi/config/v1alpha1"
	controlplanev1alpha1 "getpumi.dev/pumi/api/gen/pumi/controlplane/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	factsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/facts/v1alpha1"
	forgev1alpha1 "getpumi.dev/pumi/api/gen/pumi/forge/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	metricsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/metrics/v1alpha1"
	policyv1alpha1 "getpumi.dev/pumi/api/gen/pumi/policy/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	servicev1alpha1 "getpumi.dev/pumi/api/gen/pumi/service/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

// jsonSchemaDir is the directory that make generate writes the JSON Schemas
// to (decision 0160).
const jsonSchemaDir = "gen/jsonschema"

// schemaFiles are the files of the api module's protobuf schema, one of each
// package, from which the generator writes JSON Schemas.
var schemaFiles = []protoreflect.FileDescriptor{
	cloudeventsv1.File_io_cloudevents_v1_cloudevents_proto,
	attestationv1alpha1.File_pumi_attestation_v1alpha1_attestation_proto,
	configv1alpha1.File_pumi_config_v1alpha1_config_proto,
	controlplanev1alpha1.File_pumi_controlplane_v1alpha1_controlplane_proto,
	eventsv1alpha1.File_pumi_events_v1alpha1_invocations_proto,
	factsv1alpha1.File_pumi_facts_v1alpha1_code_proto,
	forgev1alpha1.File_pumi_forge_v1alpha1_forge_proto,
	harnessv1alpha1.File_pumi_harness_v1alpha1_harness_proto,
	metricsv1alpha1.File_pumi_metrics_v1alpha1_metrics_proto,
	policyv1alpha1.File_pumi_policy_v1alpha1_policy_proto,
	runnerv1alpha1.File_pumi_runner_v1alpha1_runner_proto,
	servicev1alpha1.File_pumi_service_v1alpha1_service_proto,
	workflowv1alpha1.File_pumi_workflow_v1alpha1_workflow_proto,
}

// topLevelMessages returns the full names of the top-level messages of every
// file of the packages of schemaFiles.
func topLevelMessages(t *testing.T) []string {
	t.Helper()
	names := []string{}
	for _, file := range schemaFiles {
		pkg := file.Package()
		dir := filepath.Join("proto", filepath.FromSlash(strings.ReplaceAll(string(pkg), ".", "/")))
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".proto") {
				continue
			}
			path := strings.ReplaceAll(string(pkg), ".", "/") + "/" + e.Name()
			fd, err := registryFile(path)
			if err != nil {
				t.Fatalf("%s is not registered: %v", path, err)
			}
			for i := range fd.Messages().Len() {
				names = append(names, string(fd.Messages().Get(i).FullName()))
			}
		}
	}
	slices.Sort(names)
	return names
}

func TestEveryTopLevelMessageHasAJSONSchema(t *testing.T) {
	t.Parallel()
	want := []string{}
	for _, name := range topLevelMessages(t) {
		want = append(want, name+".jsonschema.bundle.json")
	}
	schemas := os.DirFS(jsonSchemaDir)
	entries, err := fs.ReadDir(schemas, ".")
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s holds\n%q\nwant one self-contained JSON Schema for each top-level message\n%q", jsonSchemaDir, got, want)
	}
	for _, name := range got {
		data, err := fs.ReadFile(schemas, name)
		if err != nil {
			t.Fatal(err)
		}
		var schema struct {
			ID     string                     `json:"$id"`
			Schema string                     `json:"$schema"`
			Ref    string                     `json:"$ref"`
			Defs   map[string]json.RawMessage `json:"$defs"`
		}
		if err := json.Unmarshal(data, &schema); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		def := strings.TrimSuffix(name, ".bundle.json") + ".json"
		if schema.ID != name || schema.Schema != "https://json-schema.org/draft/2020-12/schema" || schema.Ref != "#/$defs/"+def || schema.Defs[def] == nil {
			t.Errorf("%s is not a JSON Schema 2020-12 bundle of its message: $id %q, $schema %q, $ref %q", name, schema.ID, schema.Schema, schema.Ref)
		}
	}
}

// registryFile returns the registered file descriptor at path.
func registryFile(path string) (protoreflect.FileDescriptor, error) {
	return protoregistry.GlobalFiles.FindFileByPath(path)
}
