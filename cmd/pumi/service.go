// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	servicev1alpha1 "getpumi.dev/pumi/api/gen/pumi/service/v1alpha1"
	"getpumi.dev/pumi/api/gen/pumi/service/v1alpha1/servicev1alpha1connect"
	"getpumi.dev/pumi/internal/cli"
	"getpumi.dev/pumi/internal/coordinator"
	"getpumi.dev/pumi/internal/router"
)

// The Pumi service wires the router and the coordinator, which do not import
// each other, in the process of pumi start (requirement SVC-002, decision 0706):
// the coordinator keeps the projects and starts each one as pumi run starts a
// clone, and the router serves the service's API on the computer's loopback
// address and checks the person's token.

// dataDir returns the service's data directory: pumi in XDG_STATE_HOME, or
// ~/.local/state/pumi without it (requirement SVC-001).
func dataDir(env environment) string {
	if state := env.getenv("XDG_STATE_HOME"); state != "" {
		return filepath.Join(state, "pumi")
	}
	return filepath.Join(env.getenv("HOME"), ".local", "state", "pumi")
}

// serviceAddress returns where the commands look for the service: PUMI_SERVICE,
// or the default address (requirement SVC-007).
func serviceAddress(env environment) string {
	if address := env.getenv("PUMI_SERVICE"); address != "" {
		return address
	}
	return router.DefaultAddress
}

// kept adapts the coordinator to the interface that the router declares.
type kept struct {
	c *coordinator.Coordinator
}

// Add keeps the project in the coordinator.
func (k kept) Add(ctx context.Context, name, clone, config string, environment map[string]string) (router.Project, error) {
	p, err := k.c.Add(ctx, name, clone, config, environment)
	return routerProject(p), err
}

// List lists the coordinator's projects.
func (k kept) List() []router.Project {
	var out []router.Project
	for _, p := range k.c.List() {
		out = append(out, routerProject(p))
	}
	return out
}

// routerProject returns the router's project of p.
func routerProject(p coordinator.Project) router.Project {
	return router.Project{Name: p.Name, Clone: p.Clone, Config: p.Config, Running: p.Running, Reason: p.Reason, RetryAt: p.RetryAt}
}

// lockedWriter is a writer that its users share, which writes one call at a
// time.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// prefixWriter writes each line that it is given to w with prefix before it, and
// holds back an unfinished line until it ends.
type prefixWriter struct {
	w      io.Writer
	prefix string
	mu     sync.Mutex
	line   []byte
}

func (p *prefixWriter) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.line = append(p.line, b...)
	for {
		i := bytes.IndexByte(p.line, '\n')
		if i < 0 {
			return len(b), nil
		}
		if _, err := io.WriteString(p.w, p.prefix+string(p.line[:i+1])); err != nil {
			return 0, err
		}
		p.line = p.line[i+1:]
	}
}

// overlay returns base with the entries of over, KEY=VALUE, in place of those of
// the same name.
func overlay(base, over []string) []string {
	names := map[string]bool{}
	for _, entry := range over {
		name, _, _ := strings.Cut(entry, "=")
		names[name] = true
	}
	out := slices.DeleteFunc(slices.Clone(base), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return names[name]
	})
	return append(out, over...)
}

// projectStarter returns the function that starts a project of the service: the
// run of its clone with its configuration file, in the service's environment
// with the project's own over it (requirement SVC-004), the log held as "the
// Pumi service" (requirement SVC-006), and its output prefixed by its name.
func projectStarter(env environment, out io.Writer) coordinator.Start {
	return func(ctx context.Context, p coordinator.Project, vars []string, ready func()) error {
		own := environment{vars: overlay(env.vars, vars), providers: env.providers}
		w := &prefixWriter{w: out, prefix: "[" + p.Name + "] "}
		return runEmbeddedWith(ctx, own, p.Clone, p.Config, w, runOptions{holder: "the Pumi service", ready: ready})
	}
}

// startService runs the Pumi service until ctx is done: the coordinator on the
// projects in the data directory, and the router in front of it on the loopback
// address listen, or the default one when it is empty, which only the person's
// token opens (requirements SVC-001 and SVC-007).
func startService(ctx context.Context, env environment, listen string, out io.Writer) error {
	if listen == "" {
		listen = router.DefaultAddress
	}
	listener, err := router.Listen(ctx, listen)
	if err != nil {
		return err
	}
	data := dataDir(env)
	token, err := router.EnsureToken(data)
	if err != nil {
		_ = listener.Close()
		return err
	}
	shared := &lockedWriter{w: out}
	coord := coordinator.New(data, projectStarter(env, shared))
	handler := router.New(kept{coord}, token)
	_, _ = fmt.Fprintf(shared, "pumi service listens on %s; its data is in %s; stop it with Ctrl-C.\n", listener.Addr(), data)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	return runAll(cancel, []func() error{
		func() error { return coord.Run(ctx) },
		func() error {
			select {
			case <-coord.Started():
			case <-ctx.Done():
				_ = listener.Close()
				return nil
			}
			return router.Serve(ctx, listener, handler)
		},
	})
}

// noService is the error of a command that finds no service.
func noService(address string, cause error) error {
	return fmt.Errorf("no Pumi service runs at %s: `pumi start` runs one in this terminal, and `pumi install` installs one that keeps running (%w)", address, cause)
}

// serviceClients returns the clients of the service that the commands reach, with
// the person's token from the data directory.
func serviceClients(env environment) (servicev1alpha1connect.ProjectServiceClient, error) {
	address := serviceAddress(env)
	token, err := router.ReadToken(dataDir(env))
	if err != nil {
		return nil, noService(address, err)
	}
	return servicev1alpha1connect.NewProjectServiceClient(router.Client(address, token)), nil
}

// addProject gives the service the clone and the configuration file of req, with
// PATH and the variables that the configuration names, from the person's
// terminal, and prints the project (requirements SVC-003 and SVC-004, decision
// 0762). A variable that the terminal lacks is refused by name before anything
// is sent. A project that the service keeps but cannot run is reported as an
// error, with its reason.
func addProject(ctx context.Context, env environment, dir string, req cli.ProjectRequest, out io.Writer) error {
	clone := req.Clone
	if clone == "" {
		clone = dir
	}
	clone, err := filepath.Abs(clone)
	if err != nil {
		return err
	}
	config, err := filepath.Abs(req.Config)
	if err != nil {
		return err
	}
	cfg, err := readConfig(config)
	if err != nil {
		return err
	}
	vars := map[string]string{"PATH": env.getenv("PATH")}
	var missing []string
	for _, name := range variablesOf(cfg) {
		if value := env.getenv(name); value != "" {
			vars[name] = value
		} else {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("the environment of this terminal lacks %s, which the configuration names: set it and add the project again", strings.Join(missing, ", "))
	}
	client, err := serviceClients(env)
	if err != nil {
		return err
	}
	res, err := client.AddProject(ctx, &servicev1alpha1.AddProjectRequest{Name: req.Name, Clone: clone, Config: config, Environment: vars})
	if err != nil {
		if router.Unreachable(err) {
			return noService(serviceAddress(env), err)
		}
		return fmt.Errorf("the service refused the project: %w", err)
	}
	p := res.GetProject()
	if !p.GetRunning() {
		_, _ = fmt.Fprintf(out, "%s\n", projectLine(p))
		return fmt.Errorf("the project %s is kept but does not run: %s", p.GetName(), p.GetReason())
	}
	_, _ = fmt.Fprintf(out, "%s\n", projectLine(p))
	return nil
}

// variablesOf returns the names of the variables that the configuration names
// and the service's project needs from the terminal: the forge's token and the
// providers' API keys, each once.
func variablesOf(cfg *config) []string {
	names := slices.Clone(cfg.credentialVariables())
	if f := cfg.file.GetForge(); f != nil {
		names = append(names, f.GetTokenEnv())
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// listProjects prints the service's projects, each with whether it runs and why
// not (requirement SVC-003).
func listProjects(ctx context.Context, env environment, out io.Writer) error {
	client, err := serviceClients(env)
	if err != nil {
		return err
	}
	res, err := client.ListProjects(ctx, &servicev1alpha1.ListProjectsRequest{})
	if err != nil {
		if router.Unreachable(err) {
			return noService(serviceAddress(env), err)
		}
		return err
	}
	if len(res.GetProjects()) == 0 {
		_, _ = fmt.Fprintln(out, "The service keeps no project: add one with `pumi project add`.")
	}
	for _, p := range res.GetProjects() {
		_, _ = fmt.Fprintln(out, projectLine(p))
	}
	return nil
}

// projectLine returns the line of the project p: its name, whether it runs, its
// clone and, when it does not run, why and when the service tries it again
// (requirement SVC-005).
func projectLine(p *servicev1alpha1.Project) string {
	state := "running"
	if !p.GetRunning() {
		state = "not running"
	}
	line := fmt.Sprintf("%s\t%s\t%s", p.GetName(), state, p.GetClone())
	if p.GetReason() != "" {
		line += "\t" + strings.TrimSpace(strings.ReplaceAll(p.GetReason(), "\n", " "))
	}
	if at := p.GetRetryAt(); at != nil {
		line += "; tried again at " + at.AsTime().Local().Format(time.RFC3339)
	}
	return line
}
