// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"

	"form31.dev/form31/api/events"
)

// The plans of the shown runs on a sign-in. Both implement the archived
// plan in .form31/plan.md of the trunk.
const (
	// signInCountedPlan is the plan that runs to done, whose usage the
	// runner counts from the figures that the adapter passes.
	signInCountedPlan = "counted-by-the-runner"
	// signInCappedPlan is the plan whose agent run has the small token cap
	// shownTokenCap.
	signInCappedPlan = "capped-by-the-runner"
)

// TestShownRunsOnASignIn runs the real harness that FORM31_SHOWN_HARNESS
// names on the person's own sign-in, in the direct mode: no gateway is in
// the path, the harness talks to the provider itself, and the runner
// counts, prices and caps the usage figures that the adapter passes
// (decisions 0240 and 0241). The first plan runs to done, and its
// invocation.result holds the runner's count. The second plan's agent run
// has a small token cap: the runner stops the run once the figures reach
// it, which for Claude Code is during the run and for codex, which reports
// its usage once per run, when the run ends (decision 0243); the run
// reports cap_reached and the plan escalates. f31 log prints each
// invocation's log, with the harness's version.
//
// It is skipped when FORM31_SHOWN_API_KEY_ENV names a key, because then the
// adapter is in the API key mode and TestShownRunsThroughTheGateway runs.
//
// It runs alone, not in parallel: it sets TMPDIR and PATH for the form31
// commands it starts, which the shown runs read from the process
// environment, and it runs real harnesses, so it is not run with other tests
// (decision 0587).
func TestShownRunsOnASignIn(t *testing.T) {
	if key := os.Getenv(envProviderVariable); key != "" {
		t.Skipf("%s names the key %s, so the adapter is in the API key mode, which TestShownRunsThroughTheGateway shows", envProviderVariable, key)
	}
	h, err := shownHarnessOf(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	clone, plan, adapter := shownSetup(t)
	s := prepareCommands(t, clone, plan, adapter)
	s.writeCappedConfig()
	ctx := t.Context()

	s.form31(exec.CommandContext(ctx, "f31", "add", "--config", "../form31.txtpb", "--track", "counted", signInCountedPlan))
	first := s.start(exec.CommandContext(ctx, "f31", "run", "--config", "../form31.txtpb"))
	s.waitCountedDone(first, signInCountedPlan)
	s.form31(exec.CommandContext(ctx, "f31", "status"))
	if err := s.stop(first, syscall.SIGINT); err != nil {
		t.Errorf("f31 run exited with %v after SIGINT, want status 0", err)
	}
	t.Logf("the output of the first f31 run:\n%s", first.out.String())
	countedLog := s.form31(exec.CommandContext(ctx, "f31", "log", "--config", "../form31.txtpb", signInCountedPlan+"/1"))
	if !strings.Contains(countedLog, h.process+" --version: ") {
		t.Errorf("f31 log of %s/1 does not name the version of %s", signInCountedPlan, h.process)
	}

	s.form31(exec.CommandContext(ctx, "f31", "add", "--config", cappedConfig, "--track", "capped", signInCappedPlan))
	second := s.start(exec.CommandContext(ctx, "f31", "run", "--config", cappedConfig))
	s.waitLog(second, runTimeout, "escalation.raised of the second plan", ofTypeFor(events.TypeEscalationRaised, signInCappedPlan))
	s.form31(exec.CommandContext(ctx, "f31", "status"))
	s.form31(exec.CommandContext(ctx, "f31", "log", signInCappedPlan+"/1"))
	if err := s.stop(second, syscall.SIGINT); err != nil {
		t.Errorf("f31 run exited with %v after SIGINT, want status 0", err)
	}
	t.Logf("the output of the second f31 run:\n%s", second.out.String())

	evs := readLog(t, s.run)
	showLog(t, "shown runs on a sign-in", s.run)
	checkCounted(t, evs, signInCountedPlan)
	checkCapped(t, evs, signInCappedPlan)
	showChange(t, s.run, evs, signInCountedPlan+"/1")
}
