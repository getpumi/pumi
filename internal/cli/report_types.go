// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package cli

// The types of the report and their JSON (requirement RPT-004), with the cost in
// microdollars and the lengths in seconds.

// gateOutcomes counts the enforced decisions of a gate.
type gateOutcomes struct {
	Allow int `json:"allow"`
	Deny  int `json:"deny"`
}

// stopTotal is the number and the total length of the stops of one cause.
type stopTotal struct {
	Count int `json:"count"`
	// Seconds is the total of the lengths that are known.
	Seconds int64 `json:"seconds"`
}

// comparisonCounts counts the enforced decisions of a gate by how their shadow
// decisions compare.
type comparisonCounts struct {
	Agree        int `json:"agree"`
	Disagree     int `json:"disagree"`
	NotEvaluated int `json:"not_evaluated"`
}

// reportMetrics are the run metrics of a plan, a track or the whole report
// (decision 0061), with the cost in microdollars and the lengths in seconds.
type reportMetrics struct {
	Tokens           int64 `json:"tokens"`
	CostMicrodollars int64 `json:"cost_microdollars"`
	// CutOffRuns is how many runs started and have no result and no lease that
	// holds. Only the runs among them with a usage.recorded add their last
	// recorded spend to the tokens and the cost (requirement RPT-006).
	CutOffRuns int `json:"cut_off_runs"`
	// UnreportedRuns is how many runs started and have no result and no
	// usage.recorded, whose spend the tokens and the cost leave out.
	UnreportedRuns int `json:"unreported_runs"`
	// WallSeconds is the wall time, or null when it is not known.
	WallSeconds *int64                      `json:"wall_seconds"`
	Attempts    map[string]int              `json:"attempts"`
	Gates       map[string]gateOutcomes     `json:"gates"`
	Warnings    int                         `json:"warnings"`
	Overrides   int                         `json:"overrides"`
	Reversals   int                         `json:"reversals"`
	Stops       map[string]stopTotal        `json:"stops"`
	Comparison  map[string]comparisonCounts `json:"comparison"`
}

func newMetrics() reportMetrics {
	return reportMetrics{
		Attempts: map[string]int{}, Gates: map[string]gateOutcomes{},
		Stops: map[string]stopTotal{}, Comparison: map[string]comparisonCounts{},
	}
}

// jsonStop is one wait of a plan for a person (requirement RPT-002).
type jsonStop struct {
	Cause string `json:"cause"`
	// Start and End are RFC 3339 times, or empty when the log gives none, and
	// End is empty for an open stop.
	Start string `json:"start"`
	End   string `json:"end"`
	Open  bool   `json:"open"`
	// Seconds is the length, up to the last event of the log for an open stop,
	// or null when it is not known.
	Seconds *int64 `json:"seconds"`
}

// jsonDifference is a decision whose shadow decision did not agree, or was not
// evaluated (requirement RPT-003).
type jsonDifference struct {
	Plan         string   `json:"plan"`
	Gate         string   `json:"gate"`
	Enforced     string   `json:"enforced"`
	Shadow       string   `json:"shadow"`
	MissingFacts []string `json:"missing_facts"`
}

// jsonPlan is the report of one plan.
type jsonPlan struct {
	Plan string `json:"plan"`
	reportMetrics
	StopList      []jsonStop       `json:"stop_list"`
	Disagreements []jsonDifference `json:"disagreements"`
	NotEvaluated  []jsonDifference `json:"not_evaluated"`
	// CutOff holds the invocations that started and have no result and whose
	// last lease ended, and Running those whose log has no end of their last
	// lease yet: a run whose pumi run was killed is among them until the next
	// pumi run expires its lease, because renewals are not events.
	CutOff  []string `json:"cut_off"`
	Running []string `json:"running"`
	// SpendSoFar has one entry for each invocation of CutOff and Running, in
	// the order the invocations started.
	SpendSoFar []jsonSpend `json:"spend_so_far"`
}

// jsonSpend is the spend so far of an invocation that started and has no
// result: its last usage.recorded, which Reported says it has (requirement
// RPT-006, decision 0685).
type jsonSpend struct {
	Invocation string `json:"invocation"`
	// Running is whether the log has no end of the invocation's last lease yet.
	Running          bool  `json:"running"`
	Reported         bool  `json:"reported"`
	Tokens           int64 `json:"tokens"`
	CostMicrodollars int64 `json:"cost_microdollars"`
	// Seconds are the usage seconds of the last usage.recorded, which the
	// runner counted when the tokens or the cost last changed. They are not the
	// run's length so far.
	Seconds int64 `json:"seconds"`
}

// jsonTrack is the report of one track.
type jsonTrack struct {
	Track string        `json:"track"`
	Total reportMetrics `json:"total"`
	Plans []jsonPlan    `json:"plans"`
}

// jsonReport is the report, which pumi report --json prints (requirement
// RPT-004).
type jsonReport struct {
	// HasShadow is whether the log holds a decision with MODE_SHADOW.
	HasShadow bool          `json:"has_shadow"`
	Total     reportMetrics `json:"total"`
	Tracks    []jsonTrack   `json:"tracks"`
}
