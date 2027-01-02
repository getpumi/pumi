// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	"form31.dev/form31/api/gen/form31/runner/v1alpha1/runnerv1alpha1connect"
	"form31.dev/form31/internal/controlplane/embeddedlog"
)

// deadlineExceeded reports whether err says that a call's deadline passed.
func deadlineExceeded(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || connect.CodeOf(err) == connect.CodeDeadlineExceeded
}

// runnerClient returns the client of runner-a, which claimedCheck claims as,
// that Client gives embedded mode.
func runnerClient(t *testing.T, s *Service) runnerv1alpha1connect.RunnerServiceClient {
	t.Helper()
	conn, err := s.Client(Identity{Caller: CallerRunner, Principal: "runner-a", Roles: []string{RoleGate}, Tenant: embeddedlog.Tenant})
	if err != nil {
		t.Fatal(err)
	}
	return runnerv1alpha1connect.NewRunnerServiceClient(conn)
}

// TestAStalledCallIsGivenUpAtItsDeadline: a heartbeat through Client that the
// control plane does not answer, here because another call holds the leases,
// returns at its deadline and does not wait for the answer (decision 0744).
func TestAStalledCallIsGivenUpAtItsDeadline(t *testing.T) {
	t.Parallel()
	s := testService(t)
	_, claimed := claimedCheck(t, s)
	runner := runnerClient(t, s)
	s.runs.leaseMu.Lock()
	defer s.runs.leaseMu.Unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := runner.Heartbeat(ctx, &runnerv1alpha1.HeartbeatRequest{
			Invocation: "invocation-1", LeaseNumber: claimed.GetLeaseNumber(),
		})
		done <- err
	}()
	select {
	case err := <-done:
		if !deadlineExceeded(err) {
			t.Errorf("the stalled heartbeat = %v, want deadline exceeded", err)
		}
	case <-time.After(10 * time.Second):
		t.Error("the stalled heartbeat did not return 10 s after its deadline")
	}
}

// TestACallPastItsDeadlineIsNotStarted: InProcess refuses a call whose deadline
// has passed before the server sees it, so that nothing is done for it
// (decision 0744).
func TestACallPastItsDeadlineIsNotStarted(t *testing.T) {
	t.Parallel()
	past, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	_, err := InProcess(connect.NewServer()).NewClientStream(past, connect.Spec{
		StreamType: connect.StreamTypeUnary, Procedure: runnerv1alpha1connect.RunnerServiceSendLogProcedure,
	})
	if !deadlineExceeded(err) {
		t.Errorf("the start of a call past its deadline = %v, want deadline exceeded", err)
	}
}

// TestACallWithADeadlineKeepsAnErrorBeforeTheRequestIsRead: a call with a
// deadline ahead that the server refuses before it reads the request, here one
// of a procedure that it does not have, gets the server's error, as a call
// without a deadline does.
func TestACallWithADeadlineKeepsAnErrorBeforeTheRequestIsRead(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	runner := runnerv1alpha1connect.NewRunnerServiceClient(connect.NewClient(InProcess(connect.NewServer())))
	if _, err := runner.Heartbeat(ctx, &runnerv1alpha1.HeartbeatRequest{}); connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Errorf("the call of a procedure that the server does not have = %v, want unimplemented", err)
	}
}

// TestAHeartbeatThatWasGivenUpDoesNotRenewTheLease: a heartbeat whose context
// is done when it reaches the handler fails and leaves the lease's end as it
// was (decision 0744).
func TestAHeartbeatThatWasGivenUpDoesNotRenewTheLease(t *testing.T) {
	t.Parallel()
	s := testService(t)
	h, claimed := claimedCheck(t, s)
	before := s.runs.leases["invocation-1"].deadline
	past, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	_, err := h.Heartbeat(past, &runnerv1alpha1.HeartbeatRequest{Invocation: "invocation-1", LeaseNumber: claimed.GetLeaseNumber()})
	if !deadlineExceeded(err) {
		t.Errorf("the heartbeat = %v, want deadline exceeded", err)
	}
	if after := s.runs.leases["invocation-1"].deadline; !after.Equal(before) {
		t.Errorf("the lease ends at %v after the heartbeat, want still %v", after, before)
	}
}

// TestARenewalGivenUpWhileItWaitsDoesNotRenewTheLease: a renewal that waits
// for the leases while its call is given up fails once it holds them, and
// leaves the lease's end as it was (decision 0744). The sleep lets the renewal
// reach the lock; a renewal that is later than that fails the same way.
func TestARenewalGivenUpWhileItWaitsDoesNotRenewTheLease(t *testing.T) {
	t.Parallel()
	s := testService(t)
	_, claimed := claimedCheck(t, s)
	before := s.runs.leases["invocation-1"].deadline
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	s.runs.leaseMu.Lock()
	go func() {
		_, err := s.renew(ctx, "invocation-1", claimed.GetLeaseNumber())
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	s.runs.leaseMu.Unlock()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("the renewal given up while it waited = %v, want canceled", err)
	}
	if after := s.runs.leases["invocation-1"].deadline; !after.Equal(before) {
		t.Errorf("the lease ends at %v after the renewal, want still %v", after, before)
	}
}

// TestACallWithADeadlineAheadIsAnswered: a heartbeat through Client whose
// deadline has not passed gets the control plane's answer: the renewed lease,
// or, under a lease that is not current, the code aborted, on which the runner
// stops the run (decision 0205).
func TestACallWithADeadlineAheadIsAnswered(t *testing.T) {
	t.Parallel()
	s := testService(t)
	_, claimed := claimedCheck(t, s)
	runner := runnerClient(t, s)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	beat := func(lease int64) (*runnerv1alpha1.HeartbeatResponse, error) {
		return runner.Heartbeat(ctx, &runnerv1alpha1.HeartbeatRequest{Invocation: "invocation-1", LeaseNumber: lease})
	}
	res, err := beat(claimed.GetLeaseNumber())
	if err != nil || res.GetLeaseTimeout().AsDuration() != s.runs.leaseTimeout {
		t.Errorf("the heartbeat = %v, %v; want the lease timeout %v", res, err, s.runs.leaseTimeout)
	}
	if _, err := beat(claimed.GetLeaseNumber() + 1); connect.CodeOf(err) != connect.CodeAborted {
		t.Errorf("the heartbeat under a lease that is not current = %v, want aborted", err)
	}
}
