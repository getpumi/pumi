// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"form31.dev/form31/api/events"
	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/kernel/workflow"
)

// budgetsHeading is the heading of the section that the budgets gate's
// findings give an implementing task.
const budgetsHeading = "## The budgets gate's findings"

// levelThresholds are the thresholds of the level that these tests run at.
var levelThresholds = map[string]int64{"function.parameters": 7}

// metricsKernel returns a kernel of the first workflow for the project of the
// archive step after the conformance audit, whose level has thresholds, with
// the client c.
func metricsKernel(t *testing.T, c *scriptClient, thresholds map[string]int64) (*kernel, *planRun) {
	t.Helper()
	k, r := firstWorkflowKernel(t, basicsProject(configv1alpha1.Project_ARCHIVE_STEP_AFTER_CONFORMANCE), treeFiles{})
	k.cfg.Client = c
	k.cfg.MetricThresholds = thresholds
	return k, r
}

// Verifies: MTR-006
func TestTheBudgetsStatesRequestACheckOfTheMetricsProgramWithTheThresholds(t *testing.T) {
	t.Parallel()
	k, r := metricsKernel(t, &scriptClient{}, levelThresholds)
	for _, state := range []string{"budgets", "archived-budgets"} {
		doc := documentOfState(t, k, r, state)
		if doc.GetComponent().GetName() != "metrics" || doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_CHECK {
			t.Errorf("the request of %s is for %v, want a check of the component metrics", state, doc.GetComponent())
		}
		if doc.GetOutputMessage() != "form31.metrics.v1alpha1.Report" || doc.GetInput().GetTree() != inputTree {
			t.Errorf("the request of %s has the output %q and the tree %q, want the report and the plan's tree", state, doc.GetOutputMessage(), doc.GetInput().GetTree())
		}
		if !maps.Equal(doc.GetMetricThresholds(), levelThresholds) {
			t.Errorf("the request of %s has the thresholds %v, want %v", state, doc.GetMetricThresholds(), levelThresholds)
		}
	}
}

// The thresholds that the kernel gives an invocation are a copy: a change to
// them does not reach the configuration. The test calls thresholdsOf itself,
// because a request's document goes through the event's encoding, which
// copies the map whatever thresholdsOf does.
func TestTheThresholdsOfAnInvocationAreACopy(t *testing.T) {
	t.Parallel()
	k, _ := metricsKernel(t, &scriptClient{}, map[string]int64{"function.parameters": 7})
	got := k.thresholdsOf(k.states["budgets"].GetInvoke())
	got["function.parameters"] = 99
	if k.cfg.MetricThresholds["function.parameters"] != 7 {
		t.Error("thresholdsOf shares the thresholds map with the configuration")
	}
}

// Verifies: MTR-006
func TestNoOtherStateGivesTheThresholdsToItsInvocation(t *testing.T) {
	t.Parallel()
	k, r := metricsKernel(t, &scriptClient{}, levelThresholds)
	for _, s := range k.cfg.Workflow.Definition().GetStates() {
		if s.GetInvoke().GetKind() != workflowv1alpha1.Invoke_KIND_CHECK || s.GetInvoke().GetMetricThresholds() {
			continue
		}
		if got := documentOfState(t, k, r, s.GetName()).GetMetricThresholds(); len(got) != 0 {
			t.Errorf("the request of %s has the thresholds %v, want none", s.GetName(), got)
		}
	}
}

// typesOf returns the types of the events, without their prefix.
func typesOf(evs []*cloudeventsv1.CloudEvent) []string {
	var out []string
	for _, e := range evs {
		out = append(out, strings.TrimPrefix(e.GetType(), events.TypePrefix))
	}
	return out
}

// lastFired returns the transition.fired that the client appended last.
func lastFired(t *testing.T, c *scriptClient) *cloudeventsv1.CloudEvent {
	t.Helper()
	for _, e := range slices.Backward(c.appended) {
		if e.GetType() == events.TypeTransitionFired {
			return e
		}
	}
	t.Fatal("the kernel appended no transition.fired")
	return nil
}

// enterBudgets has the plan, in the checking state checking, get the result of
// its checks and then enter the scope state, as the kernel does for each
// trigger, and returns the transition.fired that entered the budgets state,
// after the scope gate allowed. The client allows each decision.
func enterBudgets(t *testing.T, k *kernel, r *planRun, c *scriptClient, checking string) *cloudeventsv1.CloudEvent {
	t.Helper()
	r.state = checking
	evs := succeeded(t, k, r, checking, outsideOutput(""), "")
	if err := k.fireFor(t.Context(), evs[len(evs)-1]); err != nil {
		t.Fatal(err)
	}
	if err := k.fireFor(t.Context(), lastFired(t, c)); err != nil {
		t.Fatal(err)
	}
	return lastFired(t, c)
}

// budgetsStates are the budgets states and what leads to and from them.
var budgetsStates = []struct{ checking, state, next string }{
	{"checking", "budgets", "dco"},
	{"archived-checking", "archived-budgets", "archived-dco"},
}

// Verifies: MTR-006
func TestAPlanThatEntersTheBudgetsStateWithThresholdsGetsARequestAndNoDecision(t *testing.T) {
	t.Parallel()
	for _, tt := range budgetsStates {
		t.Run(tt.state, func(t *testing.T) {
			t.Parallel()
			c := &scriptClient{}
			k, r := metricsKernel(t, c, levelThresholds)
			entered := enterBudgets(t, k, r, c, tt.checking)
			want := []string{"decide:checks", "append:transition.fired", "decide:scope", "append:transition.fired", "append:invocation.requested"}
			if !slices.Equal(c.calls, want) || r.state != tt.state {
				t.Fatalf("the kernel's calls are %q and the plan is in %s, want %q and %s", c.calls, r.state, want, tt.state)
			}
			// The entry itself decides nothing: the gate waits for the result.
			if err := k.fireFor(t.Context(), entered); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(c.calls, want) {
				t.Errorf("after the entry the kernel's calls are %q, want no more than %q", c.calls, want)
			}
		})
	}
}

// Verifies: MTR-006
func TestAPlanThatEntersTheBudgetsStateWithNoThresholdStartsNoInvocationAndDecidesOnEntry(t *testing.T) {
	t.Parallel()
	for _, tt := range budgetsStates {
		t.Run(tt.state, func(t *testing.T) {
			t.Parallel()
			c := &scriptClient{}
			k, r := metricsKernel(t, c, nil)
			entered := enterBudgets(t, k, r, c, tt.checking)
			if got, want := typesOf(c.appended), []string{"transition.fired", "transition.fired"}; !slices.Equal(got, want) {
				t.Fatalf("the kernel appended %q on entering %s, want %q: no invocation of the metrics program, and the DCO check's invocation comes with the next transition", got, tt.state, want)
			}
			if err := k.fireFor(t.Context(), entered); err != nil {
				t.Fatal(err)
			}
			checkBudgetsTransition(t, c, entered, tt.state, tt.next)
			// The same trigger again moves the plan and decides nothing.
			if err := k.fireFor(t.Context(), entered); err != nil {
				t.Fatal(err)
			}
			// The transition into the DCO state also requests its check.
			if got := budgetsDecisions(c); got != 1 || len(c.appended) != 4 {
				t.Errorf("after the trigger again: %d decisions and %d events, want 1 and 4", got, len(c.appended))
			}
		})
	}
}

// checkBudgetsTransition fails the test unless the client's last appended event
// is the transition from state to next on the result, caused by entered, after
// one decision of the budgets gate.
func checkBudgetsTransition(t *testing.T, c *scriptClient, entered *cloudeventsv1.CloudEvent, state, next string) {
	t.Helper()
	var fired eventsv1alpha1.TransitionFired
	last := lastFired(t, c)
	if err := unpack(last, &fired); err != nil {
		t.Fatal(err)
	}
	if fired.GetFromState() != state || fired.GetToState() != next || fired.GetTrigger() != "result" {
		t.Errorf("the transition is %v, want %s to %s on its result", &fired, state, next)
	}
	if got := last.GetAttributes()[events.ExtensionCause].GetCeString(); got != entered.GetId() {
		t.Errorf("the transition's cause is %q, want the entry %q", got, entered.GetId())
	}
	if got := budgetsDecisions(c); got != 1 {
		t.Errorf("the budgets gate was decided %d times, want once", got)
	}
}

// budgetsDecisions returns how many times the client decided the budgets gate.
func budgetsDecisions(c *scriptClient) int {
	return len(slices.DeleteFunc(slices.Clone(c.calls), func(call string) bool { return call != "decide:budgets" }))
}

// Verifies: MTR-006
func TestARestartAfterTheBudgetsDecisionWithNoThresholdDecidesNothingAgain(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	k, r := metricsKernel(t, c, nil)
	entered := enterBudgets(t, k, r, c, "checking")
	if err := k.fireFor(t.Context(), entered); err != nil {
		t.Fatal(err)
	}
	// The log of the first run up to the decision of the budgets gate, which
	// the entry's second transition followed.
	var decision *cloudeventsv1.CloudEvent
	for _, e := range c.made {
		if e.GetAttributes()[events.ExtensionCause].GetCeString() == entered.GetId() {
			decision = e
		}
	}
	if decision == nil {
		t.Fatal("the first run made no decision caused by the entry")
	}
	c2 := &scriptClient{}
	k2, r2 := metricsKernel(t, c2, nil)
	r2.state = "budgets"
	for i, e := range []*cloudeventsv1.CloudEvent{entered, decision} {
		k2.index(&controlplanev1alpha1.Entry{Event: e, Position: uint64(i + 1)})
	}
	if err := k2.handle(t.Context(), &controlplanev1alpha1.Entry{Event: entered, Position: 1}); err != nil {
		t.Fatal(err)
	}
	if got := budgetsDecisions(c2); got != 0 {
		t.Errorf("after a restart the budgets gate was decided %d times, want none: %v", got, c2.calls)
	}
	if got, want := typesOf(c2.appended), []string{"transition.fired", "invocation.requested"}; !slices.Equal(got, want) {
		t.Fatalf("after a restart the kernel appended %q, want the transition that the log's decision allowed, with the DCO check it requests", got)
	}
	var fired eventsv1alpha1.TransitionFired
	if err := unpack(c2.appended[0], &fired); err != nil {
		t.Fatal(err)
	}
	if fired.GetFromState() != "budgets" || fired.GetToState() != "dco" {
		t.Errorf("after a restart the transition is %v, want budgets to dco", &fired)
	}
}

// reportOf returns the JSON of a metrics report of the plan's tree whose units
// have the given values of function.parameters, each as file:line:name:value.
func reportOf(units ...string) string {
	var items []string
	for _, u := range units {
		p := strings.Split(u, ":")
		items = append(items, fmt.Sprintf(`{"file":%q,"line":%s,"name":%q,"values":{"function.parameters":%s}}`, p[0], p[1], p[2], p[3]))
	}
	return `{"tree":"` + inputTree + `","adapter":"lizard","adapterVersion":"1","units":[` + strings.Join(items, ",") + `]}`
}

// budgetsDecided returns the entry of a decision of the budgets gate for plan
// that allows when allow is true and denies otherwise, and lets the kernel index
// it.
func budgetsDecided(t *testing.T, k *kernel, plan string, allow bool) *controlplanev1alpha1.Entry {
	t.Helper()
	return gateDecidedFor(t, k, "budgets", plan, allow)
}

// Verifies: MTR-009
func TestImplementingAfterTheBudgetsGateDeniedGetsTheUnitsOverTheirThresholds(t *testing.T) {
	t.Parallel()
	k, r := metricsKernel(t, &scriptClient{}, levelThresholds)
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, budgetsHeading) {
		t.Errorf("the first implementing task holds the budgets gate's findings:\n%s", got)
	}
	result(t, k, r, "budgets", reportOf("src/b.go:12:Load:8", "src/a.go:3:Run:9", "src/c.go:1:Fine:7"))
	budgetsDecided(t, k, "p1", false)
	want := strings.Join([]string{
		"",
		"## The budgets gate's findings",
		"",
		"The budgets gate failed the tree as the last implementing run left it: the metrics below are over their thresholds. Bring each value to its threshold or under, then report the change again:",
		"",
		"- `src/a.go:3` `Run`: `function.parameters` is 9, over the threshold 7",
		"- `src/b.go:12` `Load`: `function.parameters` is 8, over the threshold 7",
		"",
	}, "\n")
	got := taskOfState(t, k, r, "implementing")
	if !strings.Contains(got, want) || strings.Contains(got, "src/c.go") {
		t.Errorf("the implementing task after the budgets gate denied =\n%s\nwant it to hold\n%s\nand not name the unit that is not over its threshold", got, want)
	}
	for _, state := range []string{"planning", "plan-review", "conformance-audit", "second-opinion"} {
		if got := taskOfState(t, k, r, state); strings.Contains(got, budgetsHeading) {
			t.Errorf("the task of %s holds the budgets gate's findings:\n%s", state, got)
		}
	}
	// A later measurement under the threshold and a decision that allows.
	result(t, k, r, "budgets", reportOf("src/a.go:3:Run:2"))
	budgetsDecided(t, k, "p1", true)
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, budgetsHeading) {
		t.Errorf("the implementing task after the budgets gate allowed holds its findings:\n%s", got)
	}
}

// Verifies: MTR-009
func TestTheBudgetsFindingsNameAMetricThatNoUnitGives(t *testing.T) {
	t.Parallel()
	// The thresholds come from the measurement's document, so a level with
	// another metric and another threshold than the other tests gets them.
	k, r := metricsKernel(t, &scriptClient{}, map[string]int64{"function.cyclomatic_complexity": 15, "function.parameters": 5})
	result(t, k, r, "budgets", `{"tree":"`+inputTree+`","adapter":"lizard","adapterVersion":"1"}`)
	budgetsDecided(t, k, "p1", false)
	got := taskOfState(t, k, r, "implementing")
	for _, want := range []string{
		"- `function.cyclomatic_complexity`: the report gave no value, and its threshold is 15\n",
		"- `function.parameters`: the report gave no value, and its threshold is 5\n",
	} {
		if !strings.Contains(got, budgetsHeading+"\n") || !strings.Contains(got, want) {
			t.Errorf("the implementing task =\n%s\nwant the section with %q", got, want)
		}
	}
}

// Verifies: MTR-009
func TestABudgetsDenialWithNoMeasurementSaysNoneWasGiven(t *testing.T) {
	t.Parallel()
	k, r := metricsKernel(t, &scriptClient{}, nil)
	budgetsDecided(t, k, "p1", false)
	if got := taskOfState(t, k, r, "implementing"); !strings.Contains(got, budgetsHeading+"\n") || !strings.Contains(got, "\n- none given\n") ||
		!strings.Contains(got, "the metrics adapter did not measure the tree") || strings.Contains(got, "the metrics below are over their thresholds") {
		t.Errorf("the implementing task after a budgets denial with no measurement =\n%s\nwant the section with none given", got)
	}
}

// Verifies: MTR-009
func TestTheBudgetsDenialAndItsFindingsAreFoundAgainAfterARestart(t *testing.T) {
	t.Parallel()
	k, r := metricsKernel(t, &scriptClient{}, levelThresholds)
	evs := succeeded(t, k, r, "budgets", reportOf("src/a.go:3:Run:9"), "")
	denial := budgetsDecided(t, k, "p1", false)
	k2, r2 := metricsKernel(t, &scriptClient{}, levelThresholds)
	for _, e := range evs {
		if err := k2.follow(e); err != nil {
			t.Fatal(err)
		}
	}
	k2.index(denial)
	if got := taskOfState(t, k2, r2, "implementing"); !strings.Contains(got, budgetsHeading+"\n") || !strings.Contains(got, "- `src/a.go:3` `Run`: `function.parameters` is 9, over the threshold 7\n") {
		t.Errorf("after a restart the implementing task =\n%s\nwant the budgets gate's findings naming src/a.go", got)
	}
}

// Verifies: MTR-009
func TestAnotherPlansBudgetsDenialGivesThePlanNoBudgetsFindings(t *testing.T) {
	t.Parallel()
	k, r := metricsKernel(t, &scriptClient{}, levelThresholds)
	result(t, k, r, "budgets", reportOf("src/a.go:3:Run:9"))
	budgetsDecided(t, k, "p2", false)
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, budgetsHeading) {
		t.Errorf("the implementing task of p1 after a budgets denial of p2 holds the budgets gate's findings:\n%s", got)
	}
}

// Verifies: MTR-009
func TestABudgetsDenialOfANewerTreeListsNoUnitOfAnOlderMeasurement(t *testing.T) {
	t.Parallel()
	k, r := metricsKernel(t, &scriptClient{}, levelThresholds)
	result(t, k, r, "budgets", reportOf("src/b.go:12:Load:8"))
	budgetsDecided(t, k, "p1", false)
	// A later implementing run leaves a newer tree, which was not measured
	// before the gate denied it.
	r.head = "a-newer-tree"
	got := taskOfState(t, k, r, "implementing")
	if strings.Contains(got, "src/b.go:12") || !strings.Contains(got, "the metrics adapter did not measure the tree") {
		t.Errorf("the implementing task after a denial of an unmeasured newer tree =\n%s\nwant no unit of the older measurement", got)
	}
}

// measuringFirstWorkflow is a workflow whose initial state measures the code.
const measuringFirstWorkflow = `name: "measure-first"
version: "1"
initial: "budgets"

states {
  name: "budgets"
  gate: "budgets"
  invoke {
    role: ROLE_GATE
    kind: KIND_CHECK
    component: "metrics"
    task: "measure"
    output_message: "form31.metrics.v1alpha1.Report"
    metric_thresholds: true
  }
  transitions {
    trigger { result {} }
    target: "done"
    action: "budgets"
  }
  transitions {
    trigger { result {} }
    target: "stopped"
    action: "escalate"
  }
  transitions {
    trigger { cap_reached {} }
    target: "stopped"
    action: "escalate"
  }
  transitions {
    trigger { failed {} }
    target: "stopped"
    action: "escalate"
  }
}

states {
  name: "done"
  final {}
}

states {
  name: "stopped"
  final {}
}
`

// measuringFirstPlan returns the plan p1, added and not started, of a kernel
// of measuringFirstWorkflow whose level has thresholds, with the client c.
func measuringFirstPlan(t *testing.T, c *scriptClient, thresholds map[string]int64) *planRun {
	t.Helper()
	wf, err := workflow.Load(fstest.MapFS{"workflow.txtpb": &fstest.MapFile{Data: []byte(measuringFirstWorkflow)}}, "workflow.txtpb")
	if err != nil {
		t.Fatal(err)
	}
	k, err := newKernel(Config{
		Client: c, Workflow: wf, MetricThresholds: thresholds,
		Base: &runnerv1alpha1.Invocation{
			Component: &harnessv1alpha1.Component{Name: "scripted", Version: "1"},
			Input:     &harnessv1alpha1.Input{Repo: "case", Tree: inputTree},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	follow(t, k, &eventsv1alpha1.PlanAdded{Plan: "p1", Track: "a"}, "add-p1")
	return k.plans["p1"]
}

// Verifies: MTR-006
func TestAPlanThatStartsInAMeasuringStateWithNoThresholdStartsNoInvocationAndDecidesOnEntry(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	r := measuringFirstPlan(t, c, nil)
	if err := r.begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, want := typesOf(c.appended), []string{"transition.fired"}; !slices.Equal(got, want) {
		t.Fatalf("the kernel appended %q as the plan started, want %q: no invocation of the metrics program", got, want)
	}
	var fired eventsv1alpha1.TransitionFired
	if err := unpack(c.appended[0], &fired); err != nil {
		t.Fatal(err)
	}
	if fired.GetFromState() != "budgets" || fired.GetToState() != "done" || fired.GetTrigger() != "result" {
		t.Errorf("the transition is %v, want budgets to done on its result", &fired)
	}
	if got := budgetsDecisions(c); got != 1 {
		t.Errorf("the budgets gate was decided %d times, want once", got)
	}
}

// Verifies: MTR-006
func TestAPlanThatStartsInAMeasuringStateWithThresholdsGetsARequestAndNoDecision(t *testing.T) {
	t.Parallel()
	c := &scriptClient{}
	r := measuringFirstPlan(t, c, levelThresholds)
	if err := r.begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"append:invocation.requested"}; !slices.Equal(c.calls, want) || r.state != "budgets" {
		t.Errorf("the kernel's calls are %q and the plan is in %s, want %q and budgets", c.calls, r.state, want)
	}
}
