// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"context"
	"errors"
	"fmt"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	"form31.dev/form31/api/facts"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	"form31.dev/form31/api/gen/form31/controlplane/v1alpha1/controlplanev1alpha1connect"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	"form31.dev/form31/api/gen/form31/runner/v1alpha1/runnerv1alpha1connect"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/controlplane/projections"
)

// Caller is the kind of a caller of the control plane from outside it
// (decision 0156).
type Caller string

// The callers of decision 0156 that reach the control plane through its
// services. The control plane's own appends do not go through them.
const (
	// CallerKernel is the kernel.
	CallerKernel Caller = "kernel"
	// CallerPerson is a person.
	CallerPerson Caller = "person"
	// CallerRunner is a runner, which may call only RunnerService
	// (decision 0152).
	CallerRunner Caller = "runner"
)

// appenderOf gives the appender of the table of decision 0156 that each
// caller appends as through Append. A runner has none, because it appends
// only through RunnerService.
var appenderOf = map[Caller]events.Appender{
	CallerKernel: events.AppenderKernel,
	CallerPerson: events.AppenderPerson,
}

// Identity is who a client calls as. The wiring gives each client a fixed
// identity, and the control plane takes the caller, the principal and the
// tenant only from it, never from a request (decision 0156).
type Identity struct {
	// Caller is the kind of caller.
	Caller Caller
	// Principal is the id of the caller's Cedar entity (decision 0141),
	// such as a person's name or kernel.
	Principal string
	// Roles are a person's roles.
	Roles []string
	// Tenant is the caller's tenant (decision 0039).
	Tenant string
}

// Service is the embedded control plane on one event log.
type Service struct {
	log     *embeddedlog.Log
	cfg     Config
	decider *Decider
	// digest is the digest of the policy set that decides.
	digest string
	// catalog holds the facts of the catalog by their context names.
	catalog map[string]facts.Fact
	// projections holds the registered projections by fact name.
	projections map[string]projections.Projection
	// runs is the state of RunnerService beside the log.
	runs *runs
	// reviews are the plans whose reviews someone said are available.
	reviews availableReviews
	// trace, when set, is called with "decided" after an append's
	// permissions are decided and before it is written. Tests use it to
	// append in between.
	trace func(step string)
	// appendHook, when set, is called with each event that a lease's append
	// is about to write, and an error it returns fails the append. Tests use it
	// to fail the append of one type.
	appendHook func(*cloudeventsv1.CloudEvent) error
}

// New returns the embedded control plane on log, wired with cfg. It decides
// with the core invariants, the core policies and cfg's policies, the
// policies of the pinned sets, against the Cedar schema, and refuses policies that
// do not parse or validate, a project with no name, and an extra projection
// of a fact that a projection gives or that the catalog does not have. The
// caller closes log.
func New(log *embeddedlog.Log, cfg Config) (*Service, error) {
	if cfg.Project.Name == "" {
		return nil, errors.New("the wiring names no project")
	}
	files := policyFiles(cfg)
	decider, err := NewDecider(policy.Schema, files...)
	if err != nil {
		return nil, err
	}
	catalog, err := factsByAttribute()
	if err != nil {
		return nil, err
	}
	s := &Service{
		log: log, cfg: cfg, decider: decider, digest: Digest(cfg), catalog: catalog,
		projections: map[string]projections.Projection{}, runs: newRuns(cfg),
	}
	for _, p := range projections.All() {
		s.projections[p.Fact] = p
	}
	for _, p := range cfg.ExtraProjections {
		if _, ok := s.projections[p.Fact]; ok {
			return nil, fmt.Errorf("the wiring gives an extra projection of %s, which a projection already gives", p.Fact)
		}
		if !inCatalog(catalog, p.Fact) {
			return nil, fmt.Errorf("the wiring gives an extra projection of %s, which is not a fact of the catalog", p.Fact)
		}
		s.projections[p.Fact] = p
	}
	if err := s.restoreLeases(cfg.ExpireLeasesAtStart); err != nil {
		return nil, err
	}
	return s, nil
}

// inCatalog reports whether the catalog, by context name, has the fact
// named name.
func inCatalog(catalog map[string]facts.Fact, name string) bool {
	for _, f := range catalog {
		if f.Name == name {
			return true
		}
	}
	return false
}

// Server returns a Connect server that serves ControlPlaneService,
// RunnerService and ViewService to a client with the identity id. The wiring gives each
// client its own server, built with that client's identity, so a client
// cannot call as anyone else. It refuses a caller that it does not know, an identity with
// no principal, a tenant other than the embedded log's, and a runner whose
// roles are not gate or agent, the roles of the invocations it takes
// (decision 0024).
func (s *Service) Server(id Identity) (*connect.Server, error) {
	switch id.Caller {
	case CallerKernel, CallerPerson, CallerRunner:
	default:
		return nil, fmt.Errorf("the control plane has no caller %q", id.Caller)
	}
	if id.Principal == "" {
		return nil, fmt.Errorf("the identity of the %s names no principal", id.Caller)
	}
	if id.Tenant != embeddedlog.Tenant {
		return nil, fmt.Errorf("the embedded control plane serves only the tenant %q, not %q", embeddedlog.Tenant, id.Tenant)
	}
	if id.Caller == CallerRunner {
		if err := checkRunnerRoles(id); err != nil {
			return nil, err
		}
	}
	server := connect.NewServer()
	controlplanev1alpha1connect.RegisterControlPlaneServiceHandler(server, &handler{svc: s, log: s.log, id: id})
	runnerv1alpha1connect.RegisterRunnerServiceHandler(server, &runnerHandler{svc: s, id: id})
	controlplanev1alpha1connect.RegisterViewServiceHandler(server, &viewHandler{svc: s, id: id})
	return server, nil
}

// Client returns a client of ControlPlaneService, RunnerService and
// ViewService that calls the server of the identity id in-process, the
// transport of embedded mode (decisions 0152 and 0161), which gives a call up
// at its deadline (decision 0744). The wiring wraps it in the generated
// clients. It refuses an identity that Server refuses.
func (s *Service) Client(id Identity) (*connect.Client, error) {
	server, err := s.Server(id)
	if err != nil {
		return nil, err
	}
	return connect.NewClient(InProcess(server)), nil
}

// handler serves ControlPlaneService to the callers with one identity.
type handler struct {
	controlplanev1alpha1connect.UnimplementedControlPlaneServiceHandler

	svc *Service
	log *embeddedlog.Log
	id  Identity
}

// principal returns the Cedar principal of the handler's caller.
func (h *handler) principal() principal {
	return principal{caller: h.id.Caller, id: h.id.Principal, roles: h.id.Roles}
}

// refuseRunner returns the error of every verb of ControlPlaneService that
// a runner calls, because runners use RunnerService only (decision 0152),
// and nil for every other caller.
func (h *handler) refuseRunner() error {
	if h.id.Caller == CallerRunner {
		return connect.NewError(connect.CodePermissionDenied,
			"a runner calls only RunnerService, not ControlPlaneService (decision 0152)")
	}
	return nil
}

// Append writes the events, all or none, when every condition holds
// (decision 0153), when the table of decision 0156 lets the caller append
// each event's type, and when the control plane allows the permission of
// each verdict, approval, override and cancel (decision 0156).
func (h *handler) Append(ctx context.Context, req *controlplanev1alpha1.AppendRequest) (*controlplanev1alpha1.AppendResponse, error) {
	if err := h.refuseRunner(); err != nil {
		return nil, err
	}
	evs, err := h.checkEvents(req.GetEvents())
	if err != nil {
		return nil, err
	}
	if err := checkConditions(req.GetConditions()); err != nil {
		return nil, err
	}
	positions, err := h.svc.appendAs(ctx, h.principal(), evs, req.GetConditions())
	if err != nil {
		return nil, err
	}
	return &controlplanev1alpha1.AppendResponse{Positions: positions}, nil
}

// checkEvents checks the events of an append and returns copies of them
// with the caller's tenant. It refuses an append with no events or with an
// event that is not a valid Form 31 event, with invalid argument, and an event
// whose type the caller may not append, with permission denied. The log
// writes prevhash.
func (h *handler) checkEvents(evs []*cloudeventsv1.CloudEvent) ([]*cloudeventsv1.CloudEvent, error) {
	if len(evs) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, "an append needs at least one event")
	}
	out := make([]*cloudeventsv1.CloudEvent, 0, len(evs))
	for i, original := range evs {
		e, err := withTenant(i, original, h.id.Tenant)
		if err != nil {
			return nil, err
		}
		if a, ok := appenderOf[h.id.Caller]; !ok || !events.MayAppend(e.GetType(), a) {
			return nil, connect.Errorf(connect.CodePermissionDenied,
				"event %d of the append: a %s may not append %s (decision 0156)", i+1, h.id.Caller, e.GetType())
		}
		if err := checkSwitch(i, e, nil); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// withTenant returns a copy of original, event i of a request, with the
// caller's tenant and no prevhash, which the log writes. It refuses an
// empty event and one that is not a valid Form 31 event, with invalid
// argument.
func withTenant(i int, original *cloudeventsv1.CloudEvent, tenant string) (*cloudeventsv1.CloudEvent, error) {
	if original == nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "event %d of the request is empty", i+1)
	}
	e := proto.CloneOf(original)
	if e.Attributes == nil {
		e.Attributes = map[string]*cloudeventsv1.CloudEvent_CloudEventAttributeValue{}
	}
	e.Attributes[events.ExtensionTenant] = &cloudeventsv1.CloudEvent_CloudEventAttributeValue{
		Attr: &cloudeventsv1.CloudEvent_CloudEventAttributeValue_CeString{CeString: tenant},
	}
	delete(e.Attributes, events.ExtensionPrevHash)
	if err := events.Validate(e); err != nil {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "event %d of the request: %v", i+1, err)
	}
	return e, nil
}

// checkConditions refuses, with invalid argument, a condition with no
// subject, with no expected version or at version 0.
func checkConditions(conditions []*controlplanev1alpha1.Condition) error {
	for i, c := range conditions {
		if c.GetSubject() == "" {
			return connect.Errorf(connect.CodeInvalidArgument, "condition %d of the append has no subject", i+1)
		}
		switch expected := c.GetExpected().(type) {
		case *controlplanev1alpha1.Condition_NoEvents_:
		case *controlplanev1alpha1.Condition_Version:
			if expected.Version == 0 {
				return connect.Errorf(connect.CodeInvalidArgument,
					"condition %d of the append expects version 0 of %s; a subject with no events has the condition no_events",
					i+1, c.GetSubject())
			}
		default:
			return connect.Errorf(connect.CodeInvalidArgument,
				"condition %d of the append says nothing about what %s is expected to be at", i+1, c.GetSubject())
		}
	}
	return nil
}

// conflictError is the error of an append whose conditions did not all
// hold. It holds each failed subject's current version, in the order of the
// conditions.
type conflictError struct {
	subjects []*controlplanev1alpha1.AppendConflict_Subject
}

func (e *conflictError) Error() string {
	return fmt.Sprintf("%d conditions of the append failed", len(e.subjects))
}

// connectError returns the Connect error of e: the code aborted, with the
// AppendConflict detail.
func (e *conflictError) connectError() error {
	err := connect.Errorf(connect.CodeAborted,
		"the append's conditions did not all hold; nothing was written (decision 0153)")
	detail, derr := connectproto.NewErrorDetail(&controlplanev1alpha1.AppendConflict{Subjects: e.subjects})
	if derr != nil {
		return connect.NewError(connect.CodeInternal, "the append's conflict could not be reported").WithCause(derr)
	}
	return err.WithDetail(detail)
}

// conflicts returns a *conflictError with every subject whose condition
// does not hold when version gives the subjects' versions, or nil when all
// hold. A subject named by more than one failed condition is listed once.
func conflicts(conditions []*controlplanev1alpha1.Condition, version func(string) uint64) error {
	var failed []*controlplanev1alpha1.AppendConflict_Subject
	listed := map[string]bool{}
	for _, c := range conditions {
		current := version(c.GetSubject())
		want := uint64(0)
		if v, ok := c.GetExpected().(*controlplanev1alpha1.Condition_Version); ok {
			want = v.Version
		}
		if current == want || listed[c.GetSubject()] {
			continue
		}
		listed[c.GetSubject()] = true
		failed = append(failed, &controlplanev1alpha1.AppendConflict_Subject{Subject: c.GetSubject(), CurrentVersion: current})
	}
	if len(failed) > 0 {
		return &conflictError{subjects: failed}
	}
	return nil
}

// logError returns the Connect error of an error of the log. Its text stays
// on the server, as the cause.
func logError(err error) error {
	if errors.Is(err, embeddedlog.ErrClosed) {
		return connect.NewError(connect.CodeUnavailable, "the event log is closed").WithCause(err)
	}
	return connect.NewError(connect.CodeInternal, "the event log failed").WithCause(err)
}

// filter returns the log's filter for f, after and limit. The tenant is the
// caller's, and the embedded log holds only that tenant (decision 0154).
func filter(f *controlplanev1alpha1.Filter, after uint64, limit int) embeddedlog.Filter {
	return embeddedlog.Filter{Subject: f.GetSubject(), Types: f.GetTypes(), After: after, Limit: limit}
}

// entries returns the entries of the log as the API's.
func entries(in []embeddedlog.Entry) []*controlplanev1alpha1.Entry {
	out := make([]*controlplanev1alpha1.Entry, 0, len(in))
	for _, e := range in {
		out = append(out, &controlplanev1alpha1.Entry{Position: e.Position, Event: e.Event})
	}
	return out
}

// Query returns the events that match the filter, in log order, and the
// head (decision 0154).
func (h *handler) Query(_ context.Context, req *controlplanev1alpha1.QueryRequest) (*controlplanev1alpha1.QueryResponse, error) {
	if err := h.refuseRunner(); err != nil {
		return nil, err
	}
	found, head, err := h.log.Read(filter(req.GetFilter(), req.GetAfter(), int(req.GetLimit())))
	if err != nil {
		return nil, logError(err)
	}
	return &controlplanev1alpha1.QueryResponse{Events: entries(found), Head: head}, nil
}

// subscribePage is the most events Subscribe reads from the log at once.
const subscribePage = 256

// Subscribe sends the events that match the filter after the position
// after: those in the log, then new ones as they are appended, in log order
// (decision 0154). It keeps no state beyond the stream and ends when the
// client's context is done or the log closes.
func (h *handler) Subscribe(ctx context.Context, req *controlplanev1alpha1.SubscribeRequest,
	stream controlplanev1alpha1connect.ControlPlaneServiceSubscribeServerStream,
) error {
	if err := h.refuseRunner(); err != nil {
		return err
	}
	// Over HTTP, the client's call returns when the headers arrive, so they
	// are sent before there may be an event to send.
	if err := stream.SendHeaders(); err != nil {
		return err
	}
	after := req.GetAfter()
	for {
		var err error
		if after, err = h.send(req.GetFilter(), after, stream); err != nil {
			return err
		}
		if err := h.log.Wait(ctx, after); err != nil {
			if ctx.Err() != nil {
				return connect.NewError(connect.CodeCanceled, "the subscription ended").WithCause(err)
			}
			return logError(err)
		}
	}
}

// send sends the events in the log that match f after the position after,
// in pages, and returns the position up to which it has sent every
// matching event: the head when it read the last page, or after when that
// is later.
func (h *handler) send(f *controlplanev1alpha1.Filter, after uint64,
	stream controlplanev1alpha1connect.ControlPlaneServiceSubscribeServerStream,
) (uint64, error) {
	for {
		found, head, err := h.log.Read(filter(f, after, subscribePage))
		if err != nil {
			return 0, logError(err)
		}
		for _, e := range entries(found) {
			if err := stream.Send(&controlplanev1alpha1.SubscribeResponse{Entry: e}); err != nil {
				return 0, err
			}
		}
		if len(found) < subscribePage {
			return max(after, head), nil
		}
		after = found[len(found)-1].Position
	}
}

// Decide decides the action for the plan with the facts that the control
// plane projects from its own log as of the head, the settings and the
// hard caps of the wiring, appends decision.made with the basis, the log
// head and the request's cause, with the warning.raised of a warned gate
// that let the work go on in the same append (decision 0352), and returns the outcome, the determining
// policies and the event's position (decisions 0155 and 0187). It refuses
// a request with no plan or with an action that the schema does not have,
// with invalid argument.
func (h *handler) Decide(ctx context.Context, req *controlplanev1alpha1.DecideRequest) (*controlplanev1alpha1.DecideResponse, error) {
	if err := h.refuseRunner(); err != nil {
		return nil, err
	}
	if req.GetPlan() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, "a decision needs a plan")
	}
	if !h.svc.knows(req.GetAction()) {
		return nil, connect.Errorf(connect.CodeInvalidArgument, "the Cedar schema has no action %q", req.GetAction())
	}
	k := req.GetKeys()
	d, position, err := h.svc.decideAndAppend(ctx, h.principal(), question{
		action: req.GetAction(),
		plan:   req.GetPlan(),
		cause:  req.GetCause(),
		keys: projections.Keys{
			BaseTree: k.GetBaseTree(), HeadTree: k.GetHeadTree(), HeadCommit: k.GetHeadCommit(), Invocation: k.GetInvocation(),
		},
	})
	if err != nil {
		return nil, err
	}
	var data eventsv1alpha1.DecisionMade
	if err := d.event.GetProtoData().UnmarshalTo(&data); err != nil {
		return nil, connect.NewError(connect.CodeInternal, "the decision could not be read").WithCause(err)
	}
	return &controlplanev1alpha1.DecideResponse{
		Outcome: data.GetOutcome(), DeterminingPolicies: data.GetDeterminingPolicies(), Position: position,
	}, nil
}
