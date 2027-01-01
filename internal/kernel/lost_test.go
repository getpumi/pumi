// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package kernel

import (
	"testing"

	"google.golang.org/protobuf/proto"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	"getpumi.dev/pumi/internal/kernel/workflow"
)

// leaseEvent returns the event of the lease data about invocation, as the
// control plane appends it.
func leaseEvent(t *testing.T, data proto.Message, invocation string) *cloudeventsv1.CloudEvent {
	t.Helper()
	e, err := events.New(data, events.Attributes{
		ID: "lease-" + string(data.ProtoReflect().Descriptor().Name()) + "-" + invocation, Source: "/controlplane",
		Subject: invocation, Tenant: "kernel",
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// lostRun returns the client of a kernel that starts again while the run of
// state was requested and granted a lease, whose lease.expired says whether the
// process that held it ended, and recovers the run. The control plane denies the
// actions denied.
func lostRun(t *testing.T, state string, processEnded bool, denied ...string) *scriptClient {
	t.Helper()
	c := &scriptClient{deny: map[string]bool{}}
	for _, action := range denied {
		c.deny[action] = true
	}
	k, r := pushKernel(t, c)
	r.state = state
	if err := k.follow(mustRequest(t, r, state, k.states[state].GetInvoke())); err != nil {
		t.Fatal(err)
	}
	for _, data := range []proto.Message{
		&eventsv1alpha1.LeaseGranted{Lease: r.invocation, Holder: "runner", Number: 1},
		&eventsv1alpha1.LeaseExpired{Lease: r.invocation, Number: 1, ProcessEnded: processEnded},
	} {
		if err := k.follow(leaseEvent(t, data, r.invocation)); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.recoverInDoubt(t.Context()); err != nil {
		t.Fatal(err)
	}
	return c
}

// Verifies: SVC-008
func TestALostPushUsesAnAttempt(t *testing.T) {
	t.Parallel()
	fired := firedOf(t, lostRun(t, "pushing", true))
	if len(fired) != 1 || fired[0].GetToState() != "pushing" || fired[0].GetLostRun() {
		t.Fatalf("the kernel fired %v, want the retry of pushing with no lost_run", fired)
	}
}

// Verifies: SVC-008
func TestALostAgentRunRunsAgain(t *testing.T) {
	t.Parallel()
	t.Run("the process ended", func(t *testing.T) {
		t.Parallel()
		fired := firedOf(t, lostRun(t, "implementing", true))
		if len(fired) != 1 || fired[0].GetTrigger() != InDoubt || fired[0].GetToState() != "implementing" || !fired[0].GetLostRun() {
			t.Fatalf("the kernel fired %v, want the retry of implementing on in-doubt with lost_run", fired)
		}
	})
	t.Run("the lease ended while pumi ran", func(t *testing.T) {
		t.Parallel()
		fired := firedOf(t, lostRun(t, "implementing", false))
		if len(fired) != 1 || fired[0].GetTrigger() != InDoubt || fired[0].GetLostRun() {
			t.Fatalf("the kernel fired %v, want the retry on in-doubt with no lost_run", fired)
		}
	})
	t.Run("the hard cap denies the run again", func(t *testing.T) {
		t.Parallel()
		fired := firedOf(t, lostRun(t, "implementing", true, "retry"))
		if len(fired) != 1 || fired[0].GetAction() != "escalate" || fired[0].GetLostRun() {
			t.Fatalf("the kernel fired %v, want the escalation to a person with no lost_run", fired)
		}
	})
	t.Run("a check is granted again", func(t *testing.T) {
		t.Parallel()
		if fired := firedOf(t, lostRun(t, "checking", true)); len(fired) != 0 {
			t.Fatalf("the kernel fired %v for a check in doubt, want no transition", fired)
		}
	})
	t.Run("a result that is no verdict", func(t *testing.T) {
		t.Parallel()
		k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
		finished := judged(t, k, r, "plan-review", provedReview, "tree-2", nil)
		got, err := r.checkResult(t.Context(), finished)
		if err != nil || got != workflow.InDoubt {
			t.Fatalf("checkResult = %q, %v; want in-doubt", got, err)
		}
	})
}
