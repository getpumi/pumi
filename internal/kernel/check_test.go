// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"testing"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	"google.golang.org/protobuf/proto"
)

// TestACheckNamesItsComponent: the invocation document of a check names
// the check's component from the workflow, such as spec, by which the
// configuration names its program, while an agent run keeps the
// component of the base (decision 0272).
func TestACheckNamesItsComponent(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	for state, want := range map[string]string{"spec": "spec", "checking": "checks", "planning": "scripted"} {
		req, err := r.request(t.Context(), state, k.states[state].GetInvoke(), "cause")
		if err != nil {
			t.Fatal(err)
		}
		var data eventsv1alpha1.InvocationRequested
		if err := unpack(req, &data); err != nil {
			t.Fatal(err)
		}
		doc, err := events.Document(&data)
		if err != nil {
			t.Fatal(err)
		}
		if got := doc.GetComponent(); got.GetName() != want || (state != "planning" && got.GetVersion() != "") {
			t.Errorf("the component of the invocation of %s is %v, want the name %s, and no version for a check, whose version is its program's", state, got, want)
		}
	}
	if got := k.cfg.Base.GetComponent().GetName(); got != "scripted" {
		t.Errorf("a check changed the base's component to %q", got)
	}
}

// TestACheckThatReturnsATreeSaysSo: the invocation document carries
// returns_tree from the state that started it, as the archive state sets
// it (decision 0282).
func TestACheckThatReturnsATreeSaysSo(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	for _, set := range []bool{false, true} {
		inv := proto.CloneOf(k.states["spec"].GetInvoke())
		inv.ReturnsTree = set
		req, err := r.request(t.Context(), "spec", inv, "cause")
		if err != nil {
			t.Fatal(err)
		}
		var data eventsv1alpha1.InvocationRequested
		if err := unpack(req, &data); err != nil {
			t.Fatal(err)
		}
		doc, err := events.Document(&data)
		if err != nil {
			t.Fatal(err)
		}
		if doc.GetReturnsTree() != set {
			t.Errorf("with returns_tree %v on the state, the document has returns_tree %v", set, doc.GetReturnsTree())
		}
	}
}
