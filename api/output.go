// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package api

import (
	"embed"
	"fmt"

	attestationv1alpha1 "form31.dev/form31/api/gen/form31/attestation/v1alpha1"
	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	forgev1alpha1 "form31.dev/form31/api/gen/form31/forge/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	metricsv1alpha1 "form31.dev/form31/api/gen/form31/metrics/v1alpha1"
	policyv1alpha1 "form31.dev/form31/api/gen/form31/policy/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	servicev1alpha1 "form31.dev/form31/api/gen/form31/service/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

// jsonSchemas are the JSON Schemas that make generate writes for the
// top-level messages of the api module (decision 0160).
//
//go:embed gen/jsonschema/*.jsonschema.bundle.json
var jsonSchemas embed.FS

// packages are the protobuf packages of the api module, by one file of
// each. Naming a file also links its package's types into the program, so
// that Output finds them.
var packages = []protoreflect.FileDescriptor{
	cloudeventsv1.File_io_cloudevents_v1_cloudevents_proto,
	attestationv1alpha1.File_form31_attestation_v1alpha1_attestation_proto,
	configv1alpha1.File_form31_config_v1alpha1_config_proto,
	controlplanev1alpha1.File_form31_controlplane_v1alpha1_controlplane_proto,
	eventsv1alpha1.File_form31_events_v1alpha1_invocations_proto,
	factsv1alpha1.File_form31_facts_v1alpha1_code_proto,
	forgev1alpha1.File_form31_forge_v1alpha1_forge_proto,
	harnessv1alpha1.File_form31_harness_v1alpha1_harness_proto,
	metricsv1alpha1.File_form31_metrics_v1alpha1_metrics_proto,
	policyv1alpha1.File_form31_policy_v1alpha1_policy_proto,
	runnerv1alpha1.File_form31_runner_v1alpha1_runner_proto,
	servicev1alpha1.File_form31_service_v1alpha1_service_proto,
	workflowv1alpha1.File_form31_workflow_v1alpha1_workflow_proto,
}

// Output returns the type of the top-level message of the api module with
// the full name name, which an invocation document names as its output
// schema, and the JSON Schema that make generate wrote for it, for
// harnesses that take JSON Schema (decision 0160).
func Output(name string) (protoreflect.MessageType, string, error) {
	full := protoreflect.FullName(name)
	if !full.IsValid() {
		return nil, "", fmt.Errorf("api: %q is not the full name of a protobuf message", name)
	}
	mt, err := protoregistry.GlobalTypes.FindMessageByName(full)
	if err != nil {
		return nil, "", fmt.Errorf("api: the api module has no message %s", name)
	}
	if !inPackages(mt.Descriptor().ParentFile().Package()) {
		return nil, "", fmt.Errorf("api: the message %s is not in the api module", name)
	}
	schema, err := jsonSchemas.ReadFile("gen/jsonschema/" + name + ".jsonschema.bundle.json")
	if err != nil {
		return nil, "", fmt.Errorf("api: make generate wrote no JSON Schema for %s, which is not a top-level message", name)
	}
	return mt, string(schema), nil
}

// inPackages reports whether pkg is a protobuf package of the api module.
func inPackages(pkg protoreflect.FullName) bool {
	for _, fd := range packages {
		if fd.Package() == pkg {
			return true
		}
	}
	return false
}
