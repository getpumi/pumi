// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	configv1alpha1 "getpumi.dev/pumi/api/gen/pumi/config/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/kernel/refinement"
	"getpumi.dev/pumi/internal/kernel/workflow"
)

// ownConfig is the configuration file of Pumi's own runs (decisions 0290,
// 0291 and 0307), from this package's directory.
const ownConfig = "../../.pumi/pumi.txtpb"

// The workflow files of Pumi's own runs, relative to the configuration
// file's directory: one with only the spec state (decision 0288) and one
// with the spec, planning, implementing and archive states (decision 0293).
const (
	ownSpecWorkflow  = "workflows/spec/workflow.txtpb"
	ownBuildWorkflow = "workflows/build/workflow.txtpb"
)

// TestTheOwnConfigurationIsRead: the configuration file of Pumi's own runs
// passes readConfig and names the Claude Code adapter on the sign-in path,
// the OpenSpec adapter as the spec check program, the trunk main, the
// project's commands and protected paths, and the hard caps (decision
// 0291, getpumi/pumi#150).
func TestTheOwnConfigurationIsRead(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	f := cfg.file
	if f.GetTrunk() != "main" {
		t.Errorf("the trunk is %q, want main", f.GetTrunk())
	}
	if f.GetProject().GetName() != "pumi" {
		t.Errorf("the project is %q, want pumi", f.GetProject().GetName())
	}
	if len(f.GetProject().GetCheckCommands()) == 0 {
		t.Error("the project names no check commands")
	}
	if len(f.GetProject().GetProtectedPaths()) == 0 {
		t.Error("the project names no protected paths")
	}
	if h := f.GetHardCaps(); h.GetTokens() <= 0 || h.GetCostMicrodollars() <= 0 || h.GetSeconds() <= 0 {
		t.Errorf("the hard caps are %v, want a limit on tokens, cost and time", h)
	}
	a, ok := f.GetModels().GetAdapters()["claude-code"]
	if !ok || a.GetCredentialMode() != configv1alpha1.Adapter_CREDENTIAL_MODE_SIGN_IN {
		t.Errorf("the adapter claude-code is %v, want it on the sign-in path", a)
	}
	for _, role := range []string{"planner", "implementer"} {
		if r := f.GetModels().GetRoles()[role]; r.GetAdapter() != "claude-code" {
			t.Errorf("the model role %s is %v, want it on claude-code", role, r)
		}
	}
	if c, ok := f.GetChecks()["spec"]; !ok || filepath.Base(c.GetExecutable()) != "adapter-openspec" {
		t.Errorf("the spec check program is %v, want the OpenSpec adapter", c)
	}
}

// TestTheOwnConfigurationKeepsItsSettings: Pumi's own configuration file
// names no lock, so pumi takes maxAttempts and parallelism from its
// settings section and decides with the public set's policies.
//
// Verifies: LVL-010
func TestTheOwnConfigurationKeepsItsSettings(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatal(err)
	}
	level, err := cfg.level(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := level.Settings
	if s.Parallelism != int(cfg.file.GetSettings().GetParallelism()) || s.MaxAttempts["spec"] != cfg.file.GetSettings().GetMaxAttempts()["spec"] || s.MaxAttempts["spec"] == 0 {
		t.Errorf("the settings are %+v, want the file's settings section", s)
	}
	if len(level.Policies) != 1 || level.Policies[0].Name != "public/gates.cedar" {
		t.Errorf("the policies are %v, want the public set's", level.Policies)
	}
}

// TestTheOwnWorkflowsLoad: each workflow file of Pumi's own runs loads
// with the workflow loader, from the directory of the configuration file,
// has the states its decision gives it, and starts only checks for which
// the configuration names a program (decisions 0288, 0293 and 0272).
func TestTheOwnWorkflowsLoad(t *testing.T) {
	cases := []struct {
		file   string
		stages []string
	}{
		{ownSpecWorkflow, []string{"spec", "spec-escalated", "done", "cancelled"}},
		{ownBuildWorkflow, []string{
			"door", "door-escalated", "planning", "planning-escalated", "spec", "spec-escalated",
			"plan-review", "plan-review-escalated", "implementing", "implementing-escalated",
			"archiving", "archiving-escalated", "done", "cancelled",
		}},
	}
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			p := filepath.Join(cfg.dir, c.file)
			wf, err := workflow.Load(os.DirFS(filepath.Dir(p)), filepath.Base(p))
			if err != nil {
				t.Fatalf("workflow.Load = %v, want the workflow loaded", err)
			}
			if got, want := stateNames(wf), slices.Sorted(slices.Values(c.stages)); !slices.Equal(got, want) {
				t.Errorf("the states are %q, want %q", got, want)
			}
			if err := checkPrograms(cfg, wf); err != nil {
				t.Errorf("checkPrograms = %v, want a program for each check", err)
			}
			checkAttempts(t, cfg, wf)
			checkOwnRoles(t, cfg, wf)
		})
	}
}

// checkOwnRoles fails the test unless the configuration names each model
// role that an invocation of wf asks for.
func checkOwnRoles(t *testing.T, cfg *config, wf *workflow.Workflow) {
	t.Helper()
	for _, s := range wf.Definition().GetStates() {
		if r := s.GetInvoke().GetModelRole(); r != "" && cfg.file.GetModels().GetRoles()[r] == nil {
			t.Errorf("the state %s asks for the model role %s, which the configuration does not name", s.GetName(), r)
		}
	}
}

// TestTheOwnBuildWorkflowPlansTheRequirements: Pumi's own build workflow
// starts at the door check, runs the spec gate after planning, back to
// planning when it fails, and has plan review answer on the plan with the
// planning output and the narratives, as the first workflow does
// (decisions 0318, 0326 and 0327).
//
// Verifies: PRQ-001, PRQ-002, PRQ-004
func TestTheOwnBuildWorkflowPlansTheRequirements(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	p := filepath.Join(cfg.dir, ownBuildWorkflow)
	wf, err := workflow.Load(os.DirFS(filepath.Dir(p)), filepath.Base(p))
	if err != nil {
		t.Fatalf("workflow.Load = %v, want the workflow loaded", err)
	}
	def := wf.Definition()
	if def.GetInitial() != "door" {
		t.Errorf("the initial state is %q, want door", def.GetInitial())
	}
	states := map[string]*workflowv1alpha1.State{}
	for _, s := range def.GetStates() {
		states[s.GetName()] = s
	}
	door := states["door"]
	if door.GetGate() != "door" || door.GetInvoke().GetTask() != "check-narratives" ||
		door.GetInvoke().GetOutputMessage() != "pumi.workflow.v1alpha1.NarrativesCheckOutput" {
		t.Errorf("the door state is %v, want the gate door and the task check-narratives", door)
	}
	if got := targets(states["planning"], "advance"); !slices.Equal(got, []string{"spec"}) {
		t.Errorf("planning advances to %q, want spec", got)
	}
	if got := targets(states["spec"], "spec"); !slices.Equal(got, []string{"plan-review"}) {
		t.Errorf("the spec gate goes to %q, want plan-review", got)
	}
	if got := targets(states["spec"], "retry"); !slices.Contains(got, "planning") {
		t.Errorf("the spec state retries to %q, want planning among them", got)
	}
	review := states["plan-review"]
	inv := review.GetInvoke()
	if review.GetGate() != "planReview" || inv.GetModelRole() != "plan-reviewer" || inv.GetTask() != "review-plan" ||
		inv.GetOutputMessage() != "pumi.workflow.v1alpha1.PlanReviewOutput" || !inv.GetNarratives() || !inv.GetPlanningOutput() {
		t.Errorf("the plan-review state is %v, want the planReview gate, the plan-reviewer, the planning output and the narratives", review)
	}
	if got := targets(review, "planReview"); !slices.Equal(got, []string{"implementing"}) {
		t.Errorf("the planReview gate goes to %q, want implementing", got)
	}
	if got := targets(review, "retry"); !slices.Contains(got, "planning") {
		t.Errorf("plan review retries to %q, want planning among them", got)
	}
	r := cfg.file.GetModels().GetRoles()["plan-reviewer"]
	if r.GetAdapter() != "claude-code" || r.GetModel() != "claude-opus-5-5" {
		t.Errorf("the model role plan-reviewer is %v, want claude-opus-5-5 on claude-code (decision 0329)", r)
	}
}

// targets returns the targets of the transitions of s whose action is
// action, in order.
func targets(s *workflowv1alpha1.State, action string) []string {
	var got []string
	for _, tr := range s.GetTransitions() {
		if tr.GetAction() == action {
			got = append(got, tr.GetTarget())
		}
	}
	return got
}

// TestTheOwnBudgetsAreThoseOfDecision0330: an invocation of Pumi's own
// runs may spend 20 million tokens, and a plan 100 million, with the cost
// and the time unchanged (decision 0330).
func TestTheOwnBudgetsAreThoseOfDecision0330(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	if got := cfg.file.GetBase().GetBudget().GetTokens(); got != 20_000_000 {
		t.Errorf("the invocation budget is %d tokens, want 20000000", got)
	}
	if got := cfg.file.GetHardCaps().GetTokens(); got != 100_000_000 {
		t.Errorf("the hard cap is %d tokens, want 100000000", got)
	}
}

// stateNames returns the names of the states of wf, sorted, without the
// superstate active.
func stateNames(wf *workflow.Workflow) []string {
	var names []string
	for _, s := range wf.Definition().GetStates() {
		if s.GetName() != "active" {
			names = append(names, s.GetName())
		}
	}
	slices.Sort(names)
	return names
}

// checkAttempts fails the test unless the configuration sets max_attempts
// for each gate of wf and, when a state with no gate starts an invocation,
// for in-doubt. A decision about a gate with no maxAttempts denies
// (decision 0143), and a retry from a state with no gate reads the
// in-doubt attempts (decisions 0201 and 0237).
func checkAttempts(t *testing.T, cfg *config, wf *workflow.Workflow) {
	t.Helper()
	attempts := cfg.file.GetSettings().GetMaxAttempts()
	for _, s := range wf.Definition().GetStates() {
		// The confirmation gate reads only approvedBy and is never retried,
		// so it has no attempts (decision 0345).
		if g := s.GetGate(); g != "" && g != "confirmation" && attempts[g] <= 0 {
			t.Errorf("the state %s has the gate %s, for which the configuration sets no max_attempts", s.GetName(), g)
		}
		if s.GetGate() == "" && s.GetInvoke() != nil && attempts["in-doubt"] <= 0 {
			t.Errorf("the state %s retries with the in-doubt attempts, for which the configuration sets no max_attempts", s.GetName())
		}
	}
}

// TestTheOwnConfigurationNamesAnOwnWorkflow: the configuration file names
// one of the two workflow files of Pumi's own runs.
func TestTheOwnConfigurationNamesAnOwnWorkflow(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	if w := cfg.file.GetWorkflow(); w != ownSpecWorkflow && w != ownBuildWorkflow {
		t.Errorf("the workflow is %q, want %q or %q", w, ownSpecWorkflow, ownBuildWorkflow)
	}
}

// TestTheOwnAdaptersMatchTheirHashes: each adapter and check program that
// the configuration names, when it has been built at its path, has the
// SHA-256 that the configuration gives it (decision 0308). It skips an
// executable that has not been built, as in CI, which does not build the
// adapters.
func TestTheOwnAdaptersMatchTheirHashes(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	type program struct{ name, path, sha string }
	var programs []program
	for name, a := range cfg.adapters() {
		programs = append(programs, program{"the adapter " + name, a.Path, a.SHA256})
	}
	for name, c := range cfg.checks() {
		programs = append(programs, program{"the check program " + name, c.Path, c.SHA256})
	}
	for _, p := range programs {
		data, err := os.ReadFile(p.path)
		if errors.Is(err, fs.ErrNotExist) {
			t.Logf("%s is not built at %s", p.name, p.path)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		if got := hex.EncodeToString(sum[:]); got != p.sha {
			t.Errorf("%s at %s has the SHA-256 %s, want %s", p.name, p.path, got, p.sha)
		} else {
			t.Logf("%s at %s has the SHA-256 of the configuration", p.name, p.path)
		}
	}
}

// TestTheOwnConfigurationServesTheRefinementWorkflow: the configuration of
// Pumi's own runs names a model role for each invocation of the built-in
// refinement workflow, with refinement-checker on claude-opus-5-5 on
// claude-code, and a max_attempts for each of its gates (decisions 0310 and
// 0340).
//
// Verifies: NCK-006
func TestTheOwnConfigurationServesTheRefinementWorkflow(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	wf, err := refinement.Load()
	if err != nil {
		t.Fatalf("refinement.Load = %v", err)
	}
	checkAttempts(t, cfg, wf)
	checkOwnRoles(t, cfg, wf)
	r := cfg.file.GetModels().GetRoles()["refinement-checker"]
	if r.GetAdapter() != "claude-code" || r.GetModel() != "claude-opus-5-5" {
		t.Errorf("the model role refinement-checker is %v, want claude-opus-5-5 on claude-code (decision 0340)", r)
	}
}
