// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"getpumi.dev/pumi/api"
)

// verifyTrunk is pumi verify: it runs the trunk check on the clone's trunk from the
// repository alone, prints the report's protojson, and fails after printing
// when a commit is unattested (trunk-check TRK-005).
func verifyTrunk(ctx context.Context, name string, args []string, env Env) error {
	var config string
	if _, err := parse(name, args, env, 0, func(fs *flag.FlagSet) {
		fs.StringVar(&config, "config", "", "the configuration file (required)")
	}); err != nil {
		return err
	}
	if config == "" {
		return errors.New("pumi verify: --config names no configuration file (decision 0207)")
	}
	if env.Verify == nil {
		return errors.New("pumi verify: the wiring checks no trunk")
	}
	report, err := env.Verify(ctx, config)
	if err != nil {
		return fmt.Errorf("pumi verify: %w", err)
	}
	out, err := api.TrunkReportJSON(report)
	if err != nil {
		return fmt.Errorf("pumi verify: %w", err)
	}
	if _, err := fmt.Fprintf(env.Stdout, "%s\n", out); err != nil {
		return fmt.Errorf("pumi verify: %w", err)
	}
	if n := report.GetUnattested(); n > 0 {
		return fmt.Errorf("pumi verify: %d commits of the trunk %s are unattested", n, report.GetTrunk())
	}
	return nil
}
