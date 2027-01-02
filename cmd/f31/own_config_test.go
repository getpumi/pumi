// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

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
	"testing/fstest"

	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/kernel"
	"form31.dev/form31/internal/kernel/firstworkflow"
	"form31.dev/form31/internal/kernel/refinement"
	"form31.dev/form31/internal/kernel/workflow"
)

// ownConfig is the configuration file of Form 31's own runs (decisions 0290,
// 0291 and 0307), from this package's directory.
const ownConfig = "../../.form31/form31.txtpb"

// The workflows of Form 31's own runs, relative to the configuration file's
// directory: the workflow file with only the spec state (decision 0288), and
// the folder of Form 31's own task texts of the full workflow, which is the whole
// first workflow (own-level OWN-003, decision 0494).
const (
	ownSpecWorkflow = "workflows/spec/workflow.txtpb"
	ownFullTasks    = "workflows/full"
)

// TestTheOwnConfigurationIsRead: the configuration file of Form 31's own runs
// passes readConfig and names the Claude Code adapter on the sign-in path,
// the OpenSpec adapter as the spec check program, the trunk main, the
// project's commands and protected paths, and the hard caps (decision
// 0291, getpumi/pumi#150).
//
// Verifies: FRG-002
func TestTheOwnConfigurationIsRead(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	f := cfg.file
	if f.GetTrunk() != "main" {
		t.Errorf("the trunk is %q, want main", f.GetTrunk())
	}
	if f.GetProject().GetName() != "form31" {
		t.Errorf("the project is %q, want form31", f.GetProject().GetName())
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
// Form 31's own configuration has only the tool kind read, no commands, no write
// paths and the network access of the gateway (blind-second-opinion BSO-008). It
// fails until a person writes the grant (task 4.2 of the change).
//
// Verifies: BSO-008
func TestTheOwnCompareRunOnlyReads(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	checkOwnReadOnlyGrant(t, cfg, "comparer")
}

// checkOwnReadOnlyGrant fails the test unless the own configuration grants the
// model role role only the tool kind read, no commands, no write paths and the
// network access of the gateway, as it grants the comparer (BSO-008) and the
// arbitrator (OJD-001).
func checkOwnReadOnlyGrant(t *testing.T, cfg *config, role string) {
	t.Helper()
	g, ok := cfg.file.GetGrants()[role]
	if !ok {
		t.Fatalf("the own configuration has no grant for the model role %s", role)
	}
	if got, want := g.GetTools(), []harnessv1alpha1.Capabilities_ToolKind{harnessv1alpha1.Capabilities_TOOL_KIND_READ}; !slices.Equal(got, want) {
		t.Errorf("the %s's tools are %v, want only read", role, got)
	}
	if len(g.GetCommands()) != 0 || len(g.GetWritePaths()) != 0 {
		t.Errorf("the %s has the commands %q and the write paths %q, want none", role, g.GetCommands(), g.GetWritePaths())
	}
	if got := g.GetNetwork().GetAccess(); got != harnessv1alpha1.Capabilities_Network_ACCESS_GATEWAY {
		t.Errorf("the %s's network access is %v, want the gateway's", role, got)
	}
}

// TestTheOwnArbitrationRolesHaveTheirGrants: in Form 31's own configuration, the
// grants of the model roles advocate and challenger have the tool kinds read,
// edit and run commands, the project's check commands, the write paths of the
// ceiling and the network of the implementer's grant, and the grant of the
// arbitrator has only the tool kind read, no commands, no write paths and the
// network access of the gateway (own-judging OJD-001, decision 0439).
//
// Verifies: OJD-001
func TestTheOwnArbitrationRolesHaveTheirGrants(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	for _, role := range []string{"advocate", "challenger"} {
		t.Run(role, func(t *testing.T) {
			t.Parallel()
			checkOwnSideGrant(t, cfg, role)
		})
	}
	t.Run("arbitrator", func(t *testing.T) {
		t.Parallel()
		checkOwnReadOnlyGrant(t, cfg, "arbitrator")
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

// TestTheOwnWorkflowsLoad: the spec workflow file of Form 31's own runs loads
// with the workflow loader, from the directory of the configuration file,
// has the states its decision gives it, and starts only checks for which
// the configuration names a program (decisions 0288 and 0272). The full
// workflow is derived from the first workflow, and
// TestTheOwnFullWorkflowIsTheWholeFirstWorkflow checks it.
func TestTheOwnWorkflowsLoad(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	p := filepath.Join(cfg.dir, ownSpecWorkflow)
	wf, err := workflow.Load(os.DirFS(filepath.Dir(p)), filepath.Base(p))
	if err != nil {
		t.Fatalf("workflow.Load = %v, want the workflow loaded", err)
	}
	want := slices.Sorted(slices.Values([]string{"spec", "spec-escalated", "done", "cancelled"}))
	if got := stateNames(wf); !slices.Equal(got, want) {
		t.Errorf("the states are %q, want %q", got, want)
	}
	checkOwnWorkflow(t, cfg, ownLevel(t), wf)
}

// TestTheOwnConfigurationNamesTheFirstWorkflow: the configuration of Form 31's
// own runs names the whole first workflow with the task texts of
// workflows/full, which holds only task texts of agent runs of that workflow
// (own-workflow OWF-004).
//
// Verifies: OWF-004
func TestTheOwnConfigurationNamesTheFirstWorkflow(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	if w := cfg.file.GetWorkflow(); w != "" {
		t.Errorf("the configuration names the workflow file %q, want none", w)
	}
	if f := cfg.file.GetFirstWorkflow(); f.GetUntilMergeApproval() || f.GetTasks() != ownFullTasks {
		t.Errorf("first_workflow is %v, want the whole first workflow with the tasks %s", f, ownFullTasks)
	}
	wf, err := cfg.workflow()
	if err != nil {
		t.Fatalf("workflow = %v, want the workflow loaded", err)
	}
	var agentTasks []string
	for _, s := range wf.Definition().GetStates() {
		if inv := s.GetInvoke(); inv.GetKind() == workflowv1alpha1.Invoke_KIND_HARNESS {
			agentTasks = append(agentTasks, inv.GetTask())
		}
	}
	entries, err := os.ReadDir(filepath.Join(cfg.dir, ownFullTasks))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Errorf("%s holds no task text", ownFullTasks)
	}
	for _, e := range entries {
		id, isText := strings.CutSuffix(e.Name(), ".md")
		if !isText || !slices.Contains(agentTasks, id) {
			t.Errorf("%s holds %s, which is no task text of an agent run of the workflow", ownFullTasks, e.Name())
			continue
		}
		checkOwnTaskText(t, cfg, wf, id)
	}
}

// checkOwnTaskText fails the test unless wf's task id is the text of Form 31's own
// file of that task, without its SPDX header.
func checkOwnTaskText(t *testing.T, cfg *config, wf *workflow.Workflow, id string) {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS(filepath.Join(cfg.dir, ownFullTasks)), id+".md")
	if err != nil {
		t.Fatal(err)
	}
	_, want, ok := strings.Cut(string(data), "SPDX-FileCopyrightText: The Form 31 Authors\n-->\n")
	if !ok {
		t.Fatalf("the text of the task %s has no SPDX header", id)
	}
	if got, _ := wf.Task(id); got != want {
		t.Errorf("the task %s is not the text of %s/%s.md", id, ownFullTasks, id)
	}
}

// TestAStateAddedToTheFirstWorkflowIsInForm31sOwn: a state that the first
// workflow gains is in Form 31's own workflow, with no change under .form31/
// (own-workflow OWF-005).
//
// Verifies: OWF-005
func TestAStateAddedToTheFirstWorkflowIsInForm31sOwn(t *testing.T) {
	t.Parallel()
	base, def := copyOfTheFirstWorkflow(t)
	extra := &workflowv1alpha1.State{
		Name: "extra", Parent: "active",
		Entry: &workflowv1alpha1.State_Wait{Wait: &workflowv1alpha1.Wait{}},
		Transitions: []*workflowv1alpha1.Transition{
			resolvedTransition("implementing", "resume"),
			resolvedTransition("extra", "escalate"),
		},
	}
	i := slices.IndexFunc(def.GetStates(), func(s *workflowv1alpha1.State) bool { return s.GetName() == "implementing-escalated" })
	if i < 0 {
		t.Fatal("the first workflow has no state implementing-escalated")
	}
	escalated := def.GetStates()[i]
	escalated.Transitions = slices.Insert(escalated.GetTransitions(), len(escalated.GetTransitions())-1, resolvedTransition("extra", "resume"))
	def.States = append(def.States, extra)
	src, err := prototext.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	base[firstworkflow.File] = &fstest.MapFile{Data: src}

	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	wf, err := cfg.workflowFrom(base)
	if err != nil {
		t.Fatalf("workflowFrom = %v, want the workflow loaded", err)
	}
	own := map[string]*workflowv1alpha1.State{}
	for _, s := range wf.Definition().GetStates() {
		own[s.GetName()] = s
	}
	for _, want := range []*workflowv1alpha1.State{extra, escalated} {
		if got := own[want.GetName()]; !proto.Equal(got, want) {
			t.Errorf("Form 31's own state %s is %v, want %v", want.GetName(), got, want)
		}
	}
}

// copyOfTheFirstWorkflow returns a copy of every file of the first workflow,
// and its workflow file parsed.
func copyOfTheFirstWorkflow(t *testing.T) (fstest.MapFS, *workflowv1alpha1.Workflow) {
	t.Helper()
	files := fstest.MapFS{}
	entries, err := fs.ReadDir(firstworkflow.Files(), ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := fs.ReadFile(firstworkflow.Files(), e.Name())
		if err != nil {
			t.Fatal(err)
		}
		files[e.Name()] = &fstest.MapFile{Data: data}
	}
	def := &workflowv1alpha1.Workflow{}
	if err := prototext.Unmarshal(files[firstworkflow.File].Data, def); err != nil {
		t.Fatal(err)
	}
	return files, def
}

// resolvedTransition returns a transition on an answer to an escalation.
func resolvedTransition(target, action string) *workflowv1alpha1.Transition {
	return &workflowv1alpha1.Transition{
		Trigger: &workflowv1alpha1.Trigger{Kind: &workflowv1alpha1.Trigger_Event{Event: events.TypeEscalationResolved}},
		Target:  target, Action: action,
	}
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

// TestTheOwnFullWorkflowPlansTheRequirements: Form 31's own full workflow
// starts at the door check, runs the spec gate after planning, back to
// planning when it fails, and has plan review answer on the plan with the
// planning output and the narratives, as the first workflow does
// (decisions 0318, 0326 and 0327).
//
// Verifies: PRQ-001, PRQ-002, PRQ-004
func TestTheOwnFullWorkflowPlansTheRequirements(t *testing.T) {
	t.Parallel()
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
		door.GetInvoke().GetOutputMessage() != "form31.workflow.v1alpha1.NarrativesCheckOutput" {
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
		inv.GetOutputMessage() != "form31.workflow.v1alpha1.PlanReviewOutput" || !inv.GetNarratives() || !inv.GetPlanningOutput() {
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
// one of the two workflows of Form 31's own runs.
func TestTheOwnConfigurationNamesAnOwnWorkflow(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	w, first := cfg.file.GetWorkflow(), cfg.file.GetFirstWorkflow()
	full := first != nil && !first.GetUntilMergeApproval() && first.GetTasks() == ownFullTasks
	if w != ownSpecWorkflow && !full {
		t.Errorf("the workflow is %q and first_workflow %v, want %q or the whole first workflow with the tasks %s",
			w, first, ownSpecWorkflow, ownFullTasks)
	}
}

// TestTheOwnAdaptersMatchTheirHashes: each adapter and check program that
// the configuration names, when it has been built at its path, has the
// SHA-256 that the configuration gives it (decision 0308). It skips an
// executable that has not been built, as in CI, which does not build the
// adapters.
func TestTheOwnAdaptersMatchTheirHashes(t *testing.T) {
	t.Parallel()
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
	if f := cfg.forge(); f != nil {
		programs = append(programs, program{"the forge adapter", f.Path, f.SHA256})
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
// Form 31's own runs names a model role for each invocation of the built-in
// refinement workflow, a grant for each of them and a max_attempts for each
// of its gates (decisions 0310 and 0359).
//
// Verifies: NCK-006
func TestTheOwnConfigurationServesTheRefinementWorkflow(t *testing.T) {
	t.Parallel()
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

// TestTheOwnFullWorkflowIsTheWholeFirstWorkflow: Form 31's own full workflow is
// the whole first workflow, up to and including the merge: a plan that the
// mergeApproval gate passes in awaiting-approval goes to ready-to-merge. It
// passes the checks of the programs the configuration names, a forge adapter
// among them, the model roles and the grants. Its plan and plan review tasks
// treat commands as PGR-001 and PGR-010 say (own-level OWN-003).
//
// Verifies: OWN-003
func TestTheOwnFullWorkflowIsTheWholeFirstWorkflow(t *testing.T) {
	t.Parallel()
	first, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	full := ownFullWorkflowLoaded(t)
	if !proto.Equal(full.Definition(), first.Definition()) {
		t.Errorf("the full workflow is %v, want the whole first workflow %v", full.Definition(), first.Definition())
	}
	states := map[string]*workflowv1alpha1.State{}
	for _, s := range full.Definition().GetStates() {
		states[s.GetName()] = s
	}
	for _, name := range []string{"ready-to-merge", "merging", "merged"} {
		if states[name] == nil {
			t.Errorf("the full workflow has no state %s", name)
		}
	}
	if states[firstworkflow.Done] != nil {
		t.Errorf("the full workflow has the state %s, which does not merge", firstworkflow.Done)
	}
	if got := targets(states["awaiting-approval"], "mergeApproval"); !slices.Equal(got, []string{"ready-to-merge"}) {
		t.Errorf("the mergeApproval gate goes to %q, want ready-to-merge", got)
	}
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.forge() == nil {
		t.Error("the configuration names no forge adapter")
	}
	checkOwnWorkflow(t, cfg, ownLevel(t), full)
	checkOwnTaskText(t, cfg, full, "plan")
	checkOwnTaskText(t, cfg, full, "review-plan")
	checkTaskMentions(t, full, "plan", "the commands:", "one simple command", "reason", "Refused commands")
	checkTaskMentions(t, full, "review-plan", "no reason", "no task", "broader than")
}

// TestTheOwnTasksTellOnlyRunnersHowToRunCommands: a task text of Form 31's
// full workflow that tells its agent how to run commands belongs to an
// agent state whose model role's grant has the tool for running commands,
// or to a judge or side of an arbitration, which the kernel gives the
// commands of form31-quote, so that no agent is asked for what it is not given
// (decisions 0373 and 0603).
func TestTheOwnTasksTellOnlyRunnersHowToRunCommands(t *testing.T) {
	t.Parallel()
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
		if g := cfg.file.GetGrants()[inv.GetModelRole()]; !slices.Contains(g.GetTools(), harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS) && !kernel.GetsQuoteCommands(s) {
			t.Errorf("the task %s tells the model role %s how to run commands, which neither its grant nor form31-quote gives it", inv.GetTask(), inv.GetModelRole())
		}
	}
	if told == 0 {
		t.Errorf("no task text holds %q, so this test checks nothing", advice)
	}
}

// TestEveryOwnTaskThatMayRunCommandsIsToldHowTo: each agent state of Form 31's
// full workflow that may run commands, because its model role's grant has the
// tool for running commands or because the kernel gives it form31-quote, gets a
// task text that tells it not to join commands, and each other agent state
// gets one that tells it it has no such tool, so that no agent spends a turn
// on a command the harness refuses (E12 closeout: the harness refused 39
// commands in E12's runs, 29 of them joined commands; the #348 build: the plan
// reviewer, told it had no tool, joined 18 form31-quote commands into one line).
func TestEveryOwnTaskThatMayRunCommandsIsToldHowTo(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	wf := ownFullWorkflowLoaded(t)
	const (
		advice     = "Do not join commands with"
		noCommands = "You have no tool for running commands"
	)
	for _, s := range wf.Definition().GetStates() {
		inv := s.GetInvoke()
		if inv.GetKind() != workflowv1alpha1.Invoke_KIND_HARNESS {
			continue
		}
		task, ok := wf.Task(inv.GetTask())
		if !ok {
			t.Fatalf("the state %s names the task %q, which the workflow does not have", s.GetName(), inv.GetTask())
		}
		g := cfg.file.GetGrants()[inv.GetModelRole()]
		if !slices.Contains(g.GetTools(), harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS) && !kernel.GetsQuoteCommands(s) {
			if !strings.Contains(task, noCommands) {
				t.Errorf("the state %s may not run commands as %s, and its task %s does not hold %q", s.GetName(), inv.GetModelRole(), inv.GetTask(), noCommands)
			}
			continue
		}
		if !strings.Contains(task, advice) {
			t.Errorf("the state %s may run commands as %s, and its task %s does not hold %q", s.GetName(), inv.GetModelRole(), inv.GetTask(), advice)
		}
	}
}

// TestTheOwnConfigurationNamesTheGitHubAdapter: Form 31's own configuration names
// the forge adapter adapter-github with the repository form31/form31, so that
// its full workflow, which pushes, passes the check that a workflow that starts
// an external action has one.
//
// Verifies: PUL-006
func TestTheOwnConfigurationNamesTheGitHubAdapter(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	f := cfg.file.GetForge()
	if filepath.Base(f.GetExecutable()) != "adapter-github" || f.GetRepository() != "form31/form31" {
		t.Errorf("the forge section is %v, want the adapter adapter-github with the repository form31/form31", f)
	}
	wf := ownFullWorkflowLoaded(t)
	if !wf.StartsExternalActions() {
		t.Error("the full workflow starts no external action, want it to push")
	}
	if err := checkForgeNamed(cfg, wf); err != nil {
		t.Errorf("checkForgeNamed = %v, want the full workflow accepted", err)
	}
}

// TestTheOwnImplementTaskAsksForTheFollowUps: Form 31's own implement task tells
// the agent to list the work outside the change's scope in followUps.
//
// Verifies: PUL-004
func TestTheOwnImplementTaskAsksForTheFollowUps(t *testing.T) {
	t.Parallel()
	checkTaskMentions(t, ownFullWorkflowLoaded(t), "implement", "followUps")
}

// TestTheOwnTasksAskForTheTitleAndTheSummary: Form 31's own tasks ask the
// planning agent for the plan's title, plan review to judge it and the
// implementer for a summary that is the body of the merge.
//
// Verifies: MSG-001, MSG-003
func TestTheOwnTasksAskForTheTitleAndTheSummary(t *testing.T) {
	t.Parallel()
	wf := ownFullWorkflowLoaded(t)
	checkTaskMentions(t, wf, "plan", "the title: one line that says what the change does", "Do not start it like a trailer")
	checkTaskMentions(t, wf, "review-plan", "Judge the plan's title", "Fail a plan whose title does not say in one line what the change does")
	checkTaskMentions(t, wf, "implement", "The summary is the body of the pull request and of the merge commit",
		"in the third person", "Do not say that the living specs under")
}

// ownFullWorkflowLoaded loads the full workflow of Form 31's own runs, as the
// configuration names it.
func ownFullWorkflowLoaded(t *testing.T) *workflow.Workflow {
	t.Helper()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	wf, err := cfg.workflow()
	if err != nil {
		t.Fatalf("workflow = %v, want the workflow loaded", err)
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
// itself, because cmd/f31 may not import internal/checks/dco (decision
// 0123).
const ownAgentIdentities = "../../.form31/agent-identities.json"

// TestTheOwnAgentEmailsAreTheAgentIdentities: the agent emails of the
// configuration of Form 31's own runs, which the DCO gate does not count as a
// person's sign-off (decision 0405), are the emails of the agent identities
// that make dco reads, so the two lists cannot drift apart.
func TestTheOwnAgentEmailsAreTheAgentIdentities(t *testing.T) {
	t.Parallel()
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

// TestTheOwnTaskTextsDifferFromTheFirstWorkflows: each task text in
// workflows/full differs from the first workflow's text of that task, so
// that Form 31's own runs keep only the texts that are Form 31's own and follow the
// first workflow's texts for every other task (decision 0494).
func TestTheOwnTaskTextsDifferFromTheFirstWorkflows(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	first, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	own := ownFullWorkflowLoaded(t)
	entries, err := os.ReadDir(filepath.Join(cfg.dir, ownFullTasks))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		id := strings.TrimSuffix(e.Name(), ".md")
		// The loader of own already refuses a file that is no task of the
		// workflow; the checks of ok say so here and name the file if not.
		got, ok := own.Task(id)
		if !ok {
			t.Errorf("%s/%s is no task of Form 31's own full workflow", ownFullTasks, e.Name())
			continue
		}
		firsts, ok := first.Task(id)
		if !ok {
			t.Errorf("%s/%s is no task of the first workflow", ownFullTasks, e.Name())
			continue
		}
		// A text that differs only in blank lines or spaces at its ends is
		// still the first workflow's text.
		if strings.TrimSpace(got) == strings.TrimSpace(firsts) {
			t.Errorf("%s/%s is the first workflow's text of the task %s; delete it so that Form 31's own runs use the first workflow's", ownFullTasks, e.Name(), id)
		}
	}
}

// TestEveryTaskThatQuotesAsksForUnits: the task texts of the sides of an
// arbitration, which get no judging rules, and of the second opinion and its
// comparison ask for quotes of units, in the first workflow and in Form 31's own
// full workflow (quote-index QIX-005, judging-evidence EVD-010).
func TestEveryTaskThatQuotesAsksForUnits(t *testing.T) {
	t.Parallel()
	first, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	own := ownFullWorkflowLoaded(t)
	for id, want := range map[string][]string{
		"argue-case":       {"a quote of units of a file", "`form31-quote index <path>`", "`form31-quote show <path> <unit>`"},
		"challenge-case":   {"a quote of units of a file", "`form31-quote index <path>`", "`form31-quote show <path> <unit>`"},
		"answer-questions": {"a quote of the units of a file"},
		"compare-answers":  {"a quote of units of a file"},
	} {
		for name, w := range map[string]interface {
			Task(id string) (string, bool)
		}{"the first workflow": first, "Form 31's own full workflow": own} {
			text, ok := w.Task(id)
			if !ok {
				t.Errorf("%s has no task %s", name, id)
				continue
			}
			checkAsksForUnits(t, id+" of "+name, text, want)
		}
	}
}

// checkAsksForUnits fails the test unless the task text holds each phrase of
// want and none of the wording of typed quotes.
func checkAsksForUnits(t *testing.T, what, text string, want []string) {
	t.Helper()
	for _, phrase := range want {
		if !strings.Contains(text, phrase) {
			t.Errorf("the task %s does not hold %q", what, phrase)
		}
	}
	for _, old := range []string{"quote of the lines", "quote only files as they were", "a quote of a file of"} {
		if strings.Contains(text, old) {
			t.Errorf("the task %s still holds %q", what, old)
		}
	}
}
