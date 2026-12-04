// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"testing"

	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	controlplanev1alpha1 "getpumi.dev/pumi/api/gen/pumi/controlplane/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	factsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/facts/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	policyv1alpha1 "getpumi.dev/pumi/api/gen/pumi/policy/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	"getpumi.dev/pumi/internal/controlplane"
	"getpumi.dev/pumi/internal/controlplane/embeddedlog"
	"getpumi.dev/pumi/internal/controlplane/projections"
)

// publicDefaultLevel loads the level of a clone whose lock, on the trunk,
// chooses the public set's profile default.
func publicDefaultLevel(t *testing.T) controlplane.Config {
	t.Helper()
	version, digest := publicPin(t)
	c := newLevelClone(t)
	c.write("pumi.lock.txtpb", fmt.Sprintf("profile: \"default\"\nprofile_set: \"public\"\nsets { name: \"public\" version: %q digest: %q }\n", version, digest))
	c.commit()
	level, err := c.level()
	if err != nil {
		t.Fatal(err)
	}
	return level
}

// ownRepositoryRoot is the root of the repository, from this package's
// directory.
const ownRepositoryRoot = "../.."

// ownLevel loads the level of the repository's own configuration file,
// .pumi/pumi.txtpb, as pumi run does: it reads the file, parses the lock that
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
	c := newLevelClone(t)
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
	level, err := cfg.plane(t.Context(), c.dir)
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

// checkingRequest appends the request of a check of plan-a, plan-a/1, whose
// input has the tree tree-1 and the base tree tree-0, as the kernel does.
func (p *pumi) checkingRequest() {
	p.t.Helper()
	data, err := events.InvocationRequested(casePlan, &runnerv1alpha1.Invocation{
		Invocation: casePlan + "/1", IdempotencyKey: casePlan + "/1", Role: harnessv1alpha1.Role_ROLE_GATE,
		Component:     &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "checks", Version: "1"},
		Input:         &harnessv1alpha1.Input{Repo: "case", Tree: "tree-1", BaseTree: "tree-0", Task: "run-checks"},
		OutputMessage: "pumi.workflow.v1alpha1.CheckingOutput",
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
}

// decide returns the kernel's decision of action for plan-a with the keys of
// its check's tree.
func (p *pumi) decide(action string) *controlplanev1alpha1.DecideResponse {
	p.t.Helper()
	res, err := p.kernelClient.Decide(p.t.Context(), &controlplanev1alpha1.DecideRequest{
		Action: action, Plan: casePlan,
		Keys: &controlplanev1alpha1.FactKeys{BaseTree: "tree-0", HeadTree: "tree-1", HeadCommit: "commit-1", Invocation: casePlan + "/1"},
	})
	if err != nil {
		p.t.Fatalf("the decision of %s: %v", action, err)
	}
	return res
}

// checked adds plan-a and has a check of it, plan-a/1, claimed and reported
// as succeeded with the output and the usage.
func (p *pumi) checked(output string, usage *eventsv1alpha1.InvocationResult_Usage) {
	p.t.Helper()
	addPlanA(p)
	p.checkingRequest()
	p.claim()
	p.report(&eventsv1alpha1.InvocationResult{Invocation: casePlan + "/1", Usage: usage, Output: output},
		eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, p.claims[casePlan+"/1"].GetLeaseNumber())
}

// expectChecks fails the test unless the checks gate is allowed when allow is
// true, and denied otherwise, with the policy by among those that decided it,
// and the merge is denied, by mergeBy among the policies when it is not
// empty, and not by invariant.approved-head when headDenies is false.
func (p *pumi) expectChecks(allow bool, by, mergeBy string, headDenies bool) {
	p.t.Helper()
	checks := p.decide("checks")
	if allowed := checks.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW; allowed != allow {
		p.t.Errorf("checks: outcome %v by %q, want allow %v", checks.GetOutcome(), checks.GetDeterminingPolicies(), allow)
	}
	if !slices.Contains(checks.GetDeterminingPolicies(), by) {
		p.t.Errorf("checks decided by %q, want %s among them", checks.GetDeterminingPolicies(), by)
	}
	merge := p.decide("merge")
	if merge.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW {
		p.t.Errorf("merge: allowed by %q, want a denial", merge.GetDeterminingPolicies())
	}
	if mergeBy != "" && !slices.Contains(merge.GetDeterminingPolicies(), mergeBy) {
		p.t.Errorf("merge decided by %q, want %s among them", merge.GetDeterminingPolicies(), mergeBy)
	}
	if denied := slices.Contains(merge.GetDeterminingPolicies(), "invariant.approved-head"); denied != headDenies {
		p.t.Errorf("merge decided by %q, want invariant.approved-head among them %v", merge.GetDeterminingPolicies(), headDenies)
	}
}

// headStateOf returns a projection that gives head.state as the head at the
// commit commit-1 with the tree tree, up to date or not, for a plan that the
// log holds, as E11's forge adapter will (decision 0379).
func headStateOf(tree string, upToDate bool) projections.Projection {
	head := &factsv1alpha1.HeadState{Change: "1", Value: &factsv1alpha1.HeadState_State{Commit: "commit-1", Tree: tree, UpToDate: upToDate}}
	return projections.Projection{
		Fact:  "head.state",
		Types: []string{events.TypePlanAdded},
		Project: func(_ projections.Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			if len(evs) == 0 {
				return nil, nil
			}
			return head, nil
		},
	}
}

// TestTheScopeGateHoldsAtTheLevelsAProjectRuns: at the level that a lock gives,
// which chooses the public set's profile default, a check's request and result
// in the log with paths.outside empty decide the scope gate allowed by
// gate.scope, and with Makefile in it denied; at the level of the repository's
// own .pumi/pumi.txtpb, the self-development level, which warns the scope gate,
// Makefile outside the plan passes by gate.warn with one warning.raised
// (plan-scope SCP-007).
//
// Verifies: SCP-007
func TestTheScopeGateHoldsAtTheLevelsAProjectRuns(t *testing.T) {
	levels := []struct {
		name  string
		load  func(*testing.T) controlplane.Config
		warns bool
	}{
		{"the public default profile", publicDefaultLevel, false},
		{"the repository's own file", ownLevel, true},
	}
	for _, l := range levels {
		t.Run(l.name, func(t *testing.T) {
			level := l.load(t)
			t.Run("no path outside the plan", func(t *testing.T) { expectScope(t, level, checksGoodOutput, true, "gate.scope", 0) })
			t.Run("Makefile outside the plan", func(t *testing.T) {
				if l.warns {
					expectScope(t, level, checksOutsideOutput, true, "gate.warn", 1)
				} else {
					expectScope(t, level, checksOutsideOutput, false, "", 0)
				}
			})
		})
	}
}

// expectScope fails the test unless the scope gate of plan-a, whose check
// reported output, is allowed when allow is true, and denied otherwise, at the
// level, by the policy by among those that decided it when it is not empty,
// with as many warnings in the log as warnings.
func expectScope(t *testing.T, level controlplane.Config, output string, allow bool, by string, warnings int) {
	t.Helper()
	p := newPumi(t, nil, caseSettings{}, nil, 0)
	p.level = &level
	p.startPlane()
	p.checked(output, underCaps)
	got := p.decide("scope")
	if allowed := got.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW; allowed != allow {
		t.Fatalf("scope: outcome %v by %q, want allow %v", got.GetOutcome(), got.GetDeterminingPolicies(), allow)
	}
	if by != "" && !slices.Contains(got.GetDeterminingPolicies(), by) {
		t.Errorf("scope decided by %q, want %s among them", got.GetDeterminingPolicies(), by)
	}
	if n := p.warnings(); n != warnings {
		t.Errorf("the log has %d warnings, want %d", n, warnings)
	}
}

// TestTheBasicsHoldAtTheLevelsAProjectRuns: at the level that a lock gives,
// which chooses the public set's profile default, and at the level of the
// repository's own .pumi/pumi.txtpb, a check's request and result in the log
// decide the checks gate: it passes checks that found nothing, and is denied
// by the invariant for failing tests, for a protected path that changed and for
// usage over a hard cap. The merge is denied in each case, by the same
// invariant when head.state is up to date at the plan's tree, and also when the
// checks passed, because no projection gives head.state yet, so the fact of
// the head, stale or not, is missing. Given head.state, as E11's forge adapter
// will give it, invariant.approved-head denies the merge of a stale head and of
// a head at another tree, and does not deny a head that is up to date at the
// plan's tree (basics-never-land BAS-010, decision 0379).
//
// Verifies: BAS-010
func TestTheBasicsHoldAtTheLevelsAProjectRuns(t *testing.T) {
	levels := map[string]func(*testing.T) controlplane.Config{
		"the public default profile": publicDefaultLevel,
		"the repository's own file":  ownLevel,
	}
	for name, load := range levels {
		t.Run(name, func(t *testing.T) {
			level := load(t)
			upToDate := []projections.Projection{headStateOf("tree-1", true)}
			over := &eventsv1alpha1.InvocationResult_Usage{
				Tokens: level.HardCaps.Tokens + 1, CostMicrodollars: 1, Seconds: 1,
			}
			for _, c := range []struct {
				name       string
				output     string
				usage      *eventsv1alpha1.InvocationResult_Usage
				head       []projections.Projection
				allow      bool
				by         string
				mergeBy    string
				headDenies bool
			}{
				{"the checks passed, with no head.state", checksGoodOutput, underCaps, nil, true, "core.checks", "", false},
				{"the tests failed", checksFailOutput, underCaps, upToDate, false, "invariant.verify", "invariant.verify", false},
				{"a protected path changed", checksProtectedOutput, underCaps, upToDate, false, "invariant.protected-paths", "invariant.protected-paths", false},
				{"usage is over a hard cap", checksGoodOutput, over, upToDate, false, "invariant.caps", "invariant.caps", false},
				{"the head is stale", checksGoodOutput, underCaps, []projections.Projection{headStateOf("tree-1", false)},
					true, "core.checks", "invariant.approved-head", true},
				{"the head is at another tree", checksGoodOutput, underCaps, []projections.Projection{headStateOf("tree-2", true)},
					true, "core.checks", "invariant.approved-head", true},
				{"the head is up to date at the plan's tree", checksGoodOutput, underCaps, upToDate, true, "core.checks", "", false},
			} {
				t.Run(c.name, func(t *testing.T) {
					p := newPumi(t, nil, caseSettings{}, nil, 0)
					withHead := level
					withHead.ExtraProjections = c.head
					p.level = &withHead
					p.startPlane()
					p.checked(c.output, c.usage)
					p.expectChecks(c.allow, c.by, c.mergeBy, c.headDenies)
				})
			}
		})
	}
}
