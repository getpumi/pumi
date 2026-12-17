// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"getpumi.dev/pumi/api/events"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	"getpumi.dev/pumi/internal/controlplane"
)

// usage is the tokens, the cost and the runs cut off that pumi report --json
// prints, whose keys are the contract of the JSON.
type usage struct {
	Tokens           int64 `json:"tokens"`
	CostMicrodollars int64 `json:"cost_microdollars"`
	CutOffRuns       int   `json:"cut_off_runs"`
}

// reportJSON is the part of pumi report --json that the tests of this package
// read, whose keys are the contract of the JSON.
type reportJSON struct {
	Total  usage `json:"total"`
	Tracks []struct {
		Plans []reportPlan `json:"plans"`
	} `json:"tracks"`
}

// reportPlan is a plan of the report.
type reportPlan struct {
	Plan string `json:"plan"`
	usage
	Attempts   map[string]int              `json:"attempts"`
	Gates      map[string]reportOutcomes   `json:"gates"`
	Comparison map[string]reportComparison `json:"comparison"`
	StopList   []reportStop                `json:"stop_list"`
	CutOff     []string                    `json:"cut_off"`
	Running    []string                    `json:"running"`
	SpendSoFar []reportSpend               `json:"spend_so_far"`
}

// reportSpend is the spend so far of an invocation of the report that has no
// result.
type reportSpend struct {
	Invocation       string `json:"invocation"`
	Running          bool   `json:"running"`
	Reported         bool   `json:"reported"`
	Tokens           int64  `json:"tokens"`
	CostMicrodollars int64  `json:"cost_microdollars"`
}

// reportOutcomes is the enforced outcomes of a gate, one per attempt.
type reportOutcomes struct {
	Allow int `json:"allow"`
	Deny  int `json:"deny"`
}

// reportComparison is the shadow decisions of a gate against the enforced
// outcomes, one per attempt.
type reportComparison struct {
	Agree        int `json:"agree"`
	Disagree     int `json:"disagree"`
	NotEvaluated int `json:"not_evaluated"`
}

// reportStop is a stop of a plan.
type reportStop struct {
	Cause string `json:"cause"`
}

// parseReport decodes the JSON report out.
func parseReport(t *testing.T, out []byte) reportJSON {
	t.Helper()
	var rep reportJSON
	if err := json.Unmarshal(out, &rep); err != nil {
		t.Fatalf("the report does not parse: %v\n%s", err, out)
	}
	return rep
}

// recordedUsage returns the sums of the usage of the invocation.result events
// of the clone's log, which must not be zero.
func recordedUsage(t *testing.T, c *commandClone) usage {
	t.Helper()
	results := ofType(c.log(), events.TypeInvocationResult)
	if len(results) == 0 {
		t.Fatal("the log has no invocation.result")
	}
	var sum usage
	for _, e := range results {
		u := dataOf(t, e, &eventsv1alpha1.InvocationResult{}).GetUsage()
		sum.Tokens += u.GetTokens()
		sum.CostMicrodollars += u.GetCostMicrodollars()
	}
	if sum.Tokens == 0 {
		t.Fatal("the log records no tokens, so the report's sums would prove nothing")
	}
	return sum
}

// copyLogOf copies the log.jsonl and the head of the clone of c to a new
// temporary directory, which is in no clone, and returns it.
func copyLogOf(t *testing.T, c *commandClone) string {
	t.Helper()
	src, err := os.OpenRoot(filepath.Join(c.dir, ".git", "pumi"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()
	dst, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dst.Close() })
	for _, name := range []string{"log.jsonl", "head"} {
		b, err := src.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := dst.WriteFile(name, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dst.Name()
}

// bytesOfFiles returns the name and the bytes of each file of dir.
func bytesOfFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	files := map[string]string{}
	for _, e := range entries {
		b, err := root.ReadFile(e.Name())
		if err != nil {
			t.Fatal(err)
		}
		files[e.Name()] = string(b)
	}
	return files
}

// checkJSONUsage fails the test unless the JSON report out holds the plan a1
// alone, with the usage want, and the same total.
func checkJSONUsage(t *testing.T, out string, want usage) {
	t.Helper()
	rep := parseReport(t, []byte(out))
	if rep.Total != want {
		t.Errorf("the JSON total is %+v, want the log's %+v", rep.Total, want)
	}
	if len(rep.Tracks) != 1 || len(rep.Tracks[0].Plans) != 1 || rep.Tracks[0].Plans[0].Plan != "a1" || rep.Tracks[0].Plans[0].usage != want {
		t.Errorf("the JSON tracks are %+v, want the plan a1 with the log's usage", rep.Tracks)
	}
}

// planOf returns the one plan of the JSON report that pumi report --json, with
// args, prints in the clone, whichever pumi run holds it. With no pumi run, it
// needs --config.
func planOf(t *testing.T, c *commandClone, args ...string) reportPlan {
	t.Helper()
	rep := parseReport(t, []byte(c.must(append([]string{"report", "--json"}, args...)...)))
	if len(rep.Tracks) != 1 || len(rep.Tracks[0].Plans) != 1 {
		t.Fatalf("the JSON report has the tracks %+v, want one track with the plan a1", rep.Tracks)
	}
	return rep.Tracks[0].Plans[0]
}

// TestTheReportShowsTheSpendOfARunCutOff: while an agent run waits after one
// model call through the gateway, the log holds a usage.recorded with the
// gateway's tokens of the call, and pumi report --json lists the invocation as
// running with that spend, which the plan's tokens include; when pumi run stops
// while its runner holds the lease and the next pumi run expires it at start
// (decision 0588), the report lists the invocation as cut off with the last
// recorded tokens, which the plan's total still includes.
//
// It takes a few seconds, because it starts pumi run and the test adapter as a
// process, and the spend reaches the log with the next heartbeat of the lease,
// which shortLease brings to every two seconds (decisions 0583 and 0586). No
// smaller scope proves what it proves: that the spend of a real adapter's call
// goes through the gateway, the runner's heartbeat and the control plane into
// the log, and that after a real pumi run was stopped with its lease held, the
// report reads that log as a run cut off. The folding of such a log, what a
// heartbeat carries and when the control plane records are proved by the unit
// tests of the cli, runner and controlplane packages.
//
// Between the stop and the next start the log has no end of the lease, because
// the renewals of a lease are not events, so the report still lists the run as
// running; "running" means only that the log has no end of its lease yet, and
// the report says so (decision 0685).
//
// Verifies: SPD-001, SPD-002, RPT-006
func TestTheReportShowsTheSpendOfARunCutOff(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterCallsThenWaits)
	r := c.startWith(func(plane *controlplane.Config) { plane.LeaseTimeout = shortLease })
	c.must("add", "--track", "a", "a1")
	recorded := dataOf(t, c.waitEvent(r, events.TypeUsageRecorded), &eventsv1alpha1.UsageRecorded{})
	if got, want := recorded.GetUsage().GetTokens(), int64(testInputTokens+testOutputTokens); got != want {
		t.Fatalf("the usage.recorded has %d tokens, want the gateway's %d of the one call", got, want)
	}
	inv := recorded.GetInvocation()

	running := planOf(t, c)
	last := lastRecordedTokens(t, c, inv)
	if len(running.Running) == 0 || running.Running[0] != inv || len(running.CutOff) != 0 {
		t.Errorf("the report lists running %q and cut off %q while the run waits, want only %s running", running.Running, running.CutOff, inv)
	}
	if got := running.SpendSoFar; len(got) == 0 || !got[0].Running || !got[0].Reported || got[0].Tokens != last {
		t.Errorf("the report has the spend so far %+v, want %s running with the last recorded tokens, %d", got, inv, last)
	}
	if running.Tokens != last {
		t.Errorf("the plan has %d tokens while its run is running, want the last recorded %d", running.Tokens, last)
	}

	// pumi run stops while its runner holds the lease. Until the next pumi run
	// expires it, the log has no end of the lease, and the report lists the run
	// as running.
	r.stop(t)
	stopped := planOf(t, c, "--config", c.config)
	if !slices.Contains(stopped.Running, inv) || slices.Contains(stopped.CutOff, inv) {
		t.Errorf("between the stop and the next start the report lists running %q and cut off %q, want %s running: the log has no end of its lease yet",
			stopped.Running, stopped.CutOff, inv)
	}
	if text := c.must("report", "--config", c.config); !strings.Contains(text, "the log has no end of its lease yet") {
		t.Errorf("between the stop and the next start the text report does not say that the log has no end of the lease; it is\n%s", text)
	}

	// The next pumi run expires the lease at start.
	again := c.start()
	c.waitEvent(again, events.TypeLeaseExpired)
	checkCutOffWith(t, planOf(t, c), inv, last)
}

// lastRecordedTokens returns the tokens of the last usage.recorded of the
// invocation inv in the log of c. The adapter makes one call and waits, so they
// do not change after the first.
func lastRecordedTokens(t *testing.T, c *commandClone, inv string) int64 {
	t.Helper()
	var tokens int64
	for _, e := range ofType(c.log(), events.TypeUsageRecorded) {
		if u := dataOf(t, e, &eventsv1alpha1.UsageRecorded{}); u.GetInvocation() == inv {
			tokens = u.GetUsage().GetTokens()
		}
	}
	return tokens
}

// checkCutOffWith fails the test unless the plan lists the invocation inv as cut
// off with the spend of tokens tokens, which the plan's tokens equal.
func checkCutOffWith(t *testing.T, plan reportPlan, inv string, tokens int64) {
	t.Helper()
	var found *reportSpend
	for i, s := range plan.SpendSoFar {
		if s.Invocation == inv {
			found = &plan.SpendSoFar[i]
		}
	}
	if found == nil || found.Running || !found.Reported || found.Tokens != tokens || !slices.Contains(plan.CutOff, inv) {
		t.Errorf("the report has the spend so far %+v and cut off %q, want %s cut off with its last recorded tokens, %d", plan.SpendSoFar, plan.CutOff, inv, tokens)
	}
	if plan.Tokens != tokens {
		t.Errorf("the plan has %d tokens, want the last recorded %d", plan.Tokens, tokens)
	}
}

// TestReportReadsALogCopiedOutOfItsClone: a plan is played to its end, its
// log.jsonl and head are copied to a directory outside any clone, and pumi
// report --log on the copy, run outside any clone with no configuration file,
// prints the plan's report, whose tokens and cost, in the JSON, are the sums of
// the usage of the copy's invocation.result events.
//
// Verifies: RPT-005, RPT-006
func TestReportReadsALogCopiedOutOfItsClone(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterSucceeds)
	r := c.start()
	c.must("add", "--track", "a", "a1")
	c.waitState(r, "a1", "merged")
	r.stop(t)

	want := recordedUsage(t, c)
	copied := copyLogOf(t, c)
	before := bytesOfFiles(t, copied)
	outside := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := execute(t.Context(), c.environ(), outside, append([]string{"report", "--log", filepath.Join(copied, "log.jsonl")}, args...), &out, &out); err != nil {
			t.Fatalf("pumi report %v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}

	// The text has the plan under its track, and the lines of tokens and cost;
	// the numbers are checked in the JSON, and the formatting in internal/cli.
	text := run()
	for _, want := range []string{"Track a", "Plan a1", "tokens: ", "cost: $"} {
		if !strings.Contains(text, want) {
			t.Errorf("pumi report --log wrote no %q:\n%s", want, text)
		}
	}
	checkJSONUsage(t, run("--json"), want)

	// The copy is unchanged, byte for byte, and has gained no file.
	if after := bytesOfFiles(t, copied); !maps.Equal(before, after) || len(after) != 2 {
		t.Errorf("the copy changed: it held %d files, now %d", len(before), len(after))
	}
}
