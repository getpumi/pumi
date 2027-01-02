// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package conformance

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	metricsv1alpha1 "form31.dev/form31/api/gen/form31/metrics/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
)

// The fake metrics adapter is the test binary, run again with fakeMetricsEnv
// set, as the fake harness adapter is. It reads none of the sample files:
// the files it measures and the metrics it reports come in its environment,
// and the fault in fakeMetricsFaultEnv makes it break one rule, which the
// scenario that checks the rule must catch.
const (
	fakeMetricsEnv      = "FORM31_CONFORMANCE_FAKE_METRICS"
	fakeMetricsFaultEnv = "FORM31_FAKE_METRICS_FAULT"
	fakeMetricsFilesEnv = "FORM31_FAKE_METRICS_FILES"
	fakeMetricsNamesEnv = "FORM31_FAKE_METRICS_NAMES"
)

// The metrics of the fake adapter, which the first metrics adapter's two
// metrics are (metrics MTR-001).
const (
	metricComplexity = "function.cyclomatic_complexity"
	metricParameters = "function.parameters"
)

// metricSamples are the sample files of the fake adapter's tests: of more
// than one language, and one that no metrics adapter says it measures.
var metricSamples = map[string]string{
	"src/a.py":       "def f(a, b):\n    return a\n",
	"lib/b.rs":       "fn g() {}\n",
	"docs/notes.txt": "Prose, which no adapter measures.\n",
}

// metricsMeasured are the sample files that the fake adapter says it
// measures, sorted.
var metricsMeasured = []string{"lib/b.rs", "src/a.py"}

// fakeMetricsAdapterOf returns the fake metrics adapter with the fault
// fault, or none when it is empty.
func fakeMetricsAdapterOf(fault string) MetricsAdapter {
	return MetricsAdapter{
		Path:     "/proc/self/exe",
		Files:    metricSamples,
		Measured: metricsMeasured,
		Metrics:  []string{metricComplexity, metricParameters},
		Env: []string{
			fakeMetricsEnv + "=1", fakeMetricsFaultEnv + "=" + fault,
			fakeMetricsFilesEnv + "=" + strings.Join(metricsMeasured, ","),
			fakeMetricsNamesEnv + "=" + metricComplexity + "," + metricParameters,
		},
		// A test binary built with -race waits a second when it exits, unless
		// GORACE sets atexit_sleep_ms=0 as make test does, and the tests run
		// in parallel.
		Timeout: 30 * time.Second,
	}
}

// fakeMetrics runs the fake metrics adapter and returns its exit status.
func fakeMetrics(stdin io.Reader, stdout, stderr io.Writer) int {
	line, err := bufio.NewReader(stdin).ReadBytes('\n')
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "fake metrics adapter: %v\n", err)
		return 2
	}
	inv := &harnessv1alpha1.Invocation{}
	if err := protojson.Unmarshal(line, inv); err != nil {
		_, _ = fmt.Fprintf(stderr, "fake metrics adapter: %v\n", err)
		return 2
	}
	fault := os.Getenv(fakeMetricsFaultEnv)
	report := fakeReport(inv.GetInput().GetTree(), strings.Split(os.Getenv(fakeMetricsFilesEnv), ","), strings.Split(os.Getenv(fakeMetricsNamesEnv), ","))
	applyReportFault(fault, report)
	if fault == "writes-file" {
		root, err := os.OpenRoot(inv.GetWorkspace())
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "fake metrics adapter: %v\n", err)
			return 2
		}
		defer func() { _ = root.Close() }()
		if err := root.WriteFile("src/a.py", []byte("changed\n"), 0o600); err != nil {
			_, _ = fmt.Fprintf(stderr, "fake metrics adapter: %v\n", err)
			return 2
		}
	}
	out, err := protojson.Marshal(report)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "fake metrics adapter: %v\n", err)
		return 2
	}
	result := &harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: string(out)}
	if fault == "not-completed" {
		result = &harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_FAILED}
	}
	b, err := protojson.Marshal(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Result{Result: result}})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "fake metrics adapter: %v\n", err)
		return 2
	}
	_, _ = fmt.Fprintf(stdout, "%s\n", b)
	if fault == "line-after-result" {
		_, _ = fmt.Fprintf(stdout, "%s\n", b)
	}
	if fault == "exits-nonzero" {
		return 1
	}
	return 0
}

// fakeReport returns the report of a fake that keeps the contract: one unit
// in each file, with a value for each metric.
func fakeReport(tree string, files, metrics []string) *metricsv1alpha1.Report {
	r := &metricsv1alpha1.Report{Tree: tree, Adapter: "fake-metrics", AdapterVersion: "1.0.0", Files: files}
	for i, file := range files {
		values := map[string]int64{}
		for _, m := range metrics {
			values[m] = int64(i)
		}
		r.Units = append(r.Units, &metricsv1alpha1.Unit{File: file, Line: int64(i + 1), Name: fmt.Sprintf("unit%d", i), Values: values})
	}
	return r
}

// applyReportFault makes the fault of the fake adapter in the report.
func applyReportFault(fault string, r *metricsv1alpha1.Report) {
	switch fault {
	case "wrong-tree":
		r.Tree = "not-the-input-tree"
	case "no-adapter":
		r.Adapter = ""
	case "no-adapter-version":
		r.AdapterVersion = ""
	case "files-unsorted":
		slices.Reverse(r.Files)
	case "files-twice":
		r.Files = append(r.Files, r.Files[0])
	case "no-unit":
		r.Units = nil
	case "unit-unlisted":
		r.Units = append(r.Units, &metricsv1alpha1.Unit{File: "elsewhere/c.go", Line: 1, Name: "h", Values: r.Units[0].Values})
	case "unit-no-name":
		r.Units[0].Name = ""
	case "line-zero":
		r.Units[0].Line = 0
	case "negative-value":
		r.Units[0].Values[metricParameters] = -1
	case "missing-metric":
		delete(r.Units[0].Values, metricParameters)
	case "extra-metric":
		r.Units[0].Values["function.unreported"] = 1
	case "lists-unmeasured":
		r.Files = append(r.Files, "docs/notes.txt")
		slices.Sort(r.Files)
		r.Units = append(r.Units, &metricsv1alpha1.Unit{File: "docs/notes.txt", Line: 1, Name: "notes", Values: r.Units[0].Values})
	case "leaves-out-file":
		r.Files = r.Files[1:]
		r.Units = r.Units[1:]
	}
}

// playMetricsProbe plays the metrics scenario named name against a with a
// probe, and returns the probe once the scenario's cleanups have run.
func playMetricsProbe(t *testing.T, a *MetricsAdapter, name string) *probe {
	t.Helper()
	var s metricsScenario
	for _, x := range metricsScenarios {
		if x.name == name {
			s = x
		}
	}
	if s.name == "" {
		t.Fatalf("no metrics scenario %q", name)
	}
	return runProbe(t, func(p *probe) { playMetrics(p, a, s) })
}

// The scenarios of the metrics suite (decision 0103, metrics MTR-003).
const (
	scenarioShape     = "metrics-report-shape"
	scenarioUnchanged = "metrics-workspace-unchanged"
	scenarioFiles     = "metrics-files-measured"
)

// Verifies: MTR-002
func TestRunMetricsPassesAnAdapterThatKeepsTheContract(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("the fake metrics adapter is the test binary at /proc/self/exe, which only Linux has")
	}
	RunMetrics(t, fakeMetricsAdapterOf(""))
}

// Verifies: MTR-003
func TestEveryMetricsScenarioPassesAnAdapterThatKeepsTheContract(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("the fake metrics adapter is the test binary at /proc/self/exe, which only Linux has")
	}
	a := fakeMetricsAdapterOf("")
	for _, s := range metricsScenarios {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			if p := playMetricsProbe(t, &a, s.name); p.failed || p.skipped {
				t.Errorf("the scenario did not pass; it reported:\n%s", strings.Join(p.messages, "\n"))
			}
		})
	}
}

// metricsFaults are the faults of the fake metrics adapter, each with the
// scenario that must fail for it: the other two must pass.
var metricsFaults = []struct{ fault, scenario string }{
	{"not-completed", scenarioShape},
	{"wrong-tree", scenarioShape},
	{"no-adapter", scenarioShape},
	{"no-adapter-version", scenarioShape},
	{"files-unsorted", scenarioShape},
	{"files-twice", scenarioShape},
	{"no-unit", scenarioShape},
	{"unit-unlisted", scenarioShape},
	{"unit-no-name", scenarioShape},
	{"line-zero", scenarioShape},
	{"negative-value", scenarioShape},
	{"missing-metric", scenarioShape},
	{"extra-metric", scenarioShape},
	{"exits-nonzero", scenarioShape},
	{"line-after-result", scenarioShape},
	{"writes-file", scenarioUnchanged},
	{"lists-unmeasured", scenarioFiles},
	{"leaves-out-file", scenarioFiles},
}

// Verifies: MTR-003
func TestEachMetricsScenarioFailsOnlyForTheRuleItChecks(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("the fake metrics adapter is the test binary at /proc/self/exe, which only Linux has")
	}
	for _, f := range metricsFaults {
		for _, s := range metricsScenarios {
			t.Run(fmt.Sprintf("%s in %s", f.fault, s.name), func(t *testing.T) {
				t.Parallel()
				a := fakeMetricsAdapterOf(f.fault)
				p := playMetricsProbe(t, &a, s.name)
				if p.skipped {
					t.Fatalf("the scenario was skipped: %s", strings.Join(p.messages, "\n"))
				}
				if want := s.name == f.scenario; p.failed != want {
					t.Errorf("the scenario failed = %v, want %v; it reported:\n%s", p.failed, want, strings.Join(p.messages, "\n"))
				}
			})
		}
	}
}

// Verifies: MTR-003
func TestTheMetricsSuiteHasTheThreeScenarios(t *testing.T) {
	t.Parallel()
	got := []string{}
	for _, s := range metricsScenarios {
		got = append(got, s.name)
	}
	if want := []string{scenarioShape, scenarioUnchanged, scenarioFiles}; !slices.Equal(got, want) {
		t.Errorf("the metrics scenarios are %q, want %q", got, want)
	}
}

// TestTheSampleFilesOfTheTestsAreOfMoreThanOneLanguage checks a fixture of
// these tests, not the suite: the fake adapter passes every scenario with
// samples of several languages.
func TestTheSampleFilesOfTheTestsAreOfMoreThanOneLanguage(t *testing.T) {
	t.Parallel()
	// The sample files of the tests are of more than one language, and the
	// fake adapter reads none of them, so a pass says nothing about a language.
	exts := map[string]bool{}
	for path := range metricSamples {
		exts[path[strings.LastIndex(path, "."):]] = true
	}
	if len(exts) < 2 {
		t.Errorf("the sample files have the extensions %v, want more than one language", exts)
	}
}

func TestRunMetricsRefusesAnAdapterItCannotRun(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*MetricsAdapter){
		"no path":               func(a *MetricsAdapter) { a.Path = "" },
		"no sample file":        func(a *MetricsAdapter) { a.Files = nil },
		"nothing measured":      func(a *MetricsAdapter) { a.Measured = nil },
		"measures no sample":    func(a *MetricsAdapter) { a.Measured = []string{"not/a/sample.go"} },
		"measured out of order": func(a *MetricsAdapter) { a.Measured = []string{"src/a.py", "lib/b.rs"} },
		"no metric":             func(a *MetricsAdapter) { a.Metrics = nil },
		"measured twice":        func(a *MetricsAdapter) { a.Measured = []string{"lib/b.rs", "lib/b.rs"} },
		"a metric twice":        func(a *MetricsAdapter) { a.Metrics = []string{metricComplexity, metricComplexity} },
		"a metric with no name": func(a *MetricsAdapter) { a.Metrics = []string{metricComplexity, ""} },
	} {
		a := fakeMetricsAdapterOf("")
		change(&a)
		if err := a.validate(); err == nil {
			t.Errorf("%s: validate() = nil, want an error", name)
		}
	}
	good := fakeMetricsAdapterOf("")
	if err := good.validate(); err != nil {
		t.Errorf("validate() = %v for a good adapter", err)
	}
}

// Verifies: MTR-002
func TestTheReportIsMeasuredOnTheInputTreeOfAKindCheckInvocation(t *testing.T) {
	t.Parallel()
	a := fakeMetricsAdapterOf("")
	w, err := newMetricsWorld(t, &a)
	if err != nil {
		t.Fatal(err)
	}
	inv := w.invocation()
	if inv.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_CHECK || inv.GetRole() != harnessv1alpha1.Role_ROLE_GATE {
		t.Errorf("the invocation is %v in the role %v, want a check in the gate role", inv.GetComponent().GetKind(), inv.GetRole())
	}
	if inv.GetInput().GetTree() != w.tree || inv.GetWorkspace() != w.workspace {
		t.Errorf("the input tree is %q in %q, want the workspace's tree %q in %q", inv.GetInput().GetTree(), inv.GetWorkspace(), w.tree, w.workspace)
	}
	if got := inv.GetOutputSchema().GetMessage(); got != "form31.metrics.v1alpha1.Report" || inv.GetOutputSchema().GetJsonSchema() == "" {
		t.Errorf("the output schema names %q with its JSON Schema, want form31.metrics.v1alpha1.Report", got)
	}
}

// Verifies: MTR-003
func TestTheShapeOfAReportRefusesAFileThatIsNotACleanRelativePath(t *testing.T) {
	t.Parallel()
	a := fakeMetricsAdapterOf("")
	w := &metricsWorld{a: &a, tree: "t"}
	for _, f := range []string{"", ".", "..", "/src/a.py", "./src/a.py", "src//a.py", "../a.py"} {
		r := fakeReport("t", []string{f}, a.Metrics)
		r.Adapter = "fake"
		got := reportProblems(w, r)
		if !slices.ContainsFunc(got, func(p string) bool { return strings.Contains(p, "not a clean path relative to the workspace") }) {
			t.Errorf("the report that lists %q has the problems %q, want one that says it is not a clean relative path", f, got)
		}
	}
}
