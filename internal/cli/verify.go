// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"form31.dev/form31/api"
)

// verifyTrunk is f31 verify: it runs the trunk check on the clone's trunk from the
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
		return errors.New("f31 verify: --config names no configuration file (decision 0207)")
	}
	if env.Verify == nil {
		return errors.New("f31 verify: the wiring checks no trunk")
	}
	report, err := env.Verify(ctx, config)
	if err != nil {
		return fmt.Errorf("f31 verify: %w", err)
	}
	out, err := api.TrunkReportJSON(report)
	if err != nil {
		return fmt.Errorf("f31 verify: %w", err)
	}
	if _, err := fmt.Fprintf(env.Stdout, "%s\n", out); err != nil {
		return fmt.Errorf("f31 verify: %w", err)
	}
	if n := report.GetUnattested(); n > 0 {
		return fmt.Errorf("f31 verify: %d commits of the trunk %s are unattested", n, report.GetTrunk())
	}
	return nil
}
