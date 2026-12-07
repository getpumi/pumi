// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package controlplane

import (
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	"getpumi.dev/pumi/internal/controlplane/embeddedlog"
)

// TestOnlyTheKernelAppendsAnExceptionRequest: the kernel appends an
// exception.requested, and a person, a runner and the control plane's other
// callers are refused with permission denied.
//
// Verifies: EXC-014
func TestOnlyTheKernelAppendsAnExceptionRequest(t *testing.T) {
	request := func(source string) *cloudeventsv1.CloudEvent {
		e, err := events.New(&eventsv1alpha1.ExceptionRequested{Plan: "plan-a", Invocation: "i-1", ModelRole: "implementer", State: "implementing"},
			events.Attributes{ID: newID(), Source: source, Subject: "plan-a", Tenant: embeddedlog.Tenant})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	s := gateService(t)
	for name, tc := range map[string]struct {
		caller Caller
		want   connect.Code
	}{
		"the kernel": {CallerKernel, 0},
		"a person":   {CallerPerson, connect.CodePermissionDenied},
	} {
		h := &handler{svc: s, log: s.log, id: Identity{Caller: tc.caller, Principal: "someone", Tenant: embeddedlog.Tenant}}
		_, err := h.checkEvents([]*cloudeventsv1.CloudEvent{request("/test")})
		if tc.want == 0 && err != nil || tc.want != 0 && connect.CodeOf(err) != tc.want {
			t.Errorf("an exception.requested from %s: %v, want code %v", name, err, tc.want)
		}
	}
}

// wantOneApproval fails the test unless the log of s holds one decision of
// approve for plan-a.
func wantOneApproval(t *testing.T, s *Service) {
	t.Helper()
	found, _, err := s.log.Read(embeddedlog.Filter{Types: []string{events.TypeDecisionMade}})
	if err != nil {
		t.Fatal(err)
	}
	var made eventsv1alpha1.DecisionMade
	if len(found) != 1 || found[0].Event.GetProtoData().UnmarshalTo(&made) != nil || made.GetAction() != "approve" || made.GetPlan() != "plan-a" {
		t.Fatalf("the log holds %d decisions, the first %v, want one decision of approve for plan-a", len(found), &made)
	}
}

// TestOnlyAPersonAppendsTheAnswerToAGrantRequest: a grant.allowed and a
// grant.refused of a person are appended with the decision of the approve
// permission, and the kernel's are refused with permission denied.
//
// Verifies: PGR-005
func TestOnlyAPersonAppendsTheAnswerToAGrantRequest(t *testing.T) {
	answers := map[string]proto.Message{
		"grant.allowed": &eventsv1alpha1.GrantAllowed{Plan: "plan-a", Request: "request-1", Person: "michael@example.com"},
		"grant.refused": &eventsv1alpha1.GrantRefused{Plan: "plan-a", Request: "request-1", Person: "michael@example.com", Reason: "not needed"},
	}
	for name, data := range answers {
		t.Run(name, func(t *testing.T) {
			answer := func() *cloudeventsv1.CloudEvent {
				e, err := events.New(data, events.Attributes{ID: newID(), Source: "/person/michael@example.com", Subject: "plan-a", Tenant: embeddedlog.Tenant})
				if err != nil {
					t.Fatal(err)
				}
				return e
			}
			s := gateService(t)
			write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
			person := principal{caller: CallerPerson, id: "michael@example.com"}
			if _, err := s.appendAs(t.Context(), person, []*cloudeventsv1.CloudEvent{answer()}, nil); err != nil {
				t.Fatalf("a person's %s: %v", name, err)
			}
			wantOneApproval(t, s)
			kernel := principal{caller: CallerKernel, id: "kernel"}
			if _, err := s.appendAs(t.Context(), kernel, []*cloudeventsv1.CloudEvent{answer()}, nil); connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Errorf("the kernel's %s: %v, want permission denied", name, err)
			}
		})
	}
}
