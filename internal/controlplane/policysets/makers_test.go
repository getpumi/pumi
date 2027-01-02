// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package policysets

import (
	"fmt"
	"strings"
	"testing"

	"form31.dev/form31/api/policy"
)

// Verifies: MKR-001
func TestAMakerSettingForAnotherGateIsRefusedNamingTheGate(t *testing.T) {
	t.Parallel()
	for _, gate := range policy.Gates() {
		switch gate {
		case "planReview", "ambiguity", "conformance":
			continue
		}
		t.Run("other_maker for "+gate, func(t *testing.T) {
			t.Parallel()
			_, err := load(withOwnGates(t, fmt.Sprintf("    gates { key: %q value { max_attempts: 2 other_maker: OTHER_MAKER_WARN } }\n", gate)))
			if err == nil || !strings.Contains(err.Error(), gate) || !strings.Contains(err.Error(), "other_maker") {
				t.Errorf("load = %v, want a refusal that names the gate %s and the setting other_maker", err, gate)
			}
		})
	}
	for _, gate := range policy.Gates() {
		switch gate {
		case "planReview", "conformance":
			continue
		}
		t.Run("distinct_makers for "+gate, func(t *testing.T) {
			t.Parallel()
			_, err := load(withOwnGates(t, fmt.Sprintf("    gates { key: %q value { max_attempts: 2 distinct_makers: true } }\n", gate)))
			if err == nil || !strings.Contains(err.Error(), gate) || !strings.Contains(err.Error(), "distinct_makers") {
				t.Errorf("load = %v, want a refusal that names the gate %s and the setting distinct_makers", err, gate)
			}
		})
	}
}

// Verifies: MKR-001
func TestAnOtherMakerValueThisReleaseDoesNotKnowIsRefused(t *testing.T) {
	t.Parallel()
	_, err := load(withOwnGates(t, "    gates { key: \"planReview\" value { max_attempts: 2 other_maker: 3 } }\n"))
	if err == nil || !strings.Contains(err.Error(), "planReview") || !strings.Contains(err.Error(), "other_maker value 3") {
		t.Errorf("load = %v, want a refusal that names the gate planReview and the other_maker value 3", err)
	}
}

// Verifies: MKR-001
func TestAProfileGivesTheMakerSettingsToTheGatesThatTakeThem(t *testing.T) {
	t.Parallel()
	level, err := load(withOwnGates(t, `    gates { key: "planReview" value { max_attempts: 2 other_maker: OTHER_MAKER_ENFORCE distinct_makers: true } }
    gates { key: "ambiguity" value { max_attempts: 2 other_maker: OTHER_MAKER_WARN } }
    gates { key: "conformance" value { max_attempts: 2 distinct_makers: true } }
    gates { key: "spec" value { max_attempts: 2 } }
`))
	if err != nil {
		t.Fatalf("a profile that gives the maker settings to the gates that take them is refused: %v", err)
	}
	s := level.Settings
	if s.OtherMaker["planReview"] != "enforce" || s.OtherMaker["ambiguity"] != "warn" {
		t.Errorf("otherMaker = %v, want enforce for planReview and warn for ambiguity", s.OtherMaker)
	}
	for _, gate := range []string{"conformance", "spec"} {
		if got, ok := s.OtherMaker[gate]; ok {
			t.Errorf("otherMaker of %s = %q, want none, because the profile sets none", gate, got)
		}
	}
	if !s.DistinctMakers["planReview"] || !s.DistinctMakers["conformance"] || s.DistinctMakers["ambiguity"] {
		t.Errorf("distinctMakers = %v, want true for planReview and conformance only", s.DistinctMakers)
	}
}

// Verifies: MKR-008
func TestTheDefaultProfileWarnsOnASameMakerJudge(t *testing.T) {
	t.Parallel()
	level, err := load(lockOfDefault(t))
	if err != nil {
		t.Fatal(err)
	}
	s := level.Settings
	for _, gate := range policy.Gates() {
		want, ok := "", false
		switch gate {
		case "planReview", "ambiguity", "conformance":
			want, ok = "warn", true
		}
		if got, has := s.OtherMaker[gate]; got != want || has != ok {
			t.Errorf("otherMaker of %s = %q (set %v), want %q (set %v)", gate, got, has, want, ok)
		}
	}
	if len(s.DistinctMakers) != 0 {
		for gate, v := range s.DistinctMakers {
			if v {
				t.Errorf("distinctMakers of %s is true, want no gate with distinct makers", gate)
			}
		}
	}
}
