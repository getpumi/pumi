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

	"google.golang.org/protobuf/proto"

	configv1alpha1 "getpumi.dev/pumi/api/gen/pumi/config/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/api/policy"
	"getpumi.dev/pumi/internal/controlplane"
	"getpumi.dev/pumi/internal/kernel/firstworkflow"
	"getpumi.dev/pumi/internal/kernel/refinement"
	"getpumi.dev/pumi/internal/kernel/workflow"
)

// ownConfig is the configuration file of Pumi's own runs (decisions 0290,
// 0291 and 0307), from this package's directory.
const ownConfig = "../../.pumi/pumi.txtpb"

// The workflow files of Pumi's own runs, relative to the configuration
// file's directory: one with only the spec state (decision 0288) and the full
// workflow, the first workflow up to merge approval (own-level OWN-003).
const (
	ownSpecWorkflow = "workflows/spec/workflow.txtpb"
	ownFullWorkflow = "workflows/full/workflow.txtpb"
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

// TestTheOwnCompareRunOnlyReads: the grant of the model role comparer in
// Pumi's own configuration has only the tool kind read, no commands, no write
// paths and the network access of the gateway (blind-second-opinion BSO-008). It
// fails until a person writes the grant (task 4.2 of the change).
//
// Verifies: BSO-008
func TestTheOwnCompareRunOnlyReads(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	g, ok := cfg.file.GetGrants()["comparer"]
	if !ok {
		t.Fatal("the own configuration has no grant for the model role comparer")
	}
	if got, want := g.GetTools(), []harnessv1alpha1.Capabilities_ToolKind{harnessv1alpha1.Capabilities_TOOL_KIND_READ}; !slices.Equal(got, want) {
		t.Errorf("the comparer's tools are %v, want only read", got)
	}
	if len(g.GetCommands()) != 0 || len(g.GetWritePaths()) != 0 {
		t.Errorf("the comparer has the commands %q and the write paths %q, want none", g.GetCommands(), g.GetWritePaths())
	}
	if got := g.GetNetwork().GetAccess(); got != harnessv1alpha1.Capabilities_Network_ACCESS_GATEWAY {
		t.Errorf("the comparer's network access is %v, want the gateway's", got)
	}
}

// TestTheOwnArbitrationRolesHaveTheirGrants: in Pumi's own configuration, the
// grants of the model roles advocate and challenger have the tool kinds read,
// edit and run commands, the project's check commands, the write paths of the
// ceiling and the network of the implementer's grant, and the grant of the
// arbitrator has only the tool kind read, no commands, no write paths and the
// network access of the gateway (own-judging OJD-001, decision 0439).
//
// Verifies: OJD-001
func TestTheOwnArbitrationRolesHaveTheirGrants(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	for _, role := range []string{"advocate", "challenger"} {
		t.Run(role, func(t *testing.T) { checkOwnSideGrant(t, cfg, role) })
	}
	t.Run("arbitrator", func(t *testing.T) {
		g, ok := cfg.file.GetGrants()["arbitrator"]
		if !ok {
			t.Fatal("the own configuration has no grant for the model role arbitrator")
		}
		if got, want := g.GetTools(), []harnessv1alpha1.Capabilities_ToolKind{harnessv1alpha1.Capabilities_TOOL_KIND_READ}; !slices.Equal(got, want) {
			t.Errorf("the arbitrator's tools are %v, want only read", got)
		}
		if len(g.GetCommands()) != 0 || len(g.GetWritePaths()) != 0 {
			t.Errorf("the arbitrator has the commands %q and the write paths %q, want none", g.GetCommands(), g.GetWritePaths())
		}
		if got := g.GetNetwork().GetAccess(); got != harnessv1alpha1.Capabilities_Network_ACCESS_GATEWAY {
			t.Errorf("the arbitrator's network access is %v, want the gateway's", got)
		}
	})
}

// checkOwnSideGrant fails the test unless the grant of the model role of a side
// of an arbitration, role, is what OJD-001 says.
func checkOwnSideGrant(t *testing.T, cfg *config, role string) {
	t.Helper()
	g, ok := cfg.file.GetGrants()[role]
	if !ok {
		t.Fatalf("the own configuration has no grant for the model role %s", role)
	}
	tools := []harnessv1alpha1.Capabilities_ToolKind{
		harnessv1alpha1.Capabilities_TOOL_KIND_READ,
		harnessv1alpha1.Capabilities_TOOL_KIND_EDIT,
		harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS,
	}
	if got := g.GetTools(); !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(tools))) {
		t.Errorf("the %s's tools are %v, want read, edit and run commands", role, got)
	}
	if got, want := g.GetCommands(), cfg.file.GetProject().GetCheckCommands(); !slices.Equal(got, want) {
		t.Errorf("the %s's commands are %q, want the project's check commands %q", role, got, want)
	}
	if got, want := g.GetWritePaths(), cfg.file.GetBase().GetCapabilities().GetWritePaths(); !slices.Equal(got, want) {
		t.Errorf("the %s's write paths are %q, want the ceiling's %q", role, got, want)
	}
	if got, want := g.GetNetwork(), cfg.file.GetGrants()["implementer"].GetNetwork(); !proto.Equal(got, want) {
		t.Errorf("the %s's network is %v, want the implementer's %v", role, got, want)
	}
}

// TestTheOwnWorkflowsLoad: each workflow file of Pumi's own runs loads
// with the workflow loader, from the directory of the configuration file,
// has the states its decision gives it, and starts only checks for which
// the configuration names a program (decisions 0288 and 0272, own-level
// OWN-003). The full workflow's states are those of the first workflow up to
// awaiting-approval-escalated, and done and cancelled.
func TestTheOwnWorkflowsLoad(t *testing.T) {
	cases := []struct {
		file   string
		stages []string
	}{
		{ownSpecWorkflow, []string{"spec", "spec-escalated", "done", "cancelled"}},
		{ownFullWorkflow, ownFullStates(t)},
	}
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	level := ownLevel(t)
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
			checkOwnWorkflow(t, cfg, level, wf)
		})
	}
}

// ownFullStates returns the names of the states that Pumi's own full workflow
// has: those of the first workflow but the merge states, and done.
func ownFullStates(t *testing.T) []string {
	t.Helper()
	first, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	full := []string{"done"}
	for _, name := range stateNames(first) {
		if !slices.Contains(ownMergeStates, name) {
			full = append(full, name)
		}
	}
	return full
}

// checkOwnWorkflow fails the test unless wf starts only checks for which the
// configuration names a program, with the thresholds of the level, has the
// level's attempts for its gates, and names a model role and a grant for each
// model role it asks for (decision 0272, GRT-003).
func checkOwnWorkflow(t *testing.T, cfg *config, level controlplane.Config, wf *workflow.Workflow) {
	t.Helper()
	if err := checkPrograms(cfg, wf, level.Settings.MetricThresholds); err != nil {
		t.Errorf("checkPrograms = %v, want a program for each check", err)
	}
	checkAttempts(t, level.Settings.MaxAttempts, wf)
	checkOwnRoles(t, cfg, wf)
	if err := checkGrants(cfg, wf); err != nil {
		t.Errorf("checkGrants = %v, want a grant for each model role (GRT-003)", err)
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

// ownMergeStates are the states of the first workflow that Pumi's own full
// workflow does not have: the merge is epic E11's (own-level OWN-003). The
// first is the state whose place done takes.
var ownMergeStates = []string{"ready-to-merge", "ready-to-merge-escalated", "merging", "merging-escalated", "merged"}

// TestTheOwnFullWorkflowPlansTheRequirements: Pumi's own full workflow
// starts at the door check, runs the spec gate after planning, back to
// planning when it fails, and has plan review answer on the plan with the
// planning output and the narratives, as the first workflow does
// (decisions 0318, 0326 and 0327).
//
// Verifies: PRQ-001, PRQ-002, PRQ-004
func TestTheOwnFullWorkflowPlansTheRequirements(t *testing.T) {
	def := ownFullWorkflowLoaded(t).Definition()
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

// checkAttempts fails the test unless attempts, the maxAttempts of a level by
// gate, has an entry above 0 for each gate of wf that is a gate of the schema
// (policy.Gates), such as merge is not, and, when a state with no gate starts
// an invocation, for in-doubt. A decision about a gate with no maxAttempts
// denies (decision 0143), and a retry from a state with no gate reads the
// in-doubt attempts (decisions 0201 and 0237).
func checkAttempts(t *testing.T, attempts map[string]int64, wf *workflow.Workflow) {
	t.Helper()
	for _, s := range wf.Definition().GetStates() {
		// The confirmation gate reads only approvedBy and is never retried,
		// so it has no attempts (decision 0345).
		if g := s.GetGate(); g != "" && g != "confirmation" && slices.Contains(policy.Gates(), g) && attempts[g] <= 0 {
			t.Errorf("the state %s has the gate %s, for which the level sets no max_attempts", s.GetName(), g)
		}
		if s.GetGate() == "" && s.GetInvoke() != nil && attempts["in-doubt"] <= 0 {
			t.Errorf("the state %s retries with the in-doubt attempts, for which the level sets no max_attempts", s.GetName())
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
	if w := cfg.file.GetWorkflow(); w != ownSpecWorkflow && w != ownFullWorkflow {
		t.Errorf("the workflow is %q, want %q or %q", w, ownSpecWorkflow, ownFullWorkflow)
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
	checkAttempts(t, ownLevel(t).Settings.MaxAttempts, wf)
	checkOwnRoles(t, cfg, wf)
	if err := checkGrants(cfg, wf); err != nil {
		t.Errorf("checkGrants = %v, want a grant for each model role of the refinement workflow (GRT-003)", err)
	}
}

// TestTheOwnFullWorkflowIsTheFirstWorkflowUpToMergeApproval: each state of the
// first workflow but ready-to-merge, ready-to-merge-escalated, merging,
// merging-escalated and merged is in Pumi's own full workflow, equal to it once
// each transition target ready-to-merge is read as done; the full workflow has
// no other state but done, which is final and does not mark the plan merged;
// and it passes the checks of the programs the configuration names, the model
// roles and the grants. Its plan and plan review tasks treat commands as
// PGR-001 and PGR-010 say (own-level OWN-003).
//
// Verifies: OWN-003
func TestTheOwnFullWorkflowIsTheFirstWorkflowUpToMergeApproval(t *testing.T) {
	first, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	full := ownFullWorkflowLoaded(t)
	own := map[string]*workflowv1alpha1.State{}
	for _, s := range full.Definition().GetStates() {
		own[s.GetName()] = s
	}
	for _, want := range first.Definition().GetStates() {
		if !slices.Contains(ownMergeStates, want.GetName()) {
			checkStateAsInTheFirstWorkflow(t, own[want.GetName()], want)
			delete(own, want.GetName())
		}
	}
	for name := range own {
		if name != "done" {
			t.Errorf("the full workflow has the state %s, which the first workflow does not have before ready-to-merge", name)
		}
	}
	checkDoneState(t, own["done"])
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatal(err)
	}
	checkOwnWorkflow(t, cfg, ownLevel(t), full)
	checkTaskMentions(t, full, "plan", "the commands:", "one simple command", "reason", "Refused commands")
	checkTaskMentions(t, full, "review-plan", "no reason", "no task", "broader than")
}

// checkStateAsInTheFirstWorkflow fails the test unless got, a state of Pumi's
// own full workflow, is nil when it has none, or equals want, the state of the
// first workflow with the same name, once each transition target ready-to-merge
// is read as done.
func checkStateAsInTheFirstWorkflow(t *testing.T, got, want *workflowv1alpha1.State) {
	t.Helper()
	if got == nil {
		t.Errorf("the full workflow has no state %s of the first workflow", want.GetName())
		return
	}
	read, ok := proto.Clone(want).(*workflowv1alpha1.State)
	if !ok {
		t.Fatalf("the clone of the state %s is not a state", want.GetName())
	}
	for _, tr := range read.GetTransitions() {
		if tr.GetTarget() == ownMergeStates[0] {
			tr.Target = "done"
		}
	}
	if !proto.Equal(got, read) {
		t.Errorf("the state %s is %v, want the first workflow's %v", want.GetName(), got, read)
	}
}

// checkDoneState fails the test unless done is a final state that does not mark
// the plan merged.
func checkDoneState(t *testing.T, done *workflowv1alpha1.State) {
	t.Helper()
	if done == nil {
		t.Error("the full workflow has no state done")
		return
	}
	if done.GetFinal() == nil || done.GetFinal().GetMerged() || done.GetInvoke() != nil || len(done.GetTransitions()) != 0 {
		t.Errorf("the state done is %v, want a final state that does not mark the plan merged", done)
	}
}

// TestTheOwnTasksTellOnlyRunnersHowToRunCommands: a task text of Pumi's
// full workflow that tells its agent how to run commands belongs to an
// agent state whose model role's grant has the tool for running commands,
// so that no agent is asked for what its grant does not give it (decision
// 0373).
func TestTheOwnTasksTellOnlyRunnersHowToRunCommands(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	wf := ownFullWorkflowLoaded(t)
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

// ownFullWorkflowLoaded loads the full workflow of Pumi's own runs.
func ownFullWorkflowLoaded(t *testing.T) *workflow.Workflow {
	t.Helper()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	p := filepath.Join(cfg.dir, ownFullWorkflow)
	wf, err := workflow.Load(os.DirFS(filepath.Dir(p)), filepath.Base(p))
	if err != nil {
		t.Fatalf("workflow.Load = %v, want the workflow loaded", err)
	}
	return wf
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
