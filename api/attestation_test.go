// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package api

import (
	"fmt"
	"slices"
	"testing"

	attestationv1alpha1 "form31.dev/form31/api/gen/form31/attestation/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// numberedFields returns the fields of md as "<number> <name>", in order.
func numberedFields(md protoreflect.MessageDescriptor) []string {
	fields := []string{}
	for i := range md.Fields().Len() {
		f := md.Fields().Get(i)
		fields = append(fields, fmt.Sprintf("%d %s", f.Number(), f.Name()))
	}
	return fields
}

// TestTheTrunkReportsJSONIsItsProtoJSON: TrunkReportJSON writes the
// protojson of the report.
//
// Verifies: TRK-005
func TestTheTrunkReportsJSONIsItsProtoJSON(t *testing.T) {
	t.Parallel()
	report := &attestationv1alpha1.TrunkReport{Trunk: "main", Attested: 2, Commits: []*attestationv1alpha1.TrunkReport_Commit{
		{Commit: "c", Status: attestationv1alpha1.TrunkReport_Commit_STATUS_ATTESTED, Decision: "d"},
	}}
	out, err := TrunkReportJSON(report)
	if err != nil {
		t.Fatal(err)
	}
	back := &attestationv1alpha1.TrunkReport{}
	if err := protojson.Unmarshal(out, back); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	if !proto.Equal(report, back) {
		t.Errorf("the report reads back as %v, want %v", back, report)
	}
}

// TestTheTrunkReportHasTheFieldsOf0541: TrunkReport and its Commit have their
// fields by name and number, and Commit.Status its four values.
//
// Verifies: TRK-001
func TestTheTrunkReportHasTheFieldsOf0541(t *testing.T) {
	t.Parallel()
	report := (&attestationv1alpha1.TrunkReport{}).ProtoReflect().Descriptor()
	want := []string{
		"1 trunk", "2 trunk_commit", "3 start", "4 profile",
		"5 attested", "6 unattested", "7 before_form31", "8 commits",
	}
	if got := numberedFields(report); !slices.Equal(got, want) {
		t.Fatalf("TrunkReport has %q, want %q", got, want)
	}
	for _, name := range []string{"attested", "unattested", "before_form31"} {
		if f := fieldOf(t, report, name); f.Kind() != protoreflect.Int64Kind {
			t.Errorf("TrunkReport.%s is a %v, want an int64", name, f.Kind())
		}
	}
	commits := fieldOf(t, report, "commits")
	if !commits.IsList() || commits.Message() == nil || commits.Message().FullName() != "form31.attestation.v1alpha1.TrunkReport.Commit" {
		t.Fatal("TrunkReport.commits is not a list of TrunkReport.Commit")
	}
	commit := commits.Message()
	want = []string{"1 commit", "2 date", "3 status", "4 reason", "5 decision"}
	if got := numberedFields(commit); !slices.Equal(got, want) {
		t.Fatalf("Commit has %q, want %q", got, want)
	}
	if m := fieldOf(t, commit, "date").Message(); m == nil || m.FullName() != "google.protobuf.Timestamp" {
		t.Error("Commit.date is not a Timestamp")
	}
	statuses := []string{"STATUS_UNSPECIFIED", "STATUS_ATTESTED", "STATUS_UNATTESTED", "STATUS_BEFORE_FORM31"}
	if got := valueNames(fieldOf(t, commit, "status").Enum()); !slices.Equal(got, statuses) {
		t.Errorf("Commit.Status is %q, want %q", got, statuses)
	}
}
