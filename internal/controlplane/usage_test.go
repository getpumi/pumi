// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"bytes"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane/embeddedlog"
)

// claimedCheck returns a runner's handler and its claim of the check
// invocation-1 of plan-a, which s has been asked to run.
func claimedCheck(t *testing.T, s *Service) (*runnerHandler, *runnerv1alpha1.ClaimResponse) {
	t.Helper()
	doc := &runnerv1alpha1.Invocation{
		Invocation: "invocation-1", IdempotencyKey: "key-1", Role: harnessv1alpha1.Role_ROLE_GATE,
		Component: &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "tests", Version: "1"},
	}
	requested, err := events.InvocationRequested("plan-a", doc)
	if err != nil {
		t.Fatal(err)
	}
	write(t, s, "plan-a", requested)
	h := &runnerHandler{svc: s, id: Identity{Caller: CallerRunner, Principal: "runner-a", Roles: []string{RoleGate}}}
	claimed, err := h.Claim(t.Context(), &runnerv1alpha1.ClaimRequest{ProtocolVersions: []*runnerv1alpha1.ProtocolVersion{{Major: 0, Minor: 1}}})
	if err != nil || claimed.GetInvocation() == nil {
		t.Fatalf("Claim = %v, %v; want an invocation", claimed, err)
	}
	return h, claimed
}

// recordedTokens returns the tokens of the usage.recorded events of
// invocation-1, in log order.
func recordedTokens(t *testing.T, s *Service) []int64 {
	t.Helper()
	var out []int64
	entries, _, err := s.log.Read(embeddedlog.Filter{Subject: "invocation-1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		u := &eventsv1alpha1.UsageRecorded{}
		if e.Event.GetType() == events.TypeUsageRecorded && e.Event.GetProtoData().UnmarshalTo(u) == nil {
			out = append(out, u.GetUsage().GetTokens())
		}
	}
	return out
}

// TestAFailedAppendOfUsageDoesNotFailTheHeartbeat: when the log fails to
// append usage.recorded, the heartbeat still answers with the lease renewed,
// the control plane logs the error, and a later heartbeat whose usage differs
// from the last one recorded records it (decision 0686).
//
// Verifies: SPD-002
func TestAFailedAppendOfUsageDoesNotFailTheHeartbeat(t *testing.T) {
	t.Parallel()
	s := testService(t)
	var logged bytes.Buffer
	s.runs.logger = slog.New(slog.NewTextHandler(&logged, nil))
	h, claimed := claimedCheck(t, s)
	beat := func(tokens int64) (*runnerv1alpha1.HeartbeatResponse, error) {
		return h.Heartbeat(t.Context(), &runnerv1alpha1.HeartbeatRequest{
			Invocation: "invocation-1", LeaseNumber: claimed.GetLeaseNumber(),
			Usage: &eventsv1alpha1.InvocationResult_Usage{Tokens: tokens},
		})
	}

	s.appendHook = func(e *cloudeventsv1.CloudEvent) error {
		if e.GetType() == events.TypeUsageRecorded {
			return errors.New("the disk is full")
		}
		return nil
	}
	res, err := beat(100)
	if err != nil {
		t.Fatalf("the heartbeat with a usage that the log failed to record = %v, want it answered", err)
	}
	if res.GetLeaseTimeout().AsDuration() != s.runs.leaseTimeout {
		t.Errorf("the lease timeout of the answer is %v, want the renewed %v", res.GetLeaseTimeout().AsDuration(), s.runs.leaseTimeout)
	}
	if got := recordedTokens(t, s); len(got) != 0 {
		t.Errorf("the log holds the usages %v after the failed append, want none", got)
	}
	if !strings.Contains(logged.String(), "the disk is full") {
		t.Errorf("the control plane logged %q, want the error of the append", logged.String())
	}

	s.appendHook = nil
	if _, err := beat(100); err != nil {
		t.Fatalf("the next heartbeat = %v", err)
	}
	if got := recordedTokens(t, s); !slices.Equal(got, []int64{100}) {
		t.Errorf("the log holds the usages %v after the next heartbeat, want [100]", got)
	}
}
