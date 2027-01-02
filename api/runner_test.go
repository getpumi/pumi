// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package api

import (
	"slices"
	"testing"

	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	"form31.dev/form31/api/gen/form31/runner/v1alpha1/runnerv1alpha1connect"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// runnerService is the descriptor of RunnerService.
func runnerService(t *testing.T) protoreflect.ServiceDescriptor {
	t.Helper()
	svc := runnerv1alpha1.File_form31_runner_v1alpha1_runner_proto.Services().ByName("RunnerService")
	if svc == nil {
		t.Fatal("form31.runner.v1alpha1 has no RunnerService")
	}
	if got, want := string(svc.FullName()), runnerv1alpha1connect.RunnerServiceName; got != want {
		t.Fatalf("the service is %s, but the Connect code serves %s", got, want)
	}
	return svc
}

// fieldOf returns the field name of the message md, failing the test when
// there is none.
func fieldOf(t *testing.T, md protoreflect.MessageDescriptor, name string) protoreflect.FieldDescriptor {
	t.Helper()
	f := md.Fields().ByName(protoreflect.Name(name))
	if f == nil {
		t.Fatalf("%s has no field %s", md.FullName(), name)
	}
	return f
}

// fieldNames returns the sorted names of the fields of md.
func fieldNames(md protoreflect.MessageDescriptor) []string {
	names := []string{}
	for i := range md.Fields().Len() {
		names = append(names, string(md.Fields().Get(i).Name()))
	}
	slices.Sort(names)
	return names
}

func TestRunnerServiceHasClaimHeartbeatReportAndSendLog(t *testing.T) {
	t.Parallel()
	methods := runnerService(t).Methods()
	got := []string{}
	for i := range methods.Len() {
		m := methods.Get(i)
		got = append(got, string(m.Name()))
		if m.IsStreamingClient() || m.IsStreamingServer() {
			t.Errorf("%s streams; the runner loop uses only unary calls (decision 0031)", m.Name())
		}
	}
	slices.Sort(got)
	if want := []string{"Claim", "Heartbeat", "Report", "SendLog"}; !slices.Equal(got, want) {
		t.Errorf("RunnerService has %q, want %q (decisions 0152 and 0163)", got, want)
	}
}

func TestNoRunnerRequestNamesItsPrincipalOrTenant(t *testing.T) {
	t.Parallel()
	checkNoPrincipalOrTenant(t, runnerService(t), "runner")
}

func TestClaimStatesTheProtocolVersions(t *testing.T) {
	t.Parallel()
	m := runnerService(t).Methods().ByName("Claim")
	versions := fieldOf(t, m.Input(), "protocol_versions")
	if !versions.IsList() || versions.Message() == nil {
		t.Fatal("ClaimRequest.protocol_versions is not a list of messages (decision 0041)")
	}
	if got := fieldNames(versions.Message()); !slices.Equal(got, []string{"major", "minor"}) {
		t.Errorf("ProtocolVersion has %q, want major and minor", got)
	}
	out := m.Output()
	if fieldOf(t, out, "protocol_version").Message() != versions.Message() {
		t.Error("ClaimResponse.protocol_version is not a ProtocolVersion")
	}
	if fieldOf(t, out, "invocation").Message().FullName() != "form31.runner.v1alpha1.Invocation" {
		t.Error("ClaimResponse.invocation is not the invocation document")
	}
	if fieldOf(t, out, "lease_number").Kind() != protoreflect.Int64Kind {
		t.Error("ClaimResponse.lease_number is not an int64, as in invocation.started")
	}
	fieldOf(t, out, "lease_timeout")
}

func TestHeartbeatCanCarryACancelRequest(t *testing.T) {
	t.Parallel()
	m := runnerService(t).Methods().ByName("Heartbeat")
	if fieldOf(t, m.Input(), "lease_number").Kind() != protoreflect.Int64Kind {
		t.Error("HeartbeatRequest.lease_number is not an int64")
	}
	fieldOf(t, m.Input(), "invocation")
	cancel := fieldOf(t, m.Output(), "cancel")
	if cancel.Message() == nil || !cancel.HasPresence() {
		t.Error("HeartbeatResponse.cancel is not a message that can be unset (decision 0035)")
	}
	fieldOf(t, m.Output(), "lease_timeout")
	// Verifies: RVW-002
	if f := fieldOf(t, m.Output(), "reviews_available"); f.Kind() != protoreflect.BoolKind || f.Number() != 3 {
		t.Error("HeartbeatResponse.reviews_available is not a bool with the number 3")
	}
	view := (&controlplanev1alpha1.ReviewsAvailableRequest{}).ProtoReflect().Descriptor()
	if got := fieldNames(view); !slices.Equal(got, []string{"plan"}) {
		t.Errorf("ReviewsAvailableRequest has %q, want plan", got)
	}
}

// Verifies: SPD-001
func TestHeartbeatCarriesTheUsageSoFar(t *testing.T) {
	t.Parallel()
	in := runnerService(t).Methods().ByName("Heartbeat").Input()
	f := fieldOf(t, in, "usage")
	if f.Number() != 3 || f.IsList() || !f.HasPresence() || f.Message() == nil ||
		f.Message().FullName() != "form31.events.v1alpha1.InvocationResult.Usage" {
		t.Error("HeartbeatRequest.usage is not a form31.events.v1alpha1.InvocationResult.Usage with the number 3 and presence")
	}
}

func TestReportCarriesTheLeaseNumberAndTheResult(t *testing.T) {
	t.Parallel()
	in := runnerService(t).Methods().ByName("Report").Input()
	if fieldOf(t, in, "lease_number").Kind() != protoreflect.Int64Kind {
		t.Error("ReportRequest.lease_number is not an int64 (decision 0035)")
	}
	fieldOf(t, in, "invocation")
	if got := fieldOf(t, in, "result").Message(); got != (&eventsv1alpha1.InvocationResult{}).ProtoReflect().Descriptor() {
		t.Errorf("ReportRequest.result is %v, want the data of invocation.result", got.FullName())
	}
	result := fieldOf(t, in, "result").Message()
	for _, name := range []string{"tree", "output"} {
		if f := fieldOf(t, result, name); f.Kind() != protoreflect.StringKind || f.IsList() {
			t.Errorf("InvocationResult.%s is not a string (decision 0162)", name)
		}
	}
	if got := fieldOf(t, in, "outcome").Enum(); got != eventsv1alpha1.InvocationFinished_OUTCOME_UNSPECIFIED.Descriptor() {
		t.Errorf("ReportRequest.outcome is %v, want the outcome of invocation.finished", got.FullName())
	}
	if f := fieldOf(t, in, "events"); !f.IsList() || f.Message().FullName() != "io.cloudevents.v1.CloudEvent" {
		t.Error("ReportRequest.events is not a list of CloudEvents (decision 0156)")
	}
}

func TestTheInvocationResultCarriesTheRefusals(t *testing.T) {
	t.Parallel()
	result := (&eventsv1alpha1.InvocationResult{}).ProtoReflect().Descriptor()
	f := fieldOf(t, result, "refusals")
	if !f.IsList() || f.Message() != (&harnessv1alpha1.Refusal{}).ProtoReflect().Descriptor() {
		t.Error("InvocationResult.refusals is not a list of form31.harness.v1alpha1.Refusal (decision 0249)")
	}
}

// Verifies: AMG-004
func TestTheInvocationResultNamesTheHarness(t *testing.T) {
	t.Parallel()
	result := (&eventsv1alpha1.InvocationResult{}).ProtoReflect().Descriptor()
	if f := fieldOf(t, result, "harness"); f.Kind() != protoreflect.StringKind || f.IsList() || f.Number() != 11 {
		t.Error("InvocationResult.harness is not a string with the number 11")
	}
}

// Verifies: EVD-004, ARB-004, ARB-007
func TestTheInvocationResultCarriesTheEvidenceCheck(t *testing.T) {
	t.Parallel()
	result := (&eventsv1alpha1.InvocationResult{}).ProtoReflect().Descriptor()
	if f := fieldOf(t, result, "model"); f.Kind() != protoreflect.StringKind || f.IsList() || f.Number() != 10 {
		t.Error("InvocationResult.model is not a string with the number 10")
	}
	check := fieldOf(t, result, "evidence_check").Message()
	if check == nil || check.FullName() != "form31.events.v1alpha1.InvocationResult.EvidenceCheck" {
		t.Fatal("InvocationResult.evidence_check is not a form31.events.v1alpha1.InvocationResult.EvidenceCheck")
	}
	if got, want := fieldNames(check), []string{"commands", "problems", "quotes", "reruns"}; !slices.Equal(got, want) {
		t.Errorf("EvidenceCheck has %q, want %q", got, want)
	}
	reruns := fieldOf(t, check, "reruns")
	if !reruns.IsList() || reruns.Message() == nil || reruns.Message().FullName() != "form31.events.v1alpha1.InvocationResult.EvidenceCheck.Rerun" {
		t.Fatal("EvidenceCheck.reruns is not a list of EvidenceCheck.Rerun")
	}
	if got, want := fieldNames(reruns.Message()), []string{"claimed_exit_status", "command", "exit_status", "output"}; !slices.Equal(got, want) {
		t.Errorf("EvidenceCheck.Rerun has %q, want %q", got, want)
	}
	doc := (&runnerv1alpha1.Invocation{}).ProtoReflect().Descriptor()
	if m := fieldOf(t, doc, "handoff").Message(); m == nil || m.FullName() != "form31.events.v1alpha1.PlanAdded.Handoff" {
		t.Error("Invocation.handoff is not a form31.events.v1alpha1.PlanAdded.Handoff")
	}
}

func TestSendLogCarriesTheLeaseNumberAndTheOutput(t *testing.T) {
	t.Parallel()
	m := runnerService(t).Methods().ByName("SendLog")
	if m == nil {
		t.Fatal("RunnerService has no SendLog (decision 0163)")
	}
	in := m.Input()
	if fieldOf(t, in, "lease_number").Kind() != protoreflect.Int64Kind {
		t.Error("SendLogRequest.lease_number is not an int64 (decision 0163)")
	}
	if f := fieldOf(t, in, "invocation"); f.Kind() != protoreflect.StringKind {
		t.Error("SendLogRequest.invocation is not a string")
	}
	if f := fieldOf(t, in, "output"); f.Kind() != protoreflect.BytesKind || f.IsList() {
		t.Error("SendLogRequest.output is not bytes (decision 0034)")
	}
}

func TestTheInvocationDocumentHasEveryFieldOf0024(t *testing.T) {
	t.Parallel()
	doc := (&runnerv1alpha1.Invocation{}).ProtoReflect().Descriptor()
	want := []string{
		"archived_tree", "base_commit", "budget", "capabilities", "component", "credential_handles", "fixed_paths",
		"forge_action", "handoff", "idempotency_key", "image_digest", "input", "invocation", "isolation", "metric_thresholds", "model_role", "output_message", "rejections", "returns_tree",
		"role",
	}
	slices.Sort(want)
	if got := fieldNames(doc); !slices.Equal(got, want) {
		t.Errorf("the invocation document has %q, want %q (decisions 0024, 0233, 0282, 0316, 0328, 0396 and 0443)", got, want)
	}
	// Verifies: FRG-001
	if f := doc.Fields().ByName("forge_action"); f == nil || f.Number() != 19 || f.Message() == nil || f.Message().FullName() != "form31.harness.v1alpha1.ForgeAction" {
		t.Errorf("Invocation.forge_action is not a form31.harness.v1alpha1.ForgeAction with the number 19")
	}
	if f := fieldOf(t, doc, "fixed_paths"); !f.IsList() || f.Kind() != protoreflect.StringKind || f.Number() != 15 {
		t.Errorf("Invocation.fixed_paths is not a list of strings with the number 15 (decision 0328)")
	}
	component := fieldOf(t, doc, "component").Message()
	if got := fieldNames(component); !slices.Equal(got, []string{"kind", "name", "version"}) {
		t.Errorf("Component has %q, want kind, name and version", got)
	}
	kinds := []string{}
	for i := range fieldOf(t, component, "kind").Enum().Values().Len() {
		kinds = append(kinds, string(fieldOf(t, component, "kind").Enum().Values().Get(i).Name()))
	}
	if want := []string{"KIND_UNSPECIFIED", "KIND_CHECK", "KIND_EXTERNAL_ACTION", "KIND_AGENT_RUN"}; !slices.Equal(kinds, want) {
		t.Errorf("Component.Kind is %q, want %q", kinds, want)
	}
	if got := fieldNames(fieldOf(t, doc, "input").Message()); !slices.Equal(got, []string{"base_tree", "head_commit", "project_checks", "repo", "task", "tree"}) {
		t.Errorf("Input has %q, want repo, tree, base_tree, task, project_checks and head_commit (decisions 0285, 0316, 0377 and 0402)", got)
	}
	if f := fieldOf(t, fieldOf(t, doc, "input").Message(), "project_checks"); f.Number() != 5 || f.Message().FullName() != "form31.harness.v1alpha1.ProjectChecks" {
		t.Errorf("Input.project_checks is not the message ProjectChecks with the number 5 (decision 0377)")
	}
	if got := fieldNames(fieldOf(t, doc, "budget").Message()); !slices.Equal(got, []string{"cost_microdollars", "seconds", "tokens"}) {
		t.Errorf("the budget has %q, want tokens, cost_microdollars and seconds", got)
	}
	if f := fieldOf(t, doc, "credential_handles"); !f.IsList() || f.Kind() != protoreflect.StringKind {
		t.Error("credential_handles is not a list of strings")
	}
	if fieldOf(t, doc, "capabilities").Message() != (&harnessv1alpha1.Capabilities{}).ProtoReflect().Descriptor() {
		t.Error("the document's capabilities are not the capability list of form31.harness.v1alpha1 (decision 0159)")
	}
}
