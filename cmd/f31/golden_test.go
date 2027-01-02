// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"form31.dev/form31/api/events"
	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	"form31.dev/form31/api/gen/form31/controlplane/v1alpha1/controlplanev1alpha1connect"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	"form31.dev/form31/api/gen/form31/runner/v1alpha1/runnerv1alpha1connect"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/controlplane/clocktest"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/controlplane/policysets"
	"form31.dev/form31/internal/kernel"
	"form31.dev/form31/internal/kernel/refinement"
	"form31.dev/form31/internal/kernel/workflow"
)

// The golden event-sequence cases (decision 0183). Each case is a directory
// testdata/golden/<workflow>/<case> that holds log.jsonl, the log the case
// gives, and sources.md, the regime requirements and tests it comes from,
// and may hold settings.json, the settings of the control plane that the
// case runs with. <workflow> names the directory of internal/kernel/testdata
// that holds the workflow the case runs on.
//
// The test plays a case: it starts the embedded control plane and the
// kernel on a new log and, each time the kernel waits, does what the next
// line of the case asks of someone other than the kernel. A lease.granted
// line is a scripted runner's Claim, an invocation.result line its Report,
// with the outcome of the invocation.finished line after it, a
// lease.expired line a move of the control plane's time past the lease
// timeout, and a line
// whose source starts with /person a person's Append, such as the
// plan.added of each plan (decision 0198); a decision.made line whose cause
// is the person's line after it is the control plane's decision of that
// line's permission, which the person's Append writes with it (decision
// 0156). When the kernel
// waits and the next line is the kernel's own, or a decision that the
// kernel asks for, only a restart lets the kernel go on, so the test stops
// form31 and starts it again (decision 0182). At the end the log must be the
// case: event ids, prevhash and the log_head of a decision are compared by
// shape, and a cause, the decision of a transition and the escalation of
// an answer by the line of the event they name.
//
// Each case also runs with a restart at every position: at each position
// where a write to the log ended, the test starts f31 on the first lines
// of the log, sends the events of the lines after it that the kernel waits
// for, starts the kernel and plays the rest. Each run must give the case.

// update rewrites each case's log.jsonl from a run of its seed.
var update = flag.Bool("update", false, "rewrite each golden case's log.jsonl from a run of its seed")

// goldenDir holds the cases, and workflowsDir the workflows they run on.
const (
	goldenDir    = "testdata/golden"
	workflowsDir = "../../internal/kernel/testdata"
)

// The identities of the case's callers, and the plan and track of the
// cases that run one plan.
const (
	casePlan      = "plan-a"
	caseTrack     = "main"
	runnerName    = "runner-1"
	personName    = "person-1"
	personSource  = "/person/" + personName
	idleTimeout   = 10 * time.Second
	claimWaitTime = 5 * time.Second
)

// base is the part of each invocation document that the wiring of the
// cases sets (decision 0165).
func base(s caseSettings) *runnerv1alpha1.Invocation {
	doc := &runnerv1alpha1.Invocation{
		Component: &harnessv1alpha1.Component{Name: "scripted", Version: "1"},
		Input:     &harnessv1alpha1.Input{Repo: "case", Tree: "tree-0"},
		Budget:    s.Budget,
	}
	// The ceiling holds the commands of the case's settings, which decides
	// whether an arbitration or a person answers a request for a command
	// (requirement EXC-005).
	if len(s.Ceiling) > 0 {
		doc.Capabilities = &harnessv1alpha1.Capabilities{Commands: s.Ceiling}
	}
	return doc
}

// caseSettings are the settings of the control plane that a case runs
// with, read from its settings.json.
type caseSettings struct {
	// Parallelism is the parallelism setting (decision 0189); 0 counts as
	// 1.
	Parallelism int `json:"parallelism"`
	// MaxAttempts is the profile's maxAttempts, by gate or by "in-doubt"
	// (decision 0201).
	MaxAttempts map[string]int64 `json:"maxAttempts"`
	// Reviewers is the profile's reviewers setting by gate, which the control
	// plane's policies and the kernel's rounds read (model-judgment JDG-008).
	Reviewers map[string]int64 `json:"reviewers"`
	// Budget is the budget of each invocation document, which is what a
	// lost run counts as having spent (decision 0191).
	Budget *harnessv1alpha1.Usage `json:"budget"`
	// ActionHappened is the fake answer of the adapter of an external
	// action in doubt to whether the action happened (decision 0202).
	ActionHappened bool `json:"actionHappened"`
	// ArchiveStep is the project's archive step, by its name in
	// form31.config.v1alpha1.Project.ArchiveStep, or empty for after implementing
	// (decisions 0278 and 0296).
	ArchiveStep string `json:"archiveStep"`
	// Responses is the profile's response by gate, warn or enforce, and
	// ApprovalRequired whether a gate requires a person's approval
	// (warn-instead-of-stop WRN-001 and WRN-006).
	Responses        map[string]string `json:"responses"`
	ApprovalRequired map[string]bool   `json:"approvalRequired"`
	// WarningsCap is the profile's warningsCap.
	WarningsCap int64 `json:"warningsCap"`
	// TrunkTree is the tree of the trunk that each plan starts from, which
	// is the plan's base tree and the base tree of its invocations (decision
	// 0285); empty gives no trunk, and no base tree.
	TrunkTree string `json:"trunkTree"`
	// OutsideChecksEnforced and OutsideChecksWarned are the outside checks that
	// the profile requires, enforced and warned (merge gates MRG-008). With
	// none, the outsideChecks gate passes by gate.outsideChecks once the plan
	// has a head commit.
	OutsideChecksEnforced []string `json:"outsideChecksEnforced"`
	OutsideChecksWarned   []string `json:"outsideChecksWarned"`
	// MetricThresholds are the profile's metric thresholds, by metric name,
	// which the control plane's policies and the kernel read: with none, the
	// kernel requests no measurement (code-metrics MTR-004 and MTR-006).
	MetricThresholds map[string]int64 `json:"metricThresholds"`
	// Models is the model and maker of each model role, from which the kernel
	// chooses the model roles of an arbitration's challenger and arbitrator
	// (arbitration ARB-006); with none, no dispute is argued.
	Models map[string]kernel.Model `json:"models"`
	// Ceiling is the commands of the project's ceiling, which the capabilities of
	// the base invocation hold, and ProtectedPaths the project's protected path
	// patterns (requirements EXC-003 and EXC-005).
	Ceiling        []string `json:"ceiling"`
	ProtectedPaths []string `json:"protectedPaths"`
}

// archiveStep returns the project's archive step of the settings s.
func (s caseSettings) archiveStep(t *testing.T) configv1alpha1.Project_ArchiveStep {
	t.Helper()
	if s.ArchiveStep == "" {
		return configv1alpha1.Project_ARCHIVE_STEP_UNSPECIFIED
	}
	v, ok := configv1alpha1.Project_ArchiveStep_value[s.ArchiveStep]
	if !ok {
		t.Fatalf("settings.json: the archive step %q is unknown", s.ArchiveStep)
	}
	return configv1alpha1.Project_ArchiveStep(v)
}

// readSettings returns the settings of the case in dir, from its
// settings.json, or none when it has no such file.
func readSettings(t *testing.T, dir string) caseSettings {
	t.Helper()
	var s caseSettings
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); errors.Is(err, os.ErrNotExist) {
		return s
	}
	dec := json.NewDecoder(bytes.NewReader(readFile(t, dir, "settings.json")))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		t.Fatalf("%s/settings.json: %v", dir, err)
	}
	return s
}

// planeConfig is the wiring of the control plane: the core invariants and
// policies and the public set's policies, the case's settings, the default hard caps and long
// leases, so that a lease does not expire while a case runs.
func planeConfig(s caseSettings) controlplane.Config {
	public, err := policysets.PublicPolicies()
	if err != nil {
		panic(err)
	}
	return controlplane.Config{
		Policies: public,
		Settings: controlplane.Settings{
			Parallelism: s.Parallelism, MaxAttempts: s.MaxAttempts, Reviewers: s.Reviewers,
			Responses: s.Responses, ApprovalRequired: s.ApprovalRequired, WarningsCap: s.WarningsCap,
			MetricThresholds:      s.MetricThresholds,
			OutsideChecksEnforced: s.OutsideChecksEnforced, OutsideChecksWarned: s.OutsideChecksWarned,
		},
		HardCaps:     policy.DefaultHardCaps(),
		Project:      controlplane.Project{Name: "case"},
		LeaseTimeout: time.Hour,
		ClaimWait:    claimWaitTime,
	}
}

// form31 is one run of the embedded control plane and the kernel on a clone.
type form31 struct {
	t        *testing.T
	clone    string
	wf       *workflow.Workflow
	settings caseSettings
	// clock is the control plane's time, which moves only when a case
	// lets a lease expire.
	clock *clocktest.Clock

	log          *embeddedlog.Log
	reader       controlplanev1alpha1connect.ControlPlaneServiceClient
	kernelClient controlplanev1alpha1connect.ControlPlaneServiceClient
	runner       runnerv1alpha1connect.RunnerServiceClient
	person       controlplanev1alpha1connect.ControlPlaneServiceClient

	stopKernel context.CancelFunc
	done       chan error
	idle       chan uint64
	// mu guards writes, which the kernel's Wrote adds to.
	mu sync.Mutex
	// writes are the positions at which a write to the log ended.
	writes []uint64
	// claims are the Claim responses by invocation.
	claims map[string]*runnerv1alpha1.ClaimResponse
	// trunk, when set, is the kernel's Trunk (decision 0209).
	trunk func(context.Context) (kernel.TrunkHead, error)
	// level, when set, is the control plane's whole configuration, read from
	// a lock or a configuration file, in place of the one that the settings
	// make.
	level *controlplane.Config
	// seen are the events that events has read, in log order. The log is
	// only appended to and its positions count from 1 with no gap, and
	// events reads every event with no filter, so len(seen) is the position
	// of the last event read and events asks only for those after it. Only
	// the test's goroutine calls events, so seen needs no lock.
	seen []*cloudeventsv1.CloudEvent
}

// newClone creates a git repository with one commit and returns its
// working tree. The commands have constant arguments, because gosec
// reports a command built from variables (G204). The directory's name is
// short, because the log's socket is in it, a socket's path has at most 107
// bytes on Linux, and the test's name is in the path too.
func newClone(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "c")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	git(t, dir, exec.CommandContext(t.Context(), "git", "init", "--quiet", "--initial-branch=main"))
	git(t, dir, exec.CommandContext(t.Context(), "git", "commit", "--quiet", "--allow-empty", "--message=first"))
	return dir
}

// git runs cmd in dir, without the user's and the system's configuration,
// with the variables env added to its environment.
func git(t *testing.T, dir string, cmd *exec.Cmd, env ...string) {
	t.Helper()
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(),
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Author", "GIT_AUTHOR_EMAIL=author@example.com",
		"GIT_COMMITTER_NAME=Committer", "GIT_COMMITTER_EMAIL=committer@example.com"), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s: %v\n%s", cmd, err, stderr.String())
	}
}

// logFiles returns the paths of log.jsonl and head of the clone's log
// (decision 0157).
func logFiles(clone string) (string, string) {
	dir := filepath.Join(clone, ".git", "form31")
	return filepath.Join(dir, "log.jsonl"), filepath.Join(dir, "head")
}

// newForm31 returns a run with the settings s on a new clone whose log holds
// the first n lines of lines, the lines of a log.jsonl, committed by its
// head file.
func newForm31(t *testing.T, wf *workflow.Workflow, s caseSettings, lines [][]byte, n uint64) *form31 {
	t.Helper()
	p := &form31{t: t, clone: newClone(t), wf: wf, settings: s, clock: clocktest.New(), claims: map[string]*runnerv1alpha1.ClaimResponse{}}
	if n > 0 {
		logPath, headPath := logFiles(p.clone)
		if err := os.MkdirAll(filepath.Dir(logPath), 0o750); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		for _, line := range lines[:n] {
			buf.Write(line)
			buf.WriteByte('\n')
		}
		if err := os.WriteFile(logPath, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		head, err := json.Marshal(map[string]any{"position": n, "hash": events.HashOf(lines[n-1])})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(headPath, head, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(p.stop)
	return p
}

// startPlane opens the log and starts the control plane with the clients
// of the scripted runner and the person.
func (p *form31) startPlane() {
	p.t.Helper()
	log, err := embeddedlog.Open(p.t.Context(), p.clone)
	if err != nil {
		p.t.Fatal(err)
	}
	p.log = log
	cfg := planeConfig(p.settings)
	if p.level != nil {
		cfg = *p.level
		cfg.LeaseTimeout, cfg.ClaimWait = time.Hour, claimWaitTime
	}
	cfg.Clock = p.clock
	svc, err := controlplane.New(log, cfg)
	if err != nil {
		p.t.Fatal(err)
	}
	dial := func(id controlplane.Identity) controlplanev1alpha1connect.ControlPlaneServiceClient {
		c, err := svc.Client(id)
		if err != nil {
			p.t.Fatal(err)
		}
		return controlplanev1alpha1connect.NewControlPlaneServiceClient(c)
	}
	runner, err := svc.Client(controlplane.Identity{
		Caller: controlplane.CallerRunner, Principal: runnerName, Roles: []string{controlplane.RoleAgent, controlplane.RoleGate},
		Tenant: embeddedlog.Tenant,
	})
	if err != nil {
		p.t.Fatal(err)
	}
	p.runner = runnerv1alpha1connect.NewRunnerServiceClient(runner)
	p.person = dial(controlplane.Identity{
		Caller: controlplane.CallerPerson, Principal: personName, Roles: []string{"maintainer"}, Tenant: embeddedlog.Tenant,
	})
	p.reader = p.person
	p.kernelClient = dial(controlplane.Identity{Caller: controlplane.CallerKernel, Principal: "kernel", Tenant: embeddedlog.Tenant})
}

// startKernel starts the kernel, with the parallelism setting of the
// control plane, as the wiring of f31 gives it.
func (p *form31) startKernel() {
	ctx, cancel := context.WithCancel(context.Background())
	p.stopKernel = cancel
	p.done = make(chan error, 1)
	p.idle = make(chan uint64, 64)
	refinementWf, err := refinement.Load()
	if err != nil {
		p.t.Fatal(err)
	}
	trunk := p.trunk
	if trunk == nil && p.settings.TrunkTree != "" {
		head := kernel.TrunkHead{Tree: p.settings.TrunkTree, Commit: "commit-of-" + p.settings.TrunkTree}
		trunk = func(context.Context) (kernel.TrunkHead, error) { return head, nil }
	}
	settings := planeConfig(p.settings).Settings
	if p.level != nil {
		settings = p.level.Settings
	}
	cfg := kernel.Config{
		Client: p.kernelClient, Workflow: p.wf, Refinement: refinementWf, Base: base(p.settings),
		Parallelism: planeConfig(p.settings).Settings.Parallelism,
		Reviewers:   settings.Reviewers,
		Models:      p.settings.Models,
		// The level's show_answers setting, blind by default (blind-second-opinion
		// BSO-002).
		AnswersShown: settings.AnswersShown,
		// The kernel gives the thresholds to the measurement of the budgets
		// states, and requests none with no threshold (code-metrics MTR-006).
		MetricThresholds: settings.MetricThresholds,
		// The fake adapter names the merge commit of an action that happened.
		Resolve: func(context.Context, *runnerv1alpha1.Invocation) (bool, string, error) {
			if !p.settings.ActionHappened {
				return false, "", nil
			}
			return true, "merge-commit-1", nil
		},
		KernelVersion: "v-case",
		Idle: func(head uint64) {
			select {
			case p.idle <- head:
			default:
			}
		},
		Wrote: func(position uint64) { p.wrote(position) },
		Trunk: trunk,
		// The cases' plans have the head commit commit-1 for every tree, which
		// is what their DCO checks report (merge gates MRG-004).
		HeadCommit: func(context.Context, kernel.PlanCommit) (string, string, error) {
			return "commit-1", "the text of commit-1", nil
		},
		Project: kernel.Project{ArchiveStep: p.settings.archiveStep(p.t), ProtectedPaths: p.settings.ProtectedPaths},
		// A plan added with a change tree starts from the tree that names
		// both trees (decision 0343).
		AddChange: func(_ context.Context, tree, change string) (string, error) { return tree + "+" + change, nil },
	}
	go func() { p.done <- kernel.Run(ctx, cfg) }()
}

// wrote records that a write to the log ended at position.
func (p *form31) wrote(position uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.writes = append(p.writes, position)
}

// stop stops the kernel and closes the log, if they run.
func (p *form31) stop() {
	if p.stopKernel != nil {
		p.stopKernel()
		if err := <-p.done; err != nil && !errors.Is(err, context.Canceled) {
			p.t.Errorf("the kernel stopped with %v", err)
		}
		p.stopKernel = nil
	}
	if p.log != nil {
		if err := p.log.Close(); err != nil {
			p.t.Errorf("closing the log: %v", err)
		}
		p.log = nil
	}
}

// restart stops f31 and starts it again (decision 0182).
func (p *form31) restart() {
	p.t.Helper()
	p.stop()
	p.startPlane()
	p.startKernel()
}

// head returns the head of the log.
func (p *form31) head() uint64 {
	p.t.Helper()
	res, err := p.reader.Query(p.t.Context(), &controlplanev1alpha1.QueryRequest{After: 0, Limit: 1})
	if err != nil {
		p.t.Fatal(err)
	}
	return res.GetHead()
}

// events returns every event of the log, in order.
func (p *form31) events() []*cloudeventsv1.CloudEvent {
	p.t.Helper()
	res, err := p.reader.Query(p.t.Context(), &controlplanev1alpha1.QueryRequest{After: uint64(len(p.seen))})
	if err != nil {
		p.t.Fatal(err)
	}
	for _, e := range res.GetEvents() {
		p.seen = append(p.seen, e.GetEvent())
	}
	return slices.Clone(p.seen)
}

// waitIdle waits until the kernel has handled every event of the log and
// waits for more, or has stopped because the plan finished.
func (p *form31) waitIdle() {
	p.t.Helper()
	timeout := time.After(idleTimeout)
	for {
		select {
		case h := <-p.idle:
			if h == p.head() {
				return
			}
		case err := <-p.done:
			p.done <- err
			if err != nil {
				p.t.Fatalf("the kernel stopped with %v", err)
			}
			return
		case <-timeout:
			p.t.Fatalf("the kernel did not wait for an event within %s; the log has %d events", idleTimeout, p.head())
		}
	}
}

// claim claims the next invocation as the scripted runner. The kernel
// waits, so an invocation that is ready is claimed at once; Claim would
// wait for one on the control plane's clock, which does not move, so it
// fails after idleTimeout instead.
func (p *form31) claim() {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(p.t.Context(), idleTimeout)
	defer cancel()
	res, err := p.runner.Claim(ctx, &runnerv1alpha1.ClaimRequest{ProtocolVersions: []*runnerv1alpha1.ProtocolVersion{{Major: 0, Minor: 1}}})
	if err != nil || res.GetInvocation() == nil {
		p.t.Fatalf("the scripted runner's Claim = %v, %v; want an invocation", res, err)
	}
	p.claims[res.GetInvocation().GetInvocation()] = res
	p.wrote(p.head())
}

// report reports the result of its invocation with the outcome and the
// events evs, under the lease number of the lease the log granted last
// for it.
func (p *form31) report(result *eventsv1alpha1.InvocationResult, outcome eventsv1alpha1.InvocationFinished_Outcome, number int64, evs ...*cloudeventsv1.CloudEvent) {
	p.t.Helper()
	res, err := p.runner.Report(p.t.Context(), &runnerv1alpha1.ReportRequest{
		Invocation: result.GetInvocation(), LeaseNumber: number, Result: result, Outcome: outcome, Events: evs,
	})
	if err != nil {
		p.t.Fatalf("the scripted runner's Report of %s: %v", result.GetInvocation(), err)
	}
	p.wrote(res.GetPositions()[len(res.GetPositions())-1])
}

// expire moves the control plane's time past the lease timeout, so that
// every current lease expires.
func (p *form31) expire() {
	p.t.Helper()
	p.clock.Advance(planeConfig(p.settings).LeaseTimeout + time.Second)
	p.wrote(p.head())
}

// appendAsPerson appends e as the person.
func (p *form31) appendAsPerson(e *cloudeventsv1.CloudEvent) {
	p.t.Helper()
	res, err := p.person.Append(p.t.Context(), &controlplanev1alpha1.AppendRequest{Events: []*cloudeventsv1.CloudEvent{e}})
	if err != nil {
		p.t.Fatalf("the person's append of %s: %v", e.GetType(), err)
	}
	p.wrote(res.GetPositions()[len(res.GetPositions())-1])
}
