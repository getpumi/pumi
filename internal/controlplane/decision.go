// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/cedar-policy/cedar-go"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/anypb"

	"form31.dev/form31/api/events"
	"form31.dev/form31/api/facts"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/controlplane/projections"
)

// source is the source attribute of the events that the control plane
// appends itself (decision 0133).
const source = "/controlplane"

// principal is who a decision is for: the Cedar principal (decision
// 0141), from the caller's identity, never from a request (decision 0156).
type principal struct {
	caller Caller
	// id is the id of the principal's Cedar entity.
	id string
	// roles are a person's roles.
	roles []string
	// role is a runner's role, gate or agent, which the invocation it holds
	// gives (decision 0156).
	role string
}

// entity returns the principal's Cedar entity.
func (p principal) entity() cedar.Entity {
	switch p.caller {
	case CallerKernel:
	case CallerPerson:
		return cedar.Entity{
			UID:        cedar.NewEntityUID("Form31::Person", cedar.String(p.id)),
			Attributes: cedar.NewRecord(cedar.RecordMap{"roles": stringSet(p.roles)}),
		}
	case CallerRunner:
		return cedar.Entity{
			UID:        cedar.NewEntityUID("Form31::Runner", cedar.String(p.id)),
			Attributes: cedar.NewRecord(cedar.RecordMap{"role": cedar.String(p.role)}),
		}
	}
	return cedar.Entity{UID: cedar.NewEntityUID("Form31::Kernel", cedar.String(p.id))}
}

// question is what one decision is about: the action, by its name in the
// schema, the plan, the keys of its facts, and the id of the event that
// led to it, if any, which the decision.made event names as its cause.
type question struct {
	action string
	plan   string
	keys   projections.Keys
	cause  string
}

// decided is a decision and the decision.made event that records it, and,
// for a warned gate that let the work go on, the warning.raised event that
// the control plane appends with it (decision 0352).
type decided struct {
	decision Decision
	event    *cloudeventsv1.CloudEvent
	warning  *cloudeventsv1.CloudEvent
	// shadow is the decision.made with MODE_SHADOW that follows the decision
	// of a gate when the wiring has shadow settings, appended last in the same
	// append (shadow-profile SHD-002), or nil.
	shadow *cloudeventsv1.CloudEvent
}

// policySetDigest returns sha256:<hex> of the names and texts of files, in
// order, which the decision.made events record as the policy set digest.
func policySetDigest(files []PolicyFile) string {
	h := sha256.New()
	for _, f := range files {
		// Each name and text ends with a zero byte, so that no two lists
		// of files give the same bytes.
		h.Write([]byte(f.Name))
		h.Write([]byte{0})
		h.Write([]byte(f.Text))
		h.Write([]byte{0})
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// Digest returns the policy set digest of cfg, which the decision.made
// events record: the digest of its policy files and, when the wiring names
// a lock, of the lock after them, so that two levels that choose different
// profiles over the same policies give two digests (choose-how-strict
// LVL-006).
func Digest(cfg Config) string {
	files := policyFiles(cfg)
	if cfg.Lock.Name != "" {
		files = append(files, cfg.Lock)
	}
	return policySetDigest(files)
}

// policyFiles returns the core invariants, the core policies of the
// workflow actions and the wiring's policies, which are the policies of the
// pinned sets. The control plane adds no gate policy of its own
// (choose-how-strict LVL-001).
func policyFiles(cfg Config) []PolicyFile {
	return append(CorePolicies(), cfg.Policies...)
}

// CorePolicies returns the policy files that every policy set starts with:
// the core invariants (decision 0142) and the core policies of the workflow
// actions (decision 0169). It returns a new list each time.
func CorePolicies() []PolicyFile {
	return []PolicyFile{
		{Name: "invariants.cedar", Text: policy.Invariants},
		{Name: "core.cedar", Text: policy.Core},
	}
}

// retry is the workflow action that is about another gate than its own: the
// gate it retries, which is the gate of the state the plan is in (decision
// 0169).
const retry = "retry"

// arbitrate and rework are the workflow actions of arbitration: arbitrate is
// about the gate of the state the plan is in, as retry is, and rework about the
// matter of the plan's last ruling (requirements ARB-009 and ARB-011).
const (
	arbitrate = "arbitrate"
	rework    = "rework"
	// reverse is the workflow action that follows a person's reversal of a
	// ruling: it is about the matter of the ruling that the plan's last
	// ruling.reversed names (requirement RVS-004).
	reverse = "reverse"
)

// matterOf returns the matter whose arbitration the decision of action for plan
// reads, as of the position at: for arbitrate the plan's open request when it
// has one, and otherwise the gate of the state the plan is in, for rework the
// matter of the plan's last arbitration.ruled, and for every other action the
// action itself, which is a gate (requirements ARB-009 and EXC-005).
func (s *Service) matterOf(at uint64, action, plan string) (string, error) {
	switch action {
	case arbitrate:
		request, err := s.requestMatter(at, plan)
		if err != nil || request != "" {
			return request, err
		}
		return s.gateOf(at, plan)
	case rework:
		return s.ruledMatter(at, plan)
	case reverse:
		return s.reversedMatter(at, plan)
	}
	return action, nil
}

// reversedMatter returns the matter of the arbitration.ruled that the plan's last
// ruling.reversed names as of the position at, a gate or the id of a request's
// event, or "" when the plan has no reversal (requirement RVS-004).
func (s *Service) reversedMatter(at uint64, plan string) (string, error) {
	var reversed eventsv1alpha1.RulingReversed
	ruling := ""
	if err := s.eachUpTo(at, events.TypeRulingReversed, &reversed, func(string) {
		if reversed.GetPlan() == plan {
			ruling = reversed.GetRuling()
		}
	}); err != nil || ruling == "" {
		return "", err
	}
	var ruled eventsv1alpha1.ArbitrationRuled
	matter := ""
	err := s.eachUpTo(at, events.TypeArbitrationRuled, &ruled, func(id string) {
		if id == ruling && ruled.GetPlan() == plan {
			matter = ruled.GetMatter()
		}
	})
	if err != nil {
		return "", err
	}
	return matter, nil
}

// requestMatter returns the id of the event of the plan's last request, a
// grant.requested of an agent run or an exception.requested, as of the position
// at when it comes after the plan's last transition.fired, and "" otherwise: the
// request that the plan's state decides the transitions on asked for. Its
// arbitration is about the request, not about the gate of the state (requirement
// EXC-005).
func (s *Service) requestMatter(at uint64, plan string) (string, error) {
	found, _, err := s.log.Read(embeddedlog.Filter{Types: []string{events.TypeTransitionFired, events.TypeGrantRequested, events.TypeExceptionRequested}})
	if err != nil {
		return "", err
	}
	matter := ""
	for _, e := range found {
		if e.Position > at {
			break
		}
		of, ask, err := planOfRequestEvent(e.Event)
		switch {
		case err != nil:
			return "", err
		case of != plan:
		case ask:
			matter = e.Event.GetId()
		case e.Event.GetType() == events.TypeTransitionFired:
			matter = ""
		}
	}
	return matter, nil
}

// planOfRequestEvent returns the plan that e, a transition.fired, a
// grant.requested or an exception.requested, is about, and whether it is the
// request of an agent run that asked.
func planOfRequestEvent(e *cloudeventsv1.CloudEvent) (plan string, ask bool, err error) {
	var data interface {
		proto.Message
		GetPlan() string
	}
	switch e.GetType() {
	case events.TypeTransitionFired:
		data = &eventsv1alpha1.TransitionFired{}
	case events.TypeGrantRequested:
		data = &eventsv1alpha1.GrantRequested{}
	case events.TypeExceptionRequested:
		data = &eventsv1alpha1.ExceptionRequested{}
	default:
		return "", false, nil
	}
	if err := e.GetProtoData().UnmarshalTo(data); err != nil {
		return "", false, fmt.Errorf("the data of the event %s: %w", e.GetId(), err)
	}
	switch d := data.(type) {
	case *eventsv1alpha1.GrantRequested:
		ask = d.GetModelRole() != ""
	case *eventsv1alpha1.ExceptionRequested:
		ask = true
	}
	return data.GetPlan(), ask, nil
}

// ruledMatter returns the matter of the plan's last arbitration.ruled as of the
// position at, or "" when it has none.
func (s *Service) ruledMatter(at uint64, plan string) (string, error) {
	var ruled eventsv1alpha1.ArbitrationRuled
	matter := ""
	err := s.eachUpTo(at, events.TypeArbitrationRuled, &ruled, func(string) {
		if ruled.GetPlan() == plan {
			matter = ruled.GetMatter()
		}
	})
	return matter, err
}

// eachUpTo reads the data of each event of the type typ of the log up to the
// position at, in order, into data, and calls f with the event's id after each.
func (s *Service) eachUpTo(at uint64, typ string, data proto.Message, f func(id string)) error {
	found, _, err := s.log.Read(embeddedlog.Filter{Types: []string{typ}})
	if err != nil {
		return err
	}
	for _, e := range found {
		if e.Position > at {
			break
		}
		if err := e.Event.GetProtoData().UnmarshalTo(data); err != nil {
			return fmt.Errorf("the data of the event %s: %w", e.Event.GetId(), err)
		}
		f(e.Event.GetId())
	}
	return nil
}

// knows reports whether the schema has the action.
func (s *Service) knows(action string) bool {
	_, ok := s.decider.contextAttributes(actionUID(action))
	return ok
}

// actionUID returns the Cedar UID of the action named action.
func actionUID(action string) cedar.EntityUID {
	return cedar.NewEntityUID("Form31::Action", cedar.String(action))
}

// decide decides q for p with the log as of the position at, whose line
// has the hash hash, and returns the decision, the decision.made event that
// records it, for a warned gate that let the work go on its warning.raised
// (decision 0352), and, when the wiring has shadow settings, for a gate its
// shadow decision (shadow-profile SHD-002), which the caller appends with it,
// in that order. A permission is never a gate, so its decision has neither
// a warning nor a shadow decision, and a gate that is not decided because its
// plan was never added has only the shadow decision of a deny. It projects each fact that
// the action's context declares; a fact with no projection, or that its
// projection does not give, is missing, and the decision is a deny
// (decisions 0143 and 0155). The profile settings and the hard caps come
// from the wiring. The gate of the facts and of maxAttempts is the action
// itself, except for a retry, whose gate is the gate of the state the plan
// is in, or, for a state with no gate, in-doubt: such a retry runs an
// invocation in doubt again (decision 0201).
func (s *Service) decide(at uint64, hash string, p principal, q question) (decided, error) {
	attrs, ok := s.decider.contextAttributes(actionUID(q.action))
	if !ok {
		return decided{}, fmt.Errorf("the schema has no action %q", q.action)
	}
	keys := q.keys
	keys.Plan, keys.Gate, keys.Project, keys.Head = q.plan, q.action, s.cfg.Project.Name, at
	if !isPermission(q.action) {
		added, err := s.added(at, q.plan)
		if err != nil {
			return decided{}, err
		}
		if !added {
			return s.denyUnadded(hash, q)
		}
	}
	if q.action == retry {
		gate, err := s.gateOf(at, q.plan)
		if err != nil {
			return decided{}, err
		}
		keys.Gate = gate
		if gate == "" {
			keys.Gate = projections.InDoubt
		}
	}
	matter, err := s.matterOf(at, q.action, q.plan)
	if err != nil {
		return decided{}, err
	}
	keys.Matter = matter
	context, basis, err := s.context(at, attrs, keys)
	if err != nil {
		return decided{}, err
	}
	d, err := s.record(s.decider.Decide(s.request(p, q, keys, cedar.NewRecord(context))), basis, hash, q)
	if err != nil {
		return d, err
	}
	return s.withFollowing(d, at, hash, p, q, keys, attrs, basis)
}

// denyUnadded returns the deny of q for a plan that was never added (decision
// 0176). Every decision of a gate has a shadow decision (shadow-profile
// SHD-002), so a gate's deny has one too: it reads no fact, so the shadow
// decision denies as well, and no fact is missing for it.
func (s *Service) denyUnadded(hash string, q question) (decided, error) {
	d, err := s.record(Decision{Reasons: []string{fmt.Sprintf("the plan %q was never added (decision 0176)", q.plan)}}, &eventsv1alpha1.Basis{}, hash, q)
	if err != nil || !s.shadowed(q) {
		return d, err
	}
	d.shadow, err = s.shadowDenied(hash, q, d)
	return d, err
}

// withFollowing returns d, the enforced decision of q, with the events that the
// control plane appends after it in the same append: the warning.raised of a
// warned gate that let the work go on (decision 0352), and, when the wiring has
// shadow settings, the shadow decision of a gate (shadow-profile SHD-002).
func (s *Service) withFollowing(d decided, at uint64, hash string, p principal, q question, keys projections.Keys,
	attrs []string, basis *eventsv1alpha1.Basis,
) (decided, error) {
	var err error
	if d.decision.Warned {
		if d.warning, err = s.warningOf(d, q, keys.HeadTree, attrs, basis); err != nil {
			return d, err
		}
	}
	if s.shadowed(q) {
		d.shadow, err = s.shadowOf(at, hash, p, q, keys, attrs, d)
	}
	return d, err
}

// warningOf returns the warning.raised of the decision d of q, which a
// warned gate whose context has the attributes attrs made for tree with the
// facts of basis (decision 0352).
func (s *Service) warningOf(d decided, q question, tree string, attrs []string, basis *eventsv1alpha1.Basis) (*cloudeventsv1.CloudEvent, error) {
	about, err := s.warnedAbout(attrs, basis)
	if err != nil {
		return nil, err
	}
	format := "the gate %s did not pass the tree %s of the plan %s, and the profile warns it, so the work went on; it read %s"
	switch {
	case slices.Contains(d.decision.DeterminingPolicies, arbitrationSameMaker):
		format = "the arbitration of the gate %s ruled for the work on the tree %s of the plan %s, but its challenger and arbitrator are not known to be of other makers than the disputed runs, so the work went on; it read %s"
	case allowedBySameMaker(d.decision.DeterminingPolicies):
		format = "the gate %s passed the tree %s of the plan %s, but not every judge that passed it is known to be of another maker than the work's, and the profile warns that, so the work went on; it read %s"
	}
	e, err := events.New(&eventsv1alpha1.WarningRaised{
		Gate:     q.action,
		Tree:     tree,
		Message:  fmt.Sprintf(format, q.action, tree, q.plan, about),
		Project:  s.cfg.Project.Name,
		Plan:     q.plan,
		Decision: d.event.GetId(),
	}, events.Attributes{ID: newID(), Source: source, Subject: q.plan, Tenant: embeddedlog.Tenant, Cause: d.event.GetId()})
	if err != nil {
		return nil, fmt.Errorf("building the warning.raised event: %w", err)
	}
	return e, nil
}

// arbitrationSameMaker is the core policy that passes a disputed gate on a
// ruling for the work that is not from other makers (requirement ARB-010).
const arbitrationSameMaker = "core.arbitration.sameMaker"

// allowedBySameMaker reports whether a warned decision was allowed by a policy
// that counts a judge's pass from the work's own maker, the policies
// gate.<gate>.sameMaker: their conditions hold only when the judges passed
// the tree and the sole shortfall is that not every judge that passed it is
// known to be of another maker than the work's (judge-from-another-maker
// MKR-006). It reports true also when
// gate.warn, under a warned response, allows the decision as well.
func allowedBySameMaker(determining []string) bool {
	return slices.ContainsFunc(determining, func(id string) bool { return strings.HasSuffix(id, ".sameMaker") })
}

// warnedAbout returns what a warned gate whose context has the attributes
// attrs warns about: each fact of basis that the gate reads and that not
// every settable gate reads, by its name with its fields as JSON, or that it
// read no fact of its own (warn-instead-of-stop WRN-002).
func (s *Service) warnedAbout(attrs []string, basis *eventsv1alpha1.Basis) (string, error) {
	own := s.ownFacts(attrs)
	var read []string
	for _, packed := range basis.GetFacts() {
		name, ok := own[packed.MessageName()]
		if !ok {
			continue
		}
		text, err := factText(packed)
		if err != nil {
			return "", fmt.Errorf("writing the fact %s: %w", name, err)
		}
		read = append(read, name+" "+text)
	}
	if len(read) == 0 {
		return "no fact of its own", nil
	}
	return strings.Join(read, ", "), nil
}

// ownFacts returns the names, by message, of the facts among the context
// attributes attrs that not every settable gate reads.
func (s *Service) ownFacts(attrs []string) map[protoreflect.FullName]string {
	readBy := map[string]int{}
	for _, gate := range policy.SettableGates() {
		other, _ := s.decider.contextAttributes(actionUID(gate))
		for _, name := range other {
			readBy[name]++
		}
	}
	own := map[protoreflect.FullName]string{}
	for _, name := range attrs {
		if f, ok := s.catalog[name]; ok && readBy[name] < len(policy.SettableGates()) {
			own[f.Message.FullName()] = f.Name
		}
	}
	return own
}

// factText returns the packed fact with every field, as JSON on one line.
func factText(packed *anypb.Any) (string, error) {
	msg, err := packed.UnmarshalNew()
	if err != nil {
		return "", err
	}
	text, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(msg)
	if err != nil {
		return "", err
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, text); err != nil {
		return "", err
	}
	return compact.String(), nil
}

// decideAndAppend decides q for p with the log as of its head and appends
// the decision.made, with the warning.raised of a warned gate that let the
// work go on and the shadow decision of a gate when the wiring has shadow
// settings, in one append only while the head is still where it decided,
// and decides again when it has moved, so that two decisions never take the
// open warnings over the warnings cap (warn-instead-of-stop WRN-002 and
// WRN-003). It returns the decision and the position of its decision.made.
func (s *Service) decideAndAppend(ctx context.Context, p principal, q question) (decided, uint64, error) {
	var d decided
	var position uint64
	err := untilTheHeadHolds(ctx, "the decision", func() error {
		at, hash := s.log.Snapshot()
		var err error
		if d, err = s.decide(at, hash, p, q); err != nil {
			return connect.NewError(connect.CodeInternal, "the request could not be decided").WithCause(err)
		}
		evs := []*cloudeventsv1.CloudEvent{d.event}
		if d.warning != nil {
			evs = append(evs, d.warning)
		}
		if d.shadow != nil {
			evs = append(evs, d.shadow)
		}
		if s.trace != nil {
			s.trace("decided")
		}
		positions, err := s.log.AppendAt(at, evs, nil)
		if errors.Is(err, embeddedlog.ErrHeadMoved) {
			return err
		}
		if err != nil {
			return logError(err)
		}
		position = positions[0]
		return nil
	})
	if err != nil {
		return decided{}, 0, err
	}
	return d, position, nil
}

// record returns d with the decision.made event that records it, with
// basis, made at the log head hash.
func (s *Service) record(d Decision, basis *eventsv1alpha1.Basis, hash string, q question) (decided, error) {
	outcome := eventsv1alpha1.DecisionMade_OUTCOME_DENY
	if d.Allow {
		outcome = eventsv1alpha1.DecisionMade_OUTCOME_ALLOW
	}
	e, err := events.New(&eventsv1alpha1.DecisionMade{
		PolicySetDigest:     s.digest,
		Outcome:             outcome,
		DeterminingPolicies: d.DeterminingPolicies,
		Basis:               basis,
		LogHead:             hash,
		Mode:                eventsv1alpha1.DecisionMade_MODE_ENFORCED,
		Action:              q.action,
		Plan:                q.plan,
	}, events.Attributes{ID: newID(), Source: source, Tenant: embeddedlog.Tenant, Cause: q.cause})
	if err != nil {
		return decided{}, fmt.Errorf("building the decision.made event: %w", err)
	}
	return decided{decision: d, event: e}, nil
}

// isPermission reports whether action is one of the permissions, which
// are decided for the plan of their event, added or not (decision 0164).
func isPermission(action string) bool {
	if action == reject {
		return true
	}
	for _, p := range permissionOf {
		if p == action {
			return true
		}
	}
	return false
}

// added reports whether plan has a plan.added event in the log as of the
// position at. A plan that has none is unknown, and every decision of a
// workflow action, a gate or merge for it is a deny (decision 0176).
func (s *Service) added(at uint64, plan string) (bool, error) {
	found, _, err := s.log.Read(embeddedlog.Filter{Types: []string{events.TypePlanAdded}})
	if err != nil {
		return false, err
	}
	for _, e := range found {
		if e.Position > at {
			break
		}
		var a eventsv1alpha1.PlanAdded
		if err := e.Event.GetProtoData().UnmarshalTo(&a); err != nil {
			return false, fmt.Errorf("the data of the event %s: %w", e.Event.GetId(), err)
		}
		if a.GetPlan() == plan {
			return true, nil
		}
	}
	return false, nil
}

// gateOf returns the gate of the state that plan is in, as of the position
// at: the gate of the last transition.fired of the plan, which names the
// gate of the state the workflow entered. It is empty when the plan has no
// transition or its state has no gate, and then a retry reads the in-doubt
// attempts and maxAttempts (decision 0201).
func (s *Service) gateOf(at uint64, plan string) (string, error) {
	var fired eventsv1alpha1.TransitionFired
	gate := ""
	err := s.eachUpTo(at, events.TypeTransitionFired, &fired, func(string) {
		if fired.GetPlan() == plan {
			gate = fired.GetGate()
		}
	})
	return gate, err
}

// context returns the context of a request whose action declares attrs,
// with the facts projected for keys from the log as of the position at,
// and the basis that lists those facts. The settings and the hard caps
// come from the wiring. An attribute that nothing gives is left out.
func (s *Service) context(at uint64, attrs []string, keys projections.Keys) (cedar.RecordMap, *eventsv1alpha1.Basis, error) {
	return contextOf(attrs, s.catalog, s.cfg.Settings.values(keys.Gate), s.cfg.HardCaps, func(f facts.Fact) (proto.Message, error) {
		return s.project(at, f, keys)
	})
}

// contextOf returns the context of a request whose action declares attrs, and
// the basis that lists its facts: for each attribute, the fact of the catalog
// that fact gives, the hard caps caps, or the setting of settings. An
// attribute that nothing gives, such as a fact for which fact gives nil, is
// left out. The live decision and the re-check of a published one build their
// contexts with it, so both decide alike (decision 0542).
func contextOf(attrs []string, catalog map[string]facts.Fact, settings map[string]cedar.Value, caps policy.Caps,
	fact func(facts.Fact) (proto.Message, error),
) (cedar.RecordMap, *eventsv1alpha1.Basis, error) {
	context := cedar.RecordMap{}
	basis := &eventsv1alpha1.Basis{}
	for _, name := range attrs {
		f, isFact := catalog[name]
		switch {
		case isFact:
			msg, err := fact(f)
			if err != nil {
				return nil, nil, err
			}
			if msg == nil {
				continue
			}
			packed, err := anypb.New(msg)
			if err != nil {
				return nil, nil, fmt.Errorf("packing the fact %s: %w", f.Name, err)
			}
			basis.Facts = append(basis.Facts, packed)
			context[cedar.String(name)] = factValue(msg, f)
		case name == hardCaps:
			context[cedar.String(name)] = capsRecord(caps)
		default:
			if v, ok := settings[name]; ok {
				context[cedar.String(name)] = v
			}
		}
	}
	return context, basis, nil
}

// request returns the Cedar request of q for p, with context, and the
// entities it reads: the principal, the plan with the tree its facts are
// keyed to (the head tree), and the plan's project.
func (s *Service) request(p principal, q question, keys projections.Keys, context cedar.Record) Request {
	pe := p.entity()
	project := cedar.Entity{
		UID:        cedar.NewEntityUID("Form31::Project", cedar.String(s.cfg.Project.Name)),
		Attributes: cedar.NewRecord(cedar.RecordMap{"protectedPaths": stringSet(s.cfg.Project.ProtectedPaths)}),
	}
	plan := cedar.Entity{
		UID:        cedar.NewEntityUID("Form31::Plan", cedar.String(q.plan)),
		Parents:    cedar.NewEntityUIDSet(project.UID),
		Attributes: cedar.NewRecord(cedar.RecordMap{"tree": cedar.String(keys.HeadTree)}),
	}
	return Request{
		Principal: pe.UID,
		Action:    actionUID(q.action),
		Resource:  plan.UID,
		Context:   context,
		Entities:  cedar.EntityMap{pe.UID: pe, plan.UID: plan, project.UID: project},
	}
}

// project returns the fact f for keys from the log as of the position at,
// or nil when no projection is registered for it or its projection does
// not give it. A projection that fails gives nothing, so the decision
// fails closed (decision 0143); an error of the log is returned.
func (s *Service) project(at uint64, f facts.Fact, keys projections.Keys) (proto.Message, error) {
	p, ok := s.projections[f.Name]
	if !ok {
		return nil, nil
	}
	return s.projectWith(at, p, f, keys)
}

// projectWith returns the fact f that the projection p gives for keys from the
// log as of the position at, as project does for the registered projection.
func (s *Service) projectWith(at uint64, p projections.Projection, f facts.Fact, keys projections.Keys) (proto.Message, error) {
	found, _, err := s.log.Read(embeddedlog.Filter{Types: p.Types})
	if err != nil {
		return nil, err
	}
	evs := make([]*cloudeventsv1.CloudEvent, 0, len(found))
	for _, e := range found {
		if e.Position <= at {
			evs = append(evs, e.Event)
		}
	}
	return run(p, f, keys, evs), nil
}

// run returns the fact f that p projects for keys from evs, or nil when p
// gives none, fails, or gives a message other than the fact's.
func run(p projections.Projection, f facts.Fact, keys projections.Keys, evs []*cloudeventsv1.CloudEvent) proto.Message {
	msg, err := p.Project(keys, evs)
	if err != nil || msg == nil || msg.ProtoReflect().Descriptor().FullName() != f.Message.FullName() {
		return nil
	}
	return msg
}

// factValue returns the value of the fact msg, whose catalog entry is f,
// as a Cedar value of its type (decision 0141).
func factValue(msg proto.Message, f facts.Fact) cedar.Value {
	fd := f.Message.Fields().ByName(protoreflect.Name(f.Value))
	return fieldValue(fd, msg.ProtoReflect().Get(fd))
}

// fieldValue returns v, the value of the field fd of a fact, as a Cedar
// value: a bool as a Bool, an int64 as a Long, a string as a String, a
// repeated string as a Set, and a message as a record of its fields by
// their JSON names, which facts.Describe allows and the schema declares.
func fieldValue(fd protoreflect.FieldDescriptor, v protoreflect.Value) cedar.Value {
	if fd.IsList() {
		list := v.List()
		values := make([]cedar.Value, 0, list.Len())
		for i := range list.Len() {
			values = append(values, cedar.String(list.Get(i).String()))
		}
		return cedar.NewSet(values...)
	}
	kind := fd.Kind()
	if kind == protoreflect.BoolKind {
		return cedar.Boolean(v.Bool())
	}
	if kind == protoreflect.Int64Kind {
		return cedar.Long(v.Int())
	}
	if kind != protoreflect.MessageKind {
		return cedar.String(v.String())
	}
	m := v.Message()
	record := cedar.RecordMap{}
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		field := fields.Get(i)
		record[cedar.String(field.JSONName())] = fieldValue(field, m.Get(field))
	}
	return cedar.NewRecord(record)
}

// newID returns a new event id for an event that the control plane
// appends, unique within its source.
func newID() string {
	return "decision-" + rand.Text()
}

// factsByAttribute returns the facts of the catalog by their context names.
func factsByAttribute() (map[string]facts.Fact, error) {
	catalog, err := facts.Catalog()
	if err != nil {
		return nil, fmt.Errorf("cannot read the fact catalog: %w", err)
	}
	out := map[string]facts.Fact{}
	for _, f := range catalog {
		out[f.Attribute()] = f
	}
	return out, nil
}

// contextAttributes returns the names of the attributes that the context of
// action declares, sorted, and whether the schema has the action.
func (d *Decider) contextAttributes(action cedar.EntityUID) ([]string, bool) {
	ctx, ok := d.contexts[action]
	if !ok {
		return nil, false
	}
	names := make([]string, 0, len(ctx))
	for name := range ctx {
		names = append(names, string(name))
	}
	slices.Sort(names)
	return names, true
}
