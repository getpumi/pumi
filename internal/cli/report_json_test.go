// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

import (
	"bytes"
	"encoding/json"
	"testing"
)

// The JSON keys of pumi report --json are its contract (requirement RPT-004),
// so these types write them out and do not use the types that the code
// encodes.

type docGate struct {
	Allow int `json:"allow"`
	Deny  int `json:"deny"`
}

type docStopTotal struct {
	Count   int   `json:"count"`
	Seconds int64 `json:"seconds"`
}

type docComparison struct {
	Agree        int `json:"agree"`
	Disagree     int `json:"disagree"`
	NotEvaluated int `json:"not_evaluated"`
}

type docMetrics struct {
	Tokens           int64                    `json:"tokens"`
	CostMicrodollars int64                    `json:"cost_microdollars"`
	CutOffRuns       int                      `json:"cut_off_runs"`
	UnreportedRuns   int                      `json:"unreported_runs"`
	WallSeconds      *int64                   `json:"wall_seconds"`
	Attempts         map[string]int           `json:"attempts"`
	Gates            map[string]docGate       `json:"gates"`
	Warnings         int                      `json:"warnings"`
	Overrides        int                      `json:"overrides"`
	Reversals        int                      `json:"reversals"`
	Stops            map[string]docStopTotal  `json:"stops"`
	Comparison       map[string]docComparison `json:"comparison"`
}

type docStop struct {
	Cause   string `json:"cause"`
	Start   string `json:"start"`
	End     string `json:"end"`
	Open    bool   `json:"open"`
	Seconds *int64 `json:"seconds"`
}

type docDifference struct {
	Plan         string   `json:"plan"`
	Gate         string   `json:"gate"`
	Enforced     string   `json:"enforced"`
	Shadow       string   `json:"shadow"`
	MissingFacts []string `json:"missing_facts"`
}

// docSpend is the spend so far of an invocation that started and has no result
// (requirement RPT-006).
type docSpend struct {
	Invocation       string `json:"invocation"`
	Running          bool   `json:"running"`
	Reported         bool   `json:"reported"`
	Tokens           int64  `json:"tokens"`
	CostMicrodollars int64  `json:"cost_microdollars"`
	Seconds          int64  `json:"seconds"`
}

type docPlan struct {
	Plan string `json:"plan"`
	docMetrics
	StopList      []docStop       `json:"stop_list"`
	Disagreements []docDifference `json:"disagreements"`
	NotEvaluated  []docDifference `json:"not_evaluated"`
	CutOff        []string        `json:"cut_off"`
	Running       []string        `json:"running"`
	SpendSoFar    []docSpend      `json:"spend_so_far"`
}

type docTrack struct {
	Track string     `json:"track"`
	Total docMetrics `json:"total"`
	Plans []docPlan  `json:"plans"`
}

type docReport struct {
	HasShadow bool       `json:"has_shadow"`
	Total     docMetrics `json:"total"`
	Tracks    []docTrack `json:"tracks"`
}

// jsonOf runs pumi report --json and returns the report it parses, which holds
// no key that the types above lack.
func jsonOf(t *testing.T, f *fakeLog) docReport {
	t.Helper()
	out := mustReport(t, f, "--json")
	dec := json.NewDecoder(bytes.NewReader([]byte(out)))
	dec.DisallowUnknownFields()
	var rep docReport
	if err := dec.Decode(&rep); err != nil {
		t.Fatalf("pumi report --json does not print one JSON object with the keys of the contract: %v\n%s", err, out)
	}
	if dec.More() {
		t.Fatalf("pumi report --json prints more than one JSON object:\n%s", out)
	}
	return rep
}

// TestReportJSONHasTheNumbersOfTheText: pumi report --json prints one object
// with the cost in microdollars and the lengths in seconds, and the same tokens,
// cost, attempts, stops and comparison counts as the text.
//
// Verifies: RPT-004
func TestReportJSONHasTheNumbersOfTheText(t *testing.T) {
	t.Parallel()
	f := richLog(t)
	rep := jsonOf(t, f)
	if len(rep.Tracks) != 2 || rep.Tracks[0].Track != "t" || len(rep.Tracks[0].Plans) != 2 {
		t.Fatalf("the JSON has the tracks %+v, want t with two plans and u", rep.Tracks)
	}
	a := rep.Tracks[0].Plans[0]
	if a.Plan != "a" || a.Tokens != 1500 || a.CostMicrodollars != 150000 || a.Attempts["checks"] != 2 || a.Attempts["scope"] != 1 ||
		a.Gates["scope"].Allow != 1 || a.Gates["scope"].Deny != 1 || a.Warnings != 1 || a.Overrides != 1 || a.Reversals != 0 {
		t.Errorf("the JSON of the plan a is %+v", a)
	}
	if len(a.Gates) != 1 {
		t.Errorf("the JSON of the plan a has the gates %+v, want only scope", a.Gates)
	}
	if a.WallSeconds == nil || *a.WallSeconds != 9000 {
		t.Errorf("the JSON of the plan a has wall_seconds %v, want 9000", a.WallSeconds)
	}
	if b := rep.Tracks[0].Plans[1]; b.WallSeconds != nil {
		t.Errorf("the JSON of the plan b has wall_seconds %v, want null", *b.WallSeconds)
	}
	if rep.Tracks[0].Total.Tokens != 4000 || rep.Total.Tokens != 4100 || rep.Total.CostMicrodollars != 410000 {
		t.Errorf("the JSON totals are track t %d tokens, report %d tokens and %d microdollars", rep.Tracks[0].Total.Tokens, rep.Total.Tokens, rep.Total.CostMicrodollars)
	}
	if w := rep.Tracks[0].Total.WallSeconds; w == nil || *w != 9000 {
		t.Errorf("the JSON of the track t has wall_seconds %v, want 9000", w)
	}

	// The text of the same log says the same.
	out := mustReport(t, f)
	text := section(t, out, "Plan a")
	if field(text, 4, "tokens") != "1,500" || field(text, 4, "attempts") != "checks 2; scope 1" {
		t.Errorf("the text of the plan a differs from the JSON:\n%s", out)
	}
}

// TestReportJSONHasTheStopsAndTheComparisonOfTheText: pumi report --json has the
// stops, in seconds, and the comparison counts of the text of the same log.
//
// Verifies: RPT-004
func TestReportJSONHasTheStopsAndTheComparisonOfTheText(t *testing.T) {
	t.Parallel()
	f := richLog(t)
	rep := jsonOf(t, f)
	c := rep.Tracks[1].Plans[0]
	if s := c.Stops["attempts used up"]; s.Count != 1 || s.Seconds != 1800 {
		t.Errorf("the JSON of the plan c has the stops %+v, want 1 attempts used up of 1800 seconds", c.Stops)
	}
	if len(c.StopList) != 2 || c.StopList[0].Cause != "attempts used up" || c.StopList[0].Seconds == nil || *c.StopList[0].Seconds != 1800 ||
		c.StopList[0].Open || c.StopList[0].Start != "2026-12-11T10:30:00Z" || c.StopList[0].End != "2026-12-11T11:00:00Z" {
		t.Errorf("the JSON of the plan c lists the stops %+v", c.StopList)
	}
	// The second stop is open: it has a start, no end, and runs to the last
	// event of the log that has a time.
	if open := c.StopList[1]; !open.Open || open.Start != "2026-12-11T11:00:00Z" || open.End != "" || open.Seconds == nil || *open.Seconds != 0 {
		t.Errorf("the JSON of the open stop of the plan c is %+v, want it open, with a start, no end and 0 seconds", open)
	}
	// The open stop of the plan b has no time at all.
	if open := rep.Tracks[0].Plans[1].StopList[0]; !open.Open || open.Start != "" || open.End != "" || open.Seconds != nil {
		t.Errorf("the JSON of the open stop of the plan b is %+v, want it open with no time and no length", open)
	}
	if k := c.Comparison["scope"]; k.Disagree != 1 || c.Comparison["spec"].Agree != 1 || c.Comparison["budgets"].NotEvaluated != 1 {
		t.Errorf("the JSON of the plan c has the comparison %+v", c.Comparison)
	}
	if len(c.Disagreements) != 1 || len(c.NotEvaluated) != 1 || c.NotEvaluated[0].MissingFacts[0] != "budgets.breached" || !rep.HasShadow {
		t.Errorf("the JSON of the plan c lists the disagreements %+v and the not evaluated %+v", c.Disagreements, c.NotEvaluated)
	}
	if d := c.Disagreements[0]; d.Plan != "c" || d.Gate != "scope" || d.Enforced != "allow" || d.Shadow != "deny" {
		t.Errorf("the JSON of the disagreement of the plan c is %+v", d)
	}

	out := mustReport(t, f)
	if got := field(section(t, out, "Plan c"), 4, "stops by cause"); got != "approval 1 totalling 0s; attempts used up 1 totalling 30m" {
		t.Errorf("the text of the plan c has stops by cause %q, want the totals of the JSON", got)
	}
}
