// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	servicev1alpha1 "form31.dev/form31/api/gen/form31/service/v1alpha1"
	"form31.dev/form31/api/gen/form31/service/v1alpha1/servicev1alpha1connect"
	"form31.dev/form31/internal/cli"
	"form31.dev/form31/internal/router"
)

// The commands f31 project add and f31 project list, which are clients of the
// Form 31 service's API (requirement SVC-003).

// serviceAddress returns where the commands look for the service: FORM31_SERVICE,
// or the default address (requirement SVC-007).
func serviceAddress(env environment) string {
	if address := env.getenv("FORM31_SERVICE"); address != "" {
		return address
	}
	return router.DefaultAddress
}

// noService is the error of a command that finds no service.
func noService(address string, cause error) error {
	return fmt.Errorf("no Form 31 service runs at %s: `f31 start` runs one in this terminal, and `f31 install` installs one that keeps running (%w)", address, cause)
}

// projectClient returns the client of the service that the commands reach, with
// the person's token from the data directory. It refuses an address on another
// computer, to which the token and the project's variables would go unencrypted
// (decision 0767).
func projectClient(ctx context.Context, env environment) (servicev1alpha1connect.ProjectServiceClient, error) {
	address := serviceAddress(env)
	if err := router.OnThisComputer(address); err != nil {
		return nil, fmt.Errorf("FORM31_SERVICE: %w", err)
	}
	data, err := dataDir(env)
	if err != nil {
		return nil, err
	}
	token, err := router.ReadToken(data)
	if errors.Is(err, fs.ErrNotExist) && router.Runs(ctx, address) {
		return nil, otherData(address, data, err)
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, noService(address, err)
	}
	if err != nil {
		return nil, err
	}
	return servicev1alpha1connect.NewProjectServiceClient(router.Client(address, token)), nil
}

// otherData is the error of a command that finds no token of the service at
// address in its data directory data.
func otherData(address, data string, cause error) error {
	return fmt.Errorf("%s does not hold the token of the service at %s: the service runs with other data, such as with another XDG_STATE_HOME (%w)", data, address, cause)
}

// callError returns the error of a command whose call of the service failed with
// err.
func callError(env environment, err error) error {
	switch {
	case router.Unreachable(err):
		return noService(serviceAddress(env), err)
	case router.Unauthenticated(err):
		data, _ := dataDir(env)
		return otherData(serviceAddress(env), data, err)
	}
	return fmt.Errorf("the service refused the call: %w", err)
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
	clone, err := rootOf(ctx, env, clone)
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
	vars := map[string]string{}
	var missing []string
	for _, name := range append([]string{"PATH"}, variablesOf(cfg)...) {
		if value := env.getenv(name); value != "" {
			vars[name] = value
		} else {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("the environment of this terminal lacks %s, which the project needs: set it and add the project again", strings.Join(missing, ", "))
	}
	client, err := projectClient(ctx, env)
	if err != nil {
		return err
	}
	res, err := client.AddProject(ctx, &servicev1alpha1.AddProjectRequest{Name: req.Name, Clone: clone, Config: config, Environment: vars})
	if err != nil {
		return callError(env, err)
	}
	p := res.GetProject()
	_, _ = fmt.Fprintln(out, projectLine(p))
	if !p.GetRunning() {
		return fmt.Errorf("the project %s is kept but does not run: %s", p.GetName(), p.GetReason())
	}
	return nil
}

// rootOf returns the absolute path of the clone that dir is in, the same one for
// each directory in it and each link to it, so that the clone added again
// replaces its project. For a directory that git knows no working tree of, which
// the service then refuses, it returns the directory itself.
func rootOf(ctx context.Context, env environment, dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	root, err := gitBytes(exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel"), env.cloneWithAllVariables(abs), "")
	var refused *exec.ExitError
	if errors.As(err, &refused) && refused.Exited() {
		return abs, nil
	}
	return strings.TrimSuffix(string(root), "\n"), err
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
	client, err := projectClient(ctx, env)
	if err != nil {
		return err
	}
	res, err := client.ListProjects(ctx, &servicev1alpha1.ListProjectsRequest{})
	if err != nil {
		return callError(env, err)
	}
	if len(res.GetProjects()) == 0 {
		_, _ = fmt.Fprintln(out, "The service keeps no project: add one with `f31 project add`.")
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
