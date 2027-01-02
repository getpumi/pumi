// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
)

// TestTheInvocationDocumentCarriesTheStatesModelRole: the spike's
// implementing state starts a harness with the model role implementer, and
// the kernel writes the role into the invocation document (decision
// 0233).
func TestTheInvocationDocumentCarriesTheStatesModelRole(t *testing.T) {
	t.Parallel()
	p := cancelForm31(t, "spike", caseSettings{})
	p.doSteps(addPlanA)
	requested := kernelEvents(p.events(), events.TypeInvocationRequested, casePlan)
	if len(requested) != 1 {
		t.Fatalf("the kernel requested %d invocations, want 1", len(requested))
	}
	doc := &runnerv1alpha1.Invocation{}
	if err := proto.Unmarshal(dataOf(t, requested[0], &eventsv1alpha1.InvocationRequested{}).GetDocument(), doc); err != nil {
		t.Fatal(err)
	}
	if got := doc.GetModelRole(); got != "implementer" {
		t.Errorf("the document's model role = %q, want implementer", got)
	}
}
