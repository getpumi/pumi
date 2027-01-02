// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package events names Form 31's v1alpha1 event types and builds and checks their
// CloudEvents envelopes (decisions 0132 to 0135). The data of each type is a
// message in form31.dev/form31/api/gen/form31/events/v1alpha1, and the envelope is the
// CloudEvent message of the CloudEvents protobuf format.
package events

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// SchemaVersion is the version of the event schema that this package writes
// in the schemaversion extension. The event schema is versioned apart from
// the fact catalog and the runner protocol (decision 0041). Until Form 31 is
// stable it is a version 0.y.z, from 0.1.0 (decision 0334).
const SchemaVersion = "0.1.0"

// SpecVersion is the version of the CloudEvents specification of the
// envelope.
const SpecVersion = "1.0"

// TypePrefix starts every Form 31 event type (decision 0133).
const TypePrefix = "dev.form31."

// The v1alpha1 event types (decisions 0135 and 0246). Each is written as TypePrefix and a
// name, which a test reads.
const (
	TypePlanAdded           = TypePrefix + "plan.added"
	TypeTransitionFired     = TypePrefix + "transition.fired"
	TypeDecisionMade        = TypePrefix + "decision.made"
	TypeLeaseGranted        = TypePrefix + "lease.granted"
	TypeLeaseReleased       = TypePrefix + "lease.released"
	TypeLeaseExpired        = TypePrefix + "lease.expired"
	TypeInvocationRequested = TypePrefix + "invocation.requested"
	TypeInvocationStarted   = TypePrefix + "invocation.started"
	TypeInvocationResult    = TypePrefix + "invocation.result"
	TypeInvocationFinished  = TypePrefix + "invocation.finished"
	TypeCancelRequested     = TypePrefix + "cancel.requested"
	TypeVerdictRecorded     = TypePrefix + "verdict.recorded"
	TypeWarningRaised       = TypePrefix + "warning.raised"
	TypeWarningReviewed     = TypePrefix + "warning.reviewed"
	TypeApprovalRecorded    = TypePrefix + "approval.recorded"
	TypeEscalationRaised    = TypePrefix + "escalation.raised"
	TypeEscalationResolved  = TypePrefix + "escalation.resolved"
	TypeOverrideRecorded    = TypePrefix + "override.recorded"
	TypeMergePerformed      = TypePrefix + "merge.performed"
	TypeTrunkUnattested     = TypePrefix + "trunk.unattested"
	TypeCheckIngested       = TypePrefix + "check.ingested"
	// TypeModelRoleSwitched is the 22nd event type (decision 0246).
	TypeModelRoleSwitched = TypePrefix + "model_role.switched"
	// The 23rd to 25th event types carry a plan's request for commands beyond
	// the project's ceiling and a person's answer (decision 0361).
	TypeGrantRequested = TypePrefix + "grant.requested"
	TypeGrantAllowed   = TypePrefix + "grant.allowed"
	TypeGrantRefused   = TypePrefix + "grant.refused"
	// TypeArbitrationRuled is the 26th event type, which carries the ruling of
	// an arbitration (requirement ARB-008, decision 0430).
	TypeArbitrationRuled = TypePrefix + "arbitration.ruled"
	// TypeExceptionRequested is the 27th event type, which carries an agent
	// run's request for an exception (requirement EXC-014, decision 0434).
	TypeExceptionRequested = TypePrefix + "exception.requested"
	// TypeRulingReversed is the 28th event type, which carries a person's
	// reversal of an arbitration's ruling (requirement RVS-003, decision 0429).
	TypeRulingReversed = TypePrefix + "ruling.reversed"
	// TypeUsageRecorded is the 29th event type, which carries the usage so far
	// of a running invocation (requirement SPD-002, decision 0685,
	// getpumi/pumi#322).
	TypeUsageRecorded = TypePrefix + "usage.recorded"
)

// The names of Form 31's extension attributes (decision 0133).
const (
	// ExtensionTenant names the tenant of the record (decision 0039).
	ExtensionTenant = "tenant"
	// ExtensionSchemaVersion names the version of the event schema that the
	// writer used.
	ExtensionSchemaVersion = "schemaversion"
	// ExtensionCause names the id of the event that led to this one.
	ExtensionCause = "cause"
	// ExtensionPrevHash names the hash of the previous event's stored bytes in
	// the same log, as sha256:<hex>.
	ExtensionPrevHash = "prevhash"
)

// subject is the CloudEvents attribute that names what the event is about.
const subject = "subject"

// AttributeTime names the time attribute, a CloudEvents core attribute and not a
// Form 31 extension: a timestamp that the control plane writes from its clock when
// it appends an event (requirement WAI-004).
const AttributeTime = "time"

// dataOf gives the data message of each type.
var dataOf = map[string]proto.Message{
	TypePlanAdded:           &eventsv1alpha1.PlanAdded{},
	TypeTransitionFired:     &eventsv1alpha1.TransitionFired{},
	TypeDecisionMade:        &eventsv1alpha1.DecisionMade{},
	TypeLeaseGranted:        &eventsv1alpha1.LeaseGranted{},
	TypeLeaseReleased:       &eventsv1alpha1.LeaseReleased{},
	TypeLeaseExpired:        &eventsv1alpha1.LeaseExpired{},
	TypeInvocationRequested: &eventsv1alpha1.InvocationRequested{},
	TypeInvocationStarted:   &eventsv1alpha1.InvocationStarted{},
	TypeInvocationResult:    &eventsv1alpha1.InvocationResult{},
	TypeInvocationFinished:  &eventsv1alpha1.InvocationFinished{},
	TypeCancelRequested:     &eventsv1alpha1.CancelRequested{},
	TypeVerdictRecorded:     &eventsv1alpha1.VerdictRecorded{},
	TypeWarningRaised:       &eventsv1alpha1.WarningRaised{},
	TypeWarningReviewed:     &eventsv1alpha1.WarningReviewed{},
	TypeApprovalRecorded:    &eventsv1alpha1.ApprovalRecorded{},
	TypeEscalationRaised:    &eventsv1alpha1.EscalationRaised{},
	TypeEscalationResolved:  &eventsv1alpha1.EscalationResolved{},
	TypeOverrideRecorded:    &eventsv1alpha1.OverrideRecorded{},
	TypeMergePerformed:      &eventsv1alpha1.MergePerformed{},
	TypeTrunkUnattested:     &eventsv1alpha1.TrunkUnattested{},
	TypeCheckIngested:       &eventsv1alpha1.CheckIngested{},
	TypeModelRoleSwitched:   &eventsv1alpha1.ModelRoleSwitched{},
	TypeGrantRequested:      &eventsv1alpha1.GrantRequested{},
	TypeGrantAllowed:        &eventsv1alpha1.GrantAllowed{},
	TypeGrantRefused:        &eventsv1alpha1.GrantRefused{},
	TypeArbitrationRuled:    &eventsv1alpha1.ArbitrationRuled{},

	TypeExceptionRequested: &eventsv1alpha1.ExceptionRequested{},
	TypeRulingReversed:     &eventsv1alpha1.RulingReversed{},
	TypeUsageRecorded:      &eventsv1alpha1.UsageRecorded{},
}

// typeOf gives the type of each data message, by its full name.
var typeOf = func() map[protoreflect.FullName]string {
	m := map[protoreflect.FullName]string{}
	for typ, msg := range dataOf {
		m[msg.ProtoReflect().Descriptor().FullName()] = typ
	}
	return m
}()

// prevHash is the form of the prevhash extension.
var prevHash = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// SetTime writes t as the time attribute of e (requirement WAI-004).
func SetTime(e *cloudeventsv1.CloudEvent, t time.Time) {
	if e.Attributes == nil {
		e.Attributes = map[string]*cloudeventsv1.CloudEvent_CloudEventAttributeValue{}
	}
	e.Attributes[AttributeTime] = &cloudeventsv1.CloudEvent_CloudEventAttributeValue{
		Attr: &cloudeventsv1.CloudEvent_CloudEventAttributeValue_CeTimestamp{CeTimestamp: timestamppb.New(t)},
	}
}

// TimeOf returns the time attribute of e, and whether e has one that is a
// timestamp (requirement WAI-004).
func TimeOf(e *cloudeventsv1.CloudEvent) (time.Time, bool) {
	stamp, ok := e.GetAttributes()[AttributeTime].GetAttr().(*cloudeventsv1.CloudEvent_CloudEventAttributeValue_CeTimestamp)
	if !ok || stamp.CeTimestamp.CheckValid() != nil {
		return time.Time{}, false
	}
	return stamp.CeTimestamp.AsTime(), true
}

// Types returns every event type, sorted.
func Types() []string {
	types := make([]string, 0, len(dataOf))
	for typ := range dataOf {
		types = append(types, typ)
	}
	slices.Sort(types)
	return types
}

// Data returns a new, empty data message of typ.
func Data(typ string) (proto.Message, error) {
	msg, ok := dataOf[typ]
	if !ok {
		return nil, fmt.Errorf("%q is not a Form 31 event type", typ)
	}
	return msg.ProtoReflect().New().Interface(), nil
}

// TypeOf returns the event type whose data is msg.
func TypeOf(msg proto.Message) (string, error) {
	if msg == nil {
		return "", errors.New("the event data is nil")
	}
	name := msg.ProtoReflect().Descriptor().FullName()
	typ, ok := typeOf[name]
	if !ok {
		return "", fmt.Errorf("%s is not the data of a Form 31 event type", name)
	}
	return typ, nil
}

// Attributes are the envelope attributes that the writer of an event gives.
// ID, Source and Tenant are required; the others are left out of the
// envelope when they are empty (decision 0133).
type Attributes struct {
	// ID is unique within Source.
	ID string
	// Source names the producer, such as /kernel or /runner/<id>.
	Source string
	// Subject names what the event is about, such as the plan.
	Subject string
	// Tenant is the tenant of the record.
	Tenant string
	// Cause is the id of the event that led to this one.
	Cause string
	// PrevHash is sha256:<hex> of the previous event's stored bytes in the
	// same log.
	PrevHash string
}

// New builds the envelope of an event with data and attrs. The type follows
// from the data message, and the schemaversion is SchemaVersion. It refuses
// data that is not the data of a Form 31 event type and any envelope that
// Validate refuses.
func New(data proto.Message, attrs Attributes) (*cloudeventsv1.CloudEvent, error) {
	typ, err := TypeOf(data)
	if err != nil {
		return nil, err
	}
	packed, err := anypb.New(data)
	if err != nil {
		return nil, fmt.Errorf("packing the data of %s: %w", typ, err)
	}
	e := &cloudeventsv1.CloudEvent{
		Id:          attrs.ID,
		Source:      attrs.Source,
		SpecVersion: SpecVersion,
		Type:        typ,
		Attributes:  map[string]*cloudeventsv1.CloudEvent_CloudEventAttributeValue{},
		Data:        &cloudeventsv1.CloudEvent_ProtoData{ProtoData: packed},
	}
	for name, value := range map[string]string{
		subject:                attrs.Subject,
		ExtensionTenant:        attrs.Tenant,
		ExtensionSchemaVersion: SchemaVersion,
		ExtensionCause:         attrs.Cause,
		ExtensionPrevHash:      attrs.PrevHash,
	} {
		if value != "" {
			e.Attributes[name] = &cloudeventsv1.CloudEvent_CloudEventAttributeValue{
				Attr: &cloudeventsv1.CloudEvent_CloudEventAttributeValue_CeString{CeString: value},
			}
		}
	}
	if err := Validate(e); err != nil {
		return nil, err
	}
	return e, nil
}

// Validate checks an envelope: the CloudEvents spec version, an id and a
// source that is a URI reference, a Form 31 event type, the attributes (see
// validateAttributes), and protobuf data that holds a valid message of its
// type.
func Validate(e *cloudeventsv1.CloudEvent) error {
	if e == nil {
		return errors.New("the event is nil")
	}
	if e.GetSpecVersion() != SpecVersion {
		return fmt.Errorf("the CloudEvents spec version is %q, want %q", e.GetSpecVersion(), SpecVersion)
	}
	if e.GetId() == "" {
		return errors.New("the event has no id")
	}
	if e.GetSource() == "" {
		return errors.New("the event has no source")
	}
	if _, err := url.Parse(e.GetSource()); err != nil {
		return fmt.Errorf("the source %q is not a URI reference: %w", e.GetSource(), err)
	}
	data, err := Data(e.GetType())
	if err != nil {
		return err
	}
	if err := validateAttributes(e.GetAttributes()); err != nil {
		return err
	}
	return validateData(e, data)
}

// typeURLPrefix starts the type URL of every packed message, as anypb.New
// writes it.
const typeURLPrefix = "type.googleapis.com/"

// validateData checks that the data of e is protobuf data of the message of
// its type, data, and that the message is valid.
func validateData(e *cloudeventsv1.CloudEvent, data proto.Message) error {
	packed := e.GetProtoData()
	if packed == nil {
		return fmt.Errorf("the data of %s is not protobuf data", e.GetType())
	}
	want := string(data.ProtoReflect().Descriptor().FullName())
	if got := packed.GetTypeUrl(); got != typeURLPrefix+want {
		return fmt.Errorf("the data of %s has the type URL %q, want %q", e.GetType(), got, typeURLPrefix+want)
	}
	if err := packed.UnmarshalTo(data); err != nil {
		return fmt.Errorf("the data of %s cannot be read: %w", e.GetType(), err)
	}
	if rule, ok := dataRules[e.GetType()]; ok {
		return rule(data)
	}
	return nil
}

// dataRules are the rules for the data of some types that the schema cannot
// state.
var dataRules = map[string]func(proto.Message) error{
	// An invocation request carries its document, which matches its hash
	// (decision 0165), and names its plan (decision 0175).
	TypeInvocationRequested: func(m proto.Message) error {
		if r, ok := m.(*eventsv1alpha1.InvocationRequested); ok {
			if r.GetPlan() == "" {
				return errNoPlan
			}
			_, err := Document(r)
			return err
		}
		return nil
	},
	// A refinement plan's plan.added holds a complete handoff document and
	// depends on no plan, and has no change tree (decisions 0323, 0337 and
	// 0343).
	TypePlanAdded: func(m proto.Message) error {
		if a, ok := m.(*eventsv1alpha1.PlanAdded); ok && a.GetHandoff() != nil {
			if a.GetChangeTree() != "" {
				return errors.New("a refinement plan has no change tree (decision 0343)")
			}
			return checkHandoff(a)
		}
		return nil
	},
	// An override needs a reason (decision 0139).
	TypeOverrideRecorded: func(m proto.Message) error {
		if o, ok := m.(*eventsv1alpha1.OverrideRecorded); ok && o.GetReason() == "" {
			return errors.New("the override has no reason (decision 0139)")
		}
		return nil
	},
}

// stringAttributes are the attributes that Form 31 writes, each a non-empty
// string when present.
var stringAttributes = []string{subject, ExtensionTenant, ExtensionSchemaVersion, ExtensionCause, ExtensionPrevHash}

// otherAttributes are the optional attributes of the CloudEvents
// specification that Form 31 accepts: the time, which the control plane writes
// and validateTime checks, and two that Form 31 does not write.
var otherAttributes = []string{AttributeTime, "datacontenttype", "dataschema"}

// schemaVersion is the form of the schemaversion extension: a semantic
// version, with its major and its minor version first.
var schemaVersion = regexp.MustCompile(`^(([0-9]+)\.[0-9]+)\.[0-9]+$`)

// validateAttributes checks the attributes: no attribute other than those of
// stringAttributes and otherAttributes, tenant and schemaversion present,
// each attribute of stringAttributes that is present a non-empty string,
// schemaversion compatible with SchemaVersion, prevhash sha256:<hex>, and
// the time, when present, a valid timestamp.
func validateAttributes(attrs map[string]*cloudeventsv1.CloudEvent_CloudEventAttributeValue) error {
	for name := range attrs {
		if !slices.Contains(stringAttributes, name) && !slices.Contains(otherAttributes, name) {
			return fmt.Errorf("the attribute %q is not one that Form 31 events have", name)
		}
	}
	for _, name := range []string{ExtensionTenant, ExtensionSchemaVersion} {
		if _, ok := attrs[name]; !ok {
			return fmt.Errorf("the event has no %s attribute", name)
		}
	}
	for _, name := range stringAttributes {
		v, ok := attrs[name]
		if !ok {
			continue
		}
		s, ok := v.GetAttr().(*cloudeventsv1.CloudEvent_CloudEventAttributeValue_CeString)
		if !ok || s.CeString == "" {
			return fmt.Errorf("the %s attribute is not a non-empty string", name)
		}
		if err := validateString(name, s.CeString); err != nil {
			return err
		}
	}
	return validateTime(attrs)
}

// validateTime checks that the time attribute, when present, is a valid
// timestamp: not nil and within the range of years 1 to 9999 (requirement
// WAI-004).
func validateTime(attrs map[string]*cloudeventsv1.CloudEvent_CloudEventAttributeValue) error {
	v, ok := attrs[AttributeTime]
	if !ok {
		return nil
	}
	stamp, ok := v.GetAttr().(*cloudeventsv1.CloudEvent_CloudEventAttributeValue_CeTimestamp)
	if !ok {
		return errors.New("the time attribute is not a timestamp")
	}
	if err := stamp.CeTimestamp.CheckValid(); err != nil {
		return fmt.Errorf("the time attribute is not a valid timestamp: %w", err)
	}
	return nil
}

// validateString checks the form of the string attribute name.
func validateString(name, value string) error {
	switch name {
	case ExtensionPrevHash:
		if !prevHash.MatchString(value) {
			return fmt.Errorf("the prevhash attribute %q is not sha256:<64 lower-case hex digits>", value)
		}
	case ExtensionSchemaVersion:
		if !compatible(value, SchemaVersion) {
			return fmt.Errorf("the schemaversion attribute %q is not a version of the event schema compatible with %s", value, SchemaVersion)
		}
	}
	return nil
}

// compatible reports whether a reader of the schema version current can read
// the schema version v: a version of the same major version, and under major
// version 0, where a breaking change raises the minor version, of the same
// minor version too (decision 0334).
func compatible(v, current string) bool {
	got := schemaVersion.FindStringSubmatch(v)
	want := schemaVersion.FindStringSubmatch(current)
	if got == nil {
		return false
	}
	if want[2] == "0" {
		return got[1] == want[1]
	}
	return got[2] == want[2]
}

// checkHandedOverOn returns an error when d, the day of a hand-over, is set
// and is not a date (decision 0342).
func checkHandedOverOn(d string) error {
	if d == "" {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, d); err != nil {
		return fmt.Errorf("the day of the hand-over %q is not a date YYYY-MM-DD (decision 0342)", d)
	}
	return nil
}

// checkHandoff returns an error that names each part that the handoff
// document of a's refinement plan is missing, or a dependency of the plan
// (decisions 0323 and 0337).
func checkHandoff(a *eventsv1alpha1.PlanAdded) error {
	h := a.GetHandoff()
	var missing []string
	if h.GetDocument() == "" {
		missing = append(missing, "the document")
	}
	if h.GetEpicNarrative() == "" {
		missing = append(missing, "the epic narrative")
	}
	if h.GetBackground() == "" {
		missing = append(missing, "the background")
	}
	if len(h.GetSubNarratives()) == 0 {
		missing = append(missing, "a sub-narrative")
	}
	seen := map[string]bool{}
	for _, s := range h.GetSubNarratives() {
		switch {
		case s.GetTitle() == "":
			missing = append(missing, "the title of a sub-narrative")
			continue
		case seen[s.GetTitle()]:
			return fmt.Errorf("the handoff document has two sub-narratives with the title %q (decision 0323)", s.GetTitle())
		}
		seen[s.GetTitle()] = true
		if s.GetNarrative() == "" {
			missing = append(missing, fmt.Sprintf("the narrative of the sub-narrative %q", s.GetTitle()))
		}
		if s.GetDoneWhen() == "" {
			missing = append(missing, fmt.Sprintf("the rough definition of done of the sub-narrative %q", s.GetTitle()))
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("the handoff document is missing %s (decision 0323)", strings.Join(missing, "; "))
	}
	if err := checkHandedOverOn(h.GetHandedOverOn()); err != nil {
		return err
	}
	if len(a.GetDependsOn()) > 0 {
		return errors.New("a refinement plan depends on no plan (decision 0337)")
	}
	return nil
}
