// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Command f31 is the Form 31 command-line interface. It also runs Form 31 in
// embedded mode, with every component in one process (decision 0188).
//
// A main package under cmd/ is the only kind of package that may import more
// than one component, and only to wire them together. The commands are in
// internal/cli; this package gives them the person's session with the
// control plane and the run of embedded mode, which wires the kernel, the
// embedded control plane and the in-process runner on the clone's log.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	attestationv1alpha1 "form31.dev/form31/api/gen/form31/attestation/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	"form31.dev/form31/internal/cli"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/gateway"
	"form31.dev/form31/internal/kernel"
	"form31.dev/form31/internal/router"
	"form31.dev/form31/internal/runner/quote"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	if filepath.Base(os.Args[0]) == quote.Name {
		// Started through the link that the runner puts on a judge's PATH,
		// form31 is form31-quote (quote-index QIX-005).
		code := quote.Main(ctx, os.Args[0], os.Args[1:], os.Stdout, os.Stderr)
		stop()
		os.Exit(code)
	}
	err := execute(ctx, processEnvironment(), ".", os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// environment is what f31 takes from the process that runs it: its
// environment variables, as os.Environ gives them, and the base URLs of the
// providers to which the gateway sends the calls, by API. main gives the
// process's own; a test gives each command its own, so that tests run in
// parallel without changing each other's (decision 0587).
type environment struct {
	vars      []string
	providers map[gateway.API]string
}

// processEnvironment returns the environment of the process, with the
// providers of providerURLs.
func processEnvironment() environment {
	return environment{vars: os.Environ(), providers: providerURLs}
}

// cloneWithAllVariables returns the clone at dir for the git commands of a form31
// command that has no configuration file, which knows no credential: they run
// in the environment unchanged, every variable kept (requirement CST-003).
func (e environment) cloneWithAllVariables(dir string) clone {
	return clone{dir: dir, env: e.vars}
}

// getenv returns the value of the variable name, or "" when it is not set.
// Of two entries of the same name, the last counts, as for a process that
// exec starts.
func (e environment) getenv(name string) string {
	prefix := name + "="
	for i := len(e.vars) - 1; i >= 0; i-- {
		if value, found := strings.CutPrefix(e.vars[i], prefix); found {
			return value
		}
	}
	return ""
}

// execute runs the f31 command that args name in the clone that dir is
// in, in the environment env.
//
// A command has one clone for its git commands. It starts as the clone of a
// command that has no configuration, which knows no credential and keeps every
// variable, and the command's connection replaces it with the clone of the
// configuration that the command was given with --config, without any
// credential's variable (requirement CST-003). Every command that has a
// configuration connects before it calls any callback of the clone, and runs one
// command in one call, so the callbacks read the clone that the connection set.
func execute(ctx context.Context, env environment, dir string, args []string, stdout, stderr io.Writer) error {
	git := env.cloneWithAllVariables(dir)
	return cli.Main(ctx, args, cli.Env{
		Stdout: stdout, Stderr: stderr,
		Connect: func(ctx context.Context, configPath string) (*cli.Session, error) {
			var cfg *config
			var cfgErr error
			if configPath != "" {
				cfg, cfgErr = readConfig(configPath)
			}
			if cfg != nil {
				git = cfg.cloneWithoutCredentials(env, dir)
			}
			return connectPerson(ctx, git, cfg, cfgErr)
		},
		Run: func(ctx context.Context, config string, out io.Writer) error {
			return runEmbedded(ctx, env, dir, config, out)
		},
		Branch: func(ctx context.Context, b cli.Branch) (string, error) {
			return writeBranch(ctx, git, b)
		},
		PlanningTitle: kernel.PlanningTitle,
		UpdatedBase:   kernel.UpdatedBase,
		GitUser: func(ctx context.Context) (string, string, error) {
			return gitUser(ctx, git)
		},
		ReadFile: func(ctx context.Context, tree, path string) ([]byte, bool, error) {
			return readTreeFile(ctx, git, tree, path)
		},
		ChangeTree: func(ctx context.Context, tree, folder string) (string, bool, error) {
			return changeTree(ctx, git, tree, folder)
		},
		TreeChanges: func(ctx context.Context, from, to string) (string, []*harnessv1alpha1.PersonChange, error) {
			return treeChanges(ctx, git, from, to)
		},
		EntriesTree: func(ctx context.Context, tree string, entries []*harnessv1alpha1.ExceptionRequest_Entry) (string, []*harnessv1alpha1.PersonChange, error) {
			return entriesTree(ctx, git, tree, entries)
		},
		Now:     time.Now,
		ReadLog: embeddedlog.ReadCopy,
		Verify: func(ctx context.Context, config string) (*attestationv1alpha1.TrunkReport, error) {
			return verifyTrunk(ctx, env, dir, config)
		},
		Start: func(ctx context.Context, listen string, out io.Writer) error {
			return startService(ctx, env, listen, out)
		},
		Install: func(ctx context.Context, out io.Writer) error {
			return install(ctx, env, kernelRelease(), router.DefaultAddress, out)
		},
		AddProject: func(ctx context.Context, req cli.ProjectRequest, out io.Writer) error {
			return addProject(ctx, env, dir, req, out)
		},
		ListProjects: func(ctx context.Context, out io.Writer) error {
			return listProjects(ctx, env, out)
		},
	})
}
