// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"getpumi.dev/pumi/api"
	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	"getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1/runnerv1alpha1connect"
	"getpumi.dev/pumi/internal/runner/quote"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// The defaults of Config.
const (
	// DefaultGrace is how long an adapter has to stop after the runner
	// closes its standard input, before the runner kills it (decision
	// 0035).
	DefaultGrace = 30 * time.Second
	// DefaultLogInterval is how often the runner sends a batch of the
	// adapter's log output (decision 0163).
	DefaultLogInterval = time.Second
)

// runnerPrefix starts each line that the runner adds to an invocation's
// log, such as the reason it failed the invocation.
const runnerPrefix = "pumi runner: "

// protocolVersions are the versions of the runner protocol that the runner
// supports. Until Pumi is stable the major version is 0 (decision 0334).
var protocolVersions = []*runnerv1alpha1.ProtocolVersion{{Major: 0, Minor: 1}}

// Config is what the wiring gives the in-process runner, which runs one
// harness adapter (decision 0180).
type Config struct {
	// Environ is the environment of the runner, as os.Environ gives it, from
	// which it makes the environment of each process it starts and reads the
	// forge's token (forge-adapter FRG-004). Nil means the process's own.
	// pumi run gives it the environment it was given, so that tests can run
	// several in parallel without changing each other's (decision 0587).
	Environ []string
	// CredentialVariables names the variables of Environ that hold credentials that
	// only the runner's own process uses, such as the provider API key that
	// an adapter's api_key_env names, which the gateway sends. No process
	// that the runner starts gets them, the log masks their values, and the
	// runner hides its environment when it holds one (decision 0232).
	CredentialVariables []string
	// Service is the client of RunnerService, through which the runner
	// claims invocations and reports their results (decision 0152).
	Service runnerv1alpha1connect.RunnerServiceClient
	// Adapters are the harness adapters by name (decision 0245). The
	// runner starts one of them once for each agent run (decision 0158):
	// the adapter of its model role. A check runs its program from Checks
	// instead (decision 0272), and an external action runs Forge.
	Adapters map[string]Adapter
	// Roles maps each model role, such as "implementer", to the name of its
	// adapter (decision 0245).
	Roles map[string]string
	// Forge is the forge adapter, which runs every external action, or nil
	// when there is none, which fails an external action. Only it gets the
	// variable that holds the forge's token (forge-adapter FRG-003 and
	// FRG-004).
	Forge *Forge
	// CheckInterval is how long the runner waits before it starts the forge
	// adapter for a read of the check results (ci-results CIR-005). It is used
	// as given: zero waits not at all. The wiring gives the default.
	CheckInterval time.Duration
	// Checks are the check programs by the component name of the check,
	// such as "spec". The runner starts the one of a check's component,
	// with no gateway and no model (decision 0272).
	Checks map[string]Check
	// Models maps each model role to the models that an adapter in the
	// sign-in mode gets in the harness invocation (decision 0254).
	Models map[string]Models
	// Fallbacks maps each model role whose fallback is on another adapter
	// to that adapter and model. When the provider's limit stops a run of
	// the role, the runner starts the fallback's adapter once, and the
	// role stays on it until a person switches it back (decision 0246).
	Fallbacks map[string]Fallback
	// Price prices a usage figure that an adapter in the sign-in mode
	// passes with the gateway's list-price table, in picodollars, and
	// reports whether the table lists its model (decision 0241). The runner
	// refuses an adapter in the sign-in mode without it.
	Price func(*harnessv1alpha1.UsageFigure) (picodollars int64, listed bool)
	// Remote is set when the runner runs in remote mode, which refuses an
	// adapter in the sign-in mode (decision 0240).
	Remote bool
	// Repository is a directory in the git repository that holds the
	// invocations' input trees and receives their resulting trees.
	Repository string
	// WorkDir is the directory in which the runner makes a new directory
	// for each invocation, with its workspace, and removes it after the
	// invocation.
	WorkDir string
	// Grace is how long an adapter has to stop after the runner closes its
	// standard input; DefaultGrace when zero.
	Grace time.Duration
	// LogInterval is how often the runner sends a batch of the adapter's
	// standard error; DefaultLogInterval when zero.
	LogInterval time.Duration
	// Blobs is the blob store of the runner's tenant, to which the runner
	// uploads the output files that the adapter reports (decisions 0033
	// and 0160).
	Blobs Blobs
	// Output, when set, also receives each invocation's log, masked, as it
	// is written, each line after the invocation's id and ": ", so that
	// pumi run prints it (getpumi/pumi#88).
	Output io.Writer
	// Maker returns the maker of a model, such as Anthropic, from the
	// list-price table; the result of an agent run records the maker of its
	// model (decision 0261). When it is nil, results record none.
	Maker func(model string) string
	// Gateway is the model gateway, through which every agent run's model
	// calls go. The runner refuses an agent run when it is nil (decisions
	// 0226 and 0231).
	Gateway Gateway
	// QuoteParsers are the project's parsers, in order (quote-index
	// QIX-003). The runner reads each module from the plan's base commit.
	QuoteParsers []QuoteParser
	// QuoteProgram is the program that the runner links as pumi-quote into
	// the PATH of each judge's run (quote-index QIX-005): pumi itself, which
	// runs as pumi-quote when started by that name. When it is empty, the
	// runner links nothing.
	QuoteProgram string
}

// QuoteParser maps a path glob to a project's parser module, a path of the
// repository.
type QuoteParser struct {
	Glob   string
	Module string
}

// Adapter is a harness adapter's executable and how its harness reaches
// the provider (decisions 0240 and 0245).
type Adapter struct {
	// Path is the absolute path of the executable.
	Path string
	// SHA256 is the executable's SHA-256 in lowercase hexadecimal. The
	// runner refuses to start an executable whose SHA-256 differs.
	SHA256 string
	// SignIn is set when the harness uses the person's own sign-in, and
	// not an API key that the gateway holds.
	SignIn bool
	// ReadPaths are absolute paths outside the workspace that the commands
	// of the adapter's harness may read, such as a toolchain; the runner
	// passes them in each invocation (decision 0269).
	ReadPaths []string
}

// Check is a check program's executable (decision 0272).
type Check struct {
	// Path is the absolute path of the executable.
	Path string
	// SHA256 is the executable's SHA-256 in lowercase hexadecimal. The
	// runner refuses to start an executable whose SHA-256 differs.
	SHA256 string
}

// Forge is the forge adapter, which runs every external action, and the
// repository that it works on (forge-adapter FRG-002 and FRG-003).
type Forge struct {
	// Path is the absolute path of the executable.
	Path string
	// SHA256 is the executable's SHA-256 in lowercase hexadecimal. The
	// runner refuses to start an executable whose SHA-256 differs.
	SHA256 string
	// TokenEnv is the name of the variable of the runner's environment that
	// holds the forge's token, which only the forge adapter gets (FRG-004).
	TokenEnv string
	// Repository is the repository on the forge, such as owner/name.
	Repository string
	// URL is the forge's web URL, or empty for its public host.
	URL string
	// Reviewers is the person of each forge login, for the rejections of its
	// reviews (review-comments RVW-008).
	Reviewers map[string]string
}

// Models are the models that the configuration maps a model role to, for
// an adapter in the sign-in mode (decision 0254).
type Models struct {
	// Model is the role's model.
	Model string
	// Fallback is the model of the role's fallback when the fallback is on
	// the same adapter; empty otherwise (decision 0246).
	Fallback string
}

// Fallback is the adapter and model of a model role's fallback on another
// adapter (decision 0246).
type Fallback struct {
	// Adapter is the name of the adapter.
	Adapter string
	// Model is the model.
	Model string
}

// Gateway is the model gateway as the runner sees it (decisions 0225,
// 0230 and 0231).
type Gateway interface {
	// URL is the base URL that a harness is given.
	URL() string
	// KeepsSignIn reports whether the harness of the adapter, by name,
	// keeps its own sign-in, which is when the gateway holds no API key
	// for it (decisions 0225 and 0240).
	KeepsSignIn(adapter string) bool
	// Open opens the invocation, which the adapter runs, with its budget
	// and returns a random token that is valid for it until Close. The
	// gateway writes each fallback and retry of the invocation's calls to
	// log, the invocation's log (decision 0233).
	Open(invocation, adapter string, budget *harnessv1alpha1.Usage, log io.Writer) (string, error)
	// Totals returns the usage that the gateway counted for the token's
	// invocation.
	Totals(token string) (GatewayTotals, error)
	// Close ends the token.
	Close(token string) error
}

// GatewayTotals are an invocation's usage as the gateway counted it.
type GatewayTotals struct {
	// Tokens are all the tokens of every call (decision 0227).
	Tokens int64
	// CostMicrodollars is the reference cost at the list prices (decision
	// 0229).
	CostMicrodollars int64
	// CapReached is set when the gateway refused a call of the invocation
	// because it had reached its token or cost cap (decision 0228).
	CapReached bool
}

// Blobs is the blob store as the runner sees it: bound to the runner's
// tenant, which the runner never names (decision 0039).
type Blobs interface {
	// Put stores the content read from content and returns its hash,
	// "sha256:" and the hexadecimal SHA-256.
	Put(ctx context.Context, content io.Reader) (string, error)
}

// check refuses a configuration that lacks a value the runner needs, and
// sets the defaults.
func (c *Config) check() error {
	switch {
	case c.Service == nil:
		return errors.New("runner: no RunnerService client")
	case c.Repository == "":
		return errors.New("runner: no repository")
	case c.WorkDir == "":
		return errors.New("runner: no work directory")
	case c.Blobs == nil:
		return errors.New("runner: no blob store")
	}
	if err := c.checkAdapters(); err != nil {
		return err
	}
	if c.Grace <= 0 {
		c.Grace = DefaultGrace
	}
	if c.LogInterval <= 0 {
		c.LogInterval = DefaultLogInterval
	}
	return nil
}

// checkAdapters refuses a configuration with no adapter, with an adapter,
// a check program or a forge adapter whose path is not absolute or that has
// no SHA-256 (decision 0272, forge-adapter FRG-003), with a model role whose
// adapter it does not list, with an adapter in the sign-in mode when it has
// no price table, and, in remote mode, with an adapter in the sign-in mode
// (decisions 0240, 0241 and 0245).
func (c *Config) checkAdapters() error {
	if len(c.Adapters) == 0 {
		return errors.New("runner: no adapter")
	}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(c.Adapters)) {
		a := c.Adapters[name]
		switch {
		case !filepath.IsAbs(a.Path):
			errs = append(errs, fmt.Errorf("runner: the adapter %q has the path %q, which is not absolute", name, a.Path))
		case !validSHA256(a.SHA256):
			errs = append(errs, fmt.Errorf("runner: the adapter %q has the SHA-256 %q, which is not 64 lowercase hexadecimal digits", name, a.SHA256))
		case c.Remote && a.SignIn:
			errs = append(errs, fmt.Errorf("runner: remote mode refuses the adapter %q, which is in the sign-in mode; remote mode uses API keys only (decision 0240)", name))
		case a.SignIn && c.Price == nil:
			errs = append(errs, fmt.Errorf("runner: the adapter %q is in the sign-in mode, and the runner has no price table to price its usage figures (decision 0241)", name))
		}
	}
	errs = append(errs, c.checkPrograms()...)
	errs = append(errs, c.checkForge()...)
	for _, role := range slices.Sorted(maps.Keys(c.Roles)) {
		if _, ok := c.Adapters[c.Roles[role]]; !ok {
			errs = append(errs, fmt.Errorf("runner: the model role %q names the adapter %q, which is not one of the adapters", role, c.Roles[role]))
		}
	}
	for _, role := range slices.Sorted(maps.Keys(c.Fallbacks)) {
		if _, ok := c.Adapters[c.Fallbacks[role].Adapter]; !ok {
			errs = append(errs, fmt.Errorf("runner: the fallback of the model role %q names the adapter %q, which is not one of the adapters", role, c.Fallbacks[role].Adapter))
		}
	}
	return errors.Join(errs...)
}

// checkPrograms returns an error for each check program whose path is not
// absolute or that has no SHA-256 (decision 0272).
func (c *Config) checkPrograms() []error {
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(c.Checks)) {
		p := c.Checks[name]
		switch {
		case !filepath.IsAbs(p.Path):
			errs = append(errs, fmt.Errorf("runner: the check program %q has the path %q, which is not absolute", name, p.Path))
		case !validSHA256(p.SHA256):
			errs = append(errs, fmt.Errorf("runner: the check program %q has the SHA-256 %q, which is not 64 lowercase hexadecimal digits", name, p.SHA256))
		}
	}
	return errs
}

// checkForge returns an error when there is a forge adapter whose path is
// not absolute or that has no SHA-256, as a check program is checked.
func (c *Config) checkForge() []error {
	switch f := c.Forge; {
	case f == nil:
		return nil
	case !filepath.IsAbs(f.Path):
		return []error{fmt.Errorf("runner: the forge adapter has the path %q, which is not absolute", f.Path)}
	case !validSHA256(f.SHA256):
		return []error{fmt.Errorf("runner: the forge adapter has the SHA-256 %q, which is not 64 lowercase hexadecimal digits", f.SHA256)}
	}
	return nil
}

// validSHA256 reports whether s is a SHA-256 in lowercase hexadecimal.
func validSHA256(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// Run claims and runs invocations, one at a time, until ctx is done or a
// call of RunnerService fails, and returns the error that ended it.
func Run(ctx context.Context, cfg Config) error {
	for ctx.Err() == nil {
		if _, err := RunOne(ctx, cfg); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
	}
	return ctx.Err()
}

// openHidden opens the repository of cfg for a run of an adapter. With a forge
// adapter or a variable in CredentialVariables, it first makes the process not
// dumpable, so that no other process of the user reads the forge's token or a
// provider API key from the runner's own environment, and keeps those
// variables from every git command of the repository (forge-adapter FRG-004,
// decision 0232). RunOne and MergeStatus both start from it.
func openHidden(ctx context.Context, cfg Config) (repository, error) {
	if cfg.Forge != nil || len(cfg.CredentialVariables) > 0 {
		if err := hideEnvironment(); err != nil {
			return repository{}, fmt.Errorf("runner: the runner's environment, which holds credentials, could not be hidden: %w", err)
		}
	}
	return openRepository(ctx, cfg.Repository, cfg.gitEnviron())
}

// RunOne claims an invocation through RunnerService, runs it and reports
// its result. It reports whether it claimed one: Claim is a long poll,
// which ends with none when no invocation was ready.
//
// The runner checks the input tree out into a new workspace, starts the
// adapter there with the harness invocation as one line on its standard
// input, sends heartbeats while it runs and batches of its standard error
// as the log, and reads its standard output as lines: the usage figures
// that the adapter passes while it runs, which the runner writes to the log
// as they arrive, and the result as the last line (decisions 0158, 0241
// and 0252). The refusals of the result go into invocation.result, and a
// result with the status limited fails the invocation with the limit as
// its reason in the log (decision 0249). It parses the structured output strictly into the message that
// the document names, computes the resulting tree from the workspace and
// fails the invocation when a file was written outside the allowed paths,
// before the result is appended (decisions 0159, 0160 and 0162). It then
// uploads each output file that the adapter reports to the blob store and
// records its path and hash in the result; a path outside the workspace
// fails the invocation (decision 0160). Only an invocation that succeeded
// has output files. An agent run that ends failed or cap reached keeps the
// workspace's tree when it changed only allowed paths, whatever the adapter
// wrote, so that the retry continues from its work (decision 0348).
//
// The runner masks the values of the credentials it holds for the
// invocation, the gateway token included, in the log batches, in Output
// and in the full log, which it stores in the blob store and records in
// the result by its hash, whatever the outcome (decisions 0034, 0163 and
// 0232).
//
// Before it starts the adapter of an agent run, the runner opens the
// invocation with the model gateway and passes the gateway's base URL, the
// token and whether the harness keeps its own sign-in in the harness
// invocation; after the adapter exits, it reads the gateway's totals and
// closes the token. It refuses an agent run when it has no gateway, or
// when the run's network access does not reach the gateway (decisions
// 0226 and 0231). The usage of the result is the gateway's totals, none
// for a check or an external action, with the wall time measured from the
// start of the adapter; the adapter's own figures go to the log (decision
// 0230). When the gateway refused a call of the invocation at its token or
// cost cap, the outcome is cap reached, whatever the adapter reports
// (decision 0228).
//
// An agent run whose adapter is in the sign-in mode has no gateway: its
// harness talks to the provider directly, and the harness invocation
// carries the models that the configuration maps its role to (decisions
// 0240 and 0254). The runner counts the usage figures that the adapter
// passes, prices them with the Price of the configuration, and stops the
// adapter as for a cancel once the tokens or cost reach the budget, which
// is cap reached; a figure whose model the price table does not list
// stops it too and fails the invocation. The usage of the result is the
// runner's count with the measured wall time, or, when the adapter passed
// no figures, the usage of its result, whose caps are checked when the run
// ends (decision 0241).
//
// When the provider's limit stops a run of an agent run's model role and
// the role has a fallback on another adapter, the runner starts the
// fallback's adapter once in a fresh checkout of the same input tree, with
// what the first run left of the budget, and reports that run's result
// with the usage of both and the switch of the role; when the claim says
// that the role is on its fallback, it starts only the fallback's adapter
// (decision 0246).
//
// After an agent run succeeds, when its output message holds Evidence and its
// output asks for no commands, the runner checks the output's evidence in a
// fresh checkout of the run's trees, in a new directory beside the workspace:
// each quote of a file of the checkout and of the document's handoff, which
// the adapter does not get, and then each command, run again from the root of
// the checkout, in the environment that the adapter got, when it is one
// simple command within the run's granted commands, and supervised as the
// adapter is, so that a cancel, the wall-time limit or a stop ends the
// invocation as for the adapter. The result's evidence check holds what did
// not hold; the outcome stays succeeded (decision 0424, judging-evidence
// EVD-003, EVD-004 and EVD-010).
//
// Before it starts the forge adapter for a read of the check results, the
// runner waits the CheckInterval of the configuration, renewing the lease and
// stopping on a cancel, which is not part of the read's usage. A read that
// succeeds is reported with one check.ingested for each of its results; one
// whose results are not those of its head commit fails with none (ci-results
// CIR-002, CIR-003 and CIR-005).
//
// A read of the head state whose output is the state of another commit than
// the head commit fails with no output. A merge that succeeds is reported with
// its merge.performed; one with no commit, or with trailers other than the
// merge message's, fails with none (approved-merge AMG-001 and AMG-008). The
// result of an agent run names its harness adapter (AMG-004).
//
// An external action runs the forge adapter, after the runner checked its
// SHA-256, with the forge and the document's action in the harness
// invocation; without a forge adapter it fails. Only the forge adapter's
// environment holds the variable of the forge's token. The log of every
// invocation masks the token's value, and an invocation whose structured
// output holds it fails with no output (forge-adapter FRG-001 and FRG-003 to
// FRG-005).
//
// A check runs the program that Checks names for its component, after the
// runner checked its SHA-256, with the same process contract and no
// gateway, model or model role; a check whose component has no program
// fails. Its result carries the workspace's tree only when the document
// says that it returns one, as the archive step's does, and the runner
// drops the file changes of any other check (decisions 0272, 0278 and
// 0282).
//
// When a heartbeat carries a cancel request, the runner closes the
// adapter's standard input, kills it after the grace period and reports
// the outcome cancelled (decision 0035). When the wall time reaches the
// budget's seconds, it stops the adapter the same way and reports the
// outcome cap reached (decisions 0193 and 0204). When ctx is done, or a call of RunnerService fails while the
// adapter runs, it stops the adapter the same way, reports nothing and
// returns the error: an invocation with no result is in doubt (decisions
// 0182 and 0199). A call that cannot reach the control plane ends the
// invocation only once the lease would have ended, so the wall-time limit
// holds meanwhile (decision 0205).
func RunOne(ctx context.Context, cfg Config) (bool, error) {
	if err := cfg.check(); err != nil {
		return false, err
	}
	repo, err := openHidden(ctx, cfg)
	if err != nil {
		return false, err
	}
	// The lease is counted from before the claim, so that the runner never
	// takes it to end later than the control plane does (decision 0205).
	claimed := time.Now()
	claim, err := cfg.Service.Claim(ctx, &runnerv1alpha1.ClaimRequest{ProtocolVersions: protocolVersions})
	if err != nil {
		return false, fmt.Errorf("runner: the claim: %w", err)
	}
	if claim.GetInvocation() == nil {
		return false, nil
	}
	log := &logBuffer{}
	if cfg.Output != nil {
		log.out = &lineWriter{out: cfg.Output, prefix: claim.GetInvocation().GetInvocation() + ": "}
		defer log.flush()
	}
	r := &run{cfg: cfg, repo: repo, claim: claim, claimed: claimed, doc: claim.GetInvocation(), log: log, lease: lease{keepsLease: true}}
	// The log of every invocation masks the forge's token (forge-adapter
	// FRG-005) and each provider API key the runner holds (decision 0232).
	log.mask(r.forgeToken())
	log.mask(cfg.heldCredentials()...)
	// The lease is renewed on its schedule from the claim until the report,
	// also while no process of the invocation runs (getpumi/pumi#329).
	r.startKeeper(ctx)
	defer r.stopKeeper()
	return true, r.do(ctx)
}

// run is one claimed invocation.
type run struct {
	cfg   Config
	repo  repository
	claim *runnerv1alpha1.ClaimResponse
	// claimed is when the runner asked for the claim.
	claimed time.Time
	lease
	doc *runnerv1alpha1.Invocation
	log *logBuffer
	// token is the invocation's gateway token while it is open.
	token string
	// adapter is the name of the adapter that runs the invocation, once
	// the runner picked it.
	adapter string
	// meter counts the usage figures of an agent run on the sign-in path;
	// nil on any other (decision 0241).
	meter *meter
	// budget is what the current run of an adapter may use: the
	// document's budget, or what the first run left for the run of the
	// fallback (decision 0246).
	budget *harnessv1alpha1.Usage
	// onFallback is set while the invocation runs on its model role's
	// fallback on another adapter (decision 0246).
	onFallback bool
	// rules are the project's parsers with their modules from the plan's
	// base commit, once read (quote-index QIX-003).
	rules []quote.Rule
	// quoteDir is the directory of pumi-quote of a judge's run, first on
	// its PATH, or empty (quote-index QIX-005).
	quoteDir string
}

// do runs the invocation and reports its result. When the provider's
// limit stops a run of an agent run's model role on its own adapter, and
// the role has a fallback on another adapter, the runner starts the
// fallback's adapter once, in a fresh checkout of the same input tree,
// with what the first run left of the budget, and reports that run's
// result with both runs' usage and the switch of the role; both runs are
// in the one log. When the claim says that the role is already on its
// fallback, the runner starts only the fallback's adapter, and a limit
// fails the invocation (decision 0246).
func (r *run) do(ctx context.Context) error {
	r.budget = r.doc.GetBudget()
	role := r.doc.GetModelRole()
	fallback, hasFallback := r.cfg.Fallbacks[role]
	hasFallback = hasFallback && r.doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_AGENT_RUN
	if r.claim.GetModelRoleSwitched() {
		if !hasFallback {
			return r.report(ctx, &eventsv1alpha1.InvocationResult{Invocation: r.doc.GetInvocation()}, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED,
				fmt.Errorf("the log says that the model role %q is on its fallback, but the configuration gives it no fallback on another adapter; the runner does not switch the role back by itself, and a person does with pumi role reset %s (decision 0246)", role, role))
		}
		r.onFallback = true
		r.log.note("the model role %s is on its fallback, the model %s on the adapter %s, since a limit switched it; pumi role reset %s switches it back (decision 0246)",
			role, fallback.Model, fallback.Adapter, role)
	}
	first := r.attempt(ctx)
	if first.ended != nil {
		return first.ended
	}
	if !first.limited || r.onFallback || !hasFallback {
		return r.report(ctx, first.result, first.outcome, first.problem, first.events...)
	}
	switched, err := r.switchEvent(fallback)
	if err != nil {
		return r.report(ctx, first.result, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, err)
	}
	left, ok := remaining(r.budget, first.result.GetUsage())
	if !ok {
		r.log.note("the model role %s switches to its fallback, the model %s on the adapter %s, but the first run left none of the budget for it (decision 0246)",
			role, fallback.Model, fallback.Adapter)
		return r.report(ctx, first.result, first.outcome, first.problem, switched)
	}
	r.log.note("the model role %s switches to its fallback, the model %s on the adapter %s, after the provider's limit stopped its run on the adapter %s; the fallback runs once in a fresh checkout of the input tree with %d tokens, %d microdollars and %d s of the budget left, and the role stays on it until pumi role reset %s (decision 0246)",
		role, fallback.Model, fallback.Adapter, r.adapter, left.GetTokens(), left.GetCostMicrodollars(), left.GetSeconds(), role)
	r.onFallback, r.budget = true, left
	second := r.attempt(ctx)
	if second.ended != nil {
		return second.ended
	}
	second.result.Usage = addUsage(first.result.GetUsage(), second.result.GetUsage())
	return r.report(ctx, second.result, second.outcome, second.problem, switched)
}

// attempt is how one run of an adapter for the invocation ended.
type attempt struct {
	result  *eventsv1alpha1.InvocationResult
	outcome eventsv1alpha1.InvocationFinished_Outcome
	// problem is the reason the invocation failed, when it did.
	problem error
	// ended is the error that ends the invocation without a report.
	ended error
	// limited is set when the provider's usage or rate limit stopped the
	// run, which the runner did not stop and whose caps were not reached
	// (decision 0249).
	limited bool
	// events are the events that the report carries with the result.
	events []*cloudeventsv1.CloudEvent
}

// attempt runs the adapter once in a new directory, which it removes
// after, and judges how it ended.
func (r *run) attempt(ctx context.Context) attempt {
	result := &eventsv1alpha1.InvocationResult{Invocation: r.doc.GetInvocation(), Maker: r.maker(), Model: r.model()}
	r.adapter, r.meter = "", nil
	dir, err := os.MkdirTemp(r.cfg.WorkDir, "invocation-")
	if err != nil {
		return attempt{ended: fmt.Errorf("runner: the directory of %s: %w", r.doc.GetInvocation(), err)}
	}
	defer func() { _ = os.RemoveAll(dir) }()
	work, index := filepath.Join(dir, "workspace"), filepath.Join(dir, "index")
	ex, mt, err := r.start(ctx, work, index)
	// The adapter has exited, or never started: the runner reads the
	// gateway's totals and ends the token (decisions 0230 and 0231).
	totals, gerr := r.closeGateway()
	// The result of an agent run names the harness adapter that ran it, the
	// fallback's when it is the fallback's run (approved-merge AMG-004).
	if err == nil && r.doc.GetComponent().GetKind() == harnessv1alpha1.Component_KIND_AGENT_RUN {
		result.Harness = r.adapter
	}
	switch {
	case err != nil && ctx.Err() != nil:
		// The runner stopped before the adapter started, as while it
		// checked the input tree out: like a stop while the adapter runs,
		// that ends the invocation without a report (decision 0182).
		return attempt{ended: ctx.Err()}
	case err != nil:
		return attempt{result: result, outcome: eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, problem: err}
	case ex.ended != nil:
		return attempt{ended: ex.ended}
	case ex.unstarted:
		// A cancel while the runner waited: the adapter never started.
		result.Usage = &eventsv1alpha1.InvocationResult_Usage{}
		return attempt{result: result, outcome: eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED}
	case gerr != nil:
		// The adapter ran: its work is kept as for any other failed run
		// (decision 0348).
		r.keepTreeOfFailedRun(ctx, ex, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, work, index, result)
		return attempt{result: result, outcome: eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, problem: gerr}
	}
	outcome, err := r.judge(ctx, ex, mt, work, index, totals, result)
	limited := ex.result.GetStatus() == harnessv1alpha1.Result_STATUS_LIMITED && ex.waitErr == nil && ex.readErr == nil &&
		!ex.cancelled && !ex.capped && outcome == eventsv1alpha1.InvocationFinished_OUTCOME_FAILED
	if err == nil {
		var ended error
		if outcome, ended, err = r.checkEvidence(ctx, ex, mt, dir, outcome, result); ended != nil {
			return attempt{ended: ended}
		}
	}
	return r.recordForge(ctx, work, attempt{result: result, outcome: outcome, problem: err, limited: limited})
}

// maker returns the maker of the model that the run of an agent run is
// given: the model of its model role, or of the role's fallback on another
// adapter when the role is on it (decisions 0246 and 0261). It returns
// nothing for any other kind of invocation, which runs no model, and when
// the configuration has no Maker. A fallback within the run, on the same
// adapter, is to a model of the same API, which is of the same maker in
// the price table.
func (r *run) maker() string {
	if r.cfg.Maker == nil || r.doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_AGENT_RUN {
		return ""
	}
	return r.cfg.Maker(r.model())
}

// model returns the model that the run of an agent run is given: the model of
// its model role, or of the role's fallback on another adapter when the role is
// on it. It returns nothing for any other kind of invocation (requirement
// ARB-007, decision 0428).
func (r *run) model() string {
	if r.doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_AGENT_RUN {
		return ""
	}
	role := r.doc.GetModelRole()
	if r.onFallback {
		return r.cfg.Fallbacks[role].Model
	}
	return r.cfg.Models[role].Model
}

// switchEvent returns the model_role.switched of the invocation's model
// role to fallback, which names the invocation and the limit: the adapter
// that the limit stopped and the role's own model (decision 0246). The
// control plane sets the tenant from the runner's identity.
func (r *run) switchEvent(fallback Fallback) (*cloudeventsv1.CloudEvent, error) {
	role := r.doc.GetModelRole()
	e, err := events.New(&eventsv1alpha1.ModelRoleSwitched{
		Role: role, Adapter: fallback.Adapter, Model: fallback.Model, Invocation: r.doc.GetInvocation(),
		Limit: &eventsv1alpha1.ModelRoleSwitched_Limit{Adapter: r.adapter, Model: r.cfg.Models[role].Model},
	}, events.Attributes{
		ID: r.doc.GetInvocation() + "/model-role-switched", Source: switchSource, Subject: role, Tenant: switchTenant,
	})
	if err != nil {
		return nil, fmt.Errorf("the switch of the model role %s could not be written: %w", role, err)
	}
	return e, nil
}

// The source of the switch that the runner reports, and the tenant that it
// names until the control plane replaces it with the runner's own
// (decision 0039).
const (
	switchSource = "/runner"
	switchTenant = "runner"
)

// remaining returns what budget leaves after used, and false when used
// reached any of its caps. A cap of zero sets none and stays zero.
func remaining(budget *harnessv1alpha1.Usage, used *eventsv1alpha1.InvocationResult_Usage) (*harnessv1alpha1.Usage, bool) {
	left := &harnessv1alpha1.Usage{}
	ok := true
	less := func(limit, spent int64) int64 {
		if limit <= 0 {
			return 0
		}
		if spent >= limit {
			ok = false
		}
		return limit - spent
	}
	left.Tokens = less(budget.GetTokens(), used.GetTokens())
	left.CostMicrodollars = less(budget.GetCostMicrodollars(), used.GetCostMicrodollars())
	left.Seconds = less(budget.GetSeconds(), used.GetSeconds())
	return left, ok
}

// addUsage returns the sum of a and b.
func addUsage(a, b *eventsv1alpha1.InvocationResult_Usage) *eventsv1alpha1.InvocationResult_Usage {
	return &eventsv1alpha1.InvocationResult_Usage{
		Tokens:           a.GetTokens() + b.GetTokens(),
		CostMicrodollars: a.GetCostMicrodollars() + b.GetCostMicrodollars(),
		Seconds:          a.GetSeconds() + b.GetSeconds(),
	}
}

// openGateway opens an agent run whose adapter is in the API key mode with
// the model gateway, with its budget, and returns how the harness reaches
// the gateway; the log masks the token (decisions 0226, 0231 and 0232). It
// returns nil for an agent run on the sign-in path, whose harness talks to
// the provider directly and whose usage figures the runner counts instead
// (decisions 0240 and 0241), and for any other kind of invocation, which
// makes no model calls. It refuses an agent run that checkAgentRun refuses.
func (r *run) openGateway(adapter Adapter) (*harnessv1alpha1.Gateway, error) {
	if err := checkAgentRun(r.doc, adapter.SignIn, r.cfg.Gateway != nil && !adapter.SignIn); err != nil {
		return nil, err
	}
	if r.doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_AGENT_RUN {
		return nil, nil
	}
	if adapter.SignIn {
		r.meter = newMeter(r.budget, r.cfg.Price)
		return nil, nil
	}
	token, err := r.cfg.Gateway.Open(r.doc.GetInvocation(), r.adapter, r.budget, r.log)
	if err != nil {
		return nil, fmt.Errorf("the model gateway could not open the invocation: %w", err)
	}
	r.token = token
	r.log.mask(token)
	return &harnessv1alpha1.Gateway{BaseUrl: r.cfg.Gateway.URL(), Token: token, KeepsSignIn: r.cfg.Gateway.KeepsSignIn(r.adapter)}, nil
}

// closeGateway reads the totals of the open token and closes it. It
// returns no totals when no token is open.
func (r *run) closeGateway() (GatewayTotals, error) {
	if r.token == "" {
		return GatewayTotals{}, nil
	}
	token := r.token
	r.token = ""
	totals, err := r.cfg.Gateway.Totals(token)
	if cerr := r.cfg.Gateway.Close(token); cerr != nil {
		r.log.note("the model gateway could not close the token of %s: %v", r.doc.GetInvocation(), cerr)
	}
	if err != nil {
		return GatewayTotals{}, fmt.Errorf("the model gateway's totals could not be read: %w", err)
	}
	return totals, nil
}

// start checks the input tree out into work, finds the output message and
// its JSON Schema, and runs the adapter. An error fails the invocation
// before the adapter starts.
func (r *run) start(ctx context.Context, work, index string) (*execution, protoreflect.MessageType, error) {
	adapter, err := r.pickAdapter()
	if err != nil {
		return nil, nil, err
	}
	gateway, err := r.openGateway(adapter)
	if err != nil {
		return nil, nil, err
	}
	trees := workspaceTrees{Input: r.doc.GetInput().GetTree(), Base: r.doc.GetInput().GetBaseTree(), Archived: r.doc.GetArchivedTree()}
	if err := r.repo.checkout(ctx, trees, work, index); err != nil {
		return nil, nil, fmt.Errorf("the input tree could not be checked out: %w", err)
	}
	var mt protoreflect.MessageType
	quoteReads, err := r.prepareQuote(ctx, work, trees)
	if err != nil {
		return nil, nil, err
	}
	resolved := Resolved{Workspace: work, Gateway: gateway, ReadPaths: append(slices.Clone(adapter.ReadPaths), quoteReads...), Forge: r.cfg.Forge}
	if r.meter != nil {
		models := r.cfg.Models[r.doc.GetModelRole()]
		if r.onFallback {
			// The fallback on another adapter has no fallback of its own
			// (decision 0246).
			models = Models{Model: r.cfg.Fallbacks[r.doc.GetModelRole()].Model}
		}
		resolved.SignIn, resolved.Model, resolved.FallbackModel = true, models.Model, models.Fallback
	}
	if name := r.doc.GetOutputMessage(); name != "" {
		var err error
		if mt, resolved.JSONSchema, err = api.Output(name); err != nil {
			return nil, nil, err
		}
	}
	doc := r.doc
	if !proto.Equal(doc.GetBudget(), r.budget) {
		doc = proto.CloneOf(r.doc)
		doc.Budget = proto.CloneOf(r.budget)
	}
	inv, err := HarnessInvocation(doc, resolved)
	if err != nil {
		return nil, nil, err
	}
	// A lease that the keeper found lost ends the invocation before a wait
	// or the adapter starts (decision 0666). A wait supervises the lease
	// itself, so the adapter after it needs no second check.
	if ended := r.leaseLost(ctx); ended != nil {
		return ended, mt, nil
	}
	if unstarted := r.await(ctx); unstarted != nil {
		return unstarted, mt, nil
	}
	ex, err := r.execute(ctx, adapter.Path, inv)
	return ex, mt, err
}

// pickAdapter picks the executable of the invocation: the adapter of the
// model role of an agent run, or of its fallback when the role is on it,
// the check program of a check's component, or the forge adapter for an
// external action (decisions 0245, 0246 and 0272, forge-adapter FRG-003).
// It checks the executable's SHA-256 and refuses one that does not match,
// and writes the adapter's or the check program's name, path and SHA-256 to
// the log (decision 0245).
func (r *run) pickAdapter() (Adapter, error) {
	name, what := "", "adapter"
	var a Adapter
	switch r.doc.GetComponent().GetKind() {
	case harnessv1alpha1.Component_KIND_AGENT_RUN:
		var ok bool
		if name, ok = r.cfg.Roles[r.doc.GetModelRole()]; !ok {
			return Adapter{}, fmt.Errorf("the model role %q of the agent run has no adapter (decision 0245)", r.doc.GetModelRole())
		}
		if r.onFallback {
			name = r.cfg.Fallbacks[r.doc.GetModelRole()].Adapter
		}
		a = r.cfg.Adapters[name]
	case harnessv1alpha1.Component_KIND_CHECK:
		name, what = r.doc.GetComponent().GetName(), "check program"
		c, ok := r.cfg.Checks[name]
		if !ok {
			return Adapter{}, fmt.Errorf("the check %q has no check program in the configuration, and a check runs on no adapter (decision 0272)", name)
		}
		// A check program gets no gateway, no model and no read paths
		// (decision 0272).
		a = Adapter{Path: c.Path, SHA256: c.SHA256}
	case harnessv1alpha1.Component_KIND_EXTERNAL_ACTION:
		what = "forge adapter"
		if r.cfg.Forge == nil {
			return Adapter{}, errors.New("the runner has no forge adapter to run the external action; name one in the forge section of the configuration (forge-adapter FRG-003)")
		}
		// Every action is keyed on the plan's head commit; with none, the
		// forge would act on whatever the branch holds (decision 0009).
		if r.doc.GetForgeAction().GetHeadCommit().GetName() == "" {
			return Adapter{}, errors.New("the external action's forge action has no head commit, which every forge action is keyed on, so the forge adapter is not started (decision 0009, forge-adapter FRG-003)")
		}
		a = Adapter{Path: r.cfg.Forge.Path, SHA256: r.cfg.Forge.SHA256}
	case harnessv1alpha1.Component_KIND_UNSPECIFIED:
		return Adapter{}, errors.New("the invocation's component has no kind")
	}
	// The forge adapter has no name.
	label := what
	if name != "" {
		label += " " + name
	}
	got, err := hashFile(a.Path)
	if err != nil {
		return Adapter{}, fmt.Errorf("the SHA-256 of the %s (%s) could not be computed: %w", label, a.Path, err)
	}
	if got != a.SHA256 {
		return Adapter{}, fmt.Errorf("the %s (%s) has the SHA-256 %s, but the configuration pins %s; the runner does not start it (decision 0245)", label, a.Path, got, a.SHA256)
	}
	r.adapter = name
	r.log.note("the %s (%s, SHA-256 %s) runs the invocation %s", label, a.Path, got, r.doc.GetInvocation())
	return a, nil
}

// hashFile returns the SHA-256 of the file at path, in lowercase
// hexadecimal, after following its links, as starting it does. The file is
// read through a root of its directory, because gosec reports a path built
// from a variable (G304).
func hashFile(path string) (string, error) {
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(filepath.Base(path))
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// report adds the reason the invocation failed to the log when problem is
// not nil, stores the full log in the blob store and records its hash in
// result, sends the remaining log and reports the result with the outcome
// and the events evs (decisions 0034 and 0232). When the log cannot be stored, the result has
// no log hash, the log sent says why, and the outcome stands.
func (r *run) report(ctx context.Context, result *eventsv1alpha1.InvocationResult, outcome eventsv1alpha1.InvocationFinished_Outcome, problem error, evs ...*cloudeventsv1.CloudEvent) error {
	if problem != nil {
		r.log.note("the invocation %s failed: %v", r.doc.GetInvocation(), problem)
	}
	r.log.end()
	hash, err := r.cfg.Blobs.Put(ctx, bytes.NewReader(r.log.full()))
	if err != nil {
		r.log.note("the log of %s could not be stored: %v", r.doc.GetInvocation(), err)
		r.log.end()
	}
	result.LogBlobHash = hash
	if err := r.sendLog(ctx); err != nil {
		return err
	}
	// The report ends the lease, so no heartbeat follows it.
	r.stopKeeper()
	_, err = r.cfg.Service.Report(ctx, &runnerv1alpha1.ReportRequest{
		Invocation: r.doc.GetInvocation(), LeaseNumber: r.claim.GetLeaseNumber(), Result: result, Outcome: outcome, Events: evs,
	})
	if err != nil {
		return fmt.Errorf("runner: the report of %s: %w", r.doc.GetInvocation(), err)
	}
	return nil
}

// sendLog sends the log output that has not been sent.
func (r *run) sendLog(ctx context.Context) error {
	out := r.log.take()
	if len(out) == 0 {
		return nil
	}
	_, err := r.cfg.Service.SendLog(ctx, &runnerv1alpha1.SendLogRequest{
		Invocation: r.doc.GetInvocation(), LeaseNumber: r.claim.GetLeaseNumber(), Output: out,
	})
	if err != nil {
		// The batch goes again with the next one.
		r.log.restore(out)
		return fmt.Errorf("runner: a log batch of %s: %w", r.doc.GetInvocation(), err)
	}
	return nil
}
