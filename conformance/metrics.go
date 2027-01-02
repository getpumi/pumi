// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package conformance

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"form31.dev/form31/api"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	metricsv1alpha1 "form31.dev/form31/api/gen/form31/metrics/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
)

// metricsReport is the full name of the output message of a metrics adapter
// (metrics MTR-001).
const metricsReport = "form31.metrics.v1alpha1.Report"

// MetricsAdapter describes the metrics adapter under test and the files it
// measures (decision 0103, metrics MTR-002 and MTR-003). A metrics adapter is
// a check program with the process contract of decision 0272: it reads one
// harness invocation, measures the files of its workspace that it can read,
// changes no file there, and writes a completed result whose output is a
// form31.metrics.v1alpha1.Report for the input tree. It gets no threshold.
type MetricsAdapter struct {
	// Path is the adapter's executable. The suite starts it as the runner
	// does: in the workspace, with the invocation on its standard input.
	Path string
	// Env is more environment for every run of the adapter, such as a PATH
	// that holds the tool it wraps.
	Env []string
	// Files are the sample files of the workspace, by their paths relative
	// to it, with their content. They need not be of one language, and the
	// suite assumes none.
	Files map[string]string
	// Measured are the paths among Files that the adapter says it measures,
	// sorted and each once. The report's files must be exactly these.
	Measured []string
	// Metrics are the names of the metrics the adapter reports, such as
	// function.cyclomatic_complexity. Each unit of its report has a value
	// for exactly these.
	Metrics []string
	// Timeout is how long one run of the adapter may take; zero is two
	// minutes.
	Timeout time.Duration
	// StopGrace is how long the adapter may take to end after its standard
	// input closes; zero is 30 seconds.
	StopGrace time.Duration
}

// RunMetrics runs every scenario of the metrics suite against the adapter
// a, each as a parallel subtest named after it: the shape of the report, the
// unchanged workspace and the files measured (metrics MTR-003).
func RunMetrics(t *testing.T, a MetricsAdapter) {
	t.Helper()
	if err := a.validate(); err != nil {
		t.Fatal(err)
	}
	for _, s := range metricsScenarios {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			playMetrics(t, &a, s)
		})
	}
}

// validate rejects an adapter that the suite cannot run.
func (a *MetricsAdapter) validate() error {
	switch {
	case a.Path == "":
		return errors.New("conformance: the metrics adapter has no Path")
	case len(a.Files) == 0:
		return errors.New("conformance: the metrics adapter has no sample file")
	case len(a.Measured) == 0:
		return errors.New("conformance: the metrics adapter measures no file")
	case len(a.Metrics) == 0:
		return errors.New("conformance: the metrics adapter reports no metric")
	}
	for i, f := range a.Measured {
		if _, ok := a.Files[f]; !ok {
			return fmt.Errorf("conformance: the metrics adapter says it measures %q, which is not a sample file", f)
		}
		if i > 0 && a.Measured[i-1] >= f {
			return fmt.Errorf("conformance: the files the metrics adapter measures are not sorted and each once at %q", f)
		}
	}
	for i, m := range a.Metrics {
		if m == "" || slices.Contains(a.Metrics[:i], m) {
			return fmt.Errorf("conformance: the metrics of the adapter have an empty name or %q twice", m)
		}
	}
	return nil
}

func (a *MetricsAdapter) timeout() time.Duration {
	if a.Timeout > 0 {
		return a.Timeout
	}
	return DefaultTimeout
}

func (a *MetricsAdapter) stopGrace() time.Duration {
	if a.StopGrace > 0 {
		return a.StopGrace
	}
	return DefaultStopGrace
}

// metricsWorld is what one scenario of the metrics suite runs in.
type metricsWorld struct {
	a *MetricsAdapter
	// workspace is the invocation's workspace, with one commit of the sample
	// files, and tree that commit's tree.
	workspace, tree string
}

// newMetricsWorld makes the workspace of a scenario: the sample files with
// one commit of them, as the runner makes one (decision 0247).
func newMetricsWorld(t T, a *MetricsAdapter) (*metricsWorld, error) {
	t.Helper()
	w := &metricsWorld{a: a, workspace: t.TempDir()}
	tree, err := commitFiles(t.Context(), w.workspace, a.Files)
	if err != nil {
		return nil, fmt.Errorf("conformance: the workspace could not be made: %w", err)
	}
	w.tree = tree
	return w, nil
}

// invocation returns the harness invocation of a check in the gate role
// whose output schema is the report, on the workspace's tree.
func (w *metricsWorld) invocation() *harnessv1alpha1.Invocation {
	_, schema, err := api.Output(metricsReport)
	if err != nil {
		panic(fmt.Sprintf("conformance: %v", err))
	}
	return &harnessv1alpha1.Invocation{
		Invocation:     "form31-conformance-metrics",
		IdempotencyKey: "form31-conformance-metrics",
		Component:      &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "metrics", Version: "1"},
		Input:          &harnessv1alpha1.Input{Repo: "form31-conformance", Tree: w.tree, Task: "measure"},
		Role:           harnessv1alpha1.Role_ROLE_GATE,
		Workspace:      w.workspace,
		OutputSchema:   &harnessv1alpha1.OutputSchema{Message: metricsReport, JsonSchema: schema},
	}
}

// metricsScenario is one scenario of the metrics suite. check reads how the
// run ended, with the report when the result is a completed one that parses
// as the report, or nil.
type metricsScenario struct {
	name  string
	check func(t T, w *metricsWorld, o *outcome, report *metricsv1alpha1.Report)
}

// metricsScenarios are the scenarios of the metrics suite, in order.
var metricsScenarios = []metricsScenario{
	{name: "metrics-report-shape", check: checkReportShape},
	{name: "metrics-workspace-unchanged", check: checkWorkspaceUnchanged},
	{name: "metrics-files-measured", check: checkFilesMeasured},
}

// playMetrics runs the scenario s against the adapter a.
func playMetrics(t T, a *MetricsAdapter, s metricsScenario) {
	t.Helper()
	w, err := newMetricsWorld(t, a)
	if err != nil {
		t.Fatalf("%v", err)
	}
	p, err := start(a.Path, w.workspace, append(os.Environ(), a.Env...), w.invocation(), a.stopGrace(), nil)
	if err != nil {
		t.Fatalf("conformance: %v", err)
	}
	t.Cleanup(p.kill)
	// The adapter reads one invocation and ends, so its standard input
	// closes at once.
	p.closeStdin()
	if !p.waitFor(a.timeout()) {
		t.Errorf("the adapter did not exit within %v", a.timeout())
		p.kill()
		t.Logf("the adapter's log (its standard error):\n%s", p.outcome().stderr)
		return
	}
	o := p.outcome()
	s.check(t, w, o, completedReport(o))
	if t.Failed() {
		t.Logf("the adapter's log (its standard error):\n%s", o.stderr)
	}
}

// completedReport returns the report of the outcome's result when the result
// is completed and its output parses strictly as the report, or nil.
func completedReport(o *outcome) *metricsv1alpha1.Report {
	if o.result == nil || o.result.GetStatus() != harnessv1alpha1.Result_STATUS_COMPLETED {
		return nil
	}
	r := &metricsv1alpha1.Report{}
	if err := protojson.Unmarshal([]byte(o.result.GetOutput()), r); err != nil {
		return nil
	}
	return r
}

// checkReportShape checks the process contract, a completed result and the
// shape of the report (metrics MTR-002 and MTR-003): the input tree, the
// adapter's name and version, the files sorted and each once, at least one
// unit, and for each unit a listed file, a name, a line from 1 and a value
// from 0 for exactly the metrics the adapter says it reports.
func checkReportShape(t T, w *metricsWorld, o *outcome, _ *metricsv1alpha1.Report) {
	t.Helper()
	if o.exitErr != nil {
		t.Errorf("the adapter exited with %v, want exit status 0 with a result (decision 0272)", o.exitErr)
	}
	if o.protocolErr != nil {
		t.Errorf("%v (decision 0272)", o.protocolErr)
	}
	if o.result == nil {
		return
	}
	if got := o.result.GetStatus(); got != harnessv1alpha1.Result_STATUS_COMPLETED {
		t.Errorf("the result's status is %v, want %v", got, harnessv1alpha1.Result_STATUS_COMPLETED)
		return
	}
	r := &metricsv1alpha1.Report{}
	if err := protojson.Unmarshal([]byte(o.result.GetOutput()), r); err != nil {
		t.Errorf("the structured output %q does not parse as %s: %v", o.result.GetOutput(), metricsReport, err)
		return
	}
	for _, problem := range reportProblems(w, r) {
		t.Errorf("%s", problem)
	}
}

// reportProblems returns what is wrong with the shape of the report r.
func reportProblems(w *metricsWorld, r *metricsv1alpha1.Report) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if r.GetTree() != w.tree {
		add("the report is for the tree %q, want the input tree %q", r.GetTree(), w.tree)
	}
	if r.GetAdapter() == "" {
		add("the report has no adapter name")
	}
	if r.GetAdapterVersion() == "" {
		add("the report has no adapter version")
	}
	listed := map[string]bool{}
	for i, f := range r.GetFiles() {
		listed[f] = true
		switch {
		case f == "" || f == "." || f == ".." || path.IsAbs(f) || path.Clean(f) != f || strings.HasPrefix(f, "../"):
			add("the report lists the file %q, which is not a clean path relative to the workspace", f)
		case i > 0 && r.GetFiles()[i-1] == f:
			add("the report lists the file %q twice", f)
		case i > 0 && r.GetFiles()[i-1] > f:
			add("the report's files are not sorted: %q comes after %q", f, r.GetFiles()[i-1])
		}
	}
	if len(r.GetUnits()) == 0 {
		add("the report has no unit, but the sample files hold code to measure")
	}
	for _, u := range r.GetUnits() {
		out = append(out, unitProblems(w, u, listed)...)
	}
	return out
}

// unitProblems returns what is wrong with the unit u of a report, whose listed
// files are listed.
func unitProblems(w *metricsWorld, u *metricsv1alpha1.Unit, listed map[string]bool) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	where := fmt.Sprintf("the unit %q of %q", u.GetName(), u.GetFile())
	if !listed[u.GetFile()] {
		add("%s is in a file that the report does not list", where)
	}
	if u.GetName() == "" {
		add("%s has no name", where)
	}
	if u.GetLine() < 1 {
		add("%s is at the line %d, want a line from 1", where, u.GetLine())
	}
	for _, m := range w.a.Metrics {
		if _, ok := u.GetValues()[m]; !ok {
			add("%s has no value for the metric %s, which the adapter says it reports", where, m)
		}
	}
	for m, v := range u.GetValues() {
		if !slices.Contains(w.a.Metrics, m) {
			add("%s has a value for the metric %s, which the adapter does not say it reports", where, m)
		}
		if v < 0 {
			add("%s has the value %d for %s, want a value from 0", where, v, m)
		}
	}
	return out
}

// checkWorkspaceUnchanged checks that the adapter changed no file of its
// workspace: the workspace, with every file in it, has the tree it started
// with (metrics MTR-002 and MTR-003). It compares git trees, so it does not
// see a write inside .git or to a path that git ignores. That is harmless:
// the runner removes an invocation's directory, .git included, after each
// attempt, so such a write reaches nothing Form 31 keeps, while every change to
// the code being measured changes the tree.
func checkWorkspaceUnchanged(t T, w *metricsWorld, _ *outcome, _ *metricsv1alpha1.Report) {
	t.Helper()
	// Every git argument is a constant; the directory varies.
	if _, err := git(exec.CommandContext(t.Context(), "git", "add", "--all"), w.workspace); err != nil {
		t.Fatalf("conformance: %v", err)
	}
	tree, err := git(exec.CommandContext(t.Context(), "git", "write-tree"), w.workspace)
	if err != nil {
		t.Fatalf("conformance: %v", err)
	}
	if got := strings.TrimSpace(tree); got != w.tree {
		t.Errorf("the adapter changed the workspace: its tree is %s, want the input tree %s, because a metrics adapter only measures", got, w.tree)
	}
}

// checkFilesMeasured checks that the files of the report are exactly the
// files the adapter says it measures (metrics MTR-003). It reads the files
// as a set, so that a report whose files are out of order or twice fails the
// scenario of the shape and not this one, and it checks nothing when the
// result is not a completed report, which the scenario of the shape reports.
func checkFilesMeasured(t T, w *metricsWorld, _ *outcome, r *metricsv1alpha1.Report) {
	t.Helper()
	if r == nil {
		return
	}
	got := slices.Compact(slices.Sorted(slices.Values(r.GetFiles())))
	if !slices.Equal(got, w.a.Measured) {
		t.Errorf("the report lists the files %q, want exactly the files the adapter says it measures, %q", got, w.a.Measured)
	}
}
