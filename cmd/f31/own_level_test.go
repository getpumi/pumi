// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"io/fs"
	"os"
	"path"
	"slices"
	"testing"

	"google.golang.org/protobuf/encoding/prototext"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	policyv1alpha1 "form31.dev/form31/api/gen/form31/policy/v1alpha1"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/kernel/firstworkflow"
	"form31.dev/form31/internal/kernel/refinement"
	"form31.dev/form31/internal/kernel/workflow"
)

// TestForm31sOwnConfigurationNamesItsLevel: .form31/form31.txtpb names a lock and has
// no settings section, and the level that f31 loads from the lock and the
// set's files as the trunk of a clone holds them chooses the profile
// self-development of a set that is not public, with the public set's policies
// first, which is also the scenario of choose-how-strict LVL-010 for Form 31's own
// configuration file (own-level OWN-001).
//
// Verifies: OWN-001, LVL-010
func TestForm31sOwnConfigurationNamesItsLevel(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.file.GetPolicyLock() == "" {
		t.Error("the configuration file names no lock")
	}
	if cfg.file.GetSettings() != nil {
		t.Errorf("the configuration file has the settings section %v, want none", cfg.file.GetSettings())
	}
	level := ownLevel(t)
	lock := &policyv1alpha1.Lock{}
	if err := prototext.Unmarshal([]byte(level.Lock.Text), lock); err != nil {
		t.Fatalf("the level's lock does not parse: %v", err)
	}
	if lock.GetProfile() != "self-development" || lock.GetProfileSet() == "" || lock.GetProfileSet() == "public" {
		t.Errorf("the lock chooses the profile %q of the set %q, want self-development of a set that is not public", lock.GetProfile(), lock.GetProfileSet())
	}
	if len(level.Policies) == 0 || level.Policies[0].Name != "public/gates.cedar" {
		t.Errorf("the policies are %v, want the public set's first", level.Policies)
	}
}

// TestTheOwnLockNamesThePublicDefaultAsItsShadowProfile: the level of
// .form31/form31.txtpb chooses the profile self-development of the set form31, names
// the profile default of the set public as its shadow profile, and has shadow
// settings, so that Form 31's own runs record what the public default would have
// decided (shadow-profile SHD-008).
//
// Verifies: SHD-008
func TestTheOwnLockNamesThePublicDefaultAsItsShadowProfile(t *testing.T) {
	t.Parallel()
	level := ownLevel(t)
	lock := &policyv1alpha1.Lock{}
	if err := prototext.Unmarshal([]byte(level.Lock.Text), lock); err != nil {
		t.Fatalf("the level's lock does not parse: %v", err)
	}
	if lock.GetProfile() != "self-development" || lock.GetProfileSet() != "form31" {
		t.Errorf("the lock chooses the profile %q of the set %q, want self-development of form31", lock.GetProfile(), lock.GetProfileSet())
	}
	if lock.GetShadowProfile() != "default" || lock.GetShadowProfileSet() != "public" {
		t.Errorf("the lock names the shadow profile %q of the set %q, want default of public", lock.GetShadowProfile(), lock.GetShadowProfileSet())
	}
	if level.Shadow == nil {
		t.Error("the level has no shadow settings")
	}
}

// TestTheOwnLevelAnswersBlind: the level of .form31/form31.txtpb, loaded from a
// clone of the repository's trunk, leaves show_answers of the ambiguity gate
// unset, so the second opinion is blind (blind-second-opinion BSO-006).
//
// Verifies: BSO-006
func TestTheOwnLevelAnswersBlind(t *testing.T) {
	t.Parallel()
	if ownLevel(t).Settings.AnswersShown {
		t.Error("Form 31's own level shows the answers, want it blind (decision 0432)")
	}
}

// TestEveryGateHasItsAttemptsAtBothLevels: at the level that a lock gives,
// which chooses the public set's profile default, and at Form 31's own level, each
// gate of the schema but confirmation that a state decides in the first
// workflow, in Form 31's own full workflow or in the refinement workflow has
// maxAttempts above 0, and so has the retry of an invocation in doubt (own-level
// OWN-002).
//
// Verifies: OWN-002
func TestEveryGateHasItsAttemptsAtBothLevels(t *testing.T) {
	t.Parallel()
	first, err := firstworkflow.Load()
	if err != nil {
		t.Fatal(err)
	}
	refine, err := refinement.Load()
	if err != nil {
		t.Fatal(err)
	}
	workflows := map[string]*workflow.Workflow{
		"the first workflow":          first,
		"Form 31's own full workflow": ownFullWorkflowLoaded(t),
		"the refinement workflow":     refine,
	}
	levels := map[string]func(*testing.T) controlplane.Config{
		"the public default profile": publicDefaultLevel,
		"the repository's own file":  ownLevel,
	}
	for levelName, load := range levels {
		level := load(t)
		for name, wf := range workflows {
			t.Run(levelName+", "+name, func(t *testing.T) {
				t.Parallel()
				checkAttempts(t, level.Settings.MaxAttempts, wf)
			})
		}
	}
}

// The outputs of the checks of the door at the tree tree-1, which the cases of
// OWN-004 decide: narratives.valid true and false, and a plan review that fails
// the plan.
const (
	ownDoorValidOutput    = `{"narrativesValid":{"tree":"tree-1","specAdapterVersion":"adapter-openspec v0.1.0, openspec 2.2.0","value":true},"changeNarrative":"A narrative."}`
	ownDoorNotValidOutput = `{"narrativesValid":{"tree":"tree-1","specAdapterVersion":"adapter-openspec v0.1.0, openspec 2.2.0"}}`
	ownReviewFailsOutput  = `{"verdict":"VERDICT_FAIL","reason":"The plan does not serve the narrative.",` + pointsField + `}`
)

// warnedGates returns the gates that the warning.raised events of the log name.
func (p *form31) warnedGates() []string {
	p.t.Helper()
	var gates []string
	for _, e := range p.events() {
		if e.GetType() != events.TypeWarningRaised {
			continue
		}
		var w eventsv1alpha1.WarningRaised
		if err := e.GetProtoData().UnmarshalTo(&w); err != nil {
			p.t.Fatal(err)
		}
		gates = append(gates, w.GetGate())
	}
	return gates
}

// expectWarnings fails the test unless the log's warnings name the gates.
func (p *form31) expectWarnings(gates ...string) {
	p.t.Helper()
	if got := p.warnedGates(); !slices.Equal(got, gates) {
		p.t.Errorf("the log has warnings for %q, want %q", got, gates)
	}
}

// judgedPlan returns a run at the level with plan-a added, started on a new
// plane.
func judgedPlan(t *testing.T, level controlplane.Config) *form31 {
	t.Helper()
	p := newForm31(t, nil, caseSettings{}, nil, 0)
	p.level = &level
	p.startPlane()
	addPlanA(p)
	return p
}

// checkOfGate decides gate at the level for a plan whose second invocation, a
// run of the output message with the output, is the plan's last, and fails the
// test unless the gate is allowed, by the policy by, when allow is true, and
// denied otherwise, with no warning.
func checkOfGate(t *testing.T, level controlplane.Config, gate, message, output string, allow bool, by string) {
	t.Helper()
	p := judgedPlan(t, level)
	p.judgedRun(gate, casePlan+"/2", message, harnessv1alpha1.Role_ROLE_GATE, "OpenAI", output)
	expectDecision(t, "the "+gate+" gate", p.decideOn(gate), allow, by)
	p.expectWarnings()
}

// planReviewRun returns a run at the level whose plan review gave output, from
// another maker than the planning run, so that no maker warning is raised.
func planReviewRun(t *testing.T, level controlplane.Config, output string) *form31 {
	t.Helper()
	p := judgedPlan(t, level)
	p.judgedRun("", casePlan+"/1", "form31.workflow.v1alpha1.PlanningOutput", harnessv1alpha1.Role_ROLE_AGENT, "Anthropic", planningOutputNoChange)
	p.judgedRun("planReview", casePlan+"/2", "form31.workflow.v1alpha1.PlanReviewOutput", harnessv1alpha1.Role_ROLE_GATE, "OpenAI", output)
	return p
}

// checkPlanReviewAtLevel fails the test unless the planReview gate at the level
// passes a review that passes the plan, and denies one that fails it, with no
// warning.
func checkPlanReviewAtLevel(t *testing.T, level controlplane.Config) {
	t.Helper()
	t.Run("the planReview gate passes a review that passes the plan", func(t *testing.T) {
		t.Parallel()
		p := planReviewRun(t, level, reviewNoAgreement)
		expectDecision(t, "the planReview gate", p.decideOn("planReview"), true, "gate.planReview")
		p.expectWarnings()
	})
	t.Run("the planReview gate denies a review that fails the plan", func(t *testing.T) {
		t.Parallel()
		p := planReviewRun(t, level, ownReviewFailsOutput)
		expectDecision(t, "the planReview gate", p.decideOn("planReview"), false, "")
		p.expectWarnings()
	})
}

// TestTheJudgmentGatesOfTheRunHoldAtBothLevels: at the level that a lock gives,
// which chooses the public set's profile default, and at Form 31's own level, the
// door, spec and refinementCheck gates pass a tree that their check passes and
// deny one that it fails, and the planReview gate passes a review that passes
// the plan and denies one that fails it, with no warning (own-level OWN-004,
// decision 0493).
//
// Verifies: OWN-004
func TestTheJudgmentGatesOfTheRunHoldAtBothLevels(t *testing.T) {
	t.Parallel()
	levels := []struct {
		name string
		load func(*testing.T) controlplane.Config
	}{
		{"the public default profile", publicDefaultLevel},
		{"the repository's own file", ownLevel},
	}
	checks := []struct {
		gate, message, pass, fail, by string
	}{
		{"door", "form31.workflow.v1alpha1.NarrativesCheckOutput", ownDoorValidOutput, ownDoorNotValidOutput, "gate.door"},
		{"spec", "form31.workflow.v1alpha1.SpecCheckOutput", plannedSpecValid, plannedSpecNotValid, "gate.spec"},
		{"refinementCheck", "form31.workflow.v1alpha1.RefinementCheckOutput", checkAcceptOutput, checkSendBackOutput, "gate.refinementCheck"},
	}
	for _, l := range levels {
		t.Run(l.name, func(t *testing.T) {
			t.Parallel()
			level := l.load(t)
			for _, c := range checks {
				t.Run("the "+c.gate+" gate passes a tree that its check passes", func(t *testing.T) {
					t.Parallel()
					checkOfGate(t, level, c.gate, c.message, c.pass, true, c.by)
				})
				t.Run("the "+c.gate+" gate denies a tree that its check fails", func(t *testing.T) {
					t.Parallel()
					checkOfGate(t, level, c.gate, c.message, c.fail, false, "")
				})
			}
			checkPlanReviewAtLevel(t, level)
		})
	}
}

// ownRepositoryRoot is the root of the repository, from this package's
// directory.
const ownRepositoryRoot = "../.."

// ownLevel loads the level of the repository's own configuration file,
// .form31/form31.txtpb, as f31 run does: it reads the file, parses the lock that
// it names from the repository, copies the lock and every file of the
// directory of each set that the lock pins with a directory into a new clone
// at the same paths, commits them on main, and loads the level from that
// trunk (own-level OWN-001).
func ownLevel(t *testing.T) controlplane.Config {
	t.Helper()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatal(err)
	}
	lockPath := cfg.file.GetPolicyLock()
	if lockPath == "" {
		t.Fatalf("%s names no lock", ownConfig)
	}
	src := openRoot(t, ownRepositoryRoot)
	// The level is read from .form31/form31.txtpb, so the clone needs no
	// configuration file of its own.
	c := newBareLevelClone(t)
	dst := openRoot(t, c.dir)
	copyOwnFile(t, src, dst, lockPath)
	lockText, err := src.ReadFile(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	lock := &policyv1alpha1.Lock{}
	if err := prototext.Unmarshal(lockText, lock); err != nil {
		t.Fatalf("the lock %s does not parse: %v", lockPath, err)
	}
	for _, s := range lock.GetSets() {
		if s.GetDirectory() != "" {
			copyOwnDirectory(t, src, dst, s.GetDirectory())
		}
	}
	c.commit()
	level, err := cfg.plane(t.Context(), plainClone(c.dir))
	if err != nil {
		t.Fatal(err)
	}
	return level
}

// openRoot opens the directory dir as a root, which the test closes.
func openRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

// copyOwnFile copies the file at name of the root src to the same path of the
// root dst, with the directories of the path.
func copyOwnFile(t *testing.T, src, dst *os.Root, name string) {
	t.Helper()
	data, err := src.ReadFile(name)
	if err != nil {
		t.Fatalf("cannot read %s of the repository: %v", name, err)
	}
	if err := dst.MkdirAll(path.Dir(name), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := dst.WriteFile(name, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// copyOwnDirectory copies every file of the directory dir of the root src to
// the same paths of the root dst.
func copyOwnDirectory(t *testing.T, src, dst *os.Root, dir string) {
	t.Helper()
	err := fs.WalkDir(src.FS(), dir, func(name string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			copyOwnFile(t, src, dst, name)
		}
		return err
	})
	if err != nil {
		t.Fatalf("cannot copy the directory %s of the repository: %v", dir, err)
	}
}

// TestTheOwnLevelEnforcesPlanReviewAndConformance: Form 31's own level sets the
// response of planReview and conformance to enforce, so that a plan review or
// an audit that still fails after its attempts goes to arbitration, and the
// scope gate still warns (own-level OWN-004, decision 0493).
//
// Verifies: OWN-004
func TestTheOwnLevelEnforcesPlanReviewAndConformance(t *testing.T) {
	t.Parallel()
	level := ownLevel(t)
	for _, gate := range []string{"planReview", "conformance"} {
		if got := level.Settings.Responses[gate]; got == controlplane.Warn {
			t.Errorf("the own level's response of %s is %q, want enforce", gate, got)
		}
	}
	if got := level.Settings.Responses["scope"]; got != controlplane.Warn {
		t.Errorf("the own level's response of scope is %q, want %q", got, controlplane.Warn)
	}
}
