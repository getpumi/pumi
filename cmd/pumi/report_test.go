// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"getpumi.dev/pumi/api/events"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
)

// groupDigits writes n with a comma between each three digits, as pumi report
// writes tokens.
func groupDigits(n int64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// usage is the tokens and the cost that pumi report --json prints.
type usage struct {
	Tokens           int64 `json:"tokens"`
	CostMicrodollars int64 `json:"cost_microdollars"`
}

// recordedUsage returns the sums of the usage of the invocation.result events
// of the clone's log, which must not be zero.
func recordedUsage(t *testing.T, c *commandClone) (tokens, micro int64) {
	t.Helper()
	results := ofType(c.log(), events.TypeInvocationResult)
	if len(results) == 0 {
		t.Fatal("the log has no invocation.result")
	}
	for _, e := range results {
		u := dataOf(t, e, &eventsv1alpha1.InvocationResult{}).GetUsage()
		tokens += u.GetTokens()
		micro += u.GetCostMicrodollars()
	}
	if tokens == 0 {
		t.Fatal("the log records no tokens, so the report's sums would prove nothing")
	}
	return tokens, micro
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

// checkJSONUsage fails the test unless the JSON report out holds the plan a1
// alone, with the usage want, and the same total.
func checkJSONUsage(t *testing.T, out string, want usage) {
	t.Helper()
	var rep struct {
		Total  usage `json:"total"`
		Tracks []struct {
			Plans []struct {
				Plan string `json:"plan"`
				usage
			} `json:"plans"`
		} `json:"tracks"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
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
// prints the plan's report, whose tokens and cost, in the text and in the JSON,
// are the sums of the usage of the copy's invocation.result events.
//
// Verifies: RPT-005, RPT-006
func TestReportReadsALogCopiedOutOfItsClone(t *testing.T) {
	t.Parallel()
	c := newCommandClone(t, "tracks", adapterSucceeds)
	r := c.start()
	c.must("add", "--track", "a", "a1")
	c.waitState(r, "a1", "merged")
	r.stop(t)

	tokens, micro := recordedUsage(t, c)
	copied := copyLogOf(t, c)
	outside := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := execute(t.Context(), c.environ(), outside, append([]string{"report", "--log", filepath.Join(copied, "log.jsonl")}, args...), &out, &out); err != nil {
			t.Fatalf("pumi report %v: %v\n%s", args, err, out.String())
		}
		return out.String()
	}

	text := run()
	cents := (micro + 5000) / 10000
	for _, want := range []string{
		"Track a", "Plan a1", "tokens: " + groupDigits(tokens), fmt.Sprintf("cost: $%d.%02d", cents/100, cents%100),
	} {
		if !strings.Contains(text, want) {
			t.Errorf("pumi report --log wrote no %q:\n%s", want, text)
		}
	}
	checkJSONUsage(t, run("--json"), usage{Tokens: tokens, CostMicrodollars: micro})

	// The copy is unchanged and has gained no file.
	entries, err := os.ReadDir(copied)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("the copy holds %d files after the report, want 2", len(entries))
	}
}
