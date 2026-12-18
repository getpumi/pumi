// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	controlplanev1alpha1 "getpumi.dev/pumi/api/gen/pumi/controlplane/v1alpha1"
)

// pumi report prints what each change cost, from the events of a log
// (requirements RPT-001 to RPT-006). This file holds the command and its reading
// of the events; report_types.go holds the report's types and its JSON,
// report_fold.go the fold over the events, report_assemble.go the grouping into
// tracks and totals, and report_text.go the text.

// reportFlags are the flags of pumi report.
type reportFlags struct {
	config, log string
	asJSON      bool
	plans       plans
	tracks      plans
	readLog     func(path string) ([]*cloudeventsv1.CloudEvent, error)
}

// reportTypes are the types of the events that the report counts.
var reportTypes = []string{
	events.TypePlanAdded, events.TypeTransitionFired, events.TypeDecisionMade,
	events.TypeInvocationRequested, events.TypeInvocationStarted, events.TypeInvocationResult,
	events.TypeUsageRecorded, events.TypeLeaseGranted, events.TypeLeaseReleased, events.TypeLeaseExpired,
	events.TypeWarningRaised, events.TypeOverrideRecorded, events.TypeRulingReversed,
	events.TypeApprovalRecorded, events.TypeCancelRequested,
}

// report runs pumi report.
func (f *reportFlags) report(ctx context.Context, name string, args []string, env Env) error {
	if _, err := parse(name, args, env, 0, func(fs *flag.FlagSet) {
		fs.StringVar(&f.config, "config", "", "the configuration file, needed when no pumi run runs and --log is not given")
		fs.StringVar(&f.log, "log", "", "a copy of a clone's log.jsonl to report on, read with no clone and no session")
		fs.BoolVar(&f.asJSON, "json", false, "print the report as one JSON object")
		fs.Var(&f.plans, "plan", "a plan to report on, which the --track given must hold; may be given more than once")
		fs.Var(&f.tracks, "track", "a track to report on; may be given more than once")
	}); err != nil {
		return err
	}
	evs, err := f.events(ctx, name, env)
	if err != nil {
		return err
	}
	rep, err := buildReport(evs, f.plans, f.tracks)
	if err != nil {
		return fmt.Errorf("pumi %s: %w", name, err)
	}
	if f.asJSON {
		enc := json.NewEncoder(env.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	return writeReport(env.Stdout, rep)
}

// events returns the events that the report reads: those of the copy that --log
// names, read with no session, or all those of the clone's log, read through
// the person's session. It reads every type, so that the time of the last event
// of the log, which ends an open stop, is the same in both (requirement
// RPT-002); buildReport counts only the events of reportTypes.
func (f *reportFlags) events(ctx context.Context, name string, env Env) ([]*cloudeventsv1.CloudEvent, error) {
	if f.log != "" {
		if f.readLog == nil {
			return nil, fmt.Errorf("pumi %s: this build cannot read a copy of a log", name)
		}
		evs, err := f.readLog(f.log)
		if err != nil {
			return nil, fmt.Errorf("pumi %s: %w", name, err)
		}
		return evs, nil
	}
	s, err := env.Connect(ctx, f.config)
	if err != nil {
		return nil, fmt.Errorf("pumi %s: %w", name, err)
	}
	res, err := s.Client.Query(ctx, &controlplanev1alpha1.QueryRequest{})
	if cerr := s.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, fmt.Errorf("pumi %s: cannot read the log: %w", name, err)
	}
	var evs []*cloudeventsv1.CloudEvent
	for _, entry := range res.GetEvents() {
		evs = append(evs, entry.GetEvent())
	}
	return evs, nil
}
