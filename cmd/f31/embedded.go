// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	attestationv1alpha1 "form31.dev/form31/api/gen/form31/attestation/v1alpha1"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	"form31.dev/form31/api/gen/form31/controlplane/v1alpha1/controlplanev1alpha1connect"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	"form31.dev/form31/api/gen/form31/runner/v1alpha1/runnerv1alpha1connect"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/cli"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/controlplane/attestation"
	"form31.dev/form31/internal/controlplane/blobstore"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/gateway"
	"form31.dev/form31/internal/kernel"
	"form31.dev/form31/internal/kernel/refinement"
	"form31.dev/form31/internal/kernel/workflow"
	"form31.dev/form31/internal/runner"
)

// socketName is the name of the socket of f31 run in the log's directory
// (decision 0206).
const socketName = "socket"

// The principals of the kernel and the in-process runner, and the role of
// the person until the profiles of epic E10 give roles (decision 0208).
const (
	kernelPrincipal = "kernel"
	runnerPrincipal = "runner"
	personRole      = "maintainer"
)

// person returns the person's identity: the git user.email of the clone c
// (decision 0208). The arguments of git are constant,
// because gosec reports a command built from variables (G204).
func person(ctx context.Context, git clone) (controlplane.Identity, error) {
	cmd := git.command(exec.CommandContext(ctx, "git", "config", "--get", "user.email"))
	out, err := cmd.Output()
	email := strings.TrimSpace(string(out))
	var exit *exec.ExitError
	switch {
	case err != nil && !errors.As(err, &exit):
		return controlplane.Identity{}, fmt.Errorf("cannot read the clone's git user.email: %w", err)
	case email == "":
		return controlplane.Identity{}, errors.New("the clone has no git user.email, so f31 cannot act as a person (decision 0208)")
	}
	return controlplane.Identity{
		Caller: controlplane.CallerPerson, Principal: email, Roles: []string{personRole}, Tenant: embeddedlog.Tenant,
	}, nil
}

// connectPerson returns the person's session with the control plane of the clone
// that dir is in: through the socket of the f31 run that holds the log,
// or, when no run serves it, on the log and the local blob store opened
// here with the configuration file, which is then required (decision
// 0206). Its git commands run in the clone git, which execute builds from the
// configuration file when it is given, without the variable of any provider API
// key and of the forge's token (requirement CST-003). cfg is nil when no
// configuration file is given or it could not be read, which cfgErr says once
// the person's identity is known.
func connectPerson(ctx context.Context, git clone, cfg *config, cfgErr error) (*cli.Session, error) {
	id, err := person(ctx, git)
	if err != nil {
		return nil, err
	}
	if cfgErr != nil {
		return nil, cfgErr
	}
	logDir, err := embeddedlog.DirOf(ctx, git.dir, embeddedlog.Environ(git.env))
	if err != nil {
		return nil, err
	}
	conn := controlplane.SocketClient(filepath.Join(logDir, socketName))
	client := controlplanev1alpha1connect.NewControlPlaneServiceClient(conn)
	_, err = client.Query(ctx, &controlplanev1alpha1.QueryRequest{Limit: 1})
	switch {
	case err == nil:
		return &cli.Session{
			Client: client, View: controlplanev1alpha1connect.NewViewServiceClient(conn), Person: id.Principal,
			Close: func() error { return nil },
		}, nil
	case !controlplane.NotServed(err):
		return nil, fmt.Errorf("the socket of f31 run: %w", err)
	case cfg == nil:
		return nil, errors.New("no f31 run serves the clone's log, and opening it needs the configuration file: give --config")
	}
	return openPerson(ctx, git, cfg, id)
}

// openPerson returns the person's session with the embedded control plane
// on the log of the clone c and the local blob store beside
// it, opened in this process.
func openPerson(ctx context.Context, git clone, cfg *config, id controlplane.Identity) (*cli.Session, error) {
	log, err := embeddedlog.Open(ctx, git.dir, embeddedlog.Environ(git.env), embeddedlog.Holder("an f31 command"))
	if err != nil {
		return nil, err
	}
	blobs, err := blobstore.OpenLocal(log.Dir())
	if err != nil {
		_ = log.Close()
		return nil, err
	}
	closeAll := func() error { return errors.Join(blobs.Close(), log.Close()) }
	level, err := cfg.plane(ctx, git)
	if err != nil {
		_ = closeAll()
		return nil, err
	}
	svc, _, err := newPlane(level, log, blobs, cfg)
	if err != nil {
		_ = closeAll()
		return nil, err
	}
	conn, err := svc.Client(id)
	if err != nil {
		_ = closeAll()
		return nil, err
	}
	return &cli.Session{
		Client: controlplanev1alpha1connect.NewControlPlaneServiceClient(conn), View: controlplanev1alpha1connect.NewViewServiceClient(conn),
		Person: id.Principal, Close: closeAll,
	}, nil
}

// newPlane returns the embedded control plane on log with the level plane of
// the configuration file cfg, which cfg.plane read from the trunk of the clone
// (choose-how-strict LVL-005), which reads stored logs from blobs and gives the
// workflow that the file names. It adds them to plane, which the caller keeps,
// so that the level is read once.
func newPlane(plane controlplane.Config, log *embeddedlog.Log, blobs blobstore.Store, cfg *config) (*controlplane.Service, controlplane.Config, error) {
	wf, err := cfg.workflow()
	if err != nil {
		return nil, controlplane.Config{}, err
	}
	plane.Blobs = blobs
	plane.Workflow = wf.Definition()
	refinementWf, err := refinement.Load()
	if err != nil {
		return nil, controlplane.Config{}, err
	}
	plane.RefinementWorkflow = refinementWf.Definition()
	svc, err := controlplane.New(log, plane)
	return svc, plane, err
}

// runEmbedded runs embedded mode on the clone that dir is in, with the
// configuration file at configPath, until ctx is done, and returns nil then
// (decisions 0188 and 0198): the embedded control plane on the clone's log,
// with the local blob store and the workflow that the file names (decision
// 0494), which ViewService reads, served to the person on the socket beside it
// (decision 0206), the kernel on that workflow, starting each plan from the
// trunk's tree
// (decision 0209), the model gateway on 127.0.0.1 (decision 0231), and the
// in-process runner with the file's adapters, the adapter of each agent
// run picked by its model role (decision 0245) or by the role's fallback on
// another adapter after a limit (decision 0246), whose agent runs go through
// the gateway when their adapter is in the API key mode, and otherwise talk
// to the provider directly while the runner counts their usage (decisions
// 0240 and 0241), whose output goes to out and whose output files go to the
// local blob store beside the log (decision 0232). It refuses a workflow, or
// the refinement workflow, that names a model role which the file neither
// lists nor gives a default role for, such as refinement-checker, and gives
// each such role the default (decisions 0233 and 0257),
// refuses a workflow that starts a check with no program (decision 0272), and
// one that starts an external action with no forge adapter or whose token
// variable is unset or empty (forge-adapter FRG-002 and FRG-004),
// refuses a workflow, or the refinement workflow, with an agent run of a
// model role that the file's grants do not name, before it opens the log,
// so that the kernel can give each agent run the grant of its model role
// (decision 0355), and records the maker of each agent run's model
// (decision 0261). It stops when any of them fails.
//
// The kernel asks the forge adapter whether a merge in doubt happened, and
// names the build's version in each merge's trailers (approved-merge AMG-004
// and AMG-009).
//
// It reads the variables that the configuration names, and the providers'
// URLs, from env, and gives the runner env's variables. Every git command that
// it runs itself runs in env's variables without the variable of any provider
// API key and of the forge's token, by the runner's list of credentials
// (requirement CST-003).
//
// Each of adjust changes the control plane's configuration before it is used.
// f31 run gives none; tests change the level with them.
func runEmbedded(ctx context.Context, env environment, dir, configPath string, out io.Writer, adjust ...func(*controlplane.Config)) error {
	return runEmbeddedWith(ctx, env, dir, configPath, out, runOptions{holder: "f31 run"}, adjust...)
}

// runOptions are what the Form 31 service changes in the run of a clone that form31
// run does not: who holds the log, which the process that the lock refuses
// names (requirement SVC-006), and a function that the run calls once it serves
// its clone, which tells the coordinator that the project runs (requirement
// SVC-005).
type runOptions struct {
	// holder is what the log's record says holds it, such as "f31 run".
	holder string
	// ready is called once the run serves the clone, or nil.
	ready func()
	// heartbeatInterval is how often the runner sends a heartbeat, or zero for the
	// runner's own interval. Only tests set it.
	heartbeatInterval time.Duration
}

// serving tells the coordinator that the run serves its clone, when it has
// asked.
func (o runOptions) serving() {
	if o.ready != nil {
		o.ready()
	}
}

// runEmbeddedWith is runEmbedded with opts.
func runEmbeddedWith(ctx context.Context, env environment, dir, configPath string, out io.Writer, opts runOptions, adjust ...func(*controlplane.Config)) error {
	cfg, err := readConfig(configPath)
	if err != nil {
		return err
	}
	wf, err := cfg.workflow()
	if err != nil {
		return err
	}
	refinementWf, err := refinement.Load()
	if err != nil {
		return err
	}
	// The level is read once, from the trunk's commit, when f31 run starts
	// (choose-how-strict LVL-005), before the log opens, so that a level that
	// sets a metric threshold with no metrics program is refused first
	// (code-metrics MTR-005).
	git := cfg.cloneWithoutCredentials(env, dir)
	level, err := adjustedPlane(ctx, cfg, git, adjust)
	if err != nil {
		return err
	}
	if err := checkWorkflows(cfg, env, wf, refinementWf, thresholdsChecked(level)); err != nil {
		return err
	}
	id, err := person(ctx, git)
	if err != nil {
		return err
	}
	log, err := embeddedlog.Open(ctx, dir, embeddedlog.Environ(git.env), embeddedlog.Holder(opts.holder))
	if err != nil {
		return err
	}
	defer func() { _ = log.Close() }()
	// The local blob store is beside the log, in the form31 directory
	// (decision 0232). It is opened while the log's lock is held, which
	// lets it remove the temporary files that a crash left.
	blobs, err := blobstore.OpenLocal(log.Dir())
	if err != nil {
		return err
	}
	defer func() { _ = blobs.Close() }()
	// The only runner of embedded mode is the one in this process, so the
	// control plane expires the leases that the log holds when it starts,
	// which a runner that ended with an earlier f31 run held (decision 0588).
	// A command that reads the log without f31 run leaves them.
	level.ExpireLeasesAtStart = true
	// A lease does not expire while the run stops, so that an agent that takes
	// longer to stop than its lease lasts is a lost run too (requirement SVC-008).
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	level.Stopping = ctx.Done()
	svc, plane, err := newPlane(level, log, blobs, cfg)
	if err != nil {
		return err
	}
	kernelClient, runnerClient, err := newClients(svc)
	if err != nil {
		return err
	}
	// The socket serves the control plane only to the person.
	personServer, err := svc.Server(id)
	if err != nil {
		return err
	}
	sock, err := controlplane.ListenSocket(ctx, filepath.Join(log.Dir(), socketName))
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "form31-work-")
	if err != nil {
		_ = sock.Close()
		return err
	}
	defer func() { _ = os.RemoveAll(work) }()
	gw, err := serveGateway(ctx, cfg, env, out)
	if err != nil {
		_ = sock.Close()
		return err
	}
	if gw != nil {
		defer gw.shutdown(ctx)
	}
	_, _ = fmt.Fprintf(out, "f31 runs the plans of %s; stop it with Ctrl-C.\n%s\n", log.Dir(), gw.describe(cfg))
	opts.serving()

	// The runner and the kernel's question about a merge in doubt use one
	// configuration, and share the output.
	rcfg := runnerConfig(cfg, gw, blobs, dir, work, out)
	rcfg.Service, rcfg.Environ = runnerClient, env.vars
	rcfg.HeartbeatInterval = opts.heartbeatInterval
	parts := []func() error{
		func() error { return sock.Serve(ctx, personServer) },
		func() error { return runner.Run(ctx, rcfg) },
		func() error {
			kc := kernelConfig(cfg, plane)
			kc.Client, kc.Workflow, kc.Refinement = kernelClient, wf, refinementWf
			kc.Resolve, kc.KernelVersion = resolveMerge(rcfg), kernelVersion()
			return runKernel(ctx, kc, git, configPath, cfg.file.GetTrunk(), out)
		},
	}
	return runAll(cancel, parts)
}

// runKernel runs the kernel of kc with the functions that reach the clone git,
// with the configuration file at configPath whose trunk is trunk,
// printing a trunk check that fails to out.
func runKernel(ctx context.Context, kc kernel.Config, git clone, configPath, trunk string, out io.Writer) error {
	kc.Trunk = func(ctx context.Context) (kernel.TrunkHead, error) { return trunkHead(ctx, git, trunk) }
	kc.HeadCommit = func(ctx context.Context, c kernel.PlanCommit) (string, string, error) {
		return headCommit(ctx, git, c)
	}
	kc.HasFile = func(ctx context.Context, tree, path string) (bool, error) { return hasFile(ctx, git, tree, path) }
	kc.ChangedPaths = func(ctx context.Context, from, to string) ([]string, error) {
		return changedPaths(ctx, git, from, to)
	}
	kc.AddChange = func(ctx context.Context, tree, change string) (string, error) {
		return addChange(ctx, git, tree, change)
	}
	err := wireTrunkCheck(ctx, &kc, git, configPath, trunk, out)
	if err == nil {
		err = kernel.Run(ctx, kc)
	}
	// A stop kills the git that runs, whose error names only the signal.
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// wireTrunkCheck gives the kernel's configuration kc the trunk check of the
// clone git, with the configuration file at configPath whose trunk
// is trunk, which reads the clone and fetches nothing, the start of the check,
// which it writes in the clone when it has none, and the printing of a check
// that fails to out (trunk-check TRK-006 and TRK-008).
func wireTrunkCheck(ctx context.Context, kc *kernel.Config, git clone, configPath, trunk string, out io.Writer) error {
	repo, err := newTrunkRepository(ctx, git, configPath, trunk)
	if err != nil {
		return err
	}
	kc.Start = repo.writeStart
	kc.CheckTrunk = func(ctx context.Context, logDecisions map[string]*cloudeventsv1.CloudEvent, reached string) (*attestationv1alpha1.TrunkReport, error) {
		if _, err := repo.writeStart(ctx); err != nil {
			return nil, err
		}
		return attestation.Check(ctx, repo, logDecisions, reached)
	}
	kc.TrunkCheckFailed = func(err error) {
		_, _ = fmt.Fprintf(out, "f31 run: the trunk check failed: %v\n", err)
	}
	return nil
}

// resolveMerge returns the kernel's Resolve for the runner's configuration
// rcfg: it asks the forge adapter whether the merge in doubt happened
// (approved-merge AMG-009). A merge is the only external action that the kernel
// asks about, so any other is an error.
func resolveMerge(rcfg runner.Config) func(context.Context, *runnerv1alpha1.Invocation) (bool, string, error) {
	return func(ctx context.Context, doc *runnerv1alpha1.Invocation) (bool, string, error) {
		if kind := doc.GetForgeAction().GetKind(); kind != harnessv1alpha1.ForgeAction_KIND_MERGE {
			return false, "", fmt.Errorf("the forge adapter cannot say whether the action %v of %s happened", kind, doc.GetInvocation())
		}
		return runner.MergeStatus(ctx, rcfg, doc)
	}
}

// kernelVersion returns the version of the main module as the build recorded
// it, which the Form31-Kernel trailer of a merge names, or (devel) for a build
// that records none.
func kernelVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}

// adjustedPlane returns the control plane's configuration that cfg.plane
// reads, changed by each of adjust.
func adjustedPlane(ctx context.Context, cfg *config, git clone, adjust []func(*controlplane.Config)) (controlplane.Config, error) {
	level, err := cfg.plane(ctx, git)
	if err != nil {
		return controlplane.Config{}, err
	}
	for _, change := range adjust {
		change(&level)
	}
	return level, nil
}

// kernelConfig returns the part of the kernel's configuration that f31 run
// takes from the configuration file and from the settings of the level that
// the control plane read; the caller adds the client, the workflows and the
// functions that reach the clone.
func kernelConfig(cfg *config, plane controlplane.Config) kernel.Config {
	return kernel.Config{
		Base: cfg.file.GetBase(), Grants: cfg.file.GetGrants(), Project: cfg.project(),
		// The forge action of an external action names the trunk
		// (forge-adapter FRG-003).
		TrunkBranch: cfg.file.GetTrunk(),
		// The Reviewed-by trailer of a merge names the published identity of
		// each person that forge.identities gives one (merge-message MSG-006).
		Identities: cfg.identities(),
		// The kernel chooses the model roles of an arbitration's challenger
		// and arbitrator by their models and makers (arbitration ARB-006).
		Models:      kernelModels(cfg),
		Parallelism: plane.Settings.Parallelism,
		Reviewers:   plane.Settings.Reviewers,
		// Whether the second opinion's task shows the planning agent's answers
		// (blind-second-opinion BSO-002).
		AnswersShown: plane.Settings.AnswersShown,
		// The kernel gives the level's thresholds to the measurement
		// (code-metrics MTR-006).
		MetricThresholds: plane.Settings.MetricThresholds,
	}
}

// thresholdsChecked returns the metric thresholds that MTR-005 checks against
// the metrics program: those of the profile in use alone. The shadow profile's
// thresholds only feed the shadow decisions and need no program to load
// (shadow-profile SHD-001).
func thresholdsChecked(level controlplane.Config) map[string]int64 {
	return level.Settings.MetricThresholds
}

// checkWorkflows refuses, before f31 run opens the log, a workflow or the
// refinement workflow that the configuration cannot run: a model role that
// resolveRoles cannot resolve, a check with no program, an external action
// with no forge adapter or whose token variable is unset or empty, and an
// agent run of a model role with no grant (decisions 0257, 0272 and 0355,
// forge-adapter FRG-002 and FRG-004), and a level that sets a metric
// threshold, in thresholds, when the configuration names no program for the
// metrics (code-metrics MTR-005). It reads the token's variable from env.
func checkWorkflows(cfg *config, env environment, wf, refinementWf *workflow.Workflow, thresholds map[string]int64) error {
	if err := resolveRoles(cfg, wf, refinementWf); err != nil {
		return err
	}
	if err := errors.Join(checkPrograms(cfg, wf, thresholds), checkForgeNamed(cfg, wf), checkForgeToken(cfg, env, wf)); err != nil {
		return err
	}
	return checkGrants(cfg, wf, refinementWf)
}

// runAll runs each of parts in its own goroutine, calls cancel when any of
// them returns, and returns the first error that is not a cancel once all
// have returned.
func runAll(cancel context.CancelFunc, parts []func() error) error {
	errs := make(chan error, len(parts))
	for _, part := range parts {
		go func() {
			err := part()
			cancel()
			errs <- err
		}()
	}
	var first error
	for range parts {
		if err := <-errs; first == nil && err != nil && !errors.Is(err, context.Canceled) {
			first = err
		}
	}
	return first
}

// newClients returns the kernel's and the runner's clients of the control
// plane on svc, in-process.
func newClients(svc *controlplane.Service) (controlplanev1alpha1connect.ControlPlaneServiceClient, runnerv1alpha1connect.RunnerServiceClient, error) {
	k, err := svc.Client(controlplane.Identity{Caller: controlplane.CallerKernel, Principal: kernelPrincipal, Tenant: embeddedlog.Tenant})
	if err != nil {
		return nil, nil, err
	}
	r, err := svc.Client(controlplane.Identity{
		Caller: controlplane.CallerRunner, Principal: runnerPrincipal,
		Roles: []string{controlplane.RoleAgent, controlplane.RoleGate}, Tenant: embeddedlog.Tenant,
	})
	if err != nil {
		return nil, nil, err
	}
	return controlplanev1alpha1connect.NewControlPlaneServiceClient(k), runnerv1alpha1connect.NewRunnerServiceClient(r), nil
}

// trunkHead returns the commit and tree of the branch trunk of the clone git
// (decisions 0209 and 0313). The tree is read from the commit, so that both are of the same commit
// also when the branch moves between the two reads. git cat-file reads the
// names on its standard input, so its arguments are constant (gosec G204).
func trunkHead(ctx context.Context, git clone, trunk string) (kernel.TrunkHead, error) {
	commit, err := objectOf(ctx, git, "refs/heads/"+trunk, "commit")
	if err != nil {
		return kernel.TrunkHead{}, err
	}
	if commit == "" {
		return kernel.TrunkHead{}, fmt.Errorf("the clone has no branch %s, the trunk of the configuration file", trunk)
	}
	tree, err := objectOf(ctx, git, commit+"^{tree}", "tree")
	if err != nil {
		return kernel.TrunkHead{}, err
	}
	return kernel.TrunkHead{Tree: tree, Commit: commit}, nil
}

// objectOf returns the object that name names in the clone git, or "" when it
// names no object of the type kind.
func objectOf(ctx context.Context, git clone, name, kind string) (string, error) {
	cmd := git.command(exec.CommandContext(ctx, "git", "cat-file", "--batch-check=%(objectname) %(objecttype)"))
	cmd.Stdin = strings.NewReader(name + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git cat-file: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	object, typ, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	if typ != kind {
		return "", nil
	}
	return object, nil
}

// hasFile reports whether the tree of the clone git holds a file at
// path, relative to the tree's root (decision 0250): a blob, not a
// directory or a submodule. A tree that the clone does not have is an
// error. The git arguments are constant; the names go on standard input.
func hasFile(ctx context.Context, git clone, tree, path string) (bool, error) {
	cmd := git.command(exec.CommandContext(ctx, "git", "cat-file", "--batch-check=%(objecttype)"))
	cmd.Stdin = strings.NewReader(tree + "^{tree}\n" + tree + ":" + path + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return false, fmt.Errorf("git cat-file: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 2 || lines[0] != "tree" {
		return false, fmt.Errorf("the clone has no tree %s", tree)
	}
	return lines[1] == "blob", nil
}

// kernelModels returns the model and maker of each model role of cfg for the
// kernel, with the maker from the gateway's list-price table, as the runner's
// Maker takes it (arbitration ARB-006, decision 0428).
func kernelModels(cfg *config) map[string]kernel.Model {
	out := map[string]kernel.Model{}
	for name, r := range modelRoles(cfg) {
		out[name] = kernel.Model{Model: r.Model, Maker: gateway.MakerOf(r.Model)}
	}
	return out
}

// quoteProgram returns the path of f31's own executable, which the runner
// links as form31-quote, or nothing when it cannot be found.
func quoteProgram() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	return path
}

// runnerConfig returns the configuration of the in-process runner for the
// configuration file cfg, without its service: the adapters, checks, forge
// adapter and models of cfg, the model gateway gw, which is nil on the sign-in path,
// the blobs of the local blob store, the repository dir, the work directory
// work and the output out. f31 run and the shown runs both use it, so that
// they run the same runner.
func runnerConfig(cfg *config, gw *modelGateway, blobs blobstore.Store, dir, work string, out io.Writer) runner.Config {
	return runner.Config{
		Adapters: cfg.adapters(), Roles: cfg.roleAdapters(),
		Checks: cfg.checks(), Forge: cfg.forge(), CheckInterval: cfg.checkInterval(), Repository: dir, WorkDir: work, Output: out,
		Blobs: blobstore.ForTenant(blobs, embeddedlog.Tenant), Gateway: runnerGateway(gw),
		Models: roleModels(cfg), Fallbacks: fallbacks(cfg), Price: gateway.FigureCost, Maker: gateway.MakerOf,
		QuoteParsers: cfg.quoteParsers(), QuoteProgram: quoteProgram(), CredentialVariables: cfg.credentialVariables(),
	}
}
