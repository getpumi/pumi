// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"getpumi.dev/pumi/api/events"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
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
