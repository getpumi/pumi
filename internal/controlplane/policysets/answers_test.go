// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package policysets

import (
	"strings"
	"testing"
)

// Verifies: BSO-002
func TestShowAnswersIsTheAmbiguityGatesSetting(t *testing.T) {
	t.Parallel()
	level, err := load(withOwnGates(t, "    gates { key: \"ambiguity\" value { max_attempts: 2 show_answers: true } }\n"))
	if err != nil {
		t.Fatalf("a profile that sets show_answers for the gate ambiguity is refused: %v", err)
	}
	if !level.Settings.AnswersShown {
		t.Errorf("AnswersShown = false, want true for a profile whose ambiguity gate sets show_answers")
	}

	_, err = load(withOwnGates(t, "    gates { key: \"planReview\" value { max_attempts: 2 show_answers: true } }\n"))
	if err == nil || !strings.Contains(err.Error(), "planReview") || !strings.Contains(err.Error(), "show_answers") {
		t.Errorf("load = %v, want a refusal that names the gate planReview and the setting show_answers", err)
	}

	level, err = load(withOwnGates(t, "    gates { key: \"ambiguity\" value { max_attempts: 2 } }\n"))
	if err != nil {
		t.Fatal(err)
	}
	if level.Settings.AnswersShown {
		t.Errorf("AnswersShown = true, want false for a profile with no such setting")
	}
}

// Verifies: BSO-006
func TestTheDefaultProfileAnswersBlind(t *testing.T) {
	t.Parallel()
	level, err := load(lockOfDefault(t))
	if err != nil {
		t.Fatal(err)
	}
	if level.Settings.AnswersShown {
		t.Errorf("AnswersShown = true, want false: the public set's profile default answers blind (decision 0432)")
	}
}
