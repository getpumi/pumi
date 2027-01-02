// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package api

import (
	"encoding/json"
	"slices"
	"testing"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// bundleHasProperty reports whether the JSON Schema bundle of the message
// name has the property in the message's own definition.
func bundleHasProperty(t *testing.T, name, schema, property string) bool {
	t.Helper()
	var bundle struct {
		Defs map[string]struct {
			Properties map[string]any `json:"properties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal([]byte(schema), &bundle); err != nil {
		t.Fatal(err)
	}
	_, ok := bundle.Defs[name+".jsonschema.json"].Properties[property]
	return ok
}

// checkEvidenceList fails the test unless the field evidence of md is a list
// of form31.harness.v1alpha1.Evidence.
func checkEvidenceList(t *testing.T, md protoreflect.MessageDescriptor) {
	t.Helper()
	f := fieldOf(t, md, "evidence")
	if !f.IsList() || f.Message() == nil || f.Message().FullName() != "form31.harness.v1alpha1.Evidence" {
		t.Errorf("%s.evidence is not a list of form31.harness.v1alpha1.Evidence", md.FullName())
	}
}

// checkJudgeOutput fails the test unless the judge's output message name has
// a list of points, in the message and in its JSON Schema.
func checkJudgeOutput(t *testing.T, name string) {
	t.Helper()
	mt, schema, err := Output(name)
	if err != nil {
		t.Fatalf("Output(%q): %v", name, err)
	}
	f := fieldOf(t, mt.Descriptor(), "points")
	if !f.IsList() || f.Message() == nil || f.Message().FullName() != "form31.harness.v1alpha1.Point" {
		t.Errorf("%s.points is not a list of form31.harness.v1alpha1.Point", name)
	}
	if !bundleHasProperty(t, name, schema, "points") {
		t.Errorf("the JSON Schema of %s has no property points", name)
	}
}

// Verifies: EVD-001
func TestEveryJudgeOutputListsItsPointsWithEvidence(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"form31.workflow.v1alpha1.PlanReviewOutput",
		"form31.workflow.v1alpha1.RefinementCheckOutput",
		"form31.workflow.v1alpha1.SecondOpinion",
		"form31.workflow.v1alpha1.AnswerComparison",
		"form31.events.v1alpha1.VerdictRecorded",
	} {
		checkJudgeOutput(t, name)
	}

	point := (&harnessv1alpha1.Point{}).ProtoReflect().Descriptor()
	if got, want := fieldNames(point), []string{"evidence", "outcome", "point"}; !slices.Equal(got, want) {
		t.Errorf("Point has %q, want %q", got, want)
	}
	checkEvidenceList(t, point)
	outcomes := []string{"OUTCOME_UNSPECIFIED", "OUTCOME_PASS", "OUTCOME_FAIL", "OUTCOME_GAMING"}
	if got := valueNames(fieldOf(t, point, "outcome").Enum()); !slices.Equal(got, outcomes) {
		t.Errorf("Point.Outcome is %q, want %q", got, outcomes)
	}

	evidence := (&harnessv1alpha1.Evidence{}).ProtoReflect().Descriptor()
	if got, want := fieldNames(evidence), []string{"command", "handoff_quote", "quote"}; !slices.Equal(got, want) {
		t.Fatalf("Evidence has %q, want %q", got, want)
	}
	if n := evidence.Oneofs().Len(); n != 0 {
		t.Errorf("Evidence has %d oneofs, want none, so that an adapter's JSON Schema needs none", n)
	}
	for field, want := range map[string][]string{
		"quote":         {"blob", "first_line", "last_line", "last_unit", "parser", "parser_sha256", "path", "text", "unit"},
		"command":       {"command", "exit_status", "output"},
		"handoff_quote": {"last_unit", "parser", "parser_sha256", "part", "sub_narrative", "text", "unit"},
	} {
		if got := fieldNames(fieldOf(t, evidence, field).Message()); !slices.Equal(got, want) {
			t.Errorf("Evidence.%s has %q, want %q", field, got, want)
		}
	}

	checkEvidenceList(t, (&workflowv1alpha1.PlanReviewOutput_Agreement{}).ProtoReflect().Descriptor())
	checkEvidenceList(t, (&workflowv1alpha1.SecondOpinion_Answer{}).ProtoReflect().Descriptor())
	checkEvidenceList(t, (&workflowv1alpha1.AnswerComparison_Comparison{}).ProtoReflect().Descriptor())
}

// Verifies: EVD-001
func TestAPlanReviewWithEveryKindOfEvidenceRoundTrips(t *testing.T) {
	t.Parallel()
	want := &workflowv1alpha1.PlanReviewOutput{
		Verdict: workflowv1alpha1.PlanReviewOutput_VERDICT_PASS,
		Points: []*harnessv1alpha1.Point{{
			Point: "The module is named.", Outcome: harnessv1alpha1.Point_OUTCOME_PASS,
			Evidence: []*harnessv1alpha1.Evidence{
				{Quote: &harnessv1alpha1.Evidence_Quote{Path: "go.mod", FirstLine: 1, LastLine: 1, Text: "module example.com/x"}},
				{Command: &harnessv1alpha1.Evidence_Command{Command: "test -f go.mod", ExitStatus: 0, Output: ""}},
				{HandoffQuote: &harnessv1alpha1.Evidence_HandoffQuote{
					Part: harnessv1alpha1.Evidence_HandoffQuote_PART_SUB_NARRATIVE, SubNarrative: "Start plans", Text: "Plans start",
				}},
			},
		}},
	}
	data, err := protojson.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	got := &workflowv1alpha1.PlanReviewOutput{}
	if err := protojson.Unmarshal(data, got); err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(got, want) {
		t.Errorf("the round trip gave %v, want %v", got, want)
	}
}

// The projection of refinement.check turns the part of a finding's quote into
// the part of a handoff quote by its number, so the two enums must have the
// same names and numbers.
func TestTheHandoffQuotePartsOfAFindingAndOfEvidenceAreTheSame(t *testing.T) {
	t.Parallel()
	finding := workflowv1alpha1.RefinementCheckOutput_Quote_PART_UNSPECIFIED.Descriptor()
	evidence := harnessv1alpha1.Evidence_HandoffQuote_PART_UNSPECIFIED.Descriptor()
	if finding.Values().Len() != evidence.Values().Len() {
		t.Fatalf("%s has %d values and %s %d, want the same", finding.FullName(), finding.Values().Len(), evidence.FullName(), evidence.Values().Len())
	}
	for i := range finding.Values().Len() {
		f, e := finding.Values().Get(i), evidence.Values().Get(i)
		if f.Name() != e.Name() || f.Number() != e.Number() {
			t.Errorf("%s is %s = %d, but %s is %s = %d", finding.FullName(), f.Name(), f.Number(), evidence.FullName(), e.Name(), e.Number())
		}
	}
}

// checkFields fails the test unless the message md has each field with its
// number, of the kind, not a list.
func checkFields(t *testing.T, md protoreflect.MessageDescriptor, fields map[string]protoreflect.FieldNumber, kind protoreflect.Kind) {
	t.Helper()
	for name, number := range fields {
		f := fieldOf(t, md, name)
		if f.Number() != number || f.Kind() != kind || f.IsList() {
			t.Errorf("%s.%s is %v number %d, want a %v with number %d", md.FullName(), name, f.Kind(), f.Number(), kind, number)
		}
	}
}

// Verifies: EVD-010, EVD-011, NCK-007
func TestAQuoteNamesUnitsAndHoldsWhatForm31Resolved(t *testing.T) {
	t.Parallel()
	units := map[string]protoreflect.FieldNumber{"unit": 5, "last_unit": 6, "parser": 7, "parser_sha256": 8, "blob": 9}
	checkFields(t, (&harnessv1alpha1.Evidence_Quote{}).ProtoReflect().Descriptor(), units, protoreflect.StringKind)
	checkFields(t, (&harnessv1alpha1.Evidence_HandoffQuote{}).ProtoReflect().Descriptor(),
		map[string]protoreflect.FieldNumber{"unit": 4, "last_unit": 5, "parser": 6, "parser_sha256": 7}, protoreflect.StringKind)
	checkFields(t, (&workflowv1alpha1.RefinementCheckOutput_Quote{}).ProtoReflect().Descriptor(),
		map[string]protoreflect.FieldNumber{"unit": 4, "last_unit": 5, "parser": 6, "parser_sha256": 7}, protoreflect.StringKind)
}
