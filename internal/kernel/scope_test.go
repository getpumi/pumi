// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
)

// scopeHeading is the heading of the section that the scope gate's findings
// give an implementing task.
const scopeHeading = "## The scope gate's findings"

// declaredOf returns the declared paths that the next check of state is given.
func declaredOf(t *testing.T, k *kernel, r *planRun, state string) []string {
	t.Helper()
	return documentOfState(t, k, r, state).GetInput().GetProjectChecks().GetDeclaredPaths()
}

// Verifies: SCP-003
func TestTheCheckGetsTheDeclaredPathsOfTheLastPlanningOutput(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, basicsProject(0), treeFiles{})
	if got := declaredOf(t, k, r, "checking"); len(got) != 0 {
		t.Errorf("before any planning output the check's declared paths are %q, want none", got)
	}
	evs := succeeded(t, k, r, "planning", `{"plan":"p","declaredPaths":["internal/**","go.mod"]}`, "")
	if got, want := declaredOf(t, k, r, "checking"), []string{"internal/**", "go.mod"}; !slices.Equal(got, want) {
		t.Errorf("after planning the check's declared paths are %q, want %q", got, want)
	}
	// The same after a restart, which follows the same events again.
	k2, r2 := firstWorkflowKernel(t, basicsProject(0), treeFiles{})
	for _, e := range evs {
		if err := k2.follow(e); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := declaredOf(t, k2, r2, "checking"), []string{"internal/**", "go.mod"}; !slices.Equal(got, want) {
		t.Errorf("after a restart the check's declared paths are %q, want %q", got, want)
	}
	// Planning ran again: only the later output counts.
	succeeded(t, k, r, "planning", `{"plan":"p","declaredPaths":["cmd/**"]}`, "")
	if got, want := declaredOf(t, k, r, "checking"), []string{"cmd/**"}; !slices.Equal(got, want) {
		t.Errorf("after planning again the check's declared paths are %q, want %q", got, want)
	}
}

// Verifies: SCP-003
func TestEveryCheckThatAsksForTheProjectChecksGetsTheDeclaredPaths(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, basicsProject(0), treeFiles{})
	succeeded(t, k, r, "planning", `{"plan":"p","declaredPaths":["internal/**"]}`, "")
	for _, state := range []string{"checking", "archived-checking"} {
		if got := declaredOf(t, k, r, state); !slices.Equal(got, []string{"internal/**"}) {
			t.Errorf("the declared paths of %s are %q, want internal/**", state, got)
		}
	}
}

// scopeDecided returns the entry of a decision of the scope gate for p1, which
// allows the plan's tree when allow is true and denies it otherwise, and lets
// the kernel index it.
func scopeDecided(t *testing.T, k *kernel, allow bool) *controlplanev1alpha1.Entry {
	t.Helper()
	return scopeDecidedFor(t, k, "p1", allow)
}

// scopeDecidedFor is scopeDecided for the plan plan.
func scopeDecidedFor(t *testing.T, k *kernel, plan string, allow bool) *controlplanev1alpha1.Entry {
	t.Helper()
	return gateDecidedFor(t, k, "scope", plan, allow)
}

// gateDecidedFor returns the entry of a decision of the gate's action for plan,
// which allows when allow is true and denies otherwise, and lets the kernel
// index it.
func gateDecidedFor(t *testing.T, k *kernel, action, plan string, allow bool) *controlplanev1alpha1.Entry {
	t.Helper()
	outcome := eventsv1alpha1.DecisionMade_OUTCOME_DENY
	if allow {
		outcome = eventsv1alpha1.DecisionMade_OUTCOME_ALLOW
	}
	id := fmt.Sprintf("%s-decision-%d", action, len(k.positionOf))
	e, err := events.New(&eventsv1alpha1.DecisionMade{Outcome: outcome, Action: action, Plan: plan},
		events.Attributes{ID: id, Source: "/controlplane", Subject: plan, Tenant: "kernel", Cause: "result-" + id})
	if err != nil {
		t.Fatal(err)
	}
	entry := &controlplanev1alpha1.Entry{Event: e, Position: uint64(2000 + len(k.positionOf))}
	k.index(entry)
	return entry
}

// outsideOutput is the checking output of the input tree that reports the
// paths outside the plan.
func outsideOutput(paths string) string {
	return `{"verifyPassed":{"tree":"` + inputTree + `","gateVersion":"v1","value":true},` +
		`"pathsProtected":{"baseTree":"b","headTree":"` + inputTree + `"},` +
		`"pathsOutside":{"plan":"p1","baseTree":"b","headTree":"` + inputTree + `","value":[` + paths + `]}}`
}

// Verifies: SCP-006
func TestImplementingAfterTheScopeGateDeniedGetsThePathsOutside(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, basicsProject(0), treeFiles{})
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, scopeHeading) {
		t.Errorf("the first implementing task holds the scope gate's findings:\n%s", got)
	}
	result(t, k, r, "checking", outsideOutput(`"Makefile","cmd/x.go"`))
	scopeDecided(t, k, false)
	want := strings.Join([]string{
		"",
		"## The scope gate's findings",
		"",
		"The scope gate failed the tree as the last implementing run left it: it changed paths outside the plan's declared paths. Undo each change to a path outside them, then report the change again; if the plan needs one of these changes, stop with the question in the output's `stop.question` instead (decision 0631):",
		"",
		"- `Makefile`",
		"- `cmd/x.go`",
		"",
	}, "\n")
	if got := taskOfState(t, k, r, "implementing"); !strings.Contains(got, want) {
		t.Errorf("the implementing task after the scope gate denied =\n%s\nwant it to hold\n%s", got, want)
	}
	for _, state := range []string{"planning", "plan-review", "conformance-audit", "second-opinion"} {
		if got := taskOfState(t, k, r, state); strings.Contains(got, scopeHeading) {
			t.Errorf("the task of %s holds the scope gate's findings:\n%s", state, got)
		}
	}
	// A later check that reports no path outside, and a decision that allows.
	result(t, k, r, "checking", outsideOutput(""))
	scopeDecided(t, k, true)
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, scopeHeading) {
		t.Errorf("the implementing task after the scope gate allowed holds its findings:\n%s", got)
	}
}

// Verifies: SCP-006
func TestAScopeDenialWithNoPathsGivenSaysNoneWasGiven(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, basicsProject(0), treeFiles{})
	result(t, k, r, "checking", `{"verifyPassed":{"tree":"`+inputTree+`","gateVersion":"v1","value":true}}`)
	scopeDecided(t, k, false)
	if got := taskOfState(t, k, r, "implementing"); !strings.Contains(got, scopeHeading+"\n") || !strings.Contains(got, "\n- none given\n") {
		t.Errorf("the implementing task after a scope denial with no paths =\n%s\nwant the section with none given", got)
	}
}

// Verifies: SCP-006
func TestTheScopeDenialIsFoundAgainAfterARestart(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, basicsProject(0), treeFiles{})
	evs := succeeded(t, k, r, "checking", outsideOutput(`"Makefile"`), "")
	denial := scopeDecided(t, k, false)
	k2, r2 := firstWorkflowKernel(t, basicsProject(0), treeFiles{})
	for _, e := range evs {
		if err := k2.follow(e); err != nil {
			t.Fatal(err)
		}
	}
	k2.index(denial)
	if got := taskOfState(t, k2, r2, "implementing"); !strings.Contains(got, scopeHeading+"\n") || !strings.Contains(got, "\n- `Makefile`\n") {
		t.Errorf("after a restart the implementing task =\n%s\nwant the scope gate's findings naming Makefile", got)
	}
}

// Verifies: SCP-006
func TestAnotherPlansScopeDenialGivesThePlanNoScopeFindings(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, basicsProject(0), treeFiles{})
	result(t, k, r, "checking", outsideOutput(`"Makefile"`))
	scopeDecidedFor(t, k, "p2", false)
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, scopeHeading) {
		t.Errorf("the implementing task of p1 after a scope denial of p2 holds the scope gate's findings:\n%s", got)
	}
}

// Verifies: SCP-006
func TestAPlanningOutputAfterTheScopeGateDeniedDropsItsFindings(t *testing.T) {
	t.Parallel()
	// After a replan answer (decision 0632) the planner may declare the paths
	// that the scope gate found outside, so the next implementing run is not
	// told to undo them: the next check decides the scope again.
	k, r := firstWorkflowKernel(t, basicsProject(0), treeFiles{})
	result(t, k, r, "checking", outsideOutput(`"Makefile"`))
	scopeDecided(t, k, false)
	if got := taskOfState(t, k, r, "implementing"); !strings.Contains(got, scopeHeading) {
		t.Fatalf("the implementing task after the scope gate denied holds no findings:\n%s", got)
	}
	succeeded(t, k, r, "planning", `{"plan":"p","declaredPaths":["internal/**","Makefile"]}`, "")
	if got := taskOfState(t, k, r, "implementing"); strings.Contains(got, scopeHeading) {
		t.Errorf("the implementing task after planning again holds the scope gate's findings:\n%s", got)
	}
	// The next check finds a path outside the new declared paths, and the
	// scope gate denies again: its findings are back.
	result(t, k, r, "checking", outsideOutput(`"cmd/x.go"`))
	scopeDecided(t, k, false)
	checkTask(t, taskOfState(t, k, r, "implementing"), scopeHeading, "- `cmd/x.go`")
}
