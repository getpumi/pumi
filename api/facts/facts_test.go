// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package facts

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
)

// want is the catalog of decision 0136, with questions.open of decision
// 0171: Cedar type, keys and source of each fact, by name.
var want = map[string]struct {
	cedarType string
	keys      []string
	source    factsv1alpha1.Source
}{
	"verify.passed":      {"Bool", []string{"tree", "gate_version"}, factsv1alpha1.Source_SOURCE_MACHINE},
	"paths.protected":    {"Set<String>", []string{"base_tree", "head_tree"}, factsv1alpha1.Source_SOURCE_MACHINE},
	"paths.outside":      {"Set<String>", []string{"plan", "base_tree", "head_tree"}, factsv1alpha1.Source_SOURCE_MACHINE},
	"spec.valid":         {"Bool", []string{"tree", "spec_adapter_version"}, factsv1alpha1.Source_SOURCE_MACHINE},
	"plan.review":        {"Record", []string{"plan", "tree"}, factsv1alpha1.Source_SOURCE_MODEL},
	"ambiguity.opinions": {"Record", []string{"plan", "invocation"}, factsv1alpha1.Source_SOURCE_MODEL},
	"budgets.breached":   {"Set<String>", []string{"tree", "metrics_adapter_version"}, factsv1alpha1.Source_SOURCE_MACHINE},
	"conformance.audit":  {"Record", []string{"plan", "tree"}, factsv1alpha1.Source_SOURCE_MODEL},
	"approved.by":        {"Set<String>", []string{"tree"}, factsv1alpha1.Source_SOURCE_PERSON},
	"dco.signed":         {"Bool", []string{"head_commit"}, factsv1alpha1.Source_SOURCE_MACHINE},
	"attempts":           {"Long", []string{"plan", "gate"}, factsv1alpha1.Source_SOURCE_MACHINE},
	"warnings.open":      {"Long", []string{"project"}, factsv1alpha1.Source_SOURCE_MACHINE},
	"usage":              {"Record", []string{"invocation", "plan"}, factsv1alpha1.Source_SOURCE_MACHINE},
	"head.state":         {"Record", []string{"change"}, factsv1alpha1.Source_SOURCE_MACHINE},
	"outside.checks":     {"Set<String>", []string{"head_commit"}, factsv1alpha1.Source_SOURCE_MACHINE},
	"overrides":          {"Set<String>", []string{"plan", "tree"}, factsv1alpha1.Source_SOURCE_PERSON},
	"questions.open":     {"Long", []string{"plan", "invocation"}, factsv1alpha1.Source_SOURCE_MACHINE},
	"narratives.valid":   {"Bool", []string{"tree", "spec_adapter_version"}, factsv1alpha1.Source_SOURCE_MACHINE},
	"plan.changes":       {"Record", []string{"plan", "invocation"}, factsv1alpha1.Source_SOURCE_MODEL},
	"refinement.check":   {"Record", []string{"plan", "invocation"}, factsv1alpha1.Source_SOURCE_MODEL},
	"grant.pending":      {"Long", []string{"plan", "invocation"}, factsv1alpha1.Source_SOURCE_MACHINE},
	"arbitration":        {"Record", []string{"plan", "matter"}, factsv1alpha1.Source_SOURCE_MODEL},
}

// Verifies: ARB-016
func TestCatalogIsTheV1Catalog(t *testing.T) {
	t.Parallel()
	if Budget != 22 || CatalogVersion != "0.2.3" {
		t.Errorf("the budget is %d and the catalog version %s, want 22 and 0.2.3 (decision 0430)", Budget, CatalogVersion)
	}
	catalog, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, f := range catalog {
		names = append(names, f.Name)
		w, ok := want[f.Name]
		if !ok {
			t.Errorf("%s is not a fact of decisions 0136 and 0171", f.Name)
			continue
		}
		if f.CedarType != w.cedarType || f.Source != w.source || !slices.Equal(f.Keys, w.keys) {
			t.Errorf("%s: Cedar type %s, source %s, keys %q; want %s, %s, %q",
				f.Name, f.CedarType, f.Source, f.Keys, w.cedarType, w.source, w.keys)
		}
		if f.Producer == "" || f.Value != "value" {
			t.Errorf("%s: producer %q, value field %q", f.Name, f.Producer, f.Value)
		}
	}
	// The 16 facts of decision 0136, questions.open (decision 0171),
	// narratives.valid and plan.changes (decisions 0327 and 0333) and
	// refinement.check (decisions 0322 and 0323), grant.pending (decisions 0356
	// and 0363) and arbitration (decision 0430), at the budget of 22.
	if len(names) != 22 || len(names) != len(want) || len(names) > Budget {
		t.Errorf("the catalog has %d facts %q, want the 22 of decisions 0136, 0171, 0322, 0327, 0333, 0363 and 0430", len(names), names)
	}
	if !slices.IsSorted(names) {
		t.Errorf("Catalog() is not sorted by name: %q", names)
	}
}

// Verifies: ARB-009
func TestTheArbitrationFactRecordsAReversal(t *testing.T) {
	t.Parallel()
	md := (&factsv1alpha1.Arbitration_Ruling{}).ProtoReflect().Descriptor()
	for name, kind := range map[protoreflect.Name]protoreflect.Kind{
		"reversed":      protoreflect.BoolKind,
		"reversal_tree": protoreflect.StringKind,
	} {
		f := md.Fields().ByName(name)
		if f == nil || f.Kind() != kind || f.IsList() {
			t.Errorf("Arbitration.Ruling has no %s of kind %s (requirement ARB-009)", name, kind)
		}
	}
}

// TestQuestionsOpenIsProducedFromTheInvocationResult checks that the
// planning output in invocation.result gives the open questions (decision
// 0171).
func TestQuestionsOpenIsProducedFromTheInvocationResult(t *testing.T) {
	t.Parallel()
	catalog, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(catalog, func(f Fact) bool { return f.Name == "questions.open" })
	if i < 0 {
		t.Fatal("the catalog has no questions.open")
	}
	if got := catalog[i].Producer; got != "invocation.result" {
		t.Errorf("questions.open: producer %q, want invocation.result", got)
	}
}

// TestEveryMessageIsAFact checks that every top-level message of the
// form31.facts.v1alpha1 package other than FactOptions is in the catalog, so a
// message cannot be added without a fact option.
func TestEveryMessageIsAFact(t *testing.T) {
	t.Parallel()
	catalog, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	inCatalog := map[protoreflect.FullName]bool{}
	for _, f := range catalog {
		inCatalog[f.Message.FullName()] = true
	}
	protoregistry.GlobalFiles.RangeFilesByPackage("form31.facts.v1alpha1", func(fd protoreflect.FileDescriptor) bool {
		for i := range fd.Messages().Len() {
			m := fd.Messages().Get(i)
			if m.Name() != "FactOptions" && !inCatalog[m.FullName()] {
				t.Errorf("%s is not in the catalog", m.FullName())
			}
		}
		return true
	})
}

// TestModelFactsRecordTheirModels checks that the value of every fact from
// model judgment names the model of each verdict or opinion (decision 0137).
func TestModelFactsRecordTheirModels(t *testing.T) {
	t.Parallel()
	catalog, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range catalog {
		if f.Source != factsv1alpha1.Source_SOURCE_MODEL {
			continue
		}
		value := f.Message.Fields().ByName(protoreflect.Name(f.Value))
		if !namesModels(value.Message()) {
			t.Errorf("%s: the value does not record a model", f.Name)
		}
	}
}

// namesModels reports whether md or a message in it has a field named model
// or models.
func namesModels(md protoreflect.MessageDescriptor) bool {
	return namesModelsIn(md, map[protoreflect.FullName]bool{})
}

// namesModelsIn is namesModels that skips the messages in seen, so that a
// recursive message ends the walk.
func namesModelsIn(md protoreflect.MessageDescriptor, seen map[protoreflect.FullName]bool) bool {
	if md == nil || seen[md.FullName()] {
		return false
	}
	seen[md.FullName()] = true
	for i := range md.Fields().Len() {
		fd := md.Fields().Get(i)
		if fd.Name() == "model" || fd.Name() == "models" || namesModelsIn(fd.Message(), seen) {
			return true
		}
	}
	return false
}

func TestCatalogVersionAndBudget(t *testing.T) {
	t.Parallel()
	// A prerelease version 0.y.z until Form 31 is stable, from 0.1.0, with z
	// raised by the facts that break nothing (decisions 0334, 0335 and 0363).
	// The reshaped ambiguity.opinions breaks the fact, so the version goes to
	// 0.2.0 (model-judgment JDG-005). The makers that plan.review,
	// conformance.audit and ambiguity.opinions add are fields added to facts,
	// which break none, so z goes to 1 (judge-from-another-maker MKR-003 and
	// MKR-004). The fact arbitration is new, which breaks none, so z goes to 2
	// (requirement ARB-016). The fields reversed and reversal_tree of
	// arbitration break none, so z goes to 3 (requirement ARB-009).
	if CatalogVersion != "0.2.3" {
		t.Errorf("CatalogVersion = %q, want 0.2.3", CatalogVersion)
	}
	// The budget of decision 0017, raised to 22 by decision 0430.
	if Budget != 22 {
		t.Errorf("Budget = %d, want 22", Budget)
	}
}

// field is a field of a synthetic fact message. A message field has the type
// typeName, or form31.facts.v1alpha1.FactOptions when typeName is empty. An optional
// field has explicit presence.
type field struct {
	name     string
	typ      descriptorpb.FieldDescriptorProto_Type
	repeated bool
	role     factsv1alpha1.Role
	typeName string
	optional bool
}

// synthetic builds a message named name in its own file of package
// form31.facts.test, with the fact option opts, or none when opts is nil.
func synthetic(t *testing.T, name string, opts *factsv1alpha1.FactOptions, fields ...field) protoreflect.MessageDescriptor {
	t.Helper()
	return syntheticWith(t, name, opts, nil, fields...)
}

// syntheticWith is synthetic with the nested messages nested.
func syntheticWith(t *testing.T, name string, opts *factsv1alpha1.FactOptions, nested []*descriptorpb.DescriptorProto, fields ...field) protoreflect.MessageDescriptor {
	t.Helper()
	msg := &descriptorpb.DescriptorProto{Name: proto.String(name), NestedType: nested}
	if opts != nil {
		msg.Options = &descriptorpb.MessageOptions{}
		proto.SetExtension(msg.Options, factsv1alpha1.E_Fact, opts)
	}
	var number int32
	for _, f := range fields {
		number++
		msg.Field = append(msg.Field, fieldProto(msg, number, f))
	}
	file := &descriptorpb.FileDescriptorProto{
		Name:        proto.String("form31/facts/test/" + strings.ToLower(name) + ".proto"),
		Package:     proto.String("form31.facts.test"),
		Dependency:  []string{"form31/facts/v1alpha1/options.proto"},
		MessageType: []*descriptorpb.DescriptorProto{msg},
		Syntax:      proto.String("proto3"),
	}
	fd, err := protodesc.NewFile(file, protoregistry.GlobalFiles)
	if err != nil {
		t.Fatal(err)
	}
	return fd.Messages().Get(0)
}

// fieldProto returns the field f of msg with the field number number, and
// adds the oneof that an optional field needs.
func fieldProto(msg *descriptorpb.DescriptorProto, number int32, f field) *descriptorpb.FieldDescriptorProto {
	label := descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL
	if f.repeated {
		label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED
	}
	fdp := &descriptorpb.FieldDescriptorProto{
		Name:     proto.String(f.name),
		Number:   proto.Int32(number),
		Label:    label.Enum(),
		Type:     f.typ.Enum(),
		JsonName: proto.String(f.name),
	}
	if f.typ == descriptorpb.FieldDescriptorProto_TYPE_MESSAGE {
		fdp.TypeName = proto.String(".form31.facts.v1alpha1.FactOptions")
		if f.typeName != "" {
			fdp.TypeName = proto.String(f.typeName)
		}
	}
	if f.optional {
		fdp.Proto3Optional = proto.Bool(true)
		var index int32
		for range msg.OneofDecl {
			index++
		}
		fdp.OneofIndex = proto.Int32(index)
		msg.OneofDecl = append(msg.OneofDecl, &descriptorpb.OneofDescriptorProto{Name: proto.String("_" + f.name)})
	}
	if f.role != factsv1alpha1.Role_ROLE_UNSPECIFIED {
		fdp.Options = &descriptorpb.FieldOptions{}
		proto.SetExtension(fdp.Options, factsv1alpha1.E_Role, f.role)
	}
	return fdp
}

var (
	tString = descriptorpb.FieldDescriptorProto_TYPE_STRING
	tBool   = descriptorpb.FieldDescriptorProto_TYPE_BOOL
	tInt64  = descriptorpb.FieldDescriptorProto_TYPE_INT64
	tMsg    = descriptorpb.FieldDescriptorProto_TYPE_MESSAGE
	key     = factsv1alpha1.Role_ROLE_KEY
	val     = factsv1alpha1.Role_ROLE_VALUE
)

// opts returns fact options for a valid Bool fact from a machine.
func opts() *factsv1alpha1.FactOptions {
	return &factsv1alpha1.FactOptions{Name: "test.fact", CedarType: "Bool", Producer: "a test", Source: factsv1alpha1.Source_SOURCE_MACHINE}
}

func TestDescribeReadsAFact(t *testing.T) {
	t.Parallel()
	md := synthetic(t, "Good", opts(), field{"tree", tString, false, key, "", false}, field{"value", tBool, false, val, "", false})
	f, err := Describe(md)
	if err != nil {
		t.Fatal(err)
	}
	if f.Name != "test.fact" || f.CedarType != "Bool" || f.Producer != "a test" ||
		f.Source != factsv1alpha1.Source_SOURCE_MACHINE || !slices.Equal(f.Keys, []string{"tree"}) || f.Value != "value" {
		t.Errorf("Describe() = %+v", f)
	}
}

func TestDescribeRefuses(t *testing.T) {
	t.Parallel()
	with := func(change func(*factsv1alpha1.FactOptions)) *factsv1alpha1.FactOptions {
		o := opts()
		change(o)
		return o
	}
	keyField := field{"tree", tString, false, key, "", false}
	boolValue := field{"value", tBool, false, val, "", false}
	tests := []struct {
		name   string
		opts   *factsv1alpha1.FactOptions
		fields []field
		want   string
	}{
		{"NoOption", nil, []field{keyField, boolValue}, "no fact option"},
		{"NoName", with(func(o *factsv1alpha1.FactOptions) { o.Name = "" }), []field{keyField, boolValue}, "no name"},
		{"NoProducer", with(func(o *factsv1alpha1.FactOptions) { o.Producer = "" }), []field{keyField, boolValue}, "no producer"},
		{"NoSource", with(func(o *factsv1alpha1.FactOptions) { o.Source = factsv1alpha1.Source_SOURCE_UNSPECIFIED }), []field{keyField, boolValue}, "no source"},
		{"NoKey", opts(), []field{boolValue}, "no key"},
		{"NoValue", opts(), []field{keyField}, "one value"},
		{"TwoValues", opts(), []field{keyField, boolValue, {"other", tBool, false, val, "", false}}, "one value"},
		{"FieldWithoutRole", opts(), []field{keyField, boolValue, {"extra", tString, false, factsv1alpha1.Role_ROLE_UNSPECIFIED, "", false}}, "extra"},
		{"RepeatedKey", opts(), []field{{"trees", tString, true, key, "", false}, boolValue}, "trees"},
		{"BoolNotBool", opts(), []field{keyField, {"value", tInt64, false, val, "", false}}, "Bool"},
		{"LongNotLong", with(func(o *factsv1alpha1.FactOptions) { o.CedarType = "Long" }), []field{keyField, boolValue}, "Long"},
		{"SetNotRepeated", with(func(o *factsv1alpha1.FactOptions) { o.CedarType = "Set<String>" }), []field{keyField, {"value", tString, false, val, "", false}}, "Set<String>"},
		{"RecordNotMessage", with(func(o *factsv1alpha1.FactOptions) { o.CedarType = "Record" }), []field{keyField, boolValue}, "Record"},
		{"RecordRepeated", with(func(o *factsv1alpha1.FactOptions) { o.CedarType = "Record" }), []field{keyField, {"value", tMsg, true, val, "", false}}, "Record"},
		{"UnknownCedarType", with(func(o *factsv1alpha1.FactOptions) { o.CedarType = "Decimal" }), []field{keyField, boolValue}, "Decimal"},
		{"UnknownRole", opts(), []field{keyField, boolValue, {name: "extra", typ: tString, role: factsv1alpha1.Role(3)}}, "extra"},
		{"OptionalKey", opts(), []field{{name: "tree", typ: tString, role: key, optional: true}, boolValue}, "tree"},
		// A record whose field is an enum: FactOptions has the enum source.
		{"RecordWithEnum", record(), []field{keyField, {"value", tMsg, false, val, "", false}}, "source"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			refuses(t, synthetic(t, tt.name, tt.opts, tt.fields...), tt.want)
		})
	}
}

// refuses checks that Describe fails on md with an error that names want.
func refuses(t *testing.T, md protoreflect.MessageDescriptor, want string) {
	t.Helper()
	f, err := Describe(md)
	if err == nil {
		t.Fatalf("Describe() = %+v, want an error", f)
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("Describe() error = %q, want it to name %q", err, want)
	}
}

// record returns fact options for a valid Record fact from a machine.
func record() *factsv1alpha1.FactOptions {
	o := opts()
	o.CedarType = "Record"
	return o
}

// nestedMessage returns a message named name with the fields fields.
func nestedMessage(name string, fields ...field) *descriptorpb.DescriptorProto {
	msg := &descriptorpb.DescriptorProto{Name: proto.String(name)}
	var number int32
	for _, f := range fields {
		number++
		msg.Field = append(msg.Field, fieldProto(msg, number, f))
	}
	return msg
}

func TestDescribeReadsARecord(t *testing.T) {
	t.Parallel()
	inner := nestedMessage("Inner", field{name: "ok", typ: tBool})
	totals := nestedMessage("Totals",
		field{name: "count", typ: tInt64},
		field{name: "label", typ: tString},
		field{name: "flag", typ: tBool},
		field{name: "limit", typ: tInt64, optional: true},
		field{name: "models", typ: tString, repeated: true},
		field{name: "inner", typ: tMsg, typeName: ".form31.facts.test.GoodRecord.Inner"},
	)
	md := syntheticWith(t, "GoodRecord", record(), []*descriptorpb.DescriptorProto{totals, inner},
		field{name: "tree", typ: tString, role: key},
		field{name: "value", typ: tMsg, role: val, typeName: ".form31.facts.test.GoodRecord.Totals"})
	if _, err := Describe(md); err != nil {
		t.Fatal(err)
	}
}

func TestDescribeRefusesARecordCedarCannotHold(t *testing.T) {
	t.Parallel()
	entry := nestedMessage("ValueEntry", field{name: "key", typ: tString}, field{name: "value", typ: tInt64})
	entry.Options = &descriptorpb.MessageOptions{MapEntry: proto.Bool(true)}
	tests := []struct {
		name  string
		inner *descriptorpb.DescriptorProto
		want  string
	}{
		{"RecordWithDouble", nestedMessage("Totals", field{name: "cost", typ: descriptorpb.FieldDescriptorProto_TYPE_DOUBLE}), "cost"},
		{"RecordWithUint64", nestedMessage("Totals", field{name: "tokens", typ: descriptorpb.FieldDescriptorProto_TYPE_UINT64}), "tokens"},
		{"RecordWithBytes", nestedMessage("Totals", field{name: "blob", typ: descriptorpb.FieldDescriptorProto_TYPE_BYTES}), "blob"},
		{"RecordWithRepeatedLong", nestedMessage("Totals", field{name: "counts", typ: tInt64, repeated: true}), "counts"},
		{"RecordWithSelf", nestedMessage("Totals", field{name: "parent", typ: tMsg, typeName: ".form31.facts.test.RecordWithSelf.Totals"}), "parent"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			md := syntheticWith(t, tt.name, record(), []*descriptorpb.DescriptorProto{tt.inner},
				field{name: "tree", typ: tString, role: key},
				field{name: "value", typ: tMsg, role: val, typeName: ".form31.facts.test." + tt.name + ".Totals"})
			refuses(t, md, tt.want)
		})
	}
	t.Run("RecordIsMap", func(t *testing.T) {
		t.Parallel()
		md := syntheticWith(t, "RecordIsMap", record(), []*descriptorpb.DescriptorProto{entry},
			field{name: "tree", typ: tString, role: key},
			field{name: "value", typ: tMsg, repeated: true, role: val, typeName: ".form31.facts.test.RecordIsMap.ValueEntry"})
		refuses(t, md, "Record")
	})
}

// facts returns n valid synthetic facts with distinct names.
func facts(t *testing.T, n int) []protoreflect.MessageDescriptor {
	t.Helper()
	mds := []protoreflect.MessageDescriptor{}
	for i := range n {
		o := opts()
		o.Name = fmt.Sprintf("test.fact%d", i)
		mds = append(mds, synthetic(t, fmt.Sprintf("Fact%d", i), o, field{"tree", tString, false, key, "", false}, field{"value", tBool, false, val, "", false}))
	}
	return mds
}

func TestFromMessagesKeepsTheBudget(t *testing.T) {
	t.Parallel()
	if _, err := FromMessages(facts(t, 22)); err != nil {
		t.Errorf("FromMessages(22 facts) = %v, want no error", err)
	}
	_, err := FromMessages(facts(t, 23))
	if err == nil || !strings.Contains(err.Error(), "22") {
		t.Errorf("FromMessages(23 facts) = %v, want an error that names the budget of 22", err)
	}
}

func TestFromMessagesRefusesADuplicateName(t *testing.T) {
	t.Parallel()
	mds := facts(t, 2)
	o := opts()
	o.Name = "test.fact0"
	mds = append(mds, synthetic(t, "Again", o, field{"tree", tString, false, key, "", false}, field{"value", tBool, false, val, "", false}))
	_, err := FromMessages(mds)
	if err == nil || !strings.Contains(err.Error(), "test.fact0") {
		t.Errorf("FromMessages() = %v, want an error that names test.fact0", err)
	}
}

func TestFromMessagesRefusesADuplicateAttribute(t *testing.T) {
	t.Parallel()
	a, b := opts(), opts()
	a.Name, b.Name = "plan.reviewCount", "planReview.count"
	mds := []protoreflect.MessageDescriptor{
		synthetic(t, "First", a, field{"tree", tString, false, key, "", false}, field{"value", tBool, false, val, "", false}),
		synthetic(t, "Second", b, field{"tree", tString, false, key, "", false}, field{"value", tBool, false, val, "", false}),
	}
	_, err := FromMessages(mds)
	if err == nil || !strings.Contains(err.Error(), "planReviewCount") {
		t.Errorf("FromMessages() = %v, want an error that names planReviewCount", err)
	}
}

func TestDescribeRefusesANameThatIsNoCedarIdentifier(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"head.up-to-date", "1st.fact", "a..b", ".a", "a b"} {
		o := opts()
		o.Name = name
		md := synthetic(t, "Bad"+fmt.Sprint(len(name)), o, field{"tree", tString, false, key, "", false}, field{"value", tBool, false, val, "", false})
		refuses(t, md, "Cedar")
	}
}

func TestAttributeIsTheCedarContextName(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"verify.passed":      "verifyPassed",
		"ambiguity.opinions": "ambiguityOpinions",
		"head.state":         "headState",
		"attempts":           "attempts",
		"a.b.c":              "aBC",
	} {
		if got := (Fact{Name: name}).Attribute(); got != want {
			t.Errorf("Fact{Name: %q}.Attribute() = %q, want %q", name, got, want)
		}
	}
}

func TestValueTypeIsTheCedarType(t *testing.T) {
	t.Parallel()
	catalog, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"verify.passed":      "Bool",
		"attempts":           "Long",
		"approved.by":        "Set<String>",
		"plan.review":        "{fail: Long, makers: Set<String>, models: Set<String>, otherMakerPass: Long, otherMakerPassMakers: Long, pass: Long, passMakers: Long, workMakers: Set<String>}",
		"ambiguity.opinions": "{disagreed: Set<String>, fromOtherMaker: Bool, makers: Set<String>, models: Set<String>, questions: Long, workMakers: Set<String>}",
		"usage":              "{costMicrodollars: Long, seconds: Long, tokens: Long}",
		"head.state":         "{commit: String, tree: String, upToDate: Bool}",
	}
	for _, f := range catalog {
		if w, ok := want[f.Name]; ok {
			if got := f.ValueType(); got != w {
				t.Errorf("%s: ValueType() = %q, want %q", f.Name, got, w)
			}
			delete(want, f.Name)
		}
	}
	if len(want) != 0 {
		t.Errorf("the catalog has none of %q", slices.Collect(maps.Keys(want)))
	}
}
