// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"fmt"
	"maps"
	"slices"

	"github.com/cedar-policy/cedar-go"
	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	"form31.dev/form31/api/facts"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/controlplane/projections"
)

// notNeeded are the attributes of the context of a gate that no shadow
// decision counts as a missing fact when the run gave none: the arbitration of a
// disputed gate exists only for a gate in dispute (arbitration ARB-009).
var notNeeded = []string{"arbitration"}

// shadowed reports whether a decision of q gets a shadow decision: the wiring
// has shadow settings and q is a gate (shadow-profile SHD-002).
func (s *Service) shadowed(q question) bool {
	return s.cfg.Shadow != nil && slices.Contains(policy.Gates(), q.action)
}

// shadowOf returns the decision.made with MODE_SHADOW that follows the decision
// enforced of the gate q, which the wiring's shadow settings decide with the
// same policies and the facts as of the same position at, caused by enforced
// (shadow-profile SHD-002). It raises no warning (SHD-003). It uses only the
// facts that the run produced: a decision that would deny while a fact that the
// gate declares is missing, or while the shadow profile asks for work that the
// profile in use did not, is recorded as not evaluated (SHD-004 and SHD-006).
func (s *Service) shadowOf(at uint64, hash string, p principal, q question, keys projections.Keys, attrs []string, enforced decided) (*cloudeventsv1.CloudEvent, error) {
	shadow := *s.cfg.Shadow
	d, basis, absent, err := s.decideShadow(at, p, q, keys, attrs, shadow)
	if err != nil {
		return nil, err
	}
	outcome := eventsv1alpha1.DecisionMade_OUTCOME_ALLOW
	var missing []string
	if !d.Allow {
		outcome = eventsv1alpha1.DecisionMade_OUTCOME_DENY
		if missing = absent; len(missing) == 0 {
			if missing, err = s.workThatDidNotRun(at, p, q, keys, attrs, shadow); err != nil {
				return nil, err
			}
		}
		if len(missing) > 0 {
			outcome = eventsv1alpha1.DecisionMade_OUTCOME_NOT_EVALUATED
		}
	}
	return s.shadowEvent(hash, q, enforced, outcome, d.DeterminingPolicies, basis, missing)
}

// shadowDenied returns the shadow decision that follows the enforced decision of
// a gate that was denied before any fact was read, because its plan was never
// added: a deny with no basis and no missing fact, as the enforced decision.
func (s *Service) shadowDenied(hash string, q question, enforced decided) (*cloudeventsv1.CloudEvent, error) {
	return s.shadowEvent(hash, q, enforced, eventsv1alpha1.DecisionMade_OUTCOME_DENY, nil, &eventsv1alpha1.Basis{}, nil)
}

// shadowEvent returns the decision.made with MODE_SHADOW that follows enforced,
// the enforced decision of q, with the outcome, the determining policies, the
// basis and the missing facts given.
func (s *Service) shadowEvent(hash string, q question, enforced decided, outcome eventsv1alpha1.DecisionMade_Outcome,
	determining []string, basis *eventsv1alpha1.Basis, missing []string,
) (*cloudeventsv1.CloudEvent, error) {
	e, err := events.New(&eventsv1alpha1.DecisionMade{
		PolicySetDigest:     s.digest,
		Outcome:             outcome,
		DeterminingPolicies: determining,
		Basis:               basis,
		LogHead:             hash,
		Mode:                eventsv1alpha1.DecisionMade_MODE_SHADOW,
		Action:              q.action,
		Plan:                q.plan,
		MissingFacts:        missing,
	}, events.Attributes{ID: newID(), Source: source, Tenant: embeddedlog.Tenant, Cause: enforced.event.GetId()})
	if err != nil {
		return nil, fmt.Errorf("building the shadow decision.made event: %w", err)
	}
	return e, nil
}

// decideShadow decides q with the settings of the shadow profile and the same
// policies, and returns the decision, the basis of its facts, and the names of
// the facts that the gate declares and that were not produced.
func (s *Service) decideShadow(at uint64, p principal, q question, keys projections.Keys, attrs []string, settings Settings) (Decision, *eventsv1alpha1.Basis, []string, error) {
	context, basis, err := contextOf(attrs, s.catalog, settings.values(keys.Gate), s.cfg.HardCaps, func(f facts.Fact) (proto.Message, error) {
		if f.Name == projections.FactBudgetsBreached {
			return s.projectWith(at, projections.ShadowBudgetsBreached(settings.MetricThresholds), f, keys)
		}
		return s.project(at, f, keys)
	})
	if err != nil {
		return Decision{}, nil, nil, err
	}
	var absent []string
	for _, name := range attrs {
		if _, isFact := s.catalog[name]; !isFact || slices.Contains(notNeeded, name) {
			continue
		}
		if _, ok := context[cedar.String(name)]; !ok {
			absent = append(absent, s.catalog[name].Name)
		}
	}
	return s.decider.Decide(s.request(p, q, keys, cedar.NewRecord(context))), basis, absent, nil
}

// workThatDidNotRun returns the names of the facts that the shadow decision
// would need work for that the profile in use did not ask for, when the shadow
// settings deny and the same settings with only that work left out allow
// (shadow-profile SHD-006): for plan review and the conformance audit, more
// reviewers than the profile in use, and for the outsideChecks gate, a required
// outside check that the profile in use does not require. A check that both
// profiles require stays as the shadow profile has it, enforced or warned, so
// that a deny of the shadow profile's stricter response to it is a deny.
//
// The budgets gate is not one of them: a metric that only the shadow profile
// checks and that the run did not measure is dealt with by
// projections.ShadowBudgetsBreached, which leaves the fact missing, so
// decideShadow names it (SHD-005).
func (s *Service) workThatDidNotRun(at uint64, p principal, q question, keys projections.Keys, attrs []string, shadow Settings) ([]string, error) {
	inUse := s.cfg.Settings
	relaxed := shadow
	var fact string
	switch q.action {
	case "planReview", "conformance":
		if shadow.Reviewers[q.action] <= inUse.Reviewers[q.action] {
			return nil, nil
		}
		relaxed.Reviewers = maps.Clone(shadow.Reviewers)
		relaxed.Reviewers[q.action] = inUse.Reviewers[q.action]
		fact = map[string]string{"planReview": projections.FactPlanReview, "conformance": projections.FactConformanceAudit}[q.action]
	case "outsideChecks":
		required := slices.Concat(inUse.OutsideChecksEnforced, inUse.OutsideChecksWarned)
		notRequired := func(c string) bool { return !slices.Contains(required, c) }
		relaxed.OutsideChecksEnforced = slices.DeleteFunc(slices.Clone(shadow.OutsideChecksEnforced), notRequired)
		relaxed.OutsideChecksWarned = slices.DeleteFunc(slices.Clone(shadow.OutsideChecksWarned), notRequired)
		if len(relaxed.OutsideChecksEnforced)+len(relaxed.OutsideChecksWarned) == len(shadow.OutsideChecksEnforced)+len(shadow.OutsideChecksWarned) {
			return nil, nil
		}
		fact = projections.FactOutsideChecks
	default:
		return nil, nil
	}
	d, _, _, err := s.decideShadow(at, p, q, keys, attrs, relaxed)
	if err != nil || !d.Allow {
		return nil, err
	}
	return []string{fact}, nil
}
