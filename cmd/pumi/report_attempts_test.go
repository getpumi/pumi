// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	factsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/facts/v1alpha1"
	"getpumi.dev/pumi/internal/cli"
	"getpumi.dev/pumi/internal/controlplane/projections"
)

// TestReportAttemptsAreTheAttemptsFact: on the events of every golden case's
// log, and of a log whose stops to ask return into a state with a gate, which
// no golden case has, the attempts that pumi report gives each plan for each gate are the
// value of the control plane's attempts fact for that plan and gate. The
// golden logs hold placeholder hashes, so the report is given the events, not
// the file, to read.
//
// Verifies: RPT-001
func TestReportAttemptsAreTheAttemptsFact(t *testing.T) {
	t.Parallel()
	logs, err := filepath.Glob(filepath.Join(goldenDir, "*", "*", "log.jsonl"))
	if err != nil || len(logs) == 0 {
		t.Fatalf("no golden logs: %v", err)
	}
	cases := map[string][]*cloudeventsv1.CloudEvent{"asked-into-a-gate": askedIntoAGate(t)}
	for _, log := range logs {
		cases[log] = readGoldenLog(t, log)
	}
	compared := 0
	for name, evs := range cases {
		for plan, gates := range reportAttempts(t, name, evs) {
			for gate, n := range gates {
				if fact := attemptsFact(t, plan, gate, evs); int64(n) != fact {
					t.Errorf("%s: the report gives %s %d attempts of %s, the attempts fact %d", name, plan, n, gate, fact)
				}
				compared++
			}
		}
	}
	if compared == 0 {
		t.Fatal("no log has an attempt to compare")
	}
}

// reportAttempts returns the attempts by plan and gate that pumi report --json
// gives for the events evs.
func reportAttempts(t *testing.T, name string, evs []*cloudeventsv1.CloudEvent) map[string]map[string]int {
	t.Helper()
	var out bytes.Buffer
	env := cli.Env{Stdout: &out, Stderr: io.Discard, ReadLog: func(string) ([]*cloudeventsv1.CloudEvent, error) { return evs, nil }}
	if err := cli.Main(t.Context(), []string{"report", "--json", "--log", name}, env); err != nil {
		t.Fatalf("%s: pumi report: %v", name, err)
	}
	var rep struct {
		Tracks []struct {
			Plans []struct {
				Plan     string         `json:"plan"`
				Attempts map[string]int `json:"attempts"`
			} `json:"plans"`
		} `json:"tracks"`
	}
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("%s: the report does not parse: %v", name, err)
	}
	got := map[string]map[string]int{}
	for _, tr := range rep.Tracks {
		for _, p := range tr.Plans {
			got[p.Plan] = p.Attempts
		}
	}
	return got
}

// attemptsFact returns the value of the control plane's attempts fact for the
// plan and gate on the events evs.
func attemptsFact(t *testing.T, plan, gate string, evs []*cloudeventsv1.CloudEvent) int64 {
	t.Helper()
	for _, p := range projections.All() {
		if p.Fact != "attempts" {
			continue
		}
		msg, err := p.Project(projections.Keys{Plan: plan, Gate: gate}, evs)
		if err != nil {
			t.Fatalf("the attempts fact of %s %s: %v", plan, gate, err)
		}
		a, ok := msg.(*factsv1alpha1.Attempts)
		if !ok {
			t.Fatalf("the attempts fact of %s %s is a %T", plan, gate, msg)
		}
		return a.GetValue()
	}
	t.Fatal("the control plane has no attempts fact")
	return 0
}

// readGoldenLog reads the events of a golden case's log.jsonl, without
// checking the hashes that the golden cases replace with placeholders.
func readGoldenLog(t *testing.T, path string) []*cloudeventsv1.CloudEvent {
	t.Helper()
	// The golden directory is opened as a root, which gosec's G304 does not
	// report for a path built from a variable.
	root, err := os.OpenRoot(goldenDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	rel, err := filepath.Rel(goldenDir, path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := root.Open(rel)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	var evs []*cloudeventsv1.CloudEvent
	s := bufio.NewScanner(f)
	s.Buffer(nil, 16<<20)
	for s.Scan() {
		ev := &cloudeventsv1.CloudEvent{}
		if err := protojson.Unmarshal(s.Bytes(), ev); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		evs = append(evs, ev)
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	return evs
}

// askedIntoAGate is a log in which a plan enters plan-review twice, and in
// between stops to ask and returns on a person's answer, enters the wait state
// again, and returns by resume after an arbitration, all into plan-review.
func askedIntoAGate(t *testing.T) []*cloudeventsv1.CloudEvent {
	t.Helper()
	var evs []*cloudeventsv1.CloudEvent
	add := func(m proto.Message) {
		ev, err := events.New(m, events.Attributes{ID: fmt.Sprintf("event-%d", len(evs)+1), Source: "/test", Tenant: "local"})
		if err != nil {
			t.Fatal(err)
		}
		evs = append(evs, ev)
	}
	add(&eventsv1alpha1.PlanAdded{Plan: casePlan, Track: caseTrack})
	move := func(from, to, trigger, action, gate string) {
		add(&eventsv1alpha1.TransitionFired{Plan: casePlan, FromState: from, ToState: to, Trigger: trigger, Action: action, Gate: gate})
	}
	move("planning", "plan-review", "result", "", "planReview")
	move("plan-review", "plan-review-asking", "asked", "", "")
	move("plan-review-asking", "plan-review-asking", events.TypeGrantAllowed, "", "")
	move("plan-review-asking", "plan-review", events.TypeGrantAllowed, "", "planReview")
	move("plan-review", "arbitrating", "asked", "arbitrate", "")
	move("arbitrating", "plan-review", "decided", "resume", "planReview")
	move("planning", "plan-review", "result", "", "planReview")
	return evs
}
