// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"context"
	"fmt"
	"slices"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/durationpb"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	"form31.dev/form31/api/gen/form31/runner/v1alpha1/runnerv1alpha1connect"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// The roles that a runner's identity may name: the roles of the
// invocations it takes (decision 0024).
const (
	// RoleGate is the gate role.
	RoleGate = "gate"
	// RoleAgent is the agent role.
	RoleAgent = "agent"
)

// roleOf gives the name of each role of the invocation document.
var roleOf = map[harnessv1alpha1.Role]string{
	harnessv1alpha1.Role_ROLE_GATE:  RoleGate,
	harnessv1alpha1.Role_ROLE_AGENT: RoleAgent,
}

// supportedVersions are the versions of the runner protocol that the
// control plane supports, the latest two minor versions (decision 0041),
// newest first. Until Form 31 is stable the major version is 0 (decision 0334).
var supportedVersions = []*runnerv1alpha1.ProtocolVersion{{Major: 0, Minor: 1}}

// runnerHandler serves RunnerService to the callers with one identity.
type runnerHandler struct {
	runnerv1alpha1connect.UnimplementedRunnerServiceHandler

	svc *Service
	id  Identity
}

// checkRunnerRoles refuses a runner identity with no role or with a role
// other than gate and agent.
func checkRunnerRoles(id Identity) error {
	if len(id.Roles) == 0 {
		return fmt.Errorf("the identity of the runner %s names no role", id.Principal)
	}
	for _, role := range id.Roles {
		if role != RoleGate && role != RoleAgent {
			return fmt.Errorf("the identity of the runner %s names the role %q; a runner takes only %s and %s",
				id.Principal, role, RoleGate, RoleAgent)
		}
	}
	return nil
}

// refuseOthers returns the error of every call of RunnerService by a
// caller that is not a runner, and nil for a runner (decision 0156).
func (h *runnerHandler) refuseOthers() error {
	if h.id.Caller != CallerRunner {
		return connect.Errorf(connect.CodePermissionDenied,
			"only a runner calls RunnerService, not the %s (decision 0156)", h.id.Caller)
	}
	return nil
}

// chooseVersion returns the newest protocol version that the request and
// the control plane both support.
func chooseVersion(requested []*runnerv1alpha1.ProtocolVersion) (*runnerv1alpha1.ProtocolVersion, error) {
	if len(requested) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "the claim names no protocol version")
	}
	for _, v := range supportedVersions {
		if slices.ContainsFunc(requested, func(r *runnerv1alpha1.ProtocolVersion) bool { return proto.Equal(r, v) }) {
			return proto.CloneOf(v), nil
		}
	}
	return nil, connect.Errorf(connect.CodeFailedPrecondition,
		"the control plane supports none of the protocol versions of the claim; it supports %v", supportedVersions)
}

// Claim waits for an invocation in one of the runner's roles that has not
// finished and has no current lease, and claims the first one requested
// by appending lease.granted and invocation.started on the condition that
// the invocation is still at the version it read (decision 0153). It
// returns no invocation when none was ready before the wait ended.
func (h *runnerHandler) Claim(ctx context.Context, req *runnerv1alpha1.ClaimRequest) (*runnerv1alpha1.ClaimResponse, error) {
	if err := h.refuseOthers(); err != nil {
		return nil, err
	}
	version, err := chooseVersion(req.GetProtocolVersions())
	if err != nil {
		return nil, err
	}
	wait, stop := context.WithCancel(ctx)
	defer stop()
	timer := h.svc.runs.clock.AfterFunc(h.svc.runs.claimWait, stop)
	defer timer.Stop()
	for {
		head := h.svc.log.Head()
		res, err := h.svc.claim(h.id)
		if err != nil {
			return nil, err
		}
		if res != nil {
			res.ProtocolVersion = version
			return res, nil
		}
		if err := h.svc.log.Wait(wait, head); err != nil {
			if ctx.Err() != nil {
				return nil, connect.NewError(connect.CodeCanceled, "the claim was cancelled").WithCause(err)
			}
			if wait.Err() != nil {
				return &runnerv1alpha1.ClaimResponse{ProtocolVersion: version}, nil
			}
			return nil, logError(err)
		}
	}
}

// claim claims the first open invocation in one of id's roles that a
// runner may claim, and returns nil when there is none. The response says
// whether the model role of an agent run is on its fallback (decision
// 0246).
func (s *Service) claim(id Identity) (*runnerv1alpha1.ClaimResponse, error) {
	open, err := s.openInvocations()
	if err != nil {
		return nil, logError(err)
	}
	for _, doc := range open {
		if !slices.Contains(id.Roles, roleOf[doc.GetRole()]) {
			continue
		}
		res, err := s.claimOne(doc, id.Principal)
		if err != nil || res == nil {
			if err != nil {
				return nil, err
			}
			continue
		}
		if res.ModelRoleSwitched, err = s.roleSwitched(doc); err != nil {
			return nil, logError(err)
		}
		return res, nil
	}
	return nil, nil
}

// claimOne claims doc's invocation for holder when a runner may claim it,
// reading its state again when another append changed it first. A runner
// may claim an invocation that has not finished and has no current lease,
// and an invocation that is not a check only when it has had no lease.
func (s *Service) claimOne(doc *runnerv1alpha1.Invocation, holder string) (*runnerv1alpha1.ClaimResponse, error) {
	for {
		st, err := s.state(doc.GetInvocation())
		if err != nil {
			return nil, logError(err)
		}
		if st.finished {
			s.closeInvocation(doc.GetInvocation())
		}
		if !st.claimable() || (st.grant != nil && !idempotent(doc)) {
			return nil, nil
		}
		res, ok, err := s.grant(doc, holder, st)
		if err != nil {
			return nil, logError(err)
		}
		if ok {
			return res, nil
		}
	}
}

// idempotent reports whether doc's component may run again after a lease
// of it ended without a result: only a check, which runs again when it is
// in doubt. An agent run or an external action whose lease ended may have
// run, so it is granted only once, and the kernel recovers it: it runs an
// agent run again as a new invocation, and asks an external action's
// adapter whether the action happened (decisions 0191 and 0202).
func idempotent(doc *runnerv1alpha1.Invocation) bool {
	return doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_CHECK
}

// Heartbeat renews the runner's lease of the invocation, and then records the
// usage so far that the heartbeat carries when its tokens or cost changed
// (requirement SPD-002, decision 0685). It returns the lease timeout and the
// invocation's cancel request, if one was appended (decision 0035). A lease
// that is not current is aborted, and a call that the runner gave up before the
// renewal fails (decision 0744); neither renews the lease nor records anything.
// A record that the log fails to append is logged and does not fail the
// heartbeat: the lease is already renewed, and the next heartbeat whose usage
// differs from the last one recorded tries again (decision 0686).
func (h *runnerHandler) Heartbeat(ctx context.Context, req *runnerv1alpha1.HeartbeatRequest) (*runnerv1alpha1.HeartbeatResponse, error) {
	if err := h.refuseOthers(); err != nil {
		return nil, err
	}
	st, err := h.svc.current(req.GetInvocation(), req.GetLeaseNumber(), h.id.Principal)
	if err != nil {
		return nil, err
	}
	timeout, err := h.svc.renew(ctx, req.GetInvocation(), req.GetLeaseNumber())
	if err != nil {
		return nil, err
	}
	if err := h.svc.recordUsage(req.GetInvocation(), req.GetLeaseNumber(), h.id.Principal, st, req.GetUsage()); err != nil {
		return nil, err
	}
	cancel, err := h.svc.cancelOf(req.GetInvocation())
	if err != nil {
		return nil, err
	}
	available, err := h.svc.reviewsAvailable(req.GetInvocation())
	if err != nil {
		return nil, err
	}
	return &runnerv1alpha1.HeartbeatResponse{Cancel: cancel, LeaseTimeout: durationpb.New(timeout), ReviewsAvailable: available}, nil
}

// cancelOf returns the first cancel request in the log that names
// invocation, or that names the invocation's plan and no invocation, which
// cancels the plan's invocations (decisions 0170 and 0175), or nil when
// there is none.
func (s *Service) cancelOf(invocation string) (*runnerv1alpha1.HeartbeatResponse_Cancel, error) {
	found, _, err := s.log.Read(filter(&controlplanev1alpha1.Filter{Types: []string{events.TypeInvocationRequested, events.TypeCancelRequested}}, 0, 0))
	if err != nil {
		return nil, logError(err)
	}
	plan := ""
	for _, e := range found {
		r := &eventsv1alpha1.InvocationRequested{}
		if e.Event.GetType() == events.TypeInvocationRequested && e.Event.GetProtoData().UnmarshalTo(r) == nil && r.GetInvocation() == invocation {
			plan = r.GetPlan()
			break
		}
	}
	for _, e := range found {
		c := &eventsv1alpha1.CancelRequested{}
		if e.Event.GetType() != events.TypeCancelRequested || e.Event.GetProtoData().UnmarshalTo(c) != nil {
			continue
		}
		if c.GetInvocation() == invocation || (c.GetInvocation() == "" && plan != "" && c.GetPlan() == plan) {
			return &runnerv1alpha1.HeartbeatResponse_Cancel{RequestedBy: c.GetRequestedBy()}, nil
		}
	}
	return nil, nil
}

// SendLog keeps a batch of the invocation's log output with its recent
// output, outside the event log (decisions 0034 and 0163). A lease that is
// not current is aborted, and the batch is dropped.
func (h *runnerHandler) SendLog(_ context.Context, req *runnerv1alpha1.SendLogRequest) (*runnerv1alpha1.SendLogResponse, error) {
	if err := h.refuseOthers(); err != nil {
		return nil, err
	}
	if _, err := h.svc.current(req.GetInvocation(), req.GetLeaseNumber(), h.id.Principal); err != nil {
		return nil, err
	}
	if err := h.svc.keepOutput(req.GetInvocation(), req.GetLeaseNumber(), req.GetOutput()); err != nil {
		return nil, err
	}
	return &runnerv1alpha1.SendLogResponse{}, nil
}

// reportOf returns the appender of the table of decision 0156 for a report
// of doc's invocation, and the role of the runner's Cedar principal: an
// external action reports as one, whatever its role, and every other
// invocation reports in its role.
func reportOf(doc *runnerv1alpha1.Invocation) (events.Appender, string) {
	role := roleOf[doc.GetRole()]
	switch {
	case doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_EXTERNAL_ACTION:
		return events.AppenderRunnerReportExternalAction, role
	case doc.GetRole() == harnessv1alpha1.Role_ROLE_GATE:
		return events.AppenderRunnerReportGateRole, role
	}
	return events.AppenderRunnerReportAgentRole, role
}

// reportedOutcomes are the outcomes that a runner reports. The kernel
// resolves an invocation on recovery, not a runner.
var reportedOutcomes = []eventsv1alpha1.InvocationFinished_Outcome{
	eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED,
	eventsv1alpha1.InvocationFinished_OUTCOME_FAILED,
	eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED,
	eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED,
}

// Report appends invocation.result, the events the invocation's kind and
// role allow, invocation.finished and lease.released, all or none, while
// the runner's lease is current, and ends the lease (decisions 0035 and
// 0156). A verdict is decided with writeVerdict before it is written. A
// lease that is not current is aborted, and nothing is written.
func (h *runnerHandler) Report(ctx context.Context, req *runnerv1alpha1.ReportRequest) (*runnerv1alpha1.ReportResponse, error) {
	if err := h.refuseOthers(); err != nil {
		return nil, err
	}
	inv, number := req.GetInvocation(), req.GetLeaseNumber()
	st, err := h.svc.current(inv, number, h.id.Principal)
	if err != nil {
		return nil, err
	}
	doc, err := h.svc.document(inv)
	if err != nil {
		return nil, logError(err)
	}
	appender, role := reportOf(doc)
	evs, err := h.reported(req, doc, appender, st)
	if err != nil {
		return nil, err
	}
	p := principal{caller: CallerRunner, id: h.id.Principal, role: role}
	for {
		positions, err := h.svc.appendAs(ctx, p, evs, []*controlplanev1alpha1.Condition{atVersion(inv, st.version)})
		if connect.CodeOf(err) == connect.CodeAborted {
			if st, err = h.svc.current(inv, number, h.id.Principal); err != nil {
				return nil, err
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		h.svc.endLease(inv, number)
		h.svc.closeInvocation(inv)
		return &runnerv1alpha1.ReportResponse{Positions: positions}, nil
	}
}

// reported checks the report req of doc's invocation at the state st and
// returns the events to write: the result, the reported events, the end
// and the release of the lease. It refuses a report with an outcome that a
// runner does not report, a result of another invocation, an event that
// is not a valid Form 31 event or that names another invocation and a switch
// of a model role that checkSwitch refuses, with invalid argument, and an
// event that appender may not append, with permission denied.
func (h *runnerHandler) reported(req *runnerv1alpha1.ReportRequest, doc *runnerv1alpha1.Invocation, appender events.Appender, st invocationState) ([]*cloudeventsv1.CloudEvent, error) {
	inv := req.GetInvocation()
	if !slices.Contains(reportedOutcomes, req.GetOutcome()) {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "the report has the outcome %v, which a runner does not report", req.GetOutcome())
	}
	result := proto.CloneOf(req.GetResult())
	if result == nil {
		result = &eventsv1alpha1.InvocationResult{}
	}
	if result.GetInvocation() != "" && result.GetInvocation() != inv {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "the report of %q carries the result of %q", inv, result.GetInvocation())
	}
	result.Invocation = inv
	first, err := event(result, runnerSource, inv, st.started)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "the result could not be written").WithCause(err)
	}
	evs := []*cloudeventsv1.CloudEvent{first}
	for i, original := range req.GetEvents() {
		e, err := h.reportedEvent(i, original, appender, inv)
		if err != nil {
			return nil, err
		}
		if err := checkSwitch(i, e, doc); err != nil {
			return nil, err
		}
		if err := checkRejection(i, e, doc); err != nil {
			return nil, err
		}
		evs = append(evs, e)
	}
	finished, err := event(&eventsv1alpha1.InvocationFinished{Invocation: inv, Outcome: req.GetOutcome()}, runnerSource, inv, first.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "the end of the invocation could not be written").WithCause(err)
	}
	released, err := event(&eventsv1alpha1.LeaseReleased{Lease: inv, Number: req.GetLeaseNumber()}, source, inv, finished.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, "the release of the lease could not be written").WithCause(err)
	}
	return append(evs, finished, released), nil
}

// reportedEvent checks event i of a report and returns a copy with the
// runner's tenant. Its data, when it has an invocation field, must name
// the invocation inv.
func (h *runnerHandler) reportedEvent(i int, original *cloudeventsv1.CloudEvent, appender events.Appender, inv string) (*cloudeventsv1.CloudEvent, error) {
	e, err := withTenant(i, original, h.id.Tenant)
	if err != nil {
		return nil, err
	}
	if !events.MayAppend(e.GetType(), appender) {
		return nil, connect.Errorf(connect.CodePermissionDenied,
			"event %d of the report: a %s may not append %s (decision 0156)", i+1, appender, e.GetType())
	}
	data, err := events.Data(e.GetType())
	if err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "event %d of the report: %v", i+1, err)
	}
	if err := e.GetProtoData().UnmarshalTo(data); err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "event %d of the report: %v", i+1, err)
	}
	if f := data.ProtoReflect().Descriptor().Fields().ByName("invocation"); f != nil && f.Kind() == protoreflect.StringKind {
		if got := data.ProtoReflect().Get(f).String(); got != inv {
			return nil, connect.Errorf(connect.CodeInvalidArgument,
				"event %d of the report of %q names the invocation %q", i+1, inv, got)
		}
	}
	return e, nil
}
