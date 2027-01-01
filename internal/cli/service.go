// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
)

// ProjectRequest is what pumi project add gives the wiring: the clone and the
// configuration file that the person named, and the project's name, which stands
// for the clone's directory name when empty (requirement SVC-003).
type ProjectRequest struct {
	// Clone is the clone's directory, or empty for the current directory.
	Clone string
	// Config is the configuration file.
	Config string
	// Name is the project's name, or empty.
	Name string
}

// commandsOfTheService are the commands that run, install and use the Pumi
// service, which Env gives their functions (requirements SVC-001, SVC-003 and
// SVC-010).
var commandsOfTheService = map[string]func(ctx context.Context, name string, args []string, env Env) error{
	"start": func(ctx context.Context, name string, args []string, env Env) error {
		var listen string
		if _, err := parse(name, args, env, 0, func(fs *flag.FlagSet) {
			fs.StringVar(&listen, "listen", "", "the loopback address to listen on, 127.0.0.1:7346 by default")
		}); err != nil {
			return err
		}
		return env.Start(ctx, listen, env.Stdout)
	},
	"install": func(ctx context.Context, name string, args []string, env Env) error {
		if _, err := parse(name, args, env, 0, nil); err != nil {
			return err
		}
		return env.Install(ctx, env.Stdout)
	},
	"project": func(ctx context.Context, name string, args []string, env Env) error {
		if len(args) == 0 || (args[0] != "add" && args[0] != "list") {
			_, _ = io.WriteString(env.Stderr, usage)
			return fmt.Errorf("pumi %s takes the command add or list: %w", name, errUsage)
		}
		if args[0] == "list" {
			if _, err := parse(name+" list", args[1:], env, 0, nil); err != nil {
				return err
			}
			return env.ListProjects(ctx, env.Stdout)
		}
		var req ProjectRequest
		// The clone is optional, which parse cannot say.
		flags := flag.NewFlagSet("pumi project add", flag.ContinueOnError)
		flags.SetOutput(env.Stderr)
		flags.StringVar(&req.Config, "config", "", "the project's configuration file (required)")
		flags.StringVar(&req.Name, "name", "", "the project's name, the clone's directory name by default")
		if err := flags.Parse(args[1:]); err != nil {
			return fmt.Errorf("pumi project add: %w", err)
		}
		rest := flags.Args()
		if len(rest) > 1 {
			return fmt.Errorf("pumi project add takes at most one clone, after the flags, not %q", rest)
		}
		if req.Config == "" {
			return errors.New("pumi project add: --config names no configuration file")
		}
		if len(rest) == 1 {
			req.Clone = rest[0]
		}
		return env.AddProject(ctx, req, env.Stdout)
	},
}

func init() {
	for name, command := range commandsOfTheService {
		commands[name] = command
	}
}
