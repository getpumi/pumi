// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package api_test

import (
	"testing"

	"google.golang.org/protobuf/encoding/protojson"

	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
)

// TestAnImplementationOutputThatListsFollowUps: an implementing run's output
// with followUps parses strictly into ImplementationOutput, with each
// follow-up's work and reason.
//
// Verifies: PUL-004
func TestAnImplementationOutputThatListsFollowUps(t *testing.T) {
	t.Parallel()
	out := `{"summary":"s","followUps":[{"work":"Rename Y","reason":"another topic"}]}`
	var got workflowv1alpha1.ImplementationOutput
	if err := protojson.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("the output does not parse into ImplementationOutput: %v", err)
	}
	m := got.ProtoReflect()
	field := m.Descriptor().Fields().ByName("follow_ups")
	if field == nil || !field.IsList() {
		t.Fatal("ImplementationOutput has no repeated field follow_ups")
	}
	list := m.Get(field).List()
	if list.Len() != 1 {
		t.Fatalf("the output has %d follow-ups, want 1", list.Len())
	}
	item := list.Get(0).Message()
	for name, want := range map[string]string{"work": "Rename Y", "reason": "another topic"} {
		f := item.Descriptor().Fields().ByTextName(name)
		if f == nil || item.Get(f).String() != want {
			t.Errorf("the follow-up's %s is not %q: %v", name, want, item.Interface())
		}
	}
}
