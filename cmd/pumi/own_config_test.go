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
	"strings"
	"testing"

	"getpumi.dev/pumi/api/events"
	configv1alpha1 "getpumi.dev/pumi/api/gen/pumi/config/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/kernel/refinement"
	"getpumi.dev/pumi/internal/kernel/workflow"
	"getpumi.dev/pumi/internal/kernel/workflow/workflowtest"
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
	level, err := cfg.plane(t.Context(), t.TempDir())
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
			"door", "door-escalated", "planning", "planning-escalated", "granting", "planning-asking", "spec", "spec-escalated",
			"plan-review", "plan-review-escalated", "plan-review-asking", "implementing", "implementing-escalated", "implementing-asking",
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
			if err := checkGrants(cfg, wf); err != nil {
				t.Errorf("checkGrants = %v, want a grant for each model role (GRT-006)", err)
			}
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

// TestTheOwnBudgetsAreThoseOfDecision0370: an invocation of Pumi's own
// runs may spend 40 million tokens (decision 0366) and run for 60 minutes
// (decision 0370), and a plan may spend 100 million tokens (decision 0330).
func TestTheOwnBudgetsAreThoseOfDecision0370(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	if got := cfg.file.GetBase().GetBudget().GetTokens(); got != 40_000_000 {
		t.Errorf("the invocation budget is %d tokens, want 40000000", got)
	}
	if got := cfg.file.GetBase().GetBudget().GetSeconds(); got != 3600 {
		t.Errorf("the invocation budget is %d seconds, want 3600", got)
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
	if err := checkGrants(cfg, wf); err != nil {
		t.Errorf("checkGrants = %v, want a grant for each model role of the refinement workflow (GRT-003)", err)
	}
	r := cfg.file.GetModels().GetRoles()["refinement-checker"]
	if r.GetAdapter() != "claude-code" || r.GetModel() != "claude-opus-5-5" {
		t.Errorf("the model role refinement-checker is %v, want claude-opus-5-5 on claude-code (decision 0340)", r)
	}
}

// The commands and the network of Pumi's own ceiling (decisions 0310 and
// 0358).
var (
	ownCeilingCommands = []string{
		"make build", "make test", "make lint", "make imports", "make spdx", "make generate",
		"make buf", "make cedar", "make dco", "go test", "go build", "go vet", "gofmt",
		"go list", "go doc", "go mod tidy", "git status", "git diff", "git log", "git show",
	}
	ownCeilingHosts = []string{"proxy.golang.org", "sum.golang.org"}
)

// TestTheOwnCeilingIsThatOfDecision0358: the ceiling of Pumi's own runs
// holds the decided commands, and not the make targets that need hosts
// beyond the Go proxy, Docker or a push, with the write paths and network
// of decision 0310 and the tools for reading, editing and running commands.
//
// Verifies: GRT-006
func TestTheOwnCeilingIsThatOfDecision0358(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	c := cfg.file.GetBase().GetCapabilities()
	if got, want := slices.Sorted(slices.Values(c.GetCommands())), slices.Sorted(slices.Values(ownCeilingCommands)); !slices.Equal(got, want) {
		t.Errorf("the ceiling's commands are %q, want %q", got, want)
	}
	for _, left := range []string{"make license", "make notices", "make pins", "make image"} {
		if slices.Contains(c.GetCommands(), left) {
			t.Errorf("the ceiling holds %q, which decision 0358 leaves out", left)
		}
	}
	wantPaths := []string{"api/**", "cmd/**", "conformance/**", "internal/**", "openspec/**", "go.mod", "go.sum"}
	if !slices.Equal(c.GetWritePaths(), wantPaths) {
		t.Errorf("the ceiling's write paths are %q, want %q (decision 0310)", c.GetWritePaths(), wantPaths)
	}
	checkOwnNetwork(t, "the ceiling", c, harnessv1alpha1.Capabilities_Network_ACCESS_HOSTS, ownCeilingHosts)
	checkOwnTools(t, "the ceiling", c, harnessv1alpha1.Capabilities_TOOL_KIND_READ, harnessv1alpha1.Capabilities_TOOL_KIND_EDIT, harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS)
}

// TestTheOwnPlannerGrant: Pumi's own planner reads, edits and runs the
// read-only commands, writes only under openspec/changes and reaches the
// Go proxy (decisions 0358 and 0360).
//
// Verifies: GRT-010
func TestTheOwnPlannerGrant(t *testing.T) {
	g := ownGrant(t, "planner")
	want := []string{"go list", "go doc", "git status", "git diff", "git log", "git show"}
	if !slices.Equal(g.GetCommands(), want) {
		t.Errorf("the planner's commands are %q, want %q", g.GetCommands(), want)
	}
	if want := []string{"openspec/changes/**"}; !slices.Equal(g.GetWritePaths(), want) {
		t.Errorf("the planner's write paths are %q, want %q", g.GetWritePaths(), want)
	}
	checkOwnNetwork(t, "the planner", g, harnessv1alpha1.Capabilities_Network_ACCESS_HOSTS, ownCeilingHosts)
	checkOwnTools(t, "the planner", g, harnessv1alpha1.Capabilities_TOOL_KIND_READ, harnessv1alpha1.Capabilities_TOOL_KIND_EDIT, harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS)
}

// TestTheOwnReviewerGrants: Pumi's own plan reviewer and refinement
// checker only read, and reach only their models (decisions 0358 and
// 0360).
//
// Verifies: GRT-011
func TestTheOwnReviewerGrants(t *testing.T) {
	for _, role := range []string{"plan-reviewer", "refinement-checker"} {
		g := ownGrant(t, role)
		if len(g.GetCommands()) != 0 || len(g.GetWritePaths()) != 0 {
			t.Errorf("the grant of %s has the commands %q and the write paths %q, want none", role, g.GetCommands(), g.GetWritePaths())
		}
		checkOwnNetwork(t, "the grant of "+role, g, harnessv1alpha1.Capabilities_Network_ACCESS_GATEWAY, nil)
		checkOwnTools(t, "the grant of "+role, g, harnessv1alpha1.Capabilities_TOOL_KIND_READ)
	}
}

// TestTheOwnImplementerGrant: Pumi's own implementer gets the five check
// commands, to which each plan adds its own commands (plan_grants), and the
// ceiling's write paths and network (decisions 0356, 0358 and 0360).
//
// Verifies: GRT-012
func TestTheOwnImplementerGrant(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	g := ownGrant(t, "implementer")
	want := []string{
		"make build", "make test", "make lint", "make imports", "make spdx",
	}
	if !slices.Equal(g.GetCommands(), want) {
		t.Errorf("the implementer's commands are %q, want %q", g.GetCommands(), want)
	}
	if ceiling := cfg.file.GetBase().GetCapabilities().GetWritePaths(); !slices.Equal(g.GetWritePaths(), ceiling) {
		t.Errorf("the implementer's write paths are %q, want the ceiling's %q", g.GetWritePaths(), ceiling)
	}
	checkOwnNetwork(t, "the implementer", g, harnessv1alpha1.Capabilities_Network_ACCESS_HOSTS, ownCeilingHosts)
	checkOwnTools(t, "the implementer", g, harnessv1alpha1.Capabilities_TOOL_KIND_READ, harnessv1alpha1.Capabilities_TOOL_KIND_EDIT, harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS)
}

// TestTheOwnBuildWorkflowUsesPlanGrants: in Pumi's own build workflow,
// planning's result first tries requestGrant into granting; a yes goes on as
// planning's result would have, to planning-escalated on ask (this workflow
// has no second opinion) or to the spec gate on advance; a no goes back to
// planning by resume; implementing alone sets plan_grants; and the plan and
// plan review tasks ask for and judge the commands (decisions 0356 and 0361).
//
// Verifies: PGR-011
func TestTheOwnBuildWorkflowUsesPlanGrants(t *testing.T) {
	wf := ownBuildWorkflowLoaded(t)
	for _, c := range []struct {
		state   string
		trigger workflow.Trigger
		want    []string
	}{
		{"planning", workflow.Result, []string{"granting:requestGrant", "planning-escalated:ask", "spec:advance", "planning-escalated:escalate"}},
		{"granting", workflow.Event(events.TypeGrantAllowed), []string{"planning-escalated:ask", "spec:advance", "granting:escalate"}},
		{"granting", workflow.Event(events.TypeGrantRefused), []string{"planning:resume", "granting:escalate"}},
	} {
		if got := transitionsOn(wf, c.state, c.trigger); !slices.Equal(got, c.want) {
			t.Errorf("%s on %s moves %q, want %q", c.state, c.trigger, got, c.want)
		}
	}
	var setting []string
	for _, s := range wf.Definition().GetStates() {
		if s.GetInvoke().GetPlanGrants() {
			setting = append(setting, s.GetName())
		}
	}
	if !slices.Equal(setting, []string{"implementing"}) {
		t.Errorf("the states that set plan_grants are %q, want implementing alone", setting)
	}
	checkTaskMentions(t, wf, "plan", "the commands:", "one simple command", "reason", "Refused commands")
	checkTaskMentions(t, wf, "review-plan", "no reason", "no task", "broader than")
}

// TestTheOwnBuildWorkflowLetsItsAgentsAsk: planning, plan review and
// implementing each try requestGrant into their own asking state first on
// asked and otherwise escalate, and each asking state goes back to its state
// by resume on either answer, as in the first workflow.
//
// Verifies: ASK-012
func TestTheOwnBuildWorkflowLetsItsAgentsAsk(t *testing.T) {
	wf := ownBuildWorkflowLoaded(t)
	for _, name := range []string{"planning", "plan-review", "implementing"} {
		workflowtest.CheckAsking(t, wf, name, name+"-escalated")
	}
}

// TestTheOwnTasksAskForOneCommandPerCall: the planner and the implementer,
// which run commands, are told to run one command per call from the top of
// the workspace, with no joined line and no cd, and to read files with their
// harness's tools; the plan reviewer, which runs no commands, is told so and
// to read with those tools.
func TestTheOwnTasksAskForOneCommandPerCall(t *testing.T) {
	wf := ownBuildWorkflowLoaded(t)
	for _, id := range []string{"plan", "implement"} {
		checkTaskMentions(t, wf, id,
			"Run one command per call, from the top of the workspace.",
			"Do not join commands with `;`, `&&`, `||` or `|`, and do not change directory with `cd`",
			"Read and search files with your harness's tools for reading and searching files, not with shell commands")
	}
	// The implementer gets go test only when the plan lists it, so its
	// text names the import path only for such a command.
	checkTaskMentions(t, wf, "plan", "A command that runs the tests of a package of `api` names it by its import path")
	checkTaskMentions(t, wf, "implement", "When the plan lists a `go test` command for a package of `api`")
	checkTaskMentions(t, wf, "review-plan", "You run no commands", "tools for reading and searching files")
	if task, _ := wf.Task("review-plan"); strings.Contains(task, "one command per call") {
		t.Errorf("the task review-plan tells the plan reviewer how to run commands, which its grant does not give it")
	}
}

// TestTheOwnImplementerKeepsItsProgressInTasks: the implementer ticks each
// task of the change's tasks.md when it finishes it, and writes each test it
// saw failing under its task there at once, so that both stay in the tree
// when its run stops at a cap; the planner declares tasks.md so that the
// implementer may write it.
func TestTheOwnImplementerKeepsItsProgressInTasks(t *testing.T) {
	wf := ownBuildWorkflowLoaded(t)
	checkTaskMentions(t, wf, "implement",
		"When you see a new test fail, write at once, under its task in the change's `tasks.md`, a line `Seen failing: <command>: <the failing tests>`.",
		"When you finish a task of the change's `tasks.md`, tick it (`- [x]`). Leave a task you did not finish unticked.")
	checkTaskMentions(t, wf, "plan", "Include the change's `tasks.md`")
}

// TestTheOwnPlannerListsGoCommandsDraftsRecordsAndMarksProtectedTasks: the
// planner is told to list the Go commands that the work runs, because the
// implementing run gets the plan's commands in place of its role's; to give
// a draft decision record with each open question; and to put the tasks
// that change a protected path in a last group marked for a person, whose
// paths it does not declare and plan review does not require, and which the
// implementer is told to leave unticked (decision 0371).
func TestTheOwnPlannerListsGoCommandsDraftsRecordsAndMarksProtectedTasks(t *testing.T) {
	wf := ownBuildWorkflowLoaded(t)
	checkTaskMentions(t, wf, "plan",
		"and no others, so list each Go command that the work runs beyond the project's checks, such as `go build`, `go vet`, `gofmt` or the `go test` of the packages it changes",
		"With each question, give a draft decision record for the design repository: the context, the options you considered, your answer and the reasons",
		"Write the draft in your answer to the question, after the answer itself.",
		"Leave out the paths of the tasks in the group `For a person`",
		"Put each task of the change's `tasks.md` that changes a protected path in a last group of tasks headed `For a person`; a person does those tasks after implementing and ticks them.")
	checkTaskMentions(t, wf, "review-plan", "except the paths of the tasks in the group `For a person` of the change's `tasks.md`")
	checkTaskMentions(t, wf, "implement", "Do not do the tasks of the group `For a person`, and leave them unticked")
}

// ownBuildWorkflowLoaded loads the build workflow of Pumi's own runs.
func ownBuildWorkflowLoaded(t *testing.T) *workflow.Workflow {
	t.Helper()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	p := filepath.Join(cfg.dir, ownBuildWorkflow)
	wf, err := workflow.Load(os.DirFS(filepath.Dir(p)), filepath.Base(p))
	if err != nil {
		t.Fatalf("workflow.Load = %v, want the workflow loaded", err)
	}
	return wf
}

// transitionsOn returns, as target:action, the transitions of wf's state on
// trigger, in order.
func transitionsOn(wf *workflow.Workflow, state string, trigger workflow.Trigger) []string {
	var out []string
	for _, tr := range wf.Transitions() {
		if tr.State == state && tr.Trigger == trigger {
			out = append(out, tr.Target+":"+tr.Action)
		}
	}
	return out
}

// checkTaskMentions fails the test unless wf's task id mentions each of
// wants.
func checkTaskMentions(t *testing.T, wf *workflow.Workflow, id string, wants ...string) {
	t.Helper()
	task, _ := wf.Task(id)
	for _, want := range wants {
		if !strings.Contains(task, want) {
			t.Errorf("the task %s does not mention %q", id, want)
		}
	}
}

// ownGrant returns the grant of role in Pumi's own configuration, and
// fails the test when the file gives none.
func ownGrant(t *testing.T, role string) *harnessv1alpha1.Capabilities {
	t.Helper()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	g, ok := cfg.file.GetGrants()[role]
	if !ok {
		t.Fatalf("the configuration gives %s no grant", role)
	}
	return g
}

// checkOwnNetwork fails the test unless c's network access is access with
// exactly the hosts hosts.
func checkOwnNetwork(t *testing.T, what string, c *harnessv1alpha1.Capabilities, access harnessv1alpha1.Capabilities_Network_Access, hosts []string) {
	t.Helper()
	n := c.GetNetwork()
	if n.GetAccess() != access || !slices.Equal(n.GetHosts(), hosts) {
		t.Errorf("the network of %s is %v, want %v with the hosts %q", what, n, access, hosts)
	}
}

// checkOwnTools fails the test unless c's kinds of tool are exactly tools.
func checkOwnTools(t *testing.T, what string, c *harnessv1alpha1.Capabilities, tools ...harnessv1alpha1.Capabilities_ToolKind) {
	t.Helper()
	if !slices.Equal(c.GetTools(), tools) {
		t.Errorf("the tools of %s are %v, want %v", what, c.GetTools(), tools)
	}
}
