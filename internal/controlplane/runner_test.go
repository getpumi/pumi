// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane_test

import (
	"bytes"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectinprocess"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	"form31.dev/form31/api/gen/form31/controlplane/v1alpha1/controlplanev1alpha1connect"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	"form31.dev/form31/api/gen/form31/runner/v1alpha1/runnerv1alpha1connect"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/controlplane/clocktest"
	"form31.dev/form31/internal/controlplane/embeddedlog"
)

// plane is an embedded control plane on a fake clock, with a kernel client
// and a gate runner client in-process.
type plane struct {
	svc    *controlplane.Service
	clock  *clocktest.Clock
	kernel controlplanev1alpha1connect.ControlPlaneServiceClient
	runner runnerv1alpha1connect.RunnerServiceClient
}

// newPlane returns an embedded control plane on log with a fake clock.
func newPlane(t *testing.T, log *embeddedlog.Log) plane {
	t.Helper()
	return newPlaneWith(t, log, func(*controlplane.Config) {})
}

// newPlaneWith is newPlane with the configuration that adjust changes.
func newPlaneWith(t *testing.T, log *embeddedlog.Log, adjust func(*controlplane.Config)) plane {
	t.Helper()
	clock := clocktest.New()
	cfg := config()
	cfg.Clock = clock
	adjust(&cfg)
	svc, err := controlplane.New(log, cfg)
	if err != nil {
		t.Fatal(err)
	}
	dial := func(id controlplane.Identity) *connect.Client {
		server, err := svc.Server(id)
		if err != nil {
			t.Fatal(err)
		}
		return connect.NewClient(connectinprocess.New(server))
	}
	return plane{
		svc: svc, clock: clock,
		kernel: controlplanev1alpha1connect.NewControlPlaneServiceClient(dial(identity(controlplane.CallerKernel))),
		runner: runnerv1alpha1connect.NewRunnerServiceClient(dial(identity(controlplane.CallerRunner))),
	}
}

// requestCheck has the kernel request a check in the gate role named
// invocation.
func (p plane) requestCheck(t *testing.T, invocation string) {
	t.Helper()
	p.request(t, invocation, &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "tests", Version: "1"})
}

// request has the kernel request an invocation of component in the gate
// role named invocation.
func (p plane) request(t *testing.T, invocation string, component *harnessv1alpha1.Component) {
	t.Helper()
	data, err := events.InvocationRequested("plan-a", &runnerv1alpha1.Invocation{
		Invocation: invocation, IdempotencyKey: "key-" + invocation, Role: harnessv1alpha1.Role_ROLE_GATE, Component: component,
	})
	if err != nil {
		t.Fatal(err)
	}
	e, err := events.New(data, events.Attributes{ID: "request-" + invocation, Source: "/kernel", Subject: "plan-a", Tenant: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.kernel.Append(t.Context(), &controlplanev1alpha1.AppendRequest{Events: []*cloudeventsv1.CloudEvent{e}}); err != nil {
		t.Fatal(err)
	}
}

// claim claims an invocation that is ready.
func (p plane) claim(t *testing.T) *runnerv1alpha1.ClaimResponse {
	t.Helper()
	res, err := p.runner.Claim(t.Context(), &runnerv1alpha1.ClaimRequest{ProtocolVersions: []*runnerv1alpha1.ProtocolVersion{{Major: 0, Minor: 1}}})
	if err != nil || res.GetInvocation() == nil {
		t.Fatalf("Claim = %v, %v; want an invocation", res, err)
	}
	return res
}

// head returns the head of the log.
func (p plane) head(t *testing.T) uint64 {
	t.Helper()
	res, err := p.kernel.Query(t.Context(), &controlplanev1alpha1.QueryRequest{})
	if err != nil {
		t.Fatal(err)
	}
	return res.GetHead()
}

// openLogIn opens the embedded log of the clone dir and closes it when the
// test ends.
func openLogIn(t *testing.T, dir string) *embeddedlog.Log {
	t.Helper()
	log, err := embeddedlog.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	return log
}

// count returns the number of events of typ in the log.
func (p plane) count(t *testing.T, typ string) int {
	t.Helper()
	res, err := p.kernel.Query(t.Context(), &controlplanev1alpha1.QueryRequest{Filter: &controlplanev1alpha1.Filter{Types: []string{typ}}})
	if err != nil {
		t.Fatal(err)
	}
	return len(res.GetEvents())
}

// TestClaimReturnsNoInvocationWhenTheWaitEnds: Claim is a long poll that
// returns no invocation, with the protocol version, when none is ready
// before the wait of the wiring ends.
func TestClaimReturnsNoInvocationWhenTheWaitEnds(t *testing.T) {
	t.Parallel()
	p := newPlane(t, openLog(t))
	type claimed struct {
		res *runnerv1alpha1.ClaimResponse
		err error
	}
	done := make(chan claimed, 1)
	go func() {
		res, err := p.runner.Claim(t.Context(), &runnerv1alpha1.ClaimRequest{ProtocolVersions: []*runnerv1alpha1.ProtocolVersion{{Major: 0, Minor: 1}}})
		done <- claimed{res, err}
	}()
	<-p.clock.Added
	p.clock.Advance(controlplane.DefaultClaimWait)
	got := <-done
	if got.err != nil || got.res.GetInvocation() != nil || got.res.GetProtocolVersion().GetMinor() != 1 {
		t.Fatalf("Claim = %v, %v; want no invocation and the protocol version 1.0", got.res, got.err)
	}
}

// TestSendLogKeepsTheRecentOutputOfARunningInvocation: the control plane
// keeps the latest output of a running invocation outside the event log,
// and drops it when the invocation ends (decision 0034).
func TestSendLogKeepsTheRecentOutputOfARunningInvocation(t *testing.T) {
	t.Parallel()
	p := newPlane(t, openLog(t))
	p.requestCheck(t, "invocation-1")
	res := p.claim(t)
	head := p.head(t)
	for _, line := range []string{"first\n", "second\n"} {
		if _, err := p.runner.SendLog(t.Context(), &runnerv1alpha1.SendLogRequest{
			Invocation: "invocation-1", LeaseNumber: res.GetLeaseNumber(), Output: []byte(line),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if got := p.svc.RecentLog("invocation-1"); string(got) != "first\nsecond\n" {
		t.Errorf("RecentLog = %q, want both batches", got)
	}
	if n := p.head(t); n != head {
		t.Errorf("the log has %d events after the batches, want %d: the output stays out of it", n, head)
	}
	big := bytes.Repeat([]byte("x"), 1<<20)
	if _, err := p.runner.SendLog(t.Context(), &runnerv1alpha1.SendLogRequest{
		Invocation: "invocation-1", LeaseNumber: res.GetLeaseNumber(), Output: append(big, '\n'),
	}); err != nil {
		t.Fatal(err)
	}
	if got := p.svc.RecentLog("invocation-1"); len(got) != 1<<20 || got[len(got)-1] != '\n' {
		t.Errorf("RecentLog holds %d bytes, want the last 1 MiB", len(got))
	}
	p.clock.Advance(res.GetLeaseTimeout().AsDuration())
	if got := p.svc.RecentLog("invocation-1"); got != nil {
		t.Errorf("RecentLog after the lease expired = %d bytes, want none", len(got))
	}
}

// TestALeaseInTheLogExpiresAfterARestart: a control plane that starts on a
// log with a current lease sets its timer again, so the lease still
// expires when its runner is gone.
func TestALeaseInTheLogExpiresAfterARestart(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	log, err := embeddedlog.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	first := newPlane(t, log)
	first.requestCheck(t, "invocation-1")
	res := first.claim(t)
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	second := newPlane(t, openLogIn(t, dir))
	second.clock.Advance(res.GetLeaseTimeout().AsDuration() - time.Second)
	if n := second.count(t, events.TypeLeaseExpired); n != 0 {
		t.Fatalf("the lease expired before its timeout")
	}
	second.clock.Advance(time.Second)
	if n := second.count(t, events.TypeLeaseExpired); n != 1 {
		t.Fatalf("the log holds %d lease.expired events after the timeout, want 1", n)
	}
	if got := second.claim(t); got.GetLeaseNumber() != 2 {
		t.Fatalf("the reclaim has lease %d, want 2", got.GetLeaseNumber())
	}
}

// TestAControlPlaneWithTheOnlyRunnerExpiresTheLeasesOfTheLogAtOnce: a
// control plane that is told that the only runner runs in its own process, as
// in embedded mode, expires each lease that the log holds as current when it
// starts, without waiting for the lease's timeout, with the lease.expired
// that the timeout would write, so the invocation is claimed again at once
// (decision 0588).
func TestAControlPlaneWithTheOnlyRunnerExpiresTheLeasesOfTheLogAtOnce(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	log, err := embeddedlog.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	first := newPlane(t, log)
	first.requestCheck(t, "invocation-1")
	first.claim(t)
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	second := newPlaneWith(t, openLogIn(t, dir), func(cfg *controlplane.Config) { cfg.ExpireLeasesAtStart = true })
	if n := second.count(t, events.TypeLeaseExpired); n != 1 {
		t.Fatalf("the log holds %d lease.expired events when the control plane has started, want 1", n)
	}
	if got := second.claim(t); got.GetLeaseNumber() != 2 {
		t.Fatalf("the reclaim has lease %d, want 2", got.GetLeaseNumber())
	}
}

// expiredLeases returns the data of the lease.expired events of the log.
func (p plane) expiredLeases(t *testing.T) []*eventsv1alpha1.LeaseExpired {
	t.Helper()
	res, err := p.kernel.Query(t.Context(), &controlplanev1alpha1.QueryRequest{Filter: &controlplanev1alpha1.Filter{Types: []string{events.TypeLeaseExpired}}})
	if err != nil {
		t.Fatal(err)
	}
	var out []*eventsv1alpha1.LeaseExpired
	for _, e := range res.GetEvents() {
		var data eventsv1alpha1.LeaseExpired
		if err := e.GetEvent().GetProtoData().UnmarshalTo(&data); err != nil {
			t.Fatal(err)
		}
		out = append(out, &data)
	}
	return out
}

// TestALeaseExpiredAtStartIsMarked: the lease.expired of a lease that the
// control plane expires when it starts says that the process that held it ended,
// and one whose timer expires while the control plane runs does not (decision
// 0761).
//
// Verifies: SVC-008
func TestALeaseExpiredAtStartIsMarked(t *testing.T) {
	t.Parallel()
	dir := newClone(t)
	log, err := embeddedlog.Open(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	first := newPlane(t, log)
	first.requestCheck(t, "invocation-1")
	first.claim(t)
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	second := newPlaneWith(t, openLogIn(t, dir), func(cfg *controlplane.Config) { cfg.ExpireLeasesAtStart = true })
	expired := second.expiredLeases(t)
	if len(expired) != 1 || !expired[0].GetProcessEnded() {
		t.Fatalf("the lease.expired events at the start are %v, want one with process_ended", expired)
	}
	// The reclaim's lease runs out while the control plane runs.
	res := second.claim(t)
	second.clock.Advance(res.GetLeaseTimeout().AsDuration())
	expired = second.expiredLeases(t)
	if len(expired) != 2 || expired[1].GetProcessEnded() {
		t.Fatalf("the lease.expired events are %v, want a second one with no process_ended", expired)
	}
}

// TestNoLeaseExpiresWhileTheProcessStops: once the process of the control plane
// begins to stop, a lease whose timeout ends stays current in the log, so that
// the next start expires it as one whose process ended (decision 0761).
//
// Verifies: SVC-008
func TestNoLeaseExpiresWhileTheProcessStops(t *testing.T) {
	t.Parallel()
	stopping := make(chan struct{})
	p := newPlaneWith(t, openLogIn(t, newClone(t)), func(cfg *controlplane.Config) { cfg.Stopping = stopping })
	p.requestCheck(t, "invocation-1")
	timeout := p.claim(t).GetLeaseTimeout().AsDuration()
	p.clock.Advance(timeout)
	if n := p.count(t, events.TypeLeaseExpired); n != 1 {
		t.Fatalf("the log holds %d lease.expired events before the stop, want 1", n)
	}
	p.claim(t)
	close(stopping)
	p.clock.Advance(timeout)
	if n := p.count(t, events.TypeLeaseExpired); n != 1 {
		t.Fatalf("the log holds %d lease.expired events after the stop, want still 1", n)
	}
}

// TestServerRefusesARunnerWithoutItsRoles: a runner's identity names the
// roles of the invocations it takes, gate or agent (decision 0024).
func TestServerRefusesARunnerWithoutItsRoles(t *testing.T) {
	t.Parallel()
	svc := newService(t)
	for name, roles := range map[string][]string{
		"no role":         nil,
		"a person's role": {"maintainer"},
	} {
		id := controlplane.Identity{Caller: controlplane.CallerRunner, Principal: "r", Roles: roles, Tenant: embeddedlog.Tenant}
		if _, err := svc.Server(id); err == nil {
			t.Errorf("Server for a runner with %s succeeded, want an error", name)
		}
	}
}

// TestAnAgentRunOrExternalActionIsNotClaimedAgainAfterItsLeaseExpires: an
// agent run or an external action whose lease expired without a result may
// have run, so no runner claims it again. The kernel recovers it: an agent
// run runs again as a new invocation, and the kernel asks the adapter of an
// external action whether the action happened (decision 0191). A check is
// claimed again, as TestALeaseInTheLogExpiresAfterARestart shows.
func TestAnAgentRunOrExternalActionIsNotClaimedAgainAfterItsLeaseExpires(t *testing.T) {
	t.Parallel()
	for name, kind := range map[string]harnessv1alpha1.Component_Kind{
		"agent run":       harnessv1alpha1.Component_KIND_AGENT_RUN,
		"external action": harnessv1alpha1.Component_KIND_EXTERNAL_ACTION,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := newPlane(t, openLog(t))
			p.request(t, "invocation-1", &harnessv1alpha1.Component{Kind: kind, Name: "component", Version: "1"})
			res := p.claim(t)
			p.clock.Advance(res.GetLeaseTimeout().AsDuration())
			if n := p.count(t, events.TypeLeaseExpired); n != 1 {
				t.Fatalf("the log holds %d lease.expired events after the timeout, want 1", n)
			}
			for len(p.clock.Added) > 0 {
				<-p.clock.Added
			}
			type claimed struct {
				res *runnerv1alpha1.ClaimResponse
				err error
			}
			done := make(chan claimed, 1)
			go func() {
				res, err := p.runner.Claim(t.Context(), &runnerv1alpha1.ClaimRequest{ProtocolVersions: []*runnerv1alpha1.ProtocolVersion{{Major: 0, Minor: 1}}})
				done <- claimed{res, err}
			}()
			<-p.clock.Added
			p.clock.Advance(controlplane.DefaultClaimWait)
			if got := <-done; got.err != nil || got.res.GetInvocation() != nil {
				t.Fatalf("Claim = %v, %v; want no invocation: the %s's lease expired", got.res, got.err, name)
			}
			if n := p.count(t, events.TypeLeaseGranted); n != 1 {
				t.Errorf("the log holds %d lease.granted events, want 1", n)
			}
		})
	}
}
