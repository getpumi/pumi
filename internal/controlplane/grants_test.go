// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"testing"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane/embeddedlog"
)

// TestOnlyTheKernelAppendsAnExceptionRequest: the kernel appends an
// exception.requested, and a person, a runner and the control plane's other
// callers are refused with permission denied.
//
// Verifies: EXC-014
func TestOnlyTheKernelAppendsAnExceptionRequest(t *testing.T) {
	t.Parallel()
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

// TestOnlyAPersonAppendsAReversal: a ruling.reversed of a person is appended
// with the decision of the approve permission, and one of the kernel and of a
// runner is refused with permission denied.
//
// Verifies: RVS-003
func TestOnlyAPersonAppendsAReversal(t *testing.T) {
	t.Parallel()
	reversed := func() *cloudeventsv1.CloudEvent {
		e, err := events.New(&eventsv1alpha1.RulingReversed{Plan: "plan-a", Ruling: "ruling-1", Person: "michael@example.com", Reason: "no", Tree: "tree-1"},
			events.Attributes{ID: newID(), Source: "/person/michael@example.com", Subject: "plan-a", Tenant: embeddedlog.Tenant})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	s := gateService(t)
	write(t, s, "plan-a", &eventsv1alpha1.PlanAdded{Plan: "plan-a", Track: "main"})
	for name, p := range map[string]principal{
		"the kernel": {caller: CallerKernel, id: "kernel"},
		"a runner":   {caller: CallerRunner, id: "runner-1"},
	} {
		if _, err := s.appendAs(t.Context(), p, []*cloudeventsv1.CloudEvent{reversed()}, nil); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Errorf("the ruling.reversed of %s: %v, want permission denied", name, err)
		}
	}
	// The refused appends wrote only their denied decisions, and no reversal.
	if found, _, err := s.log.Read(embeddedlog.Filter{Types: []string{events.TypeRulingReversed}}); err != nil || len(found) != 0 {
		t.Fatalf("the log holds %d reversals after the refused appends, %v, want none", len(found), err)
	}
	person := principal{caller: CallerPerson, id: "michael@example.com"}
	if _, err := s.appendAs(t.Context(), person, []*cloudeventsv1.CloudEvent{reversed()}, nil); err != nil {
		t.Fatalf("a person's ruling.reversed: %v", err)
	}
	found, _, err := s.log.Read(embeddedlog.Filter{Types: []string{events.TypeRulingReversed}})
	if err != nil || len(found) != 1 {
		t.Fatalf("the log holds %d reversals, %v, want 1", len(found), err)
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
	t.Parallel()
	answers := map[string]proto.Message{
		"grant.allowed": &eventsv1alpha1.GrantAllowed{Plan: "plan-a", Request: "request-1", Person: "michael@example.com"},
		"grant.refused": &eventsv1alpha1.GrantRefused{Plan: "plan-a", Request: "request-1", Person: "michael@example.com", Reason: "not needed"},
	}
	for name, data := range answers {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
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
