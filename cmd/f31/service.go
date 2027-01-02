// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/coordinator"
	"form31.dev/form31/internal/router"
)

// The Form 31 service wires the router and the coordinator, which do not import
// each other, in the process of f31 start (requirement SVC-002, decision 0706):
// the coordinator keeps the projects and starts each one as f31 run starts a
// clone, and the router serves the service's API on the computer's loopback
// address and checks the person's token.

// dataDir returns the service's data directory: f31 in XDG_STATE_HOME, or
// ~/.local/state/form31 without it (requirement SVC-001). It is never relative to
// the current directory, which differs between the service and a command.
func dataDir(env environment) (string, error) {
	state := env.getenv("XDG_STATE_HOME")
	if state == "" && env.getenv("HOME") != "" {
		state = filepath.Join(env.getenv("HOME"), ".local", "state")
	}
	if !filepath.IsAbs(state) {
		return "", errors.New("f31 cannot tell where the service's data is: HOME is not set, or XDG_STATE_HOME or HOME is no absolute path")
	}
	return filepath.Join(state, "form31"), nil
}

// coordinatorProjects adapts the coordinator to the interface that the router declares.
type coordinatorProjects struct {
	c *coordinator.Coordinator
}

// Add keeps the project in the coordinator.
func (k coordinatorProjects) Add(ctx context.Context, name, clone, config string, environment map[string]string) (router.Project, error) {
	p, err := k.c.Add(ctx, name, clone, config, environment)
	return routerProject(p), err
}

// List lists the coordinator's projects.
func (k coordinatorProjects) List() []router.Project {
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
// Form 31 service" (requirement SVC-006), and its output prefixed by its name. A log
// that another process holds keeps the project from running only for now
// (requirement SVC-005).
func projectStarter(env environment, out io.Writer) coordinator.Start {
	return func(ctx context.Context, p coordinator.Project, vars []string, ready func()) error {
		own := projectEnvironment(env, p.Config, vars)
		w := &prefixWriter{w: out, prefix: prefixOf(p.Name)}
		err := runEmbeddedWith(ctx, own, p.Clone, p.Config, w, runOptions{holder: "the Form 31 service", ready: ready})
		if errors.Is(err, embeddedlog.ErrHeld) {
			return coordinator.Busy(err)
		}
		return err
	}
}

// prefixOf returns what starts each line of the service's output about the
// project name.
func prefixOf(name string) string {
	return "[" + name + "] "
}

// projectEnvironment returns the environment of a project of the service with the
// configuration file config: the service's env with the entries of vars, which
// the service keeps for the project, that the file names now over it.
func projectEnvironment(env environment, config string, vars []string) environment {
	return environment{vars: overlay(env.vars, namedBy(config, vars)), providers: env.providers}
}

// namedBy returns the entries of vars that the configuration file at path names
// now, and PATH. A variable that it named when the project was added, and names
// no more, may hold a credential that the runner no longer knows as one and would
// give to an agent (requirement CST-002). With a file that cannot be read, which
// the run then refuses, it returns only PATH.
func namedBy(path string, vars []string) []string {
	names := []string{"PATH"}
	if cfg, err := readConfig(path); err == nil {
		names = append(names, variablesOf(cfg)...)
	}
	return slices.DeleteFunc(slices.Clone(vars), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return !slices.Contains(names, name)
	})
}

// startService runs the Form 31 service until ctx is done: the coordinator on the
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
	data, err := dataDir(env)
	if err != nil {
		_ = listener.Close()
		return err
	}
	token, err := router.EnsureToken(data)
	if err != nil {
		_ = listener.Close()
		return err
	}
	shared := &lockedWriter{w: out}
	coord := coordinator.New(data, projectStarter(env, shared), coordinator.WithReport(func(name string, err error) {
		_, _ = fmt.Fprintf(&prefixWriter{w: shared, prefix: prefixOf(name)}, "the project does not run: %v\n", err)
	}))
	handler := router.New(coordinatorProjects{coord}, token)
	_, _ = fmt.Fprintf(shared, "f31 service listens on %s; its data is in %s; stop it with Ctrl-C.\n", listener.Addr(), data)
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
