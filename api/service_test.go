// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package api

import (
	"slices"
	"strings"
	"testing"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	servicev1alpha1 "form31.dev/form31/api/gen/form31/service/v1alpha1"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// methodsOf returns the names of the methods of the service name of the file
// of the Form 31 service.
func methodsOf(t *testing.T, name string) []string {
	t.Helper()
	svc := servicev1alpha1.File_form31_service_v1alpha1_service_proto.Services().ByName(protoreflect.Name(name))
	if svc == nil {
		t.Fatalf("form31.service.v1alpha1 has no %s", name)
	}
	var out []string
	for i := range svc.Methods().Len() {
		out = append(out, string(svc.Methods().Get(i).Name()))
	}
	slices.Sort(out)
	return out
}

// fieldsByName returns the fields of msg by their names.
func fieldsByName(msg protoreflect.MessageDescriptor) map[string]protoreflect.FieldDescriptor {
	out := map[string]protoreflect.FieldDescriptor{}
	for i := range msg.Fields().Len() {
		out[string(msg.Fields().Get(i).Name())] = msg.Fields().Get(i)
	}
	return out
}

// Verifies: SVC-003
// Verifies: SVC-005
// Verifies: SVC-007
func TestTheServiceAPIHasOnlyTheCallsAndFieldsOfTheSpec(t *testing.T) {
	t.Parallel()
	if got, want := methodsOf(t, "ProjectService"), []string{"AddProject", "ListProjects"}; !slices.Equal(got, want) {
		t.Errorf("ProjectService has %q, want %q", got, want)
	}
	if got, want := methodsOf(t, "HealthService"), []string{"Running"}; !slices.Equal(got, want) {
		t.Errorf("HealthService has %q, want %q", got, want)
	}
	file := servicev1alpha1.File_form31_service_v1alpha1_service_proto
	if got := string(file.Package()); got != "form31.service.v1alpha1" {
		t.Errorf("the package is %s, want form31.service.v1alpha1", got)
	}
	add := fieldsByName((&servicev1alpha1.AddProjectRequest{}).ProtoReflect().Descriptor())
	for _, name := range []string{"name", "clone", "config", "environment"} {
		if add[name] == nil {
			t.Errorf("AddProjectRequest has no field %s", name)
		}
	}
	if f := add["environment"]; f != nil && !f.IsMap() {
		t.Errorf("the environment of AddProjectRequest is no map")
	}
	checkProjectFields(t)
	checkRunningResponseNamesNoProject(t)
}

// checkProjectFields fails the test unless a listed Project has the fields that
// SVC-003 and SVC-005 name.
func checkProjectFields(t *testing.T) {
	t.Helper()
	project := fieldsByName((&servicev1alpha1.Project{}).ProtoReflect().Descriptor())
	for name, kind := range map[string]protoreflect.Kind{
		"name": protoreflect.StringKind, "clone": protoreflect.StringKind, "config": protoreflect.StringKind,
		"running": protoreflect.BoolKind, "reason": protoreflect.StringKind, "retry_at": protoreflect.MessageKind,
	} {
		if f := project[name]; f == nil || f.Kind() != kind {
			t.Errorf("Project has the field %s as %v, want %v", name, f, kind)
		}
	}
	if f := project["retry_at"]; f != nil && (f.Number() != 6 || f.Message().FullName() != "google.protobuf.Timestamp") {
		t.Errorf("Project.retry_at is %v, want a google.protobuf.Timestamp with the number 6", f)
	}
}

// checkRunningResponseNamesNoProject fails the test when the answer to the
// question whether the service runs has a field that says anything of projects.
func checkRunningResponseNamesNoProject(t *testing.T) {
	t.Helper()
	for name := range fieldsByName((&servicev1alpha1.RunningResponse{}).ProtoReflect().Descriptor()) {
		for _, secret := range []string{"project", "clone", "count", "name"} {
			if strings.Contains(name, secret) {
				t.Errorf("RunningResponse has the field %s, which names a %s", name, secret)
			}
		}
	}
}

// Verifies: SVC-008
func TestALostRunIsMarked(t *testing.T) {
	t.Parallel()
	expired := fieldsByName((&eventsv1alpha1.LeaseExpired{}).ProtoReflect().Descriptor())["process_ended"]
	if expired == nil || expired.Kind() != protoreflect.BoolKind || expired.Number() != 3 {
		t.Errorf("LeaseExpired.process_ended is %v, want a bool with the number 3", expired)
	}
	fired := fieldsByName((&eventsv1alpha1.TransitionFired{}).ProtoReflect().Descriptor())["lost_run"]
	if fired == nil || fired.Kind() != protoreflect.BoolKind || fired.Number() != 10 {
		t.Errorf("TransitionFired.lost_run is %v, want a bool with the number 10", fired)
	}
}
