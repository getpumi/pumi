// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package events

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// v1Types are the 21 event types of decision 0135 and the 22nd of
// decision 0246, the three grant types of decision 0361, arbitration.ruled
// (requirement ARB-016) and usage.recorded, the 29th, which raises the budget
// of decision 0017 (#322, requirement ARB-016).
var v1Types = []string{
	"plan.added", "transition.fired", "decision.made",
	"lease.granted", "lease.released", "lease.expired",
	"invocation.requested", "invocation.started", "invocation.result", "invocation.finished", "cancel.requested",
	"verdict.recorded", "warning.raised", "warning.reviewed",
	"approval.recorded", "escalation.raised", "escalation.resolved", "override.recorded",
	"merge.performed", "trunk.unattested", "check.ingested",
	"model_role.switched",
	"grant.requested", "grant.allowed", "grant.refused",
	"arbitration.ruled", "exception.requested", "ruling.reversed",
	"usage.recorded",
}

// Verifies: ARB-016
func TestTypesAreTheV1Types(t *testing.T) {
	t.Parallel()
	want := []string{}
	for _, name := range v1Types {
		want = append(want, "dev.form31."+name)
	}
	slices.Sort(want)
	if got := Types(); !slices.Equal(got, want) {
		t.Errorf("Types() = %q, want %q", got, want)
	}
	// The budget of decision 0017, raised for arbitration (requirement
	// ARB-016) and for usage.recorded, the 29th type (#322).
	if n := len(Types()); n > 29 {
		t.Errorf("%d event types, more than the budget of 29 (decision 0017)", n)
	}
}

// Verifies: SPD-002, ARB-016
func TestOnlyTheControlPlaneRecordsUsage(t *testing.T) {
	t.Parallel()
	const typ = "dev.form31.usage.recorded"
	if got, want := Appenders(typ), []Appender{AppenderControlPlane}; !slices.Equal(got, want) {
		t.Errorf("Appenders(usage.recorded) = %q, want %q", got, want)
	}
	data, err := Data(typ)
	if err != nil {
		t.Fatal(err)
	}
	md := data.ProtoReflect().Descriptor()
	if md.FullName() != "form31.events.v1alpha1.UsageRecorded" {
		t.Errorf("the data of usage.recorded is %s, want form31.events.v1alpha1.UsageRecorded", md.FullName())
	}
	got := []string{}
	for i := range md.Fields().Len() {
		got = append(got, string(md.Fields().Get(i).Name()))
	}
	slices.Sort(got)
	want := []string{"invocation", "lease_number", "usage"}
	if !slices.Equal(got, want) {
		t.Errorf("UsageRecorded has %q, want %q", got, want)
	}
}

// Verifies: ARB-016
func TestOnlyTheKernelRulesAnArbitration(t *testing.T) {
	t.Parallel()
	if got, want := Appenders(TypeArbitrationRuled), []Appender{AppenderKernel}; !slices.Equal(got, want) {
		t.Errorf("Appenders(arbitration.ruled) = %q, want %q", got, want)
	}
	data, err := Data(TypeArbitrationRuled)
	if err != nil {
		t.Fatal(err)
	}
	md := data.ProtoReflect().Descriptor()
	if md.FullName() != "form31.events.v1alpha1.ArbitrationRuled" {
		t.Errorf("the data of arbitration.ruled is %s, want form31.events.v1alpha1.ArbitrationRuled", md.FullName())
	}
	got := []string{}
	for i := range md.Fields().Len() {
		got = append(got, string(md.Fields().Get(i).Name()))
	}
	slices.Sort(got)
	want := []string{
		"case_invocation", "challenge_invocation", "disputed", "for_work", "makers", "matter", "models",
		"other_makers", "plan", "points", "reason", "ruling_invocation", "tree", "work_makers",
	}
	if !slices.Equal(got, want) {
		t.Errorf("ArbitrationRuled has %q, want %q", got, want)
	}
}

// Verifies: EXC-014, ARB-016
func TestOnlyTheKernelRequestsAnException(t *testing.T) {
	t.Parallel()
	if got, want := Appenders(TypeExceptionRequested), []Appender{AppenderKernel}; !slices.Equal(got, want) {
		t.Errorf("Appenders(exception.requested) = %q, want %q", got, want)
	}
	data, err := Data(TypeExceptionRequested)
	if err != nil {
		t.Fatal(err)
	}
	md := data.ProtoReflect().Descriptor()
	if md.FullName() != "form31.events.v1alpha1.ExceptionRequested" {
		t.Errorf("the data of exception.requested is %s, want form31.events.v1alpha1.ExceptionRequested", md.FullName())
	}
	got := []string{}
	for i := range md.Fields().Len() {
		got = append(got, string(md.Fields().Get(i).Name()))
	}
	slices.Sort(got)
	want := []string{"invocation", "model_role", "plan", "request", "state", "tree"}
	if !slices.Equal(got, want) {
		t.Errorf("ExceptionRequested has %q, want %q", got, want)
	}
}

// Verifies: RVS-003, ARB-016
func TestOnlyAPersonReversesARuling(t *testing.T) {
	t.Parallel()
	if got, want := Appenders(TypeRulingReversed), []Appender{AppenderPerson}; !slices.Equal(got, want) {
		t.Errorf("Appenders(ruling.reversed) = %q, want %q", got, want)
	}
	for _, typ := range []string{TypeArbitrationRuled, TypeExceptionRequested} {
		if got, want := Appenders(typ), []Appender{AppenderKernel}; !slices.Equal(got, want) {
			t.Errorf("Appenders(%s) = %q, want %q", typ, got, want)
		}
	}
	data, err := Data(TypeRulingReversed)
	if err != nil {
		t.Fatal(err)
	}
	md := data.ProtoReflect().Descriptor()
	if md.FullName() != "form31.events.v1alpha1.RulingReversed" {
		t.Errorf("the data of ruling.reversed is %s, want form31.events.v1alpha1.RulingReversed", md.FullName())
	}
	got := []string{}
	for i := range md.Fields().Len() {
		got = append(got, string(md.Fields().Get(i).Name()))
	}
	slices.Sort(got)
	want := []string{"entries_tree", "person", "plan", "reason", "ruling", "tree", "tree_changes"}
	if !slices.Equal(got, want) {
		t.Errorf("RulingReversed has %q, want %q", got, want)
	}
}

// typeConstants returns the values of the constants in events.go whose names
// start with Type, other than TypePrefix.
func typeConstants(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "events.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	values := []string{}
	for _, decl := range file.Decls {
		if gen, ok := decl.(*ast.GenDecl); ok && gen.Tok == token.CONST {
			values = append(values, typeValues(t, gen)...)
		}
	}
	slices.Sort(values)
	return values
}

// typeValues returns the values of the Type constants in one const
// declaration.
func typeValues(t *testing.T, gen *ast.GenDecl) []string {
	t.Helper()
	values := []string{}
	for _, spec := range gen.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, name := range vs.Names {
			if strings.HasPrefix(name.Name, "Type") && name.Name != "TypePrefix" {
				values = append(values, constantValue(t, name.Name, vs.Values[i]))
			}
		}
	}
	return values
}

// constantValue returns the value of a constant written as TypePrefix + "name".
func constantValue(t *testing.T, name string, expr ast.Expr) string {
	t.Helper()
	bin, ok := expr.(*ast.BinaryExpr)
	if !ok {
		t.Fatalf("%s is not written as TypePrefix + \"name\"", name)
	}
	prefix, okPrefix := bin.X.(*ast.Ident)
	lit, okLit := bin.Y.(*ast.BasicLit)
	if !okPrefix || prefix.Name != "TypePrefix" || !okLit || lit.Kind != token.STRING {
		t.Fatalf("%s is not written as TypePrefix + \"name\"", name)
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		t.Fatal(err)
	}
	return TypePrefix + s
}

// dataMessages returns the full names of the top-level messages of the
// form31.events.v1alpha1 package other than Basis, sorted.
func dataMessages(t *testing.T) []string {
	t.Helper()
	names := []string{}
	protoregistry.GlobalFiles.RangeFilesByPackage("form31.events.v1alpha1", func(fd protoreflect.FileDescriptor) bool {
		for i := range fd.Messages().Len() {
			if m := fd.Messages().Get(i); m.Name() != "Basis" {
				names = append(names, string(m.FullName()))
			}
		}
		return true
	})
	if len(names) == 0 {
		t.Fatal("no messages registered for package form31.events.v1alpha1")
	}
	slices.Sort(names)
	return names
}

// TestEveryTypeHasDataAndEveryDataHasAType checks that the Type constants,
// Types and the data messages agree, so a type cannot be added without a data
// message, or a data message without a type.
func TestEveryTypeHasDataAndEveryDataHasAType(t *testing.T) {
	t.Parallel()
	if got, want := typeConstants(t), Types(); !slices.Equal(got, want) {
		t.Errorf("Type constants in events.go = %q, want Types() = %q", got, want)
	}
	mapped := []string{}
	for _, typ := range Types() {
		msg, err := Data(typ)
		if err != nil {
			t.Errorf("Data(%q): %v", typ, err)
			continue
		}
		got, err := TypeOf(msg)
		if err != nil || got != typ {
			t.Errorf("TypeOf(Data(%q)) = %q, %v; want %q", typ, got, err, typ)
		}
		mapped = append(mapped, string(msg.ProtoReflect().Descriptor().FullName()))
	}
	slices.Sort(mapped)
	if want := dataMessages(t); !slices.Equal(mapped, want) {
		t.Errorf("messages of the types = %q, want the data messages of form31.events.v1alpha1 = %q", mapped, want)
	}
}

func TestExtensionNames(t *testing.T) {
	t.Parallel()
	got := []string{ExtensionTenant, ExtensionSchemaVersion, ExtensionCause, ExtensionPrevHash}
	want := []string{"tenant", "schemaversion", "cause", "prevhash"}
	if !slices.Equal(got, want) {
		t.Errorf("extension names = %q, want %q", got, want)
	}
	// The CloudEvents specification's rule for attribute names (decision 0133).
	valid := regexp.MustCompile(`^[a-z0-9]{1,20}$`)
	for _, name := range got {
		if !valid.MatchString(name) {
			t.Errorf("extension name %q is not 1 to 20 lower-case letters and digits", name)
		}
	}
	// A prerelease version 0.y.z until Form 31 is stable, from 0.1.0 (decision 0334).
	if SchemaVersion != "0.1.0" {
		t.Errorf("SchemaVersion = %q, want 0.1.0", SchemaVersion)
	}
}

// attrs are valid attributes with every optional attribute set.
func attrs() Attributes {
	return Attributes{
		ID:       "event-1",
		Source:   "/kernel",
		Subject:  "plan-1",
		Tenant:   "tenant-1",
		Cause:    "event-0",
		PrevHash: "sha256:" + strings.Repeat("ab", 32),
	}
}

func stringAttribute(t *testing.T, e *cloudeventsv1.CloudEvent, name string) string {
	t.Helper()
	v, ok := e.GetAttributes()[name]
	if !ok {
		t.Fatalf("attribute %q is missing", name)
	}
	s, ok := v.GetAttr().(*cloudeventsv1.CloudEvent_CloudEventAttributeValue_CeString)
	if !ok {
		t.Fatalf("attribute %q is %T, want a string", name, v.GetAttr())
	}
	return s.CeString
}

func TestNewBuildsTheEnvelope(t *testing.T) {
	t.Parallel()
	data := &eventsv1alpha1.PlanAdded{Plan: "plan-1", Track: "main"}
	e, err := New(data, attrs())
	if err != nil {
		t.Fatal(err)
	}
	if e.GetSpecVersion() != "1.0" || e.GetId() != "event-1" || e.GetSource() != "/kernel" || e.GetType() != TypePlanAdded {
		t.Errorf("spec version, id, source, type = %q, %q, %q, %q", e.GetSpecVersion(), e.GetId(), e.GetSource(), e.GetType())
	}
	for name, want := range map[string]string{
		"subject":              "plan-1",
		ExtensionTenant:        "tenant-1",
		ExtensionSchemaVersion: SchemaVersion,
		ExtensionCause:         "event-0",
		ExtensionPrevHash:      attrs().PrevHash,
	} {
		if got := stringAttribute(t, e, name); got != want {
			t.Errorf("attribute %q = %q, want %q", name, got, want)
		}
	}
	got := &eventsv1alpha1.PlanAdded{}
	if err := e.GetProtoData().UnmarshalTo(got); err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(got, data) {
		t.Errorf("data = %v, want %v", got, data)
	}
}

func TestNewLeavesOutEmptyOptionalAttributes(t *testing.T) {
	t.Parallel()
	a := attrs()
	a.Subject, a.Cause, a.PrevHash = "", "", ""
	e, err := New(&eventsv1alpha1.TrunkUnattested{Commit: "c"}, a)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"subject", ExtensionCause, ExtensionPrevHash} {
		if _, ok := e.GetAttributes()[name]; ok {
			t.Errorf("attribute %q is set, want it left out", name)
		}
	}
}

func TestNewRefuses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		data  proto.Message
		attrs func(*Attributes)
		want  string
	}{
		{"no tenant", &eventsv1alpha1.PlanAdded{}, func(a *Attributes) { a.Tenant = "" }, "tenant"},
		{"no id", &eventsv1alpha1.PlanAdded{}, func(a *Attributes) { a.ID = "" }, "id"},
		{"no source", &eventsv1alpha1.PlanAdded{}, func(a *Attributes) { a.Source = "" }, "source"},
		{"bad prevhash", &eventsv1alpha1.PlanAdded{}, func(a *Attributes) { a.PrevHash = "sha256:AB" }, "prevhash"},
		{"no data", nil, func(*Attributes) {}, "data"},
		{"not event data", &eventsv1alpha1.Basis{}, func(*Attributes) {}, "form31.events.v1alpha1.Basis"},
		{"other message", durationpb.New(0), func(*Attributes) {}, "google.protobuf.Duration"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			a := attrs()
			tt.attrs(&a)
			e, err := New(tt.data, a)
			if err == nil {
				t.Fatalf("New() = %v, want an error", e)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("New() error = %q, want it to name %q", err, tt.want)
			}
		})
	}
}

// valid returns a valid envelope of plan.added.
func valid(t *testing.T) *cloudeventsv1.CloudEvent {
	t.Helper()
	e, err := New(&eventsv1alpha1.PlanAdded{Plan: "plan-1"}, attrs())
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestValidateRefuses(t *testing.T) {
	t.Parallel()
	other, err := anypb.New(&eventsv1alpha1.TrunkUnattested{})
	if err != nil {
		t.Fatal(err)
	}
	integer := &cloudeventsv1.CloudEvent_CloudEventAttributeValue{
		Attr: &cloudeventsv1.CloudEvent_CloudEventAttributeValue_CeInteger{CeInteger: 1},
	}
	tests := []struct {
		name   string
		change func(*cloudeventsv1.CloudEvent)
		want   string
	}{
		{"nil", nil, "nil"},
		{"spec version", func(e *cloudeventsv1.CloudEvent) { e.SpecVersion = "0.3" }, "spec version"},
		{"no id", func(e *cloudeventsv1.CloudEvent) { e.Id = "" }, "id"},
		{"no source", func(e *cloudeventsv1.CloudEvent) { e.Source = "" }, "source"},
		{"unknown type", func(e *cloudeventsv1.CloudEvent) { e.Type = "dev.form31.plan.removed" }, "dev.form31.plan.removed"},
		{"no tenant", func(e *cloudeventsv1.CloudEvent) { delete(e.Attributes, ExtensionTenant) }, "tenant"},
		{"empty tenant", func(e *cloudeventsv1.CloudEvent) { e.Attributes[ExtensionTenant] = str("") }, "tenant"},
		{"tenant not a string", func(e *cloudeventsv1.CloudEvent) { e.Attributes[ExtensionTenant] = integer }, "tenant"},
		{"no schemaversion", func(e *cloudeventsv1.CloudEvent) { delete(e.Attributes, ExtensionSchemaVersion) }, "schemaversion"},
		{"empty cause", func(e *cloudeventsv1.CloudEvent) { e.Attributes[ExtensionCause] = str("") }, "cause"},
		{"bad prevhash", func(e *cloudeventsv1.CloudEvent) { e.Attributes[ExtensionPrevHash] = str("md5:00") }, "prevhash"},
		{"source not a URI reference", func(e *cloudeventsv1.CloudEvent) { e.Source = "kernel\nrunner" }, "source"},
		{"basis extension", func(e *cloudeventsv1.CloudEvent) { e.Attributes["basis"] = str("x") }, "basis"},
		{"misspelled extension", func(e *cloudeventsv1.CloudEvent) { e.Attributes["PrevHash"] = str("x") }, "PrevHash"},
		{"schemaversion not a version", func(e *cloudeventsv1.CloudEvent) { e.Attributes[ExtensionSchemaVersion] = str("banana") }, "schemaversion"},
		{"schemaversion of another major version", func(e *cloudeventsv1.CloudEvent) {
			e.Attributes[ExtensionSchemaVersion] = str("1.1.0")
		}, "schemaversion"},
		// Under major version 0 a breaking change raises the minor version
		// (decision 0334).
		{"schemaversion of another minor version under major 0", func(e *cloudeventsv1.CloudEvent) {
			e.Attributes[ExtensionSchemaVersion] = str("0.2.0")
		}, "schemaversion"},
		{"data type URL of another host", func(e *cloudeventsv1.CloudEvent) {
			e.GetProtoData().TypeUrl = "example.com/form31.events.v1alpha1.PlanAdded"
		}, "type URL"},
		{"corrupt data", func(e *cloudeventsv1.CloudEvent) { e.GetProtoData().Value = []byte{0xff, 0xff} }, "data"},
		{"override without a reason", func(e *cloudeventsv1.CloudEvent) {
			e.Type = TypeOverrideRecorded
			data, err := anypb.New(&eventsv1alpha1.OverrideRecorded{Person: "p", Plan: "plan-1", Gate: "g", Tree: "t"})
			if err != nil {
				t.Fatal(err)
			}
			e.Data = &cloudeventsv1.CloudEvent_ProtoData{ProtoData: data}
		}, "reason"},
		{"text data", func(e *cloudeventsv1.CloudEvent) {
			e.Data = &cloudeventsv1.CloudEvent_TextData{TextData: "{}"}
		}, "protobuf data"},
		{"data of another type", func(e *cloudeventsv1.CloudEvent) {
			e.Data = &cloudeventsv1.CloudEvent_ProtoData{ProtoData: other}
		}, "form31.events.v1alpha1.TrunkUnattested"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var e *cloudeventsv1.CloudEvent
			if tt.change != nil {
				e = valid(t)
				tt.change(e)
			}
			err := Validate(e)
			if err == nil {
				t.Fatal("Validate() = nil, want an error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Validate() error = %q, want it to name %q", err, tt.want)
			}
		})
	}
}

func TestValidatePassesAValidEnvelope(t *testing.T) {
	t.Parallel()
	if err := Validate(valid(t)); err != nil {
		t.Errorf("Validate() = %v", err)
	}
}

// TestValidatePassesOptionalCloudEventsAttributes checks that the optional
// attributes of the CloudEvents specification are accepted, and a later patch
// version of the schema, which under major version 0 is the only later
// version that does not break (decision 0334).
func TestValidatePassesOptionalCloudEventsAttributes(t *testing.T) {
	t.Parallel()
	e := valid(t)
	e.Attributes["time"] = &cloudeventsv1.CloudEvent_CloudEventAttributeValue{
		Attr: &cloudeventsv1.CloudEvent_CloudEventAttributeValue_CeTimestamp{CeTimestamp: timestamppb.Now()},
	}
	e.Attributes["datacontenttype"] = str("application/protobuf")
	e.Attributes["dataschema"] = str("https://form31.dev/schema")
	e.Attributes[ExtensionSchemaVersion] = str("0.1.4")
	if err := Validate(e); err != nil {
		t.Errorf("Validate() = %v", err)
	}
}

// TestValidateRefusesATimeThatIsNotATimestamp checks that a time attribute that
// is a string is refused, and one that is a timestamp is accepted.
// Verifies: WAI-004
func TestValidateRefusesATimeThatIsNotATimestamp(t *testing.T) {
	t.Parallel()
	e := valid(t)
	e.Attributes["time"] = str("2026-12-11T10:00:00Z")
	err := Validate(e)
	if err == nil {
		t.Fatal("Validate() = nil, want an error for a time that is a string")
	}
	if !strings.Contains(err.Error(), "time") {
		t.Errorf("Validate() error = %q, want it to name the time attribute", err)
	}
	e.Attributes["time"] = &cloudeventsv1.CloudEvent_CloudEventAttributeValue{
		Attr: &cloudeventsv1.CloudEvent_CloudEventAttributeValue_CeTimestamp{CeTimestamp: timestamppb.Now()},
	}
	if err := Validate(e); err != nil {
		t.Errorf("Validate() = %v for a time that is a timestamp", err)
	}
}

// TestValidateRefusesATimestampThatIsNotATime checks that a time attribute whose
// timestamp is nil or out of range is refused, as TimeOf would not read it.
// Verifies: WAI-004
func TestValidateRefusesATimestampThatIsNotATime(t *testing.T) {
	t.Parallel()
	for name, ts := range map[string]*timestamppb.Timestamp{
		"a nil timestamp":                nil,
		"a timestamp before year 1":      {Seconds: -62135596801},
		"a timestamp after year 9999":    {Seconds: 253402300800},
		"a timestamp with bad nanos":     {Seconds: 1, Nanos: 1_000_000_000},
		"a timestamp with negative nano": {Seconds: 1, Nanos: -1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := valid(t)
			e.Attributes[AttributeTime] = &cloudeventsv1.CloudEvent_CloudEventAttributeValue{
				Attr: &cloudeventsv1.CloudEvent_CloudEventAttributeValue_CeTimestamp{CeTimestamp: ts},
			}
			err := Validate(e)
			if err == nil {
				t.Fatal("Validate() = nil, want an error")
			}
			if !strings.Contains(err.Error(), "time") {
				t.Errorf("Validate() error = %q, want it to name the time attribute", err)
			}
			if _, ok := TimeOf(e); ok {
				t.Error("TimeOf reads a time from the timestamp that Validate refuses")
			}
		})
	}
}

// TestSetTimeAndTimeOfRoundTrip: the time that SetTime writes is the one that
// TimeOf reads, and TimeOf reports none for an event with no time or a time that
// is a string.
//
// Verifies: WAI-004
func TestSetTimeAndTimeOfRoundTrip(t *testing.T) {
	t.Parallel()
	e := valid(t)
	if _, ok := TimeOf(e); ok {
		t.Error("TimeOf reports a time for an event that has none")
	}
	at := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	SetTime(e, at)
	if got, ok := TimeOf(e); !ok || !got.Equal(at) {
		t.Errorf("TimeOf = %v, %v, want %v", got, ok, at)
	}
	if err := Validate(e); err != nil {
		t.Errorf("Validate() = %v for an event with a time", err)
	}
	e.Attributes[AttributeTime] = str("2026-12-11T10:00:00Z")
	if _, ok := TimeOf(e); ok {
		t.Error("TimeOf reports a time for a time that is a string")
	}
	bare := &cloudeventsv1.CloudEvent{}
	SetTime(bare, at)
	if _, ok := TimeOf(bare); !ok {
		t.Error("SetTime wrote no time on an event with no attributes")
	}
}

// fill sets every field of m, recursively, so a round trip covers every
// field of every data message.
func fill(t *testing.T, m protoreflect.Message) {
	t.Helper()
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		switch {
		case fd.IsList():
			list := m.Mutable(fd).List()
			list.Append(value(t, m, fd, list.NewElement()))
		default:
			m.Set(fd, value(t, m, fd, protoreflect.Value{}))
		}
	}
}

// value returns a value for fd that is not the zero value. element is a new
// element for a list of messages.
func value(t *testing.T, m protoreflect.Message, fd protoreflect.FieldDescriptor, element protoreflect.Value) protoreflect.Value {
	t.Helper()
	if fd.Kind() == protoreflect.MessageKind {
		return messageValue(t, m, fd, element)
	}
	if fd.Kind() == protoreflect.StringKind {
		return protoreflect.ValueOfString("value-of-" + string(fd.Name()))
	}
	if fd.Kind() == protoreflect.BytesKind {
		return protoreflect.ValueOfBytes([]byte("value-of-" + string(fd.Name())))
	}
	if fd.Kind() == protoreflect.BoolKind {
		return protoreflect.ValueOfBool(true)
	}
	if fd.Kind() == protoreflect.Int64Kind {
		return protoreflect.ValueOfInt64(int64(fd.Number()) + 40)
	}
	if fd.Kind() == protoreflect.Int32Kind {
		return protoreflect.ValueOfInt32(int32(fd.Number()) + 40)
	}
	if fd.Kind() == protoreflect.EnumKind {
		return protoreflect.ValueOfEnum(fd.Enum().Values().Get(1).Number())
	}
	t.Fatalf("%s: the test does not fill a field of kind %s", fd.FullName(), fd.Kind())
	return protoreflect.Value{}
}

// messageValue returns a filled message for fd. A google.protobuf.Any, as in
// Basis, holds a Duration in place of a fact.
func messageValue(t *testing.T, m protoreflect.Message, fd protoreflect.FieldDescriptor, element protoreflect.Value) protoreflect.Value {
	t.Helper()
	if fd.Message().FullName() == "google.protobuf.Any" {
		fact, err := anypb.New(durationpb.New(3))
		if err != nil {
			t.Fatal(err)
		}
		return protoreflect.ValueOfMessage(fact.ProtoReflect())
	}
	msg := element
	if !msg.IsValid() {
		msg = m.NewField(fd)
	}
	fill(t, msg.Message())
	return msg
}

// fitRules changes the filled data of the types whose data rules a filled
// message breaks.
func fitRules(t *testing.T, data proto.Message) {
	t.Helper()
	switch d := data.(type) {
	case *eventsv1alpha1.InvocationRequested:
		// The document must match the other fields (decision 0165).
		filled, err := InvocationRequested("plan-1", document())
		if err != nil {
			t.Fatal(err)
		}
		proto.Reset(d)
		proto.Merge(d, filled)
	case *eventsv1alpha1.PlanAdded:
		splitPlanAdded(t, d)
	}
}

// splitPlanAdded round-trips a without its handoff document and then
// leaves out its dependencies and its change tree, because a refinement
// plan depends on no plan and has no change tree (decisions 0337 and 0343),
// so that the two round-trip apart. The day of the hand-over is a date.
func splitPlanAdded(t *testing.T, a *eventsv1alpha1.PlanAdded) {
	t.Helper()
	a.GetHandoff().HandedOverOn = "2026-11-29"
	other := proto.CloneOf(a)
	other.Handoff = nil
	e, err := New(other, attrs())
	if err != nil {
		t.Fatal(err)
	}
	checkRoundTrip(t, "protojson", e, other, fromJSON(t, e))
	checkRoundTrip(t, "protobuf", e, other, fromBinary(t, e))
	a.DependsOn = nil
	a.ChangeTree = ""
}

// TestRoundTrips writes an envelope of every type, with every field of its
// data set, in protojson, as the embedded log stores it, and in the
// CloudEvents protobuf format, reads it back and checks that nothing changed.
func TestRoundTrips(t *testing.T) {
	t.Parallel()
	for _, typ := range Types() {
		t.Run(typ, func(t *testing.T) {
			t.Parallel()
			data, err := Data(typ)
			if err != nil {
				t.Fatal(err)
			}
			fill(t, data.ProtoReflect())
			fitRules(t, data)
			e, err := New(data, attrs())
			if err != nil {
				t.Fatal(err)
			}
			checkRoundTrip(t, "protojson", e, data, fromJSON(t, e))
			checkRoundTrip(t, "protobuf", e, data, fromBinary(t, e))
		})
	}
}

// fromJSON writes e with protojson and reads it back.
func fromJSON(t *testing.T, e *cloudeventsv1.CloudEvent) *cloudeventsv1.CloudEvent {
	t.Helper()
	js, err := protojson.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	got := &cloudeventsv1.CloudEvent{}
	if err := protojson.Unmarshal(js, got); err != nil {
		t.Fatal(err)
	}
	return got
}

// fromBinary writes e in the protobuf format and reads it back.
func fromBinary(t *testing.T, e *cloudeventsv1.CloudEvent) *cloudeventsv1.CloudEvent {
	t.Helper()
	bin, err := proto.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	got := &cloudeventsv1.CloudEvent{}
	if err := proto.Unmarshal(bin, got); err != nil {
		t.Fatal(err)
	}
	return got
}

// checkRoundTrip checks that got, read back in format, equals want, passes
// Validate and holds data.
func checkRoundTrip(t *testing.T, format string, want *cloudeventsv1.CloudEvent, data proto.Message, got *cloudeventsv1.CloudEvent) {
	t.Helper()
	if !proto.Equal(got, want) {
		t.Errorf("%s round trip changed the envelope:\ngot  %v\nwant %v", format, got, want)
	}
	if err := Validate(got); err != nil {
		t.Errorf("%s round trip: Validate() = %v", format, err)
	}
	read, err := got.GetProtoData().UnmarshalNew()
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(read, data) {
		t.Errorf("%s round trip changed the data:\ngot  %v\nwant %v", format, read, data)
	}
}

func str(s string) *cloudeventsv1.CloudEvent_CloudEventAttributeValue {
	return &cloudeventsv1.CloudEvent_CloudEventAttributeValue{
		Attr: &cloudeventsv1.CloudEvent_CloudEventAttributeValue_CeString{CeString: s},
	}
}

// TestCompatibleVersions checks which schema versions a reader of a version
// accepts: the same major version, and under major version 0 the same minor
// version (decision 0334).
func TestCompatibleVersions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		v, current string
		want       bool
	}{
		{"0.1.0", "0.1.0", true},
		{"0.1.7", "0.1.0", true},
		{"0.2.0", "0.1.0", false},
		{"1.1.0", "0.1.0", false},
		{"1.0.0", "1.2.0", true},
		{"1.4.3", "1.2.0", true},
		{"2.0.0", "1.2.0", false},
		{"0.2.0", "1.2.0", false},
		{"1.0", "1.2.0", false},
	}
	for _, tt := range tests {
		if got := compatible(tt.v, tt.current); got != tt.want {
			t.Errorf("compatible(%q, %q) = %v, want %v", tt.v, tt.current, got, tt.want)
		}
	}
}

// completeHandoff returns a handoff document with every part (decision
// 0323).
func completeHandoff() *eventsv1alpha1.PlanAdded_Handoff {
	return &eventsv1alpha1.PlanAdded_Handoff{
		Document: "## Epic narrative\n\nE.\n", EpicNarrative: "E.", Background: "B.",
		SubNarratives: []*eventsv1alpha1.PlanAdded_SubNarrative{
			{Title: "One", Narrative: "N1.", DoneWhen: "D1."},
			{Title: "Two", Narrative: "N2.", DoneWhen: "D2.", IntendedDifference: "I2."},
		},
	}
}

func TestNewPassesACompleteHandoff(t *testing.T) {
	t.Parallel()
	if _, err := New(&eventsv1alpha1.PlanAdded{Plan: "refine-e", Track: "e", Handoff: completeHandoff()}, attrs()); err != nil {
		t.Errorf("New() = %v", err)
	}
}

// A refinement plan's plan.added holds a complete handoff document and
// depends on no plan, from any client (decisions 0323 and 0337).
func TestNewRefusesAnIncompleteHandoff(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(*eventsv1alpha1.PlanAdded)
		want   string
	}{
		{"no document", func(a *eventsv1alpha1.PlanAdded) { a.Handoff.Document = "" }, "document"},
		{"no epic narrative", func(a *eventsv1alpha1.PlanAdded) { a.Handoff.EpicNarrative = "" }, "epic narrative"},
		{"no background", func(a *eventsv1alpha1.PlanAdded) { a.Handoff.Background = "" }, "background"},
		{"no sub-narrative", func(a *eventsv1alpha1.PlanAdded) { a.Handoff.SubNarratives = nil }, "sub-narrative"},
		{"a sub-narrative with no title", func(a *eventsv1alpha1.PlanAdded) { a.Handoff.SubNarratives[0].Title = "" }, "title"},
		{"a sub-narrative with no narrative", func(a *eventsv1alpha1.PlanAdded) {
			a.Handoff.SubNarratives[1].Narrative = ""
		}, `"Two"`},
		{"a sub-narrative with no rough definition of done", func(a *eventsv1alpha1.PlanAdded) {
			a.Handoff.SubNarratives[0].DoneWhen = ""
		}, `"One"`},
		{"two sub-narratives with one title", func(a *eventsv1alpha1.PlanAdded) {
			a.Handoff.SubNarratives[1].Title = "One"
		}, `"One"`},
		{"a dependency", func(a *eventsv1alpha1.PlanAdded) { a.DependsOn = []string{"a1"} }, "depends"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			a := &eventsv1alpha1.PlanAdded{Plan: "refine-e", Track: "e", Handoff: completeHandoff()}
			tt.change(a)
			e, err := New(a, attrs())
			if err == nil {
				t.Fatalf("New() = %v, want an error", e)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("New() error = %q, want it to name %q", err, tt.want)
			}
		})
	}
}

// A plan that a person confirmed from a refinement plan's proposal starts
// from its change folder (decision 0343), and a refinement plan has none: a
// plan.added holds a handoff document or a change tree, not both.
func TestNewPassesAChangeTree(t *testing.T) {
	t.Parallel()
	if _, err := New(&eventsv1alpha1.PlanAdded{Plan: "start-plans", Track: "e", ChangeTree: "t1"}, attrs()); err != nil {
		t.Errorf("New() = %v", err)
	}
}

func TestNewRefusesAHandoffWithAChangeTree(t *testing.T) {
	t.Parallel()
	a := &eventsv1alpha1.PlanAdded{Plan: "refine-e", Track: "e", Handoff: completeHandoff(), ChangeTree: "t1"}
	if e, err := New(a, attrs()); err == nil || !strings.Contains(err.Error(), "change tree") {
		t.Errorf("New() = %v, %v, want an error that names the change tree", e, err)
	}
}

// The day of the hand-over is a UTC date, YYYY-MM-DD, when it is set: the
// agreement line of each written change names it (Q7 of create-the-plans).
func TestNewChecksTheDayOfTheHandover(t *testing.T) {
	t.Parallel()
	for day, ok := range map[string]bool{"": true, "2026-11-29": true, "2026-11-29T10:00:00Z": false, "29.11.2026": false, "2026-13-01": false} {
		h := completeHandoff()
		h.HandedOverOn = day
		_, err := New(&eventsv1alpha1.PlanAdded{Plan: "refine-e", Track: "e", Handoff: h}, attrs())
		if (err == nil) != ok {
			t.Errorf("New() with the day %q = %v, want ok %v", day, err, ok)
		}
	}
}
