// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

// Command pumi is the Pumi command-line interface. It also runs Pumi in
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

	attestationv1alpha1 "getpumi.dev/pumi/api/gen/pumi/attestation/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	"getpumi.dev/pumi/internal/cli"
	"getpumi.dev/pumi/internal/controlplane/embeddedlog"
	"getpumi.dev/pumi/internal/gateway"
	"getpumi.dev/pumi/internal/kernel"
	"getpumi.dev/pumi/internal/runner/quote"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	if filepath.Base(os.Args[0]) == quote.Name {
		// Started through the link that the runner puts on a judge's PATH,
		// pumi is pumi-quote (quote-index QIX-005).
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

// environment is what pumi takes from the process that runs it: its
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

// execute runs the pumi command that args name in the clone that dir is
// in, in the environment env.
func execute(ctx context.Context, env environment, dir string, args []string, stdout, stderr io.Writer) error {
	return cli.Main(ctx, args, cli.Env{
		Stdout: stdout, Stderr: stderr,
		Connect: func(ctx context.Context, config string) (*cli.Session, error) {
			return connectPerson(ctx, dir, config)
		},
		Run: func(ctx context.Context, config string, out io.Writer) error {
			return runEmbedded(ctx, env, dir, config, out)
		},
		Branch: func(ctx context.Context, b cli.Branch) (string, error) {
			return writeBranch(ctx, dir, b)
		},
		PlanningTitle: kernel.PlanningTitle,
		UpdatedBase:   kernel.UpdatedBase,
		GitUser: func(ctx context.Context) (string, string, error) {
			return gitUser(ctx, dir)
		},
		ReadFile: func(ctx context.Context, tree, path string) ([]byte, bool, error) {
			return readTreeFile(ctx, dir, tree, path)
		},
		ChangeTree: func(ctx context.Context, tree, folder string) (string, bool, error) {
			return changeTree(ctx, dir, tree, folder)
		},
		TreeChanges: func(ctx context.Context, from, to string) (string, []*harnessv1alpha1.PersonChange, error) {
			return treeChanges(ctx, dir, from, to)
		},
		EntriesTree: func(ctx context.Context, tree string, entries []*harnessv1alpha1.ExceptionRequest_Entry) (string, []*harnessv1alpha1.PersonChange, error) {
			return entriesTree(ctx, dir, tree, entries)
		},
		Now:     time.Now,
		ReadLog: embeddedlog.ReadCopy,
		Verify: func(ctx context.Context, config string) (*attestationv1alpha1.TrunkReport, error) {
			return verifyTrunk(ctx, dir, config)
		},
	})
}
