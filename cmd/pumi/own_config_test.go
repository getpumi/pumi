// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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
			if err := checkPrograms(cfg, wf, nil); err != nil {
				t.Errorf("checkPrograms = %v, want a program for each check", err)
			}
			checkAttempts(t, cfg, wf)
			checkOwnRoles(t, cfg, wf)
			if err := checkGrants(cfg, wf); err != nil {
				t.Errorf("checkGrants = %v, want a grant for each model role (GRT-003)", err)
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
// refinement workflow, a grant for each of them and a max_attempts for each
// of its gates (decisions 0310 and 0359).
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

// TestTheOwnTasksTellOnlyRunnersHowToRunCommands: a task text of Pumi's
// build workflow that tells its agent how to run commands belongs to an
// agent state whose model role's grant has the tool for running commands,
// so that no agent is asked for what its grant does not give it (decision
// 0373).
func TestTheOwnTasksTellOnlyRunnersHowToRunCommands(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	wf := ownBuildWorkflowLoaded(t)
	// The test finds a task that tells its agent how to run commands by this
	// phrase of the advice in plan.md and implement.md; advice in other words
	// is not found (decision 0373 removed the tests of exact sentences).
	const advice = "Do not join commands with"
	told := 0
	for _, s := range wf.Definition().GetStates() {
		inv := s.GetInvoke()
		if inv.GetKind() != workflowv1alpha1.Invoke_KIND_HARNESS {
			continue
		}
		task, ok := wf.Task(inv.GetTask())
		if !ok {
			t.Fatalf("the state %s names the task %q, which the workflow does not have", s.GetName(), inv.GetTask())
		}
		if !strings.Contains(task, advice) {
			continue
		}
		told++
		if g := cfg.file.GetGrants()[inv.GetModelRole()]; !slices.Contains(g.GetTools(), harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS) {
			t.Errorf("the task %s tells the model role %s how to run commands, which its grant does not give it", inv.GetTask(), inv.GetModelRole())
		}
	}
	if told == 0 {
		t.Errorf("no task text holds %q, so this test checks nothing", advice)
	}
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

// ownAgentIdentities is the file of agent identities that make dco reads
// (decision 0081), from this package's directory. The test reads its JSON
// itself, because cmd/pumi may not import internal/checks/dco (decision
// 0123).
const ownAgentIdentities = "../../.pumi/agent-identities.json"

// TestTheOwnAgentEmailsAreTheAgentIdentities: the agent emails of the
// configuration of Pumi's own runs, which the DCO gate does not count as a
// person's sign-off (decision 0405), are the emails of the agent identities
// that make dco reads, so the two lists cannot drift apart.
func TestTheOwnAgentEmailsAreTheAgentIdentities(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(ownAgentIdentities)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Identities []struct {
			Email string `json:"email"`
		} `json:"identities"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatalf("%s: %v", ownAgentIdentities, err)
	}
	identities := []string{}
	for _, id := range file.Identities {
		identities = append(identities, strings.ToLower(id.Email))
	}
	emails := []string{}
	for _, e := range cfg.file.GetProject().GetAgentEmails() {
		emails = append(emails, strings.ToLower(e))
	}
	if len(identities) == 0 {
		t.Fatalf("%s lists no agent identity", ownAgentIdentities)
	}
	slices.Sort(identities)
	slices.Sort(emails)
	if !slices.Equal(emails, identities) {
		t.Errorf("the project's agent_emails in %s are %q, want the emails of %s, %q", ownConfig, emails, ownAgentIdentities, identities)
	}
}
