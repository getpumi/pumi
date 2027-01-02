// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package projections holds the projection of each fact of the catalog
// that the control plane can give a decision (decision 0155). A projection
// reads events of the log as of one head and returns the fact as its
// catalog message, with its keys and its value, or nothing when the events
// do not give it. A count or set fact is 0 or empty once its key's subject
// exists and none of its source events do; a fact whose key is unknown is
// missing (decision 0174). A fact with no projection, or none from its
// events, is missing from the decision's context, so the decision is a
// deny (decision 0143). The projection of each fact is added with the work
// that produces the fact.
package projections

import (
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/shared"
)

// Keys are what the facts of one decision are looked up by: the keys of
// the Decide request (decision 0155), the plan, the gate the decision is
// for and the project. A key that does not apply is empty.
type Keys struct {
	// Plan is the plan.
	Plan string
	// Gate is the gate, which is the Cedar action of the decision, or, for a
	// retry, the gate of the state the plan is in, which it retries
	// (decision 0169).
	Gate string
	// Matter is the disputed gate that the arbitration fact of the decision is
	// about (requirement ARB-009, decision 0430).
	Matter string
	// Project is the project.
	Project string
	// BaseTree is the base tree.
	BaseTree string
	// HeadTree is the head tree.
	HeadTree string
	// HeadCommit is the head commit.
	HeadCommit string
	// Invocation is the invocation, where the action is about one.
	Invocation string
	// Head is the position of the last event of the log as of which the
	// facts are projected, 0 when the log is empty. The project exists once
	// its log has any event (decision 0174).
	Head uint64
}

// Projection projects one fact.
type Projection struct {
	// Fact is the fact's name in the catalog, such as attempts.
	Fact string
	// Types are the event types it reads.
	Types []string
	// Project returns the fact for keys from evs, the events of Types in
	// the log up to the head, in log order, or nil when they do not give
	// it. It reads nothing else, so the same events give the same fact.
	Project func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error)
}

// All returns the registered projections, sorted by fact.
func All() []Projection {
	all := []Projection{
		attempts(), overrides(), warningsOpen(), approvedBy(), usage(), questionsOpen(), specValid(), narrativesValid(),
		planReview(), planChanges(), refinementCheck(), grantPending(), verifyPassed(), pathsProtected(), pathsOutside(),
		conformanceAudit(), ambiguityOpinions(), budgetsBreached(false, nil), dcoSigned(), outsideChecks(), arbitration(),
		headState(),
	}
	slices.SortFunc(all, func(a, b Projection) int { return strings.Compare(a.Fact, b.Fact) })
	return all
}

// data reads the data of e into msg.
func data(e *cloudeventsv1.CloudEvent, msg proto.Message) error {
	if err := e.GetProtoData().UnmarshalTo(msg); err != nil {
		return fmt.Errorf("the data of the event %s (%s): %w", e.GetId(), e.GetType(), err)
	}
	return nil
}

// planned reports whether evs hold the plan.added event of plan, which is
// when the plan exists (decision 0174).
func planned(plan string, evs []*cloudeventsv1.CloudEvent) (bool, error) {
	if plan == "" {
		return false, nil
	}
	for _, e := range evs {
		if e.GetType() != events.TypePlanAdded {
			continue
		}
		var a eventsv1alpha1.PlanAdded
		if err := data(e, &a); err != nil {
			return false, err
		}
		if a.GetPlan() == plan {
			return true, nil
		}
	}
	return false, nil
}

// each calls f with the data of each event of evs of the type typ, in
// order, read into a new message of type T.
func each[T any, P interface {
	*T
	proto.Message
}](evs []*cloudeventsv1.CloudEvent, typ string, f func(P)) error {
	for _, e := range evs {
		if e.GetType() != typ {
			continue
		}
		msg := P(new(T))
		if err := data(e, msg); err != nil {
			return err
		}
		f(msg)
	}
	return nil
}

// InDoubt is the gate key of the attempts of a retry from a state with no
// gate, which retries an invocation in doubt, and the trigger of the
// transitions that recover one (decisions 0200 and 0201).
const InDoubt = "in-doubt"

// Failed is the trigger of the transitions of a failed invocation, whose
// runs again from a state with no gate count with the in-doubt attempts
// (decisions 0235 and 0237).
const Failed = "failed"

// Asked is the trigger of the transitions of an agent run that stopped to ask
// for commands (decision 0357). A plan that a transition on it moved into a
// state does not spend an attempt of a gate by the transition that leaves that
// state on a person's answer (requirement ASK-006, decision 0369).
const Asked = shared.Asked

// attempts projects attempts: the number of transition.fired events into
// the gate of the plan (decision 0136) after the plan's last rejection that
// counts (decision 0684), 0 for a plan that exists and never entered the gate
// since (decision 0174). For the gate key InDoubt, it is the number of the
// plan's transitions on in-doubt or failed back into the state they left, over
// the plan's whole life: the times it ran an invocation in doubt or a failed
// invocation again from a state with no gate (decisions 0201 and 0237). While
// the plan's last agent run was cut off by a stop of Form 31 and has not run again,
// the count is one less, so that it can run again when the attempts are used up,
// by it or by the runs before it (decision 0761).
func attempts() Projection {
	return Projection{
		Fact: "attempts",
		Types: []string{
			events.TypePlanAdded, events.TypeTransitionFired, events.TypeApprovalRecorded, events.TypeCancelRequested,
			events.TypeInvocationRequested, events.TypeLeaseExpired,
		},
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			if ok, err := planned(keys.Plan, evs); err != nil || !ok || keys.Gate == "" {
				return nil, err
			}
			c := attemptCount{plan: keys.Plan, gate: keys.Gate}
			for _, e := range evs {
				if err := c.read(e); err != nil {
					return nil, err
				}
			}
			return &factsv1alpha1.Attempts{Plan: keys.Plan, Gate: keys.Gate, Value: c.value()}, nil
		},
	}
}

// attemptCount counts the attempts of one gate of one plan over its
// transitions, its answers and its cancels, in order, with the rules that form31
// report also counts with (shared.Attempts and shared.Rejections).
type attemptCount struct {
	plan, gate string
	n          int64
	rule       shared.Attempts
	rejections shared.Rejections
	// run is the plan's last agent run, and lost whether a stop of Form 31 cut it
	// off and no transition followed.
	run  string
	lost bool
}

// value returns the count, one less while a run that a stop of Form 31 cut off has
// not run again.
func (c *attemptCount) value() int64 {
	if c.lost && c.n > 0 {
		return c.n - 1
	}
	return c.n
}

// read counts the event e: a transition, an answer about a tree of the plan,
// whose rejection that counts starts the count of a gate over (decision 0684),
// or the cancel of an invocation of the plan.
func (c *attemptCount) read(e *cloudeventsv1.CloudEvent) error {
	switch e.GetType() {
	case events.TypeTransitionFired:
		var fired eventsv1alpha1.TransitionFired
		if err := data(e, &fired); err != nil {
			return err
		}
		c.add(&fired)
	case events.TypeApprovalRecorded:
		return c.answer(e)
	case events.TypeCancelRequested:
		var cancel eventsv1alpha1.CancelRequested
		if err := data(e, &cancel); err != nil {
			return err
		}
		c.rejections.Cancel(cancel.GetInvocation())
	case events.TypeInvocationRequested:
		return c.request(e)
	case events.TypeLeaseExpired:
		var expired eventsv1alpha1.LeaseExpired
		if err := data(e, &expired); err != nil {
			return err
		}
		if expired.GetLease() == c.run {
			c.lost = expired.GetProcessEnded()
		}
	}
	return nil
}

// answer follows the answer e, when it is about a tree of the plan.
func (c *attemptCount) answer(e *cloudeventsv1.CloudEvent) error {
	if e.GetAttributes()["subject"].GetCeString() != c.plan {
		return nil
	}
	var a eventsv1alpha1.ApprovalRecorded
	if err := data(e, &a); err != nil {
		return err
	}
	if c.rejections.Follow(&a) && c.gate != InDoubt {
		c.n = 0
	}
	return nil
}

// request follows the request e, which names the plan's last agent run when it
// is one of the plan.
func (c *attemptCount) request(e *cloudeventsv1.CloudEvent) error {
	req, err := requestFor(c.plan, e)
	if err != nil || req == nil {
		return err
	}
	doc, err := events.Document(req)
	if err != nil {
		return err
	}
	c.run, c.lost = "", false
	if doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_AGENT_RUN {
		c.run = req.GetInvocation()
	}
	return nil
}

// add counts the transition fired.
func (c *attemptCount) add(fired *eventsv1alpha1.TransitionFired) {
	if fired.GetPlan() != c.plan {
		return
	}
	c.lost = false
	if c.rule.Counts(fired) && c.counts(fired) {
		c.n++
	}
}

// counts reports whether the transition is an attempt of the gate: an entry
// into it or, for the gate InDoubt, a run again from a state with no gate.
func (c *attemptCount) counts(fired *eventsv1alpha1.TransitionFired) bool {
	if c.gate == InDoubt {
		return (fired.GetTrigger() == InDoubt || fired.GetTrigger() == Failed) && fired.GetToState() == fired.GetFromState()
	}
	return fired.GetGate() == c.gate
}

// overrides projects overrides: the gates that override.recorded events
// name for the plan and the head tree (decision 0139), sorted, empty for a
// plan that exists with none (decision 0174).
func overrides() Projection {
	return Projection{
		Fact:  "overrides",
		Types: []string{events.TypePlanAdded, events.TypeOverrideRecorded},
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			if ok, err := planned(keys.Plan, evs); err != nil || !ok || keys.HeadTree == "" {
				return nil, err
			}
			gates := []string{}
			err := each(evs, events.TypeOverrideRecorded, func(o *eventsv1alpha1.OverrideRecorded) {
				if o.GetPlan() == keys.Plan && o.GetTree() == keys.HeadTree {
					gates = append(gates, o.GetGate())
				}
			})
			if err != nil {
				return nil, err
			}
			slices.Sort(gates)
			return &factsv1alpha1.Overrides{Plan: keys.Plan, Tree: keys.HeadTree, Value: slices.Compact(gates)}, nil
		},
	}
}

// warningsOpen projects warnings.open: the warning.raised events of the
// project whose id no warning.reviewed event names, 0 once the project's
// log has any event (decision 0174).
func warningsOpen() Projection {
	return Projection{
		Fact:  "warnings.open",
		Types: []string{events.TypeWarningRaised, events.TypeWarningReviewed},
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			if keys.Project == "" || keys.Head == 0 {
				return nil, nil
			}
			n, err := openWarnings(keys.Project, evs)
			if err != nil {
				return nil, err
			}
			return &factsv1alpha1.WarningsOpen{Project: keys.Project, Value: n}, nil
		},
	}
}

// openWarnings returns the number of warning.raised events of project in
// evs whose id no warning.reviewed event of evs names.
func openWarnings(project string, evs []*cloudeventsv1.CloudEvent) (int64, error) {
	reviewed := map[string]bool{}
	if err := each(evs, events.TypeWarningReviewed, func(r *eventsv1alpha1.WarningReviewed) {
		reviewed[r.GetWarning()] = true
	}); err != nil {
		return 0, err
	}
	n := int64(0)
	for _, e := range evs {
		if e.GetType() != events.TypeWarningRaised {
			continue
		}
		var w eventsv1alpha1.WarningRaised
		if err := data(e, &w); err != nil {
			return 0, err
		}
		if w.GetProject() == project && !reviewed[e.GetId()] {
			n++
		}
	}
	return n, nil
}

// approvedBy projects approved.by: the people whose last answer about the head
// tree approved it, sorted, so that a later rejection takes a person's approval
// back, unless it is a rejection that does not count (decision 0572), by the
// rule that the kernel also follows (shared.Rejections). It is empty for a tree
// nobody approved, once the plan of the decision exists (decision 0174). It
// reads no cancels: when a read reports a rejection after its cancel and no
// approval of its tree stands, there is no approval to take back, so the
// approvers are the same whether the rejection counts or not.
func approvedBy() Projection {
	return Projection{
		Fact:  "approved.by",
		Types: []string{events.TypePlanAdded, events.TypeApprovalRecorded},
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			if ok, err := planned(keys.Plan, evs); err != nil || !ok || keys.HeadTree == "" {
				return nil, err
			}
			var answers shared.Rejections
			if err := each(evs, events.TypeApprovalRecorded, func(a *eventsv1alpha1.ApprovalRecorded) { answers.Follow(a) }); err != nil {
				return nil, err
			}
			return &factsv1alpha1.ApprovedBy{Tree: keys.HeadTree, Value: append([]string{}, answers.Approvers(keys.HeadTree)...)}, nil
		},
	}
}

// invocationTypes are the event types that the facts of an invocation of a
// plan read: the plan, the invocation's request, which names its plan and
// carries its document, and its result.
var invocationTypes = []string{events.TypePlanAdded, events.TypeInvocationRequested, events.TypeInvocationResult}

// ofPlan returns the request and the last result of the invocation in evs,
// when the plan exists and its request names the plan (decision 0175). ok
// is false when the plan does not exist, or the invocation was never
// requested or was requested for another plan. The result is nil when the
// invocation has none, or when it is a judge's result that is no verdict,
// which counts as for a run in doubt (requirement EVD-004).
func ofPlan(plan, invocation string, evs []*cloudeventsv1.CloudEvent) (req *eventsv1alpha1.InvocationRequested, res *eventsv1alpha1.InvocationResult, ok bool, err error) {
	if ok, err := planned(plan, evs); err != nil || !ok {
		return nil, nil, false, err
	}
	err = each(evs, events.TypeInvocationRequested, func(r *eventsv1alpha1.InvocationRequested) {
		if r.GetInvocation() == invocation && req == nil {
			req = r
		}
	})
	if err != nil || req == nil || req.GetPlan() != plan {
		return nil, nil, false, err
	}
	if res, err = lastResult(invocation, evs); err != nil {
		return nil, nil, false, err
	}
	if res != nil {
		doc, err := events.Document(req)
		if err != nil {
			return nil, nil, false, err
		}
		res = verdictResult(doc, res)
	}
	return req, res, true, nil
}

// lastResult returns the last invocation.result of the invocation in evs, or
// nil when it has none.
func lastResult(invocation string, evs []*cloudeventsv1.CloudEvent) (res *eventsv1alpha1.InvocationResult, err error) {
	err = each(evs, events.TypeInvocationResult, func(r *eventsv1alpha1.InvocationResult) {
		if r.GetInvocation() == invocation {
			res = r
		}
	})
	return res, err
}

// verdictResult returns res, the result of the run whose document is doc, or
// nil when it is a judge's result that is no verdict (decision 0424,
// requirement EVD-004).
func verdictResult(doc *runnerv1alpha1.Invocation, res *eventsv1alpha1.InvocationResult) *eventsv1alpha1.InvocationResult {
	if len(shared.NoVerdict(doc.GetOutputMessage(), res)) > 0 {
		return nil
	}
	return res
}

// usage projects usage: what the named invocation of the plan used, from
// its invocation.result. With no invocation named, the usage of a plan
// that exists is zero (decision 0175). An invocation in doubt, whose last
// lease ended with no result, counts as having spent its whole budget, the
// budget of its document (decisions 0191 and 0199), except that an agent run
// that a stop of Form 31 cut off counts what it last recorded, and the lost runs
// before it in its row (decision 0761). Any other invocation
// that has no result yet, or one that is not the plan's, has no usage. A
// judge's result that is no verdict counts what it used (decision 0456).
func usage() Projection {
	return Projection{
		Fact:  "usage",
		Types: slices.Concat(invocationTypes, leaseTypes, []string{events.TypeUsageRecorded, events.TypeTransitionFired}),
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			if keys.Invocation == "" {
				if ok, err := planned(keys.Plan, evs); err != nil || !ok {
					return nil, err
				}
				return &factsv1alpha1.Usage{Plan: keys.Plan, Value: &factsv1alpha1.Usage_Totals{}}, nil
			}
			return invocationUsage(keys, evs)
		},
	}
}

// invocationUsage returns the usage of the invocation of keys: what its
// result says it used or, when it is in doubt, its whole budget. A judge's
// result that is no verdict still says what the run used, so it counts that
// (decision 0456).
func invocationUsage(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
	req, _, ok, err := ofPlan(keys.Plan, keys.Invocation, evs)
	if err != nil || !ok {
		return nil, err
	}
	// Not ofPlan's result, which leaves out a result that is no verdict.
	res, err := lastResult(keys.Invocation, evs)
	if err != nil {
		return nil, err
	}
	if res != nil {
		u := res.GetUsage()
		return totals(keys, u.GetTokens(), u.GetCostMicrodollars(), u.GetSeconds()), nil
	}
	ended, err := leaseEnded(keys.Invocation, evs)
	if err != nil || !ended {
		return nil, err
	}
	doc, err := events.Document(req)
	if err != nil {
		return nil, err
	}
	if doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_AGENT_RUN {
		lost, err := processEnded(keys.Invocation, evs)
		if err != nil {
			return nil, err
		}
		if lost {
			return rowUsage(keys, doc, evs)
		}
	}
	b := doc.GetBudget()
	return totals(keys, b.GetTokens(), b.GetCostMicrodollars(), b.GetSeconds()), nil
}

// rowUsage returns the usage of the lost agent run of keys, whose document is
// doc: what it used and what the lost runs before it in its row used (requirement
// SPD-003, decision 0761).
func rowUsage(keys Keys, doc *runnerv1alpha1.Invocation, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
	row, err := lostRow(keys, evs)
	if err != nil {
		return nil, err
	}
	tokens, cost, seconds, err := lostUsage(doc, evs)
	if err != nil {
		return nil, err
	}
	for _, before := range row {
		d, err := events.Document(before)
		if err != nil {
			return nil, err
		}
		t, c, s, err := lostUsage(d, evs)
		if err != nil {
			return nil, err
		}
		tokens, cost, seconds = tokens+t, cost+c, seconds+s
	}
	return totals(keys, tokens, cost, seconds), nil
}

// lostUsage returns what the lost agent run whose document is doc used: its last
// recorded usage, or its whole budget when it recorded none.
func lostUsage(doc *runnerv1alpha1.Invocation, evs []*cloudeventsv1.CloudEvent) (tokens, cost, seconds int64, err error) {
	u, err := lastRecorded(doc.GetInvocation(), evs)
	if err != nil {
		return 0, 0, 0, err
	}
	if u != nil {
		return u.GetTokens(), u.GetCostMicrodollars(), u.GetSeconds(), nil
	}
	b := doc.GetBudget()
	return b.GetTokens(), b.GetCostMicrodollars(), b.GetSeconds(), nil
}

// lostRow returns the requests of the lost runs before the invocation of keys in
// its unbroken row: each was run again by a transition with lost_run, which
// returns to the step it left. Every other transition of the plan ends the row,
// and so does a result of a run of the plan, which a round of judges follows with
// the request of the next judge and no transition.
func lostRow(keys Keys, evs []*cloudeventsv1.CloudEvent) (row []*eventsv1alpha1.InvocationRequested, err error) {
	var last *eventsv1alpha1.InvocationRequested
	for _, e := range evs {
		req, err := requestFor(keys.Plan, e)
		if err != nil {
			return nil, err
		}
		if req != nil {
			if req.GetInvocation() == keys.Invocation {
				return row, nil
			}
			last = req
		}
		ends, lost, err := followLost(keys.Plan, last.GetInvocation(), e)
		if err != nil {
			return nil, err
		}
		switch {
		case lost && last != nil:
			row = append(row, last)
		case ends:
			row = nil
		}
	}
	return row, nil
}

// followLost reports whether e runs the plan's lost run again, and whether it
// ends a row of lost runs: a result of last, the plan's last invocation, or any
// other transition of the plan.
func followLost(plan, last string, e *cloudeventsv1.CloudEvent) (ends, lost bool, err error) {
	switch e.GetType() {
	case events.TypeInvocationResult:
		var res eventsv1alpha1.InvocationResult
		if err := data(e, &res); err != nil {
			return false, false, err
		}
		return res.GetInvocation() == last, false, nil
	case events.TypeTransitionFired:
		var fired eventsv1alpha1.TransitionFired
		if err := data(e, &fired); err != nil {
			return false, false, err
		}
		ours := fired.GetPlan() == plan
		return ours && !fired.GetLostRun(), ours && fired.GetLostRun(), nil
	}
	return false, false, nil
}

// processEnded reports whether the last lease event of invocation in evs is a
// lease.expired that says that the process that held the lease ended
// (requirement SVC-008).
func processEnded(invocation string, evs []*cloudeventsv1.CloudEvent) (bool, error) {
	lost := false
	for _, e := range evs {
		lease, granted, err := leaseOf(e)
		if err != nil {
			return false, err
		}
		if lease != invocation {
			continue
		}
		lost = false
		if e.GetType() == events.TypeLeaseExpired && !granted {
			var expired eventsv1alpha1.LeaseExpired
			if err := data(e, &expired); err != nil {
				return false, err
			}
			lost = expired.GetProcessEnded()
		}
	}
	return lost, nil
}

// lastRecorded returns the usage of the last usage.recorded of invocation in
// evs, or nil when it has none.
func lastRecorded(invocation string, evs []*cloudeventsv1.CloudEvent) (last *eventsv1alpha1.InvocationResult_Usage, err error) {
	err = each(evs, events.TypeUsageRecorded, func(recorded *eventsv1alpha1.UsageRecorded) {
		if recorded.GetInvocation() == invocation {
			last = recorded.GetUsage()
		}
	})
	return last, err
}

// leaseTypes are the event types of the leases of invocations.
var leaseTypes = []string{events.TypeLeaseGranted, events.TypeLeaseReleased, events.TypeLeaseExpired}

// totals returns the usage fact of the invocation of keys with the totals
// tokens, cost and seconds.
func totals(keys Keys, tokens, cost, seconds int64) *factsv1alpha1.Usage {
	return &factsv1alpha1.Usage{Invocation: keys.Invocation, Plan: keys.Plan, Value: &factsv1alpha1.Usage_Totals{
		Tokens: tokens, CostMicrodollars: cost, Seconds: seconds,
	}}
}

// leaseEnded reports whether the last lease of invocation in evs ended,
// released or expired (decision 0199). An invocation with no lease has
// not run, and one whose last lease is current is running.
func leaseEnded(invocation string, evs []*cloudeventsv1.CloudEvent) (bool, error) {
	ended, leased := false, false
	for _, e := range evs {
		lease, granted, err := leaseOf(e)
		if err != nil {
			return false, err
		}
		if lease != invocation {
			continue
		}
		leased, ended = leased || granted, !granted
	}
	return leased && ended, nil
}

// leaseOf returns the lease that e, a lease event, names, and whether e
// grants it. It returns no lease for an event of another type.
func leaseOf(e *cloudeventsv1.CloudEvent) (string, bool, error) {
	var msg interface {
		proto.Message
		GetLease() string
	}
	switch e.GetType() {
	case events.TypeLeaseGranted:
		msg = &eventsv1alpha1.LeaseGranted{}
	case events.TypeLeaseReleased:
		msg = &eventsv1alpha1.LeaseReleased{}
	case events.TypeLeaseExpired:
		msg = &eventsv1alpha1.LeaseExpired{}
	default:
		return "", false, nil
	}
	if err := data(e, msg); err != nil {
		return "", false, err
	}
	return msg.GetLease(), e.GetType() == events.TypeLeaseGranted, nil
}

// planningOutput is the output message of a planning invocation, whose
// questions questions.open counts.
var planningOutput = (&workflowv1alpha1.PlanningOutput{}).ProtoReflect().Descriptor().FullName()

// secondOpinionOutput is the output message of the second opinion, whose answers
// the compare run compares (blind-second-opinion BSO-005).
var secondOpinionOutput = (&workflowv1alpha1.SecondOpinion{}).ProtoReflect().Descriptor().FullName()

// questionsOpen projects questions.open: the number of questions in the
// planning output of the named invocation of the plan (decision 0171). It
// is 0 for a plan that exists when no invocation is named, when the
// invocation has no result yet, and when its output is not a planning
// output (decision 0174). An invocation that is not the plan's has none,
// and an output that does not parse is an error, so the fact is missing.
func questionsOpen() Projection {
	return Projection{
		Fact:  "questions.open",
		Types: invocationTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			if keys.Invocation == "" {
				if ok, err := planned(keys.Plan, evs); err != nil || !ok {
					return nil, err
				}
				return &factsv1alpha1.QuestionsOpen{Plan: keys.Plan}, nil
			}
			req, res, ok, err := ofPlan(keys.Plan, keys.Invocation, evs)
			if err != nil || !ok {
				return nil, err
			}
			_, asked, err := questionsBefore(keys, evs)
			if err != nil {
				return nil, err
			}
			n, err := questionsIn(req, res, asked)
			if err != nil {
				return nil, fmt.Errorf("the invocation %s: %w", keys.Invocation, err)
			}
			return &factsv1alpha1.QuestionsOpen{Plan: keys.Plan, Invocation: keys.Invocation, Value: n}, nil
		},
	}
}

// grantTypes are the event types that grant.pending reads: the plan and the
// grant request with its answers.
var grantTypes = []string{events.TypePlanAdded, events.TypeGrantRequested, events.TypeGrantAllowed, events.TypeGrantRefused}

// grantPending projects grant.pending: the number of commands of the plan's
// grant.requested for the named invocation that no grant.allowed or
// grant.refused of the plan answers (decisions 0356 and 0361). It is 0 for a
// plan that exists when no invocation is named and for an invocation with no
// request, and missing for a plan that does not exist.
func grantPending() Projection {
	return Projection{
		Fact:  "grant.pending",
		Types: grantTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			if ok, err := planned(keys.Plan, evs); err != nil || !ok {
				return nil, err
			}
			answered, err := answeredGrants(keys.Plan, evs)
			if err != nil {
				return nil, err
			}
			var pending int64
			if keys.Invocation != "" {
				pending, err = pendingCommands(keys, answered, evs)
				if err != nil {
					return nil, err
				}
			}
			return &factsv1alpha1.GrantPending{Plan: keys.Plan, Invocation: keys.Invocation, Value: pending}, nil
		},
	}
}

// answeredGrants returns the ids of the grant requests that a grant.allowed
// or grant.refused of the plan names.
func answeredGrants(plan string, evs []*cloudeventsv1.CloudEvent) (map[string]bool, error) {
	answered := map[string]bool{}
	for _, e := range evs {
		var p, r string
		switch e.GetType() {
		case events.TypeGrantAllowed:
			var m eventsv1alpha1.GrantAllowed
			if err := data(e, &m); err != nil {
				return nil, err
			}
			p, r = m.GetPlan(), m.GetRequest()
		case events.TypeGrantRefused:
			var m eventsv1alpha1.GrantRefused
			if err := data(e, &m); err != nil {
				return nil, err
			}
			p, r = m.GetPlan(), m.GetRequest()
		default:
			continue
		}
		if p == plan {
			answered[r] = true
		}
	}
	return answered, nil
}

// pendingCommands counts the commands of the grant requests of the keyed
// invocation that answered does not name.
func pendingCommands(keys Keys, answered map[string]bool, evs []*cloudeventsv1.CloudEvent) (int64, error) {
	var pending int64
	for _, e := range evs {
		if e.GetType() != events.TypeGrantRequested {
			continue
		}
		var req eventsv1alpha1.GrantRequested
		if err := data(e, &req); err != nil {
			return 0, err
		}
		if req.GetPlan() == keys.Plan && req.GetInvocation() == keys.Invocation && !answered[e.GetId()] {
			pending += int64(len(req.GetCommands()))
		}
	}
	return pending, nil
}

// questionsIn returns the number of questions in res, the result of the
// invocation requested by req, that asked does not hold (shared.NewQuestions,
// decision 0601), when its document names the planning output as its output
// message, and 0 when it does not or res is nil.
func questionsIn(req *eventsv1alpha1.InvocationRequested, res *eventsv1alpha1.InvocationResult, asked map[string]bool) (int64, error) {
	doc, err := events.Document(req)
	if err != nil {
		return 0, err
	}
	if res == nil || protoreflect.FullName(doc.GetOutputMessage()) != planningOutput {
		return 0, nil
	}
	var out workflowv1alpha1.PlanningOutput
	if err := protojson.Unmarshal([]byte(res.GetOutput()), &out); err != nil {
		return 0, fmt.Errorf("the planning output does not parse: %w", err)
	}
	return int64(len(shared.NewQuestions(out.GetQuestions(), asked))), nil
}

// outputOf parses into out the output of the named invocation of the plan,
// when the invocation is the plan's, has a result and its document names
// the output message of out, and returns the document. It returns false
// otherwise, so that a fact projected from it is missing (decision 0143);
// an output that does not parse is an error.
func outputOf(keys Keys, evs []*cloudeventsv1.CloudEvent, out proto.Message, what string) (*runnerv1alpha1.Invocation, bool, error) {
	if keys.Invocation == "" {
		return nil, false, nil
	}
	req, res, ok, err := ofPlan(keys.Plan, keys.Invocation, evs)
	if err != nil || !ok || res == nil {
		return nil, false, err
	}
	doc, err := events.Document(req)
	if err != nil {
		return nil, false, err
	}
	if protoreflect.FullName(doc.GetOutputMessage()) != out.ProtoReflect().Descriptor().FullName() {
		return nil, false, nil
	}
	if err := protojson.Unmarshal([]byte(res.GetOutput()), out); err != nil {
		return nil, false, fmt.Errorf("the invocation %s: the %s does not parse: %w", keys.Invocation, what, err)
	}
	return doc, true, nil
}

// specValid projects spec.valid: the spec_valid of the spec check output
// of the named invocation of the plan, which the spec adapter reports as a
// check program (decisions 0272 and 0277), when it is for the head tree
// (decision 0300). It is missing, so the spec gate denies (decision 0143),
// when no invocation or head tree is named, when the invocation is not the
// plan's or has no result, when its output is not a spec check output or
// does not parse, and when the output holds no spec_valid or holds one for
// another tree or with no spec adapter version.
func specValid() Projection {
	return checkFact("spec.valid", "spec check output", func(out *workflowv1alpha1.SpecCheckOutput) *factsv1alpha1.SpecValid {
		return out.GetSpecValid()
	})
}

// ofTree is a fact of a check program that is keyed by the tree and the
// spec adapter's version, as spec.valid and narratives.valid are.
type ofTree interface {
	proto.Message
	GetTree() string
	GetSpecAdapterVersion() string
}

// checkFact returns the projection of fact from the output of the named
// invocation, a check program's, which what names in an error: the fact
// that get returns from the output, when it is for the head tree and names
// the spec adapter's version (decision 0300). It is missing otherwise, and
// when no invocation or head tree is named, when the invocation is not the
// plan's or has no result, and when its output is of another message.
func checkFact[O proto.Message, F ofTree](fact, what string, get func(O) F) Projection {
	return Projection{
		Fact:  fact,
		Types: invocationTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			if keys.HeadTree == "" {
				return nil, nil
			}
			var zero O
			out, ok := zero.ProtoReflect().Type().New().Interface().(O)
			if !ok {
				return nil, fmt.Errorf("the output of %s is not of its message", fact)
			}
			if _, ok, err := outputOf(keys, evs, out, what); err != nil || !ok {
				return nil, err
			}
			v := get(out)
			if !v.ProtoReflect().IsValid() || v.GetTree() != keys.HeadTree || v.GetSpecAdapterVersion() == "" {
				return nil, nil
			}
			return v, nil
		},
	}
}

// narrativesValid projects narratives.valid: the narratives_valid of the
// narratives check output of the named invocation of the plan, which the
// spec adapter reports as a check program (decisions 0318 and 0327), when it
// is for the head tree. As spec.valid, it is missing, so the door gate
// denies, when no invocation or head tree is named, when the invocation is
// not the plan's or has no result, when its output is not a narratives check
// output or does not parse, and when the output holds no narratives_valid or
// holds one for another tree or with no spec adapter version.
func narrativesValid() Projection {
	return checkFact("narratives.valid", "narratives check output", func(out *workflowv1alpha1.NarrativesCheckOutput) *factsv1alpha1.NarrativesValid {
		return out.GetNarrativesValid()
	})
}

// roundTypes are the event types that the facts of a round read: the plan,
// its transitions, which start a round, and its invocations with their
// results.
var roundTypes = []string{events.TypePlanAdded, events.TypeTransitionFired, events.TypeInvocationRequested, events.TypeInvocationResult}

// run is one invocation of a round: the document of its request and its last
// result, nil when it has none yet or it is no verdict (requirement EVD-004).
type run struct {
	doc *runnerv1alpha1.Invocation
	res *eventsv1alpha1.InvocationResult
}

// roundOf returns the plan's round of the invocation that keys name (model-
// judgment JDG-001 and JDG-009): the plan's invocations requested after its
// last transition.fired before that invocation's request, up to and including
// it, in log order, each with its result. A plan enters a state with a
// transition, so each entry into the state of a gate starts a round, and the
// runs that the state requested one after another are in it. The last run is
// the named invocation. ok is false when the plan does not exist or the
// invocation was never requested for it.
func roundOf(keys Keys, evs []*cloudeventsv1.CloudEvent) (round []run, ok bool, err error) {
	if ok, err := planned(keys.Plan, evs); err != nil || !ok || keys.Invocation == "" {
		return nil, false, err
	}
	requests, found, err := roundRequests(keys, evs)
	if err != nil || !found {
		return nil, false, err
	}
	results := map[string]*eventsv1alpha1.InvocationResult{}
	err = each(evs, events.TypeInvocationResult, func(r *eventsv1alpha1.InvocationResult) { results[r.GetInvocation()] = r })
	if err != nil {
		return nil, false, err
	}
	for _, req := range requests {
		doc, err := events.Document(req)
		if err != nil {
			return nil, false, err
		}
		res := results[req.GetInvocation()]
		if res != nil {
			res = verdictResult(doc, res)
		}
		round = append(round, run{doc: doc, res: res})
	}
	return round, true, nil
}

// roundRequests returns the invocation.requested events of the plan's round of
// the invocation that keys name, in log order, and whether the invocation was
// requested for the plan at all: those after the plan's last transition.fired
// before the invocation's request, up to and including it.
func roundRequests(keys Keys, evs []*cloudeventsv1.CloudEvent) (requests []*eventsv1alpha1.InvocationRequested, found bool, err error) {
	for _, e := range evs {
		if found {
			break
		}
		starts, err := startsRound(keys.Plan, e)
		if err != nil {
			return nil, false, err
		}
		if starts {
			requests = nil
			continue
		}
		req, err := requestFor(keys.Plan, e)
		if err != nil {
			return nil, false, err
		}
		if req != nil {
			requests = append(requests, req)
			found = req.GetInvocation() == keys.Invocation
		}
	}
	return requests, found, nil
}

// startsRound reports whether e is a transition.fired of the plan, which starts
// a new round of the runs of the state that it enters.
func startsRound(plan string, e *cloudeventsv1.CloudEvent) (bool, error) {
	if e.GetType() != events.TypeTransitionFired {
		return false, nil
	}
	var tf eventsv1alpha1.TransitionFired
	if err := data(e, &tf); err != nil {
		return false, err
	}
	return tf.GetPlan() == plan, nil
}

// requestFor returns the invocation.requested that e is when it is one of the
// plan's, and nil otherwise.
func requestFor(plan string, e *cloudeventsv1.CloudEvent) (*eventsv1alpha1.InvocationRequested, error) {
	if e.GetType() != events.TypeInvocationRequested {
		return nil, nil
	}
	var req eventsv1alpha1.InvocationRequested
	if err := data(e, &req); err != nil {
		return nil, err
	}
	if req.GetPlan() != plan {
		return nil, nil
	}
	return &req, nil
}

// counted reports whether r is a run with a result whose document names the
// output message output and whose input tree is tree.
func (r run) counted(output protoreflect.FullName, tree string) bool {
	return r.res != nil && protoreflect.FullName(r.doc.GetOutputMessage()) == output && r.doc.GetInput().GetTree() == tree
}

// judgedRound returns the round of the invocation of keys (see roundOf) when
// its last run is a run with a result whose output message is output, and
// false otherwise, so that a fact projected from it is missing.
func judgedRound(keys Keys, evs []*cloudeventsv1.CloudEvent, output protoreflect.FullName) ([]run, bool, error) {
	round, ok, err := roundOf(keys, evs)
	if err != nil || !ok {
		return nil, false, err
	}
	if last := round[len(round)-1]; last.res == nil || protoreflect.FullName(last.doc.GetOutputMessage()) != output {
		return nil, false, nil
	}
	return round, true, nil
}

// readJudged reads the output text of a judge, what in the error, into out.
// No text is an output with no verdict.
func readJudged(text string, out proto.Message, what string) error {
	if text == "" {
		return nil
	}
	if err := protojson.Unmarshal([]byte(text), out); err != nil {
		return fmt.Errorf("the %s does not parse: %w", what, err)
	}
	return nil
}

// sign returns +1 when the verdict v is pass, -1 when it is fail, and 0 for any
// other verdict (model-judgment JDG-001).
func sign[V comparable](v, pass, fail V) int {
	switch v {
	case pass:
		return 1
	case fail:
		return -1
	}
	return 0
}

// verdictsOf is how a round's verdicts are read from an output message: it
// returns +1 for a pass, -1 for a fail and 0 for any other verdict, and for no
// output at all, which counts as neither (model-judgment JDG-001).
type verdictsOf func(output string) (int, error)

// work is the judged work of a judge's run: the makers that the results of the
// work's runs recorded, and whether a judge can be from another maker than
// them (judge-from-another-maker MKR-002).
type work struct {
	// makers are the recorded makers of the work's runs, sorted, with no
	// repeated maker.
	makers []string
	// known is true when there is a work run and every work run recorded a
	// maker.
	known bool
}

// workBefore returns the work of the invocation of keys: the plan's runs with
// a result, requested before that invocation in the log, whose output message
// is output. A run that has more than one result counts by its last. The runs
// of earlier rounds count, as do retries, runs continued from a stopped run's
// tree and runs after a fallback (judge-from-another-maker MKR-002). The
// events must include the types invocation.requested and invocation.result.
func workBefore(keys Keys, evs []*cloudeventsv1.CloudEvent, output protoreflect.FullName) (work, error) {
	isWork := map[string]*runnerv1alpha1.Invocation{}
	makerOf := map[string]string{}
	for _, e := range evs {
		var reached bool
		var err error
		switch e.GetType() {
		case events.TypeInvocationRequested:
			reached, err = noteRequest(keys, e, output, isWork)
		case events.TypeInvocationResult:
			err = noteWorkResult(e, isWork, makerOf)
		}
		if err != nil || reached {
			return workOf(makerOf), err
		}
	}
	return workOf(makerOf), nil
}

// noteRequest records in docs the document of the invocation that the
// invocation.requested e asks for, when it is a run of the plan of keys whose
// output message is output, and reports whether e is the request of the
// invocation of keys. workBefore, lastPlanningBefore and
// lastSecondOpinionBefore read the log before a run with it.
func noteRequest(keys Keys, e *cloudeventsv1.CloudEvent, output protoreflect.FullName, docs map[string]*runnerv1alpha1.Invocation) (bool, error) {
	var req eventsv1alpha1.InvocationRequested
	if err := data(e, &req); err != nil {
		return false, err
	}
	if req.GetPlan() != keys.Plan {
		return false, nil
	}
	if req.GetInvocation() == keys.Invocation {
		return true, nil
	}
	doc, err := events.Document(&req)
	if err != nil {
		return false, err
	}
	if protoreflect.FullName(doc.GetOutputMessage()) == output {
		docs[req.GetInvocation()] = doc
	} else {
		delete(docs, req.GetInvocation())
	}
	return false, nil
}

// noteWorkResult records in makerOf the maker that the invocation.result e
// recorded, when its invocation is a run of isWork.
func noteWorkResult(e *cloudeventsv1.CloudEvent, isWork map[string]*runnerv1alpha1.Invocation, makerOf map[string]string) error {
	var res eventsv1alpha1.InvocationResult
	if err := data(e, &res); err != nil {
		return err
	}
	if isWork[res.GetInvocation()] != nil {
		makerOf[res.GetInvocation()] = res.GetMaker()
	}
	return nil
}

// workOf returns the work whose runs recorded the makers, by invocation.
func workOf(makerOf map[string]string) work {
	w := work{known: len(makerOf) > 0}
	for _, maker := range makerOf {
		if maker == "" {
			w.known = false
			continue
		}
		w.makers = append(w.makers, maker)
	}
	slices.Sort(w.makers)
	w.makers = slices.Compact(w.makers)
	return w
}

// fromOther reports whether a judge that recorded maker is from another maker
// than the work: it recorded a maker, the work is known, and none of the work
// recorded the same one (judge-from-another-maker MKR-002).
func (w work) fromOther(maker string) bool {
	return maker != "" && w.known && !slices.Contains(w.makers, maker)
}

// recorded returns the makers, sorted, with the empty makers and the repeated
// ones left out.
func recorded(makers []string) []string {
	out := slices.DeleteFunc(slices.Clone(makers), func(m string) bool { return m == "" })
	slices.Sort(out)
	return slices.Compact(out)
}

// tally is what tallyRound counts of a round of judges.
type tally struct {
	// pass and fail are the passing and failing verdicts, and models the model
	// role of each counted verdict.
	pass, fail int64
	models     []string
	// otherPass is the passing verdicts from another maker than the work's.
	otherPass int64
	// passMakers and otherPassMakers are the distinct recorded makers of the
	// passing verdicts, and of those from another maker.
	passMakers, otherPassMakers int64
	// makers are the recorded makers of the counted verdicts and workMakers
	// those of the work (judge-from-another-maker MKR-003).
	makers, workMakers []string
}

// tallyRound counts the verdicts of the round of the invocation of keys for
// the head tree: each run of the round with a result whose output message is
// output and whose input tree is the head tree counts once, with its model
// role in models and its maker in makers, and as from another maker than the
// plan's runs of the output message workOutput requested before the round's
// last run (judge-from-another-maker MKR-002 and MKR-003). It returns false,
// so that a fact projected from it is missing (decision 0143), when no head
// tree or invocation is named, and when the invocation is not such a run of the
// plan with a result. An output that does not parse is an error.
func tallyRound(keys Keys, evs []*cloudeventsv1.CloudEvent, output, workOutput protoreflect.FullName, verdict verdictsOf) (t tally, ok bool, err error) {
	if keys.HeadTree == "" {
		return tally{}, false, nil
	}
	round, ok, err := judgedRound(keys, evs, output)
	if err != nil || !ok {
		return tally{}, false, err
	}
	w, err := workBefore(keys, evs, workOutput)
	if err != nil {
		return tally{}, false, err
	}
	var passed, passedOther []string
	for _, r := range round {
		if !r.counted(output, keys.HeadTree) {
			continue
		}
		v, err := verdict(r.res.GetOutput())
		if err != nil {
			return tally{}, false, fmt.Errorf("the invocation %s: %w", keys.Invocation, err)
		}
		switch {
		case v > 0:
			t.pass++
			passed = append(passed, r.res.GetMaker())
			if w.fromOther(r.res.GetMaker()) {
				t.otherPass++
				passedOther = append(passedOther, r.res.GetMaker())
			}
		case v < 0:
			t.fail++
		}
		t.models = append(t.models, r.doc.GetModelRole())
		t.makers = append(t.makers, r.res.GetMaker())
	}
	t.passMakers, t.otherPassMakers = int64(len(recorded(passed))), int64(len(recorded(passedOther)))
	t.makers, t.workMakers = recorded(t.makers), w.makers
	return t, true, nil
}

// planReviewOutput is the output message of a plan review invocation.
var planReviewOutput = (&workflowv1alpha1.PlanReviewOutput{}).ProtoReflect().Descriptor().FullName()

// reviewOutput reads the plan review output text into a new message. No text
// is an output with no verdict and no agreement.
func reviewOutput(text string) (*workflowv1alpha1.PlanReviewOutput, error) {
	out := &workflowv1alpha1.PlanReviewOutput{}
	if err := readJudged(text, out, "plan review output"); err != nil {
		return nil, err
	}
	return out, nil
}

// judgedSign returns sign(v, pass, fail) for a verdict with the points: a
// gaming point makes it a fail, whatever it says (requirement EVD-007), and
// a pass whose points do not hold is a fail (requirement EVD-006).
func judgedSign[V comparable](v, pass, fail V, points []*harnessv1alpha1.Point) int {
	if shared.VerdictFails(v == fail, v == pass, points) {
		return -1
	}
	return sign(v, pass, fail)
}

// planReview projects plan.review: the verdicts of the plan's last plan review
// round, counted for the head tree (decisions 0137, 0333 and model-judgment
// JDG-009). A pass is a passing verdict whose points hold, and a fail a failing
// one, a pass whose points do not hold or one with a gaming point (judging-
// evidence EVD-006 and EVD-007); a verdict that is neither counts as neither, so the planReview gate denies and a retry
// that reads the fact is forbidden. models holds the model role of each
// counted review, and the other counts name the makers of the reviews and of
// the planning runs before the round, as tallyRound counts them
// (judge-from-another-maker MKR-003). It is missing when no invocation or head
// tree is named and when the invocation is not a plan review of the plan with
// a result.
func planReview() Projection {
	return Projection{
		Fact:  FactPlanReview,
		Types: roundTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			t, ok, err := tallyRound(keys, evs, planReviewOutput, planningOutput, func(text string) (int, error) {
				out, err := reviewOutput(text)
				if err != nil {
					return 0, err
				}
				return judgedSign(out.GetVerdict(), workflowv1alpha1.PlanReviewOutput_VERDICT_PASS, workflowv1alpha1.PlanReviewOutput_VERDICT_FAIL, out.GetPoints()), nil
			})
			if err != nil || !ok {
				return nil, err
			}
			return &factsv1alpha1.PlanReview{Plan: keys.Plan, Tree: keys.HeadTree, Value: &factsv1alpha1.PlanReview_Counts{
				Pass: t.pass, Fail: t.fail, Models: t.models, OtherMakerPass: t.otherPass, PassMakers: t.passMakers,
				OtherMakerPassMakers: t.otherPassMakers, Makers: t.makers, WorkMakers: t.workMakers,
			}}, nil
		},
	}
}

// auditOutput is the output message of a conformance audit invocation, which
// is the verdict itself.
var auditOutput = (&eventsv1alpha1.VerdictRecorded{}).ProtoReflect().Descriptor().FullName()

// implementationOutput is the output message of an implementing invocation,
// the work that the conformance audit judges (judge-from-another-maker
// MKR-002).
var implementationOutput = (&workflowv1alpha1.ImplementationOutput{}).ProtoReflect().Descriptor().FullName()

// conformanceGate is the gate of the conformance audit, which the retry of its
// state has as its gate key.
const conformanceGate = "conformance"

// conformanceAudit projects conformance.audit: the verdicts of the plan's last
// audit round, the conformance audit runs that the state requested since the
// plan last entered it, counted for the head tree (decisions 0137 and 0387,
// model-judgment JDG-001). The tree, gate, plan and model that the auditor
// writes in its output are not read: the tree is the run's input tree and the
// model its model role. A pass counts as passing, a fail as failing and any
// other verdict, or none, as neither. The maker counts compare the audits with
// the implementing runs before the round, as tallyRound counts them
// (judge-from-another-maker MKR-003). It is missing when no invocation or head
// tree is named, when the invocation is not an audit run of the plan with a
// result, and for a gate key other than the audit's, so that the retry of
// another state is not given it.
func conformanceAudit() Projection {
	return Projection{
		Fact:  FactConformanceAudit,
		Types: roundTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			if keys.Gate != conformanceGate {
				return nil, nil
			}
			t, ok, err := tallyRound(keys, evs, auditOutput, implementationOutput, func(text string) (int, error) {
				var out eventsv1alpha1.VerdictRecorded
				if err := readJudged(text, &out, "audit's output"); err != nil {
					return 0, err
				}
				return judgedSign(out.GetVerdict(), eventsv1alpha1.VerdictRecorded_VERDICT_PASS, eventsv1alpha1.VerdictRecorded_VERDICT_FAIL, out.GetPoints()), nil
			})
			if err != nil || !ok {
				return nil, err
			}
			return &factsv1alpha1.ConformanceAudit{Plan: keys.Plan, Tree: keys.HeadTree, Value: &factsv1alpha1.ConformanceAudit_Counts{
				Pass: t.pass, Fail: t.fail, Models: t.models, OtherMakerPass: t.otherPass, PassMakers: t.passMakers,
				OtherMakerPassMakers: t.otherPassMakers, Makers: t.makers, WorkMakers: t.workMakers,
			}}, nil
		},
	}
}

// ambiguityOpinions projects ambiguity.opinions for the named compare run
// (decisions 0385 and 0432, model-judgment JDG-005, blind-second-opinion
// BSO-005): the number of open questions of the plan's last planning output
// before the run, the ids of those that the plan's last second opinion before
// the run did not answer or that the run did not report as agreeing
// (shared.DisagreedQuestions), the model roles of that second opinion and of
// the run, and the second opinion's recorded maker, the makers of the planning
// runs before it and whether it is from another maker than them
// (judge-from-another-maker MKR-004). The second opinion's own agrees is not read. It is missing when the
// invocation is not a compare run of the plan with a result.
func ambiguityOpinions() Projection {
	return Projection{
		Fact:  "ambiguity.opinions",
		Types: invocationTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			var out workflowv1alpha1.AnswerComparison
			doc, ok, err := outputOf(keys, evs, &out, "compare run's output")
			if err != nil || !ok {
				return nil, err
			}
			questions, _, err := questionsBefore(keys, evs)
			if err != nil {
				return nil, err
			}
			second, err := lastSecondOpinionBefore(keys, evs)
			if err != nil {
				return nil, err
			}
			models := []string{doc.GetModelRole()}
			if second.found {
				models = []string{second.role, doc.GetModelRole()}
			}
			planned, err := workBefore(second.keys, evs, planningOutput)
			if err != nil {
				return nil, err
			}
			value := &factsv1alpha1.AmbiguityOpinions_Opinions{
				Questions: int64(len(questions)), Disagreed: shared.DisagreedQuestions(questions, second.out, &out), Models: models,
				FromOtherMaker: planned.fromOther(second.maker), Makers: recorded([]string{second.maker}), WorkMakers: planned.makers,
			}
			return &factsv1alpha1.AmbiguityOpinions{Plan: keys.Plan, Invocation: keys.Invocation, Value: value}, nil
		},
	}
}

// secondOpinion is the plan's last second opinion before a compare run: the keys
// of its invocation, its output, its model role and the maker that its result
// recorded (judge-from-another-maker MKR-004). found is false when the plan has
// none.
type secondOpinion struct {
	keys  Keys
	out   *workflowv1alpha1.SecondOpinion
	role  string
	maker string
	found bool
}

// lastSecondOpinionBefore returns the plan's last second opinion before the
// request of the invocation of keys, the last invocation of the plan whose
// output message is the second opinion's and whose last result is a verdict, in
// log order. A second opinion that asked for commands is a request, not an
// answer, and a result that is no verdict is left out as for a run in doubt
// (requirement EVD-004).
func lastSecondOpinionBefore(keys Keys, evs []*cloudeventsv1.CloudEvent) (secondOpinion, error) {
	docs := map[string]*runnerv1alpha1.Invocation{}
	last := secondOpinion{keys: keys}
	for _, e := range evs {
		switch e.GetType() {
		case events.TypeInvocationRequested:
			reached, err := noteRequest(keys, e, secondOpinionOutput, docs)
			if err != nil || reached {
				return last, err
			}
		case events.TypeInvocationResult:
			found, ok, err := secondOpinionResult(keys, e, docs)
			if err != nil {
				return secondOpinion{}, err
			}
			if ok {
				last = found
			}
		}
	}
	return last, nil
}

// secondOpinionResult returns the second opinion that the invocation.result e
// is, when its invocation is one of docs and its result is a verdict that does
// not ask for commands, and false otherwise.
func secondOpinionResult(keys Keys, e *cloudeventsv1.CloudEvent, docs map[string]*runnerv1alpha1.Invocation) (secondOpinion, bool, error) {
	var res eventsv1alpha1.InvocationResult
	if err := data(e, &res); err != nil {
		return secondOpinion{}, false, err
	}
	doc, ok := docs[res.GetInvocation()]
	if !ok || verdictResult(doc, &res) == nil || res.GetOutput() == "" {
		return secondOpinion{}, false, nil
	}
	var out workflowv1alpha1.SecondOpinion
	if err := readJudged(res.GetOutput(), &out, "second opinion"); err != nil {
		return secondOpinion{}, false, fmt.Errorf("the invocation %s: %w", res.GetInvocation(), err)
	}
	if len(out.GetCommandRequests()) > 0 {
		return secondOpinion{}, false, nil
	}
	return secondOpinion{
		keys: Keys{Plan: keys.Plan, Invocation: res.GetInvocation()}, out: &out,
		role: doc.GetModelRole(), maker: res.GetMaker(), found: true,
	}, true, nil
}

// reviewsOf returns the plan review outputs of the runs of the round that
// count for the tree, and the model role of each.
func reviewsOf(round []run, tree string) ([]*workflowv1alpha1.PlanReviewOutput, []string, error) {
	var reviews []*workflowv1alpha1.PlanReviewOutput
	var roles []string
	for _, r := range round {
		if !r.counted(planReviewOutput, tree) {
			continue
		}
		out, err := reviewOutput(r.res.GetOutput())
		if err != nil {
			return nil, nil, err
		}
		reviews = append(reviews, out)
		roles = append(roles, r.doc.GetModelRole())
	}
	return reviews, roles, nil
}

// planChanges projects plan.changes for the named plan review invocation
// (decisions 0326 and 0333, model-judgment JDG-009): the ids of the changes of
// the plan's last planning output before that invocation, which some review of
// the invocation's round gives no agreement with agrees true, sorted, and the
// numbers of the recorded decisions that the changes are to, sorted. A plan
// with no planning output has no changes. models holds the model role of each
// review of the round. It is missing when the invocation is not a plan review
// of the plan with a result.
//
// The reviews counted are those on the input tree of the round's last run.
// The fact's keys are the plan and the invocation, with no tree, so it takes
// the tree from the runs themselves; plan.review counts on the head tree that
// the keys name, which is the same tree whenever the kernel decides, because
// the kernel names its last invocation's input tree as the head tree
// (decision 0300).
func planChanges() Projection {
	return Projection{
		Fact:  "plan.changes",
		Types: roundTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			round, ok, err := judgedRound(keys, evs, planReviewOutput)
			if err != nil || !ok {
				return nil, err
			}
			reviews, roles, err := reviewsOf(round, round[len(round)-1].doc.GetInput().GetTree())
			if err != nil {
				return nil, fmt.Errorf("the invocation %s: %w", keys.Invocation, err)
			}
			planning, err := lastPlanningBefore(keys, evs)
			if err != nil {
				return nil, err
			}
			return &factsv1alpha1.PlanChanges{Plan: keys.Plan, Invocation: keys.Invocation, Value: changesOf(reviews, planning, roles)}, nil
		},
	}
}

// refinementCheck projects refinement.check: what the refinement check output
// of the named invocation of the plan comes to (decisions 0322 and 0323).
//
// pass is true for a pass verdict with no findings whose points all hold, with
// none gaming (judging-evidence EVD-006 and EVD-007); the notes do not count
// against it (requirement NCK-003). send_back is true for a send-back verdict
// with at least one finding in which every finding names its kind, quotes at
// least one part, says what a plan could not do, and whose every quote names
// a part that the plan's handoff document has, with the sub-narrative's title
// for a part of a sub-narrative, and is found in that part word for word apart
// from white space (requirements NCK-002 and NCK-007). Any other verdict
// leaves both false, so that the plan escalates (requirement NCK-008).
// models holds the model role of the invocation. The fact is missing when no
// invocation is named and when the invocation is not a refinement check of
// the plan with a result.
func refinementCheck() Projection {
	return Projection{
		Fact:  "refinement.check",
		Types: invocationTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			var out workflowv1alpha1.RefinementCheckOutput
			doc, ok, err := outputOf(keys, evs, &out, "refinement check output")
			if err != nil || !ok {
				return nil, err
			}
			handoff, err := handoffOf(keys.Plan, evs)
			if err != nil {
				return nil, err
			}
			verdict := &factsv1alpha1.RefinementCheck_Verdict{Models: []string{doc.GetModelRole()}}
			switch out.GetVerdict() {
			case workflowv1alpha1.RefinementCheckOutput_VERDICT_PASS:
				verdict.Pass = len(out.GetFindings()) == 0 && shared.PassHolds(out.GetPoints())
			case workflowv1alpha1.RefinementCheckOutput_VERDICT_SEND_BACK:
				verdict.SendBack = sendBackHolds(&out, handoff)
			case workflowv1alpha1.RefinementCheckOutput_VERDICT_UNSPECIFIED:
			}
			return &factsv1alpha1.RefinementCheck{Plan: keys.Plan, Invocation: keys.Invocation, Value: verdict}, nil
		},
	}
}

// handoffOf returns the handoff document that the plan.added of plan keeps,
// or nil when the plan has none.
func handoffOf(plan string, evs []*cloudeventsv1.CloudEvent) (*eventsv1alpha1.PlanAdded_Handoff, error) {
	var found *eventsv1alpha1.PlanAdded_Handoff
	err := each(evs, events.TypePlanAdded, func(a *eventsv1alpha1.PlanAdded) {
		if a.GetPlan() == plan && found == nil {
			found = a.GetHandoff()
		}
	})
	return found, err
}

// sendBackHolds reports whether the send-back of out holds against the
// handoff document: it has at least one finding, and every finding holds.
func sendBackHolds(out *workflowv1alpha1.RefinementCheckOutput, handoff *eventsv1alpha1.PlanAdded_Handoff) bool {
	if handoff == nil || len(out.GetFindings()) == 0 {
		return false
	}
	for _, f := range out.GetFindings() {
		if !findingHolds(f, handoff) {
			return false
		}
	}
	return true
}

// findingHolds reports whether the finding names its kind, quotes at least
// one part that the handoff document has, and says what a plan could not do.
func findingHolds(f *workflowv1alpha1.RefinementCheckOutput_Finding, handoff *eventsv1alpha1.PlanAdded_Handoff) bool {
	if f.GetKind() == workflowv1alpha1.RefinementCheckOutput_Finding_KIND_UNSPECIFIED ||
		len(f.GetQuotes()) == 0 || strings.TrimSpace(f.GetPlanCouldNot()) == "" {
		return false
	}
	for _, q := range f.GetQuotes() {
		if !quoteHolds(q, handoff) {
			return false
		}
	}
	return true
}

// quoteHolds reports whether the quote's text holds, as shared.HoldsWords
// reads it, in the part of the handoff document that the quote names.
func quoteHolds(q *workflowv1alpha1.RefinementCheckOutput_Quote, handoff *eventsv1alpha1.PlanAdded_Handoff) bool {
	// The parts of a finding's quote and of a handoff quote of evidence have
	// the same names and numbers.
	part := harnessv1alpha1.Evidence_HandoffQuote_Part(q.GetPart())
	return slices.ContainsFunc(shared.HandoffParts(handoff, part, q.GetSubNarrative()), func(text string) bool {
		return shared.HoldsWords(text, q.GetText())
	})
}

// changesOf returns the changes of planning that some review of reviews does
// not agree with and the recorded decisions they are to, each sorted once,
// with the model role of each review, which roles lists in the order of
// reviews.
func changesOf(reviews []*workflowv1alpha1.PlanReviewOutput, planning *workflowv1alpha1.PlanningOutput, roles []string) *factsv1alpha1.PlanChanges_Changes {
	agreed := make([]map[string]bool, len(reviews))
	for i, review := range reviews {
		agreed[i] = map[string]bool{}
		for _, a := range review.GetAgreements() {
			// An agreement with no evidence does not agree (judging-evidence
			// EVD-006).
			if shared.Agrees(a.GetAgrees(), a.GetEvidence()) {
				agreed[i][a.GetChangeId()] = true
			}
		}
	}
	value := &factsv1alpha1.PlanChanges_Changes{Disagreed: []string{}, Decisions: []string{}, Models: roles}
	for _, c := range planning.GetChanges() {
		if slices.ContainsFunc(agreed, func(ids map[string]bool) bool { return !ids[c.GetId()] }) {
			value.Disagreed = append(value.Disagreed, c.GetId())
		}
		if d := strings.TrimSpace(c.GetDecision()); d != "" {
			value.Decisions = append(value.Decisions, d)
		}
	}
	slices.Sort(value.Disagreed)
	value.Disagreed = slices.Compact(value.Disagreed)
	slices.Sort(value.Decisions)
	value.Decisions = slices.Compact(value.Decisions)
	return value
}

// lastPlanningBefore returns the planning output of the last invocation of
// the plan that has one and a result before the request of the invocation
// of keys, in log order, or nil when there is none.
func lastPlanningBefore(keys Keys, evs []*cloudeventsv1.CloudEvent) (*workflowv1alpha1.PlanningOutput, error) {
	isPlanning := map[string]*runnerv1alpha1.Invocation{}
	var last *workflowv1alpha1.PlanningOutput
	for _, e := range evs {
		switch e.GetType() {
		case events.TypeInvocationRequested:
			reached, err := noteRequest(keys, e, planningOutput, isPlanning)
			if err != nil || reached {
				return last, err
			}
		case events.TypeInvocationResult:
			out, err := planningResult(e, isPlanning)
			if err != nil {
				return nil, err
			}
			if out != nil {
				last = out
			}
		}
	}
	return last, nil
}

// questionsBefore returns the new questions of the plan's last planning output
// before the invocation of keys (shared.NewQuestions), and the questions already
// asked by then: those of each planning output after which a second opinion of
// the plan gave a result that is a verdict (decision 0601). The kernel keeps the
// same questions for the tasks of the second opinion and the compare run.
func questionsBefore(keys Keys, evs []*cloudeventsv1.CloudEvent) ([]*workflowv1alpha1.PlanningOutput_Question, map[string]bool, error) {
	w := questionWalk{keys: keys, isPlanning: map[string]*runnerv1alpha1.Invocation{}, isSecond: map[string]*runnerv1alpha1.Invocation{}, asked: map[string]bool{}}
	for _, e := range evs {
		reached, err := w.step(e)
		if err != nil {
			return nil, nil, err
		}
		if reached {
			break
		}
	}
	return w.last, w.asked, nil
}

// questionWalk is the state of questionsBefore: the plan's planning runs and
// second opinions requested so far, the new questions of its last planning
// output and the questions already asked.
type questionWalk struct {
	keys                 Keys
	isPlanning, isSecond map[string]*runnerv1alpha1.Invocation
	last                 []*workflowv1alpha1.PlanningOutput_Question
	asked                map[string]bool
}

// step follows the event e, and returns true when e is the request of the
// invocation of the walk's keys.
func (w *questionWalk) step(e *cloudeventsv1.CloudEvent) (bool, error) {
	switch e.GetType() {
	case events.TypeInvocationRequested:
		reached, err := noteRequest(w.keys, e, planningOutput, w.isPlanning)
		if err != nil || reached {
			return reached, err
		}
		_, err = noteRequest(w.keys, e, secondOpinionOutput, w.isSecond)
		return false, err
	case events.TypeInvocationResult:
		out, err := planningResult(e, w.isPlanning)
		if err != nil {
			return false, err
		}
		// An output that asks for an exception is a request, which the kernel
		// does not keep either (requirement EXC-004).
		if out != nil && out.GetExceptionRequest() == nil {
			w.last = shared.NewQuestions(out.GetQuestions(), w.asked)
		}
		second, answered, err := secondOpinionResult(w.keys, e, w.isSecond)
		if answered && second.out.GetExceptionRequest() == nil {
			shared.AddAsked(w.asked, w.last)
		}
		return false, err
	}
	return false, nil
}

// planningResult returns the planning output of the invocation.result e,
// or nil when its invocation is not a planning invocation of isPlanning, it
// has no output, or the output lists command requests.
func planningResult(e *cloudeventsv1.CloudEvent, isPlanning map[string]*runnerv1alpha1.Invocation) (*workflowv1alpha1.PlanningOutput, error) {
	var res eventsv1alpha1.InvocationResult
	if err := data(e, &res); err != nil {
		return nil, err
	}
	if isPlanning[res.GetInvocation()] == nil || res.GetOutput() == "" {
		return nil, nil
	}
	var out workflowv1alpha1.PlanningOutput
	if err := protojson.Unmarshal([]byte(res.GetOutput()), &out); err != nil {
		return nil, fmt.Errorf("the invocation %s: the planning output does not parse: %w", res.GetInvocation(), err)
	}
	// A planning output that asks for commands is a request, and the rest of it
	// is only as far as the work got (decision 0357).
	if len(out.GetCommandRequests()) > 0 {
		return nil, nil
	}
	return &out, nil
}
