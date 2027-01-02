// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/kernel/firstworkflow"
	"form31.dev/form31/internal/kernel/workflow"
)

// metricsOwnSet is set.txtpb of a project's own set whose profile own checks
// the metric function.parameters at 7.
func metricsOwnSet(t *testing.T) string {
	t.Helper()
	version, digest := publicPin(t)
	return fmt.Sprintf(`name: "own"
version: "0.1.0"
public { name: "public" version: %q digest: %q }
profiles {
  key: "own"
  value {
    metric_thresholds { key: "function.parameters" value: 7 }
  }
}
`, version, digest)
}

// metricsLevelThroughALock returns the configuration file and the level of a
// project whose lock chooses a profile that sets the threshold
// function.parameters 7, with the check programs of programs.
func metricsLevelThroughALock(t *testing.T, programs string) (*config, controlplane.Config) {
	t.Helper()
	c := newLevelClone(t)
	set := metricsOwnSet(t)
	c.write("policy/own/set.txtpb", set)
	c.write("form31.lock.txtpb", levelLock(t, set))
	c.commit()
	c.write("form31.txtpb", levelConfig("policy_lock: \"form31.lock.txtpb\"\n"+programs+"\n"))
	return readLevel(t, c)
}

// metricsLevelThroughSettings returns the configuration and the level of a
// project that names no lock and sets thresholds in its settings section.
func metricsLevelThroughSettings(t *testing.T, settings, programs string) (*config, controlplane.Config) {
	t.Helper()
	c := newLevelClone(t)
	c.write("form31.txtpb", levelConfig(settings+"\n"+programs+"\n"))
	return readLevel(t, c)
}

// readLevel reads the configuration file of c and its level.
func readLevel(t *testing.T, c *levelClone) (*config, controlplane.Config) {
	t.Helper()
	cfg, err := readConfig(c.config)
	if err != nil {
		t.Fatal(err)
	}
	level, err := cfg.plane(t.Context(), plainClone(c.dir))
	if err != nil {
		t.Fatal(err)
	}
	return cfg, level
}

// metricsProgram is a check program entry for the component metrics.
var metricsProgram = programText("metrics", `executable: "/opt/adapter-metrics" sha256: "`+validSHA+`"`)

const refusal = "name a metrics adapter under `checks` for `metrics` or remove the thresholds"

// Verifies: MTR-005
func TestALevelWithAThresholdAndNoMetricsProgramIsRefused(t *testing.T) {
	t.Parallel()
	wf, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	levels := map[string]func(t *testing.T, programs string) (*config, controlplane.Config){
		"a lock": metricsLevelThroughALock,
		"the settings section": func(t *testing.T, programs string) (*config, controlplane.Config) {
			return metricsLevelThroughSettings(t, `settings { metric_thresholds { key: "function.parameters" value: 7 } }`, programs)
		},
	}
	for name, load := range levels {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cfg, level := load(t, builtInPrograms)
			if got := level.Settings.MetricThresholds; !maps.Equal(got, map[string]int64{"function.parameters": 7}) {
				t.Fatalf("the level's thresholds are %v, want function.parameters 7", got)
			}
			err := checkPrograms(cfg, wf, level.Settings.MetricThresholds)
			if err == nil || !strings.Contains(err.Error(), refusal) || strings.Contains(err.Error(), `"spec"`) || strings.Contains(err.Error(), `"checks"`) {
				t.Errorf("checkPrograms with a threshold and no program for metrics = %v, want a refusal that says %q", err, refusal)
			}
			// The same level with a program for metrics is accepted.
			cfg, level = load(t, builtInPrograms+" "+metricsProgram)
			if err := checkPrograms(cfg, wf, level.Settings.MetricThresholds); err != nil {
				t.Errorf("checkPrograms with a threshold and a program for metrics = %v, want none", err)
			}
		})
	}
}

// Verifies: MTR-005
func TestALevelWithNoThresholdNeedsNoMetricsProgram(t *testing.T) {
	t.Parallel()
	wf, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg, level := metricsLevelThroughSettings(t, `settings { parallelism: 1 }`, builtInPrograms)
	if len(level.Settings.MetricThresholds) != 0 {
		t.Fatalf("the level's thresholds are %v, want none", level.Settings.MetricThresholds)
	}
	if err := checkPrograms(cfg, wf, level.Settings.MetricThresholds); err != nil {
		t.Errorf("checkPrograms with no threshold and no program for metrics = %v, want none", err)
	}
	// A program for a check that the level does not need is accepted.
	cfg, level = metricsLevelThroughSettings(t, `settings { parallelism: 1 }`, builtInPrograms+" "+metricsProgram)
	if err := checkPrograms(cfg, wf, level.Settings.MetricThresholds); err != nil {
		t.Errorf("checkPrograms with no threshold and a program for metrics = %v, want none", err)
	}
}

// Verifies: MTR-005
func TestAnotherMissingProgramIsStillNamedWhenTheLevelHasNoThreshold(t *testing.T) {
	t.Parallel()
	wf, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg, level := metricsLevelThroughSettings(t, `settings { parallelism: 1 }`, programText("checks", `executable: "/opt/form31-checks" sha256: "`+validSHA+`"`))
	err = checkPrograms(cfg, wf, level.Settings.MetricThresholds)
	if err == nil || !strings.Contains(err.Error(), `"spec"`) || strings.Contains(err.Error(), `"metrics"`) {
		t.Errorf("checkPrograms with no program for spec = %v, want an error that names spec alone", err)
	}
}

// Verifies: MTR-004
func TestAThresholdOfTheSettingsSectionThatCannotHoldIsRefused(t *testing.T) {
	t.Parallel()
	c := newLevelClone(t)
	c.write("form31.txtpb", levelConfig(`settings { metric_thresholds { key: "function.parameters" value: -1 } }
`))
	cfg, err := readConfig(c.config)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.plane(t.Context(), plainClone(c.dir)); err == nil || !strings.Contains(err.Error(), "function.parameters") || !strings.Contains(err.Error(), "below 0") {
		t.Errorf("the level of a settings section with a threshold of -1 = %v, want a refusal that names the metric and says below 0", err)
	}
}

// measured adds plan-a and has a measurement of it, plan-a/1, a check of the
// component metrics with the thresholds in its document, claimed and reported
// as succeeded with the output.
func (p *form31) measured(thresholds map[string]int64, output string) {
	p.t.Helper()
	addPlanA(p)
	data, err := events.InvocationRequested(casePlan, &runnerv1alpha1.Invocation{
		Invocation: casePlan + "/1", IdempotencyKey: casePlan + "/1", Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:        &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "metrics", Version: "1"},
		Input:            &harnessv1alpha1.Input{Repo: "case", Tree: "tree-1", BaseTree: "tree-0", Task: "measure"},
		OutputMessage:    "form31.metrics.v1alpha1.Report",
		MetricThresholds: thresholds,
	})
	if err != nil {
		p.t.Fatal(err)
	}
	e, err := events.New(data, events.Attributes{ID: "request-1", Source: "/kernel", Subject: casePlan, Tenant: embeddedlog.Tenant})
	if err != nil {
		p.t.Fatal(err)
	}
	if _, err := p.kernelClient.Append(p.t.Context(), &controlplanev1alpha1.AppendRequest{Events: []*cloudeventsv1.CloudEvent{e}}); err != nil {
		p.t.Fatal(err)
	}
	p.claim()
	p.report(&eventsv1alpha1.InvocationResult{Invocation: casePlan + "/1", Usage: underCaps, Output: output},
		eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, p.claims[casePlan+"/1"].GetLeaseNumber())
}

// reportOfValues is the report of the tree tree-1 whose one unit has the
// values cyclomatic and params.
func reportOfValues(cyclomatic, params string) string {
	return `{"tree":"tree-1","adapter":"lizard","adapterVersion":"1","files":["src/a.go"],"units":[` +
		`{"file":"src/a.go","line":3,"name":"Run","values":{"function.cyclomatic_complexity":` + cyclomatic + `,"function.parameters":` + params + `}}]}`
}

// warnings returns the number of warning.raised events in the log.
func (p *form31) warnings() int {
	p.t.Helper()
	return len(p.warnedGates())
}

// TestTheBudgetsGateHoldsAtTheDefaultLevelOfAProject: at the level that a lock
// gives, which chooses the public set's profile default, a measurement request
// and result in the log with every unit under the thresholds decide the budgets
// gate allowed by gate.budgets, and with a unit at function.parameters 9 allowed
// by gate.warn with a warning (code-metrics MTR-010).
//
// Verifies: MTR-010
func TestTheBudgetsGateHoldsAtTheDefaultLevelOfAProject(t *testing.T) {
	t.Parallel()
	level := publicDefaultLevel(t)
	if want := map[string]int64{"function.cyclomatic_complexity": 15, "function.parameters": 7}; !maps.Equal(level.Settings.MetricThresholds, want) {
		t.Fatalf("the level's thresholds are %v, want %v", level.Settings.MetricThresholds, want)
	}
	for _, c := range []struct {
		name     string
		report   string
		by       string
		warnings int
	}{
		{"every unit under the thresholds", reportOfValues("15", "7"), "gate.budgets", 0},
		{"a unit at function.parameters 9", reportOfValues("3", "9"), "gate.warn", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := newForm31(t, nil, caseSettings{}, nil, 0)
			p.level = &level
			p.startPlane()
			p.measured(level.Settings.MetricThresholds, c.report)
			got := p.decide("budgets")
			// The warn response also permits a tree that passes, so the gate's own
			// policy is among the policies that decide it; a tree that is over a
			// threshold passes by gate.warn alone, which raises the warning.
			alone := c.warnings > 0
			if got.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_ALLOW || !slices.Contains(got.GetDeterminingPolicies(), c.by) ||
				alone != (len(got.GetDeterminingPolicies()) == 1) {
				t.Errorf("budgets: outcome %v by %q, want an allow by %s (alone: %v)", got.GetOutcome(), got.GetDeterminingPolicies(), c.by, alone)
			}
			if n := p.warnings(); n != c.warnings {
				t.Errorf("the log has %d warnings, want %d", n, c.warnings)
			}
		})
	}
}

// TestTheBudgetsGateHoldsAtTheOwnLevelOfTheRepository: at the level of the
// repository's own .form31/form31.txtpb, which checks the two metrics of the first
// metrics adapter, a measurement with every unit at the level's thresholds
// decides the budgets gate allowed by gate.budgets, and one with a unit one
// over the threshold of either metric denied, with no warning: the own level
// enforces (code-metrics MTR-010).
//
// Verifies: MTR-010
func TestTheBudgetsGateHoldsAtTheOwnLevelOfTheRepository(t *testing.T) {
	t.Parallel()
	level := ownLevel(t)
	thresholds := level.Settings.MetricThresholds
	cyclomatic, params := thresholds["function.cyclomatic_complexity"], thresholds["function.parameters"]
	if len(thresholds) != 2 || cyclomatic <= 0 || params <= 0 {
		t.Fatalf("the own level's thresholds are %v, want function.cyclomatic_complexity and function.parameters", thresholds)
	}
	value := func(n int64) string { return strconv.FormatInt(n, 10) }
	type budgetsCase struct {
		name    string
		report  string
		outcome eventsv1alpha1.DecisionMade_Outcome
	}
	cases := []budgetsCase{{"every unit at the thresholds", reportOfValues(value(cyclomatic), value(params)), eventsv1alpha1.DecisionMade_OUTCOME_ALLOW}}
	for _, metric := range slices.Sorted(maps.Keys(thresholds)) {
		over := map[string]int64{"function.cyclomatic_complexity": cyclomatic, "function.parameters": params}
		over[metric]++
		cases = append(cases, budgetsCase{"a unit one over " + metric,
			reportOfValues(value(over["function.cyclomatic_complexity"]), value(over["function.parameters"])), eventsv1alpha1.DecisionMade_OUTCOME_DENY})
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := newForm31(t, nil, caseSettings{}, nil, 0)
			p.level = &level
			p.startPlane()
			p.measured(thresholds, c.report)
			got := p.decide("budgets")
			if got.GetOutcome() != c.outcome {
				t.Errorf("budgets: outcome %v by %q, want %v", got.GetOutcome(), got.GetDeterminingPolicies(), c.outcome)
			}
			if c.outcome == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW && !slices.Equal(got.GetDeterminingPolicies(), []string{"gate.budgets"}) {
				t.Errorf("budgets: allowed by %q, want gate.budgets alone", got.GetDeterminingPolicies())
			}
			if n := p.warnings(); n != 0 {
				t.Errorf("the log has %d warnings, want none", n)
			}
		})
	}
}

// TestForm31RunRefusesAThresholdWithNoMetricsProgramBeforeTheLogOpens: f31 run
// with a level that sets a threshold, the first workflow and no program for
// metrics stops with the refusal and opens no log (code-metrics MTR-005).
//
// Verifies: MTR-005
func TestForm31RunRefusesAThresholdWithNoMetricsProgramBeforeTheLogOpens(t *testing.T) {
	t.Parallel()
	first, err := filepath.Abs(filepath.Join("..", "..", "internal", "kernel", "firstworkflow", "workflow.txtpb"))
	if err != nil {
		t.Fatal(err)
	}
	c := newLevelClone(t)
	// The first workflow, and every model role on the adapter a, so that the
	// level's thresholds are the first thing f31 run refuses.
	config := levelConfig(`settings { metric_thresholds { key: "function.parameters" value: 7 } }` + "\n" + builtInPrograms + "\n")
	config = strings.Replace(config, `workflow: "workflow.txtpb"`, `workflow: "`+first+`"`, 1)
	config = strings.Replace(config, "models {", `models {
  default_role { adapter: "a" model: "m" }`, 1)
	config += forgeSection(t)
	c.write("form31.txtpb", config)
	err = runEmbedded(t.Context(), environmentOf(t), c.dir, c.config, io.Discard)
	if err == nil || !strings.Contains(err.Error(), refusal) {
		t.Fatalf("f31 run = %v, want the refusal %q", err, refusal)
	}
	dir, err := embeddedlog.DirOf(t.Context(), c.dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("f31 run made %s before it refused the level (stat: %v)", dir, err)
	}
}

// firstWorkflowWith loads the first workflow with the first n places of each
// old text of its file, or all of them when n is -1, replaced by the new text
// that follows it in pairs.
func firstWorkflowWith(t *testing.T, n int, pairs ...string) *workflow.Workflow {
	t.Helper()
	files := os.DirFS(filepath.Join("..", "..", "internal", "kernel", "firstworkflow"))
	b, err := fs.ReadFile(files, "workflow.txtpb")
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for i := 0; i+1 < len(pairs); i += 2 {
		if !strings.Contains(text, pairs[i]) {
			t.Fatalf("the first workflow has no %q", pairs[i])
		}
		text = strings.Replace(text, pairs[i], pairs[i+1], n)
	}
	wf, err := workflow.Load(overlayFS{FS: files, name: "workflow.txtpb", data: []byte(text)}, "workflow.txtpb")
	if err != nil {
		t.Fatal(err)
	}
	return wf
}

// overlayFS is FS with the file name holding data.
type overlayFS struct {
	fs.FS
	name string
	data []byte
}

func (o overlayFS) Open(name string) (fs.File, error) {
	if name == o.name {
		return fstest.MapFS{name: &fstest.MapFile{Data: o.data}}.Open(name)
	}
	return o.FS.Open(name)
}

// Verifies: MTR-005
func TestACheckNamedMetricsWithoutTheFlagNeedsAProgramLikeAnyOther(t *testing.T) {
	t.Parallel()
	wf := firstWorkflowWith(t, -1, "    metric_thresholds: true\n", "")
	cfg, level := metricsLevelThroughSettings(t, `settings { parallelism: 1 }`, builtInPrograms)
	err := checkPrograms(cfg, wf, level.Settings.MetricThresholds)
	if err == nil || !strings.Contains(err.Error(), `"metrics"`) || !strings.Contains(err.Error(), "0272") {
		t.Errorf("checkPrograms with a check metrics that does not set metric_thresholds and no program for it = %v, want the refusal of decision 0272 that names metrics", err)
	}
}

// Verifies: MTR-005
func TestTheFlagExemptsAMeasuringCheckOfAnotherName(t *testing.T) {
	t.Parallel()
	wf := firstWorkflowWith(t, -1, `component: "metrics"`, `component: "measure"`)
	cfg, level := metricsLevelThroughSettings(t, `settings { parallelism: 1 }`, builtInPrograms)
	if err := checkPrograms(cfg, wf, level.Settings.MetricThresholds); err != nil {
		t.Errorf("checkPrograms with a measuring check measure, no threshold and no program for it = %v, want none", err)
	}
	cfg, level = metricsLevelThroughSettings(t, `settings { metric_thresholds { key: "function.parameters" value: 7 } }`, builtInPrograms)
	err := checkPrograms(cfg, wf, level.Settings.MetricThresholds)
	if err == nil || !strings.Contains(err.Error(), `component "measure"`) || !strings.Contains(err.Error(), "MTR-005") || strings.Contains(err.Error(), "0272") {
		t.Errorf("checkPrograms with a measuring check measure, a threshold and no program for it = %v, want the refusal of MTR-005 that names measure", err)
	}
}

// Verifies: MTR-005
func TestACheckThatOneStateStartsWithoutTheFlagNeedsAProgram(t *testing.T) {
	t.Parallel()
	wf := firstWorkflowWith(t, 1, "    metric_thresholds: true\n", "")
	cfg, level := metricsLevelThroughSettings(t, `settings { parallelism: 1 }`, builtInPrograms)
	err := checkPrograms(cfg, wf, level.Settings.MetricThresholds)
	if err == nil || !strings.Contains(err.Error(), `"metrics"`) || !strings.Contains(err.Error(), "0272") {
		t.Errorf("checkPrograms with a check metrics that one state starts without metric_thresholds and no program for it = %v, want the refusal of decision 0272 that names metrics", err)
	}
}

// TestTheOwnConfigurationNamesAProgramForItsThresholds: with the first
// workflow, whose budgets states measure the code, the thresholds of Form 31's
// own level are met by the metrics program that .form31/form31.txtpb names, and
// the file without it is refused (code-metrics MTR-005).
//
// Verifies: MTR-005
func TestTheOwnConfigurationNamesAProgramForItsThresholds(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatal(err)
	}
	wf, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	thresholds := ownLevel(t).Settings.MetricThresholds
	// The own file names no program for the other checks of the first
	// workflow, which Form 31's own workflows do not start, so only the refusal
	// of MTR-005 is looked for.
	if err := checkPrograms(cfg, wf, thresholds); err != nil && strings.Contains(err.Error(), "MTR-005") {
		t.Errorf("checkPrograms = %v, want no refusal of MTR-005", err)
	}
	if _, ok := cfg.file.GetChecks()["metrics"]; !ok {
		t.Fatal("the own file names no program for metrics")
	}
	delete(cfg.file.Checks, "metrics")
	if err := checkPrograms(cfg, wf, thresholds); err == nil || !strings.Contains(err.Error(), "MTR-005") {
		t.Errorf("checkPrograms without the metrics program = %v, want the refusal of MTR-005", err)
	}
}
