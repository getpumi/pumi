// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package policy

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"form31.dev/form31/api/facts"
)

func TestSchemaIsEmbedded(t *testing.T) {
	t.Parallel()
	if !strings.HasPrefix(Schema, "// SPDX-License-Identifier: Apache-2.0\n") {
		t.Errorf("Schema does not start with the SPDX lines: %.80q", Schema)
	}
	if !strings.Contains(Schema, "namespace Form31 {") {
		t.Error("Schema has no Form 31 namespace")
	}
}

func TestSettings(t *testing.T) {
	t.Parallel()
	settings := Settings()
	names := make([]string, 0, len(settings))
	for _, s := range settings {
		names = append(names, s.Name)
		if !strings.HasPrefix(s.CedarType, "{") {
			switch s.CedarType {
			case "Bool", "Long", "Set<String>", "String":
			default:
				t.Errorf("%s: the Cedar type %q is not Bool, Long, Set<String>, String or a record", s.Name, s.CedarType)
			}
		}
		if s.About == "" {
			t.Errorf("%s: no About", s.Name)
		}
	}
	// The settings of decisions 0044, 0138 and 0140 that a gate reads, with
	// the response and the approval requirement (warn-instead-of-stop WRN-001).
	// and the makers requirements (judge-from-another-maker MKR-001).
	want := []string{"approvalRequired", "distinctMakers", "maxAttempts", "metricsChecked", "otherMaker", "outsideChecksEnforced", "outsideChecksWarned", "response", "reviewers", "usageBudget", "warningsCap"}
	if !slices.Equal(names, want) {
		t.Errorf("Settings() names = %q, want %q", names, want)
	}
}

func TestUsageBudgetHasTheShapeOfUsage(t *testing.T) {
	t.Parallel()
	catalog, err := facts.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	var usage string
	for _, f := range catalog {
		if f.Name == "usage" {
			usage = f.ValueType()
		}
	}
	for _, s := range Settings() {
		if s.Name == "usageBudget" && s.CedarType != usage {
			t.Errorf("usageBudget is %q, want %q, the type of usage", s.CedarType, usage)
		}
	}
}

func TestInvariantsAreEmbedded(t *testing.T) {
	t.Parallel()
	if !strings.HasPrefix(Invariants, "// SPDX-License-Identifier: Apache-2.0\n") {
		t.Errorf("Invariants does not start with the SPDX lines: %.80q", Invariants)
	}
	if !strings.Contains(Invariants, `@id("invariant.verify")`) {
		t.Error("Invariants has no invariant.verify")
	}
}

func TestCoreIsEmbedded(t *testing.T) {
	t.Parallel()
	if !strings.HasPrefix(Core, "// SPDX-License-Identifier: Apache-2.0\n") {
		t.Errorf("Core does not start with the SPDX lines: %.80q", Core)
	}
	if !strings.Contains(Core, `@id("core.escalate")`) {
		t.Error("Core has no core.escalate")
	}
}

// Verifies: LVL-001
func TestPublicSetIsEmbedded(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"public/set.txtpb", "public/gates.cedar"} {
		b, err := Public.ReadFile(name)
		if err != nil {
			t.Fatalf("Public has no %s: %v", name, err)
		}
		if !strings.Contains(string(b), "SPDX-License-Identifier: Apache-2.0\n") {
			t.Errorf("%s has no SPDX lines: %.80q", name, b)
		}
	}
	gates, err := Public.ReadFile("public/gates.cedar")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(gates), `@id("gate.spec")`) {
		t.Error("the public set's gates.cedar has no gate.spec")
	}
	set, err := Public.ReadFile("public/set.txtpb")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`name: "public"`, `version: "0.10.0"`, `policies: "gates.cedar"`, `key: "default"`} {
		if !strings.Contains(string(set), want) {
			t.Errorf("the public set's set.txtpb has no %s", want)
		}
	}
}

// The test in internal/controlplane that the schema has the actions of
// decision 0141 checks Gates() against the schema's actions.
func TestGatesAreTheGatesOfTheSchema(t *testing.T) {
	t.Parallel()
	if got := Gates(); !slices.IsSorted(got) || len(slices.Compact(slices.Clone(got))) != len(got) {
		t.Errorf("Gates() = %q, want a sorted list with no gate twice", got)
	}
	for _, g := range Gates() {
		if !slices.Contains(Actions(), g) {
			t.Errorf("the gate %s is not an action of the schema", g)
		}
	}
}

func TestDefaultHardCaps(t *testing.T) {
	t.Parallel()
	caps := DefaultHardCaps()
	if caps.Tokens <= 0 || caps.CostMicrodollars <= 0 || caps.Seconds <= 0 {
		t.Errorf("DefaultHardCaps() = %+v, want every cap above zero", caps)
	}
	values := ProjectValues()
	if len(values) != 1 || values[0].Name != "hardCaps" {
		t.Fatalf("ProjectValues() = %+v, want hardCaps only", values)
	}
	catalog, err := facts.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range catalog {
		if f.Name == "usage" {
			found = true
			if values[0].CedarType != f.ValueType() {
				t.Errorf("hardCaps is %q, want %q, the type of usage", values[0].CedarType, f.ValueType())
			}
		}
	}
	if !found {
		t.Error("the catalog has no usage fact to compare hardCaps with")
	}
	want := map[string]int64{"tokens": caps.Tokens, "costMicrodollars": caps.CostMicrodollars, "seconds": caps.Seconds}
	if got := caps.Context(); !maps.Equal(got, want) {
		t.Errorf("DefaultHardCaps().Context() = %v, want %v", got, want)
	}
}

func TestActionsAreTheActionsTheSchemaDeclares(t *testing.T) {
	t.Parallel()
	// The control plane's tests check the same list against the schema as
	// cedar-go reads it; this test shows the names and their order.
	want := []string{
		"advance", "ambiguity", "approve", "arbitrate", "ask", "budgets", "cancel", "checks", "confirmation", "conformance", "dco", "door", "escalate",
		"merge", "mergeApproval", "outsideChecks", "override", "planReview", "refinementCheck", "reject", "requestGrant", "resume",
		"retry", "reverse", "rework", "scope", "sendBack", "spec", "writeVerdict",
	}
	if got := Actions(); !slices.Equal(got, want) {
		t.Errorf("Actions() = %q, want %q", got, want)
	}
}

func TestAlwaysAllowedAreEscalateAndCancel(t *testing.T) {
	t.Parallel()
	// The workflow loader requires the last transition of each trigger to
	// guard with one of these (decisions 0169 and 0177).
	got := AlwaysAllowed()
	if want := []string{"cancel", "escalate"}; !slices.Equal(got, want) {
		t.Errorf("AlwaysAllowed() = %q, want %q", got, want)
	}
	for _, a := range got {
		if !slices.Contains(Actions(), a) {
			t.Errorf("%s is not an action of the schema", a)
		}
	}
	if len(got) > 0 {
		got[0] = "changed"
		if AlwaysAllowed()[0] == "changed" {
			t.Error("AlwaysAllowed returns a list an importer can change")
		}
	}
}

// TestSettableGatesAreTheGatesButConfirmationAndChecks: a person may
// override, and a profile may warn or require approval for, every gate but
// confirmation, which is itself a person's approval, and checks, which the
// invariants guard.
//
// Verifies: WRN-007, BAS-006
func TestSettableGatesAreTheGatesButConfirmationAndChecks(t *testing.T) {
	t.Parallel()
	got := SettableGates()
	want := slices.DeleteFunc(Gates(), func(g string) bool { return g == "confirmation" || g == "checks" })
	if !slices.Equal(got, want) || slices.Contains(got, "confirmation") || slices.Contains(got, "checks") {
		t.Errorf("SettableGates() = %q, want %q", got, want)
	}
	if !slices.Contains(Gates(), "checks") {
		t.Errorf("Gates() = %q has no checks gate", Gates())
	}
}

// Actions reads the schema once: the workflow loader asks for the list for
// every transition of every workflow it loads, and reading the schema each
// time made each load of the first workflow take about two seconds under
// the race detector.
//
// It runs alone, not in parallel: testing.AllocsPerRun counts the
// allocations of the whole process, and refuses a parallel test (decision
// 0587).
func TestActionsReadsTheSchemaOnce(t *testing.T) {
	if n := testing.AllocsPerRun(10, func() { Actions() }); n > 1 {
		t.Errorf("Actions() allocates %v times a call, want at most 1, a copy of the list read once", n)
	}
}

func TestActionsReturnsANewListEachCall(t *testing.T) {
	t.Parallel()
	first := Actions()
	first[0] = "changed"
	if got := Actions(); got[0] == "changed" {
		t.Errorf("Actions() returned the list a caller changed: %q", got)
	}
}
