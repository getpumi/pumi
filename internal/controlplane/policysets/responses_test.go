// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package policysets

import (
	"fmt"
	"strings"
	"testing"

	"getpumi.dev/pumi/api/policy"
)

// lockOfDefault is a lock that pins the bundled public set and chooses its
// profile default.
func lockOfDefault(t *testing.T) files {
	t.Helper()
	version, digest := publicPin(t)
	return files{"pumi.lock.txtpb": fmt.Sprintf(`profile: "default"
profile_set: "public"
sets { name: "public" version: %q digest: %q }
`, version, digest)}
}

// withOwnGates returns repo(t) with the profile own's gates replaced by
// gates, and the lock pinned again.
func withOwnGates(t *testing.T, gates string) files {
	t.Helper()
	f := repo(t)
	text := f["policy/own/set.txtpb"]
	start := strings.Index(text, "    gates {")
	end := strings.Index(text, "  }\n}\n")
	f["policy/own/set.txtpb"] = text[:start] + gates + text[end:]
	repin(t, f)
	return f
}

// TestAProfileGivesEachGateAResponseAndApproval: the profile own warns the
// scope gate and requires a person's approval for plan review; the settings
// carry both, and a gate the profile does not set has neither, so it
// enforces and needs no approval.
//
// Verifies: WRN-001
func TestAProfileGivesEachGateAResponseAndApproval(t *testing.T) {
	f := withOwnGates(t, `    gates { key: "scope" value { max_attempts: 2 response: RESPONSE_WARN } }
    gates { key: "planReview" value { max_attempts: 2 approval_required: true } }
    gates { key: "spec" value { max_attempts: 2 response: RESPONSE_ENFORCE } }
`)
	level, err := load(f)
	if err != nil {
		t.Fatal(err)
	}
	s := level.Settings
	if s.Responses["scope"] != "warn" || s.Responses["spec"] != "enforce" {
		t.Errorf("responses = %v, want scope warn and spec enforce", s.Responses)
	}
	if !s.ApprovalRequired["planReview"] || s.ApprovalRequired["scope"] {
		t.Errorf("approvals = %v, want plan review only", s.ApprovalRequired)
	}
	if _, ok := s.Responses["budgets"]; ok {
		t.Error("a gate that the profile does not set has a response")
	}
}

// TestTheConfirmationGateTakesNoResponseOrApproval: a profile that gives the
// confirmation gate a response or an approval requirement is refused, naming
// the gate.
//
// Verifies: WRN-007
func TestTheConfirmationGateTakesNoResponseOrApproval(t *testing.T) {
	for _, tt := range []struct {
		name  string
		gates string
	}{
		{"a response", `    gates { key: "confirmation" value { max_attempts: 2 response: RESPONSE_WARN } }
`},
		{"an approval", `    gates { key: "confirmation" value { max_attempts: 2 approval_required: true } }
`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := load(withOwnGates(t, tt.gates))
			if err == nil || !strings.Contains(err.Error(), "confirmation") {
				t.Errorf("load = %v, want a refusal that names the confirmation gate", err)
			}
		})
	}
}

// TestTheDefaultProfileSetsEachGatesResponseAndApproval: the public set's
// profile default warns the coupling and size budgets gate, requires a person's
// approval for merge approval, and enforces every other settable gate with
// no other approval, as profiles.md drafts it.
//
// Verifies: WRN-008
func TestTheDefaultProfileSetsEachGatesResponseAndApproval(t *testing.T) {
	level, err := load(lockOfDefault(t))
	if err != nil {
		t.Fatal(err)
	}
	s := level.Settings
	for _, gate := range policy.SettableGates() {
		wantResponse, wantApproval := "enforce", false
		if gate == "budgets" {
			wantResponse = "warn"
		}
		if gate == "mergeApproval" {
			wantApproval = true
		}
		response := s.Responses[gate]
		if response == "" {
			response = "enforce"
		}
		if response != wantResponse || s.ApprovalRequired[gate] != wantApproval {
			t.Errorf("%s: response %s, approval %v, want %s and %v", gate, response, s.ApprovalRequired[gate], wantResponse, wantApproval)
		}
	}
	if version, _ := publicPin(t); version != "0.9.0" {
		t.Errorf("the public set's version is %s, want 0.9.0", version)
	}
	if s.MaxAttempts["checks"] != 2 {
		t.Errorf("the default profile gives the checks gate %d attempts, want 2", s.MaxAttempts["checks"])
	}
}

// TestTheChecksGateTakesNoResponseOrApproval: a profile that warns the
// checks gate or requires a person's approval for it is refused, naming the
// gate, while a profile may give it attempts.
//
// Verifies: BAS-006
func TestTheChecksGateTakesNoResponseOrApproval(t *testing.T) {
	for _, tt := range []struct {
		name  string
		gates string
	}{
		{"a response", `    gates { key: "checks" value { max_attempts: 2 response: RESPONSE_WARN } }
`},
		{"an enforce response", `    gates { key: "checks" value { max_attempts: 2 response: RESPONSE_ENFORCE } }
`},
		{"an approval", `    gates { key: "checks" value { max_attempts: 2 approval_required: true } }
`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := load(withOwnGates(t, tt.gates))
			if err == nil || !strings.Contains(err.Error(), "checks") {
				t.Errorf("load = %v, want a refusal that names the checks gate", err)
			}
		})
	}
	level, err := load(withOwnGates(t, `    gates { key: "checks" value { max_attempts: 4 } }
`))
	if err != nil {
		t.Fatalf("a profile that gives the checks gate attempts is refused: %v", err)
	}
	if got := level.Settings.MaxAttempts["checks"]; got != 4 {
		t.Errorf("the checks gate has %d attempts, want 4", got)
	}
}

// TestAResponseValueThisReleaseDoesNotKnowIsRefused: a response value that is
// none of the values this release knows is refused, naming the gate and the
// value, and never read as enforce.
//
// Verifies: WRN-014
func TestAResponseValueThisReleaseDoesNotKnowIsRefused(t *testing.T) {
	for _, tt := range []struct {
		name  string
		gates string
		want  []string
	}{
		{"a settable gate", `    gates { key: "scope" value { max_attempts: 2 response: 3 } }
`, []string{"scope", "response value 3", "RESPONSE_ENFORCE", "RESPONSE_UNSPECIFIED", "RESPONSE_WARN"}},
		{"the confirmation gate", `    gates { key: "confirmation" value { max_attempts: 2 response: 3 } }
`, []string{"confirmation", "response value 3"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := load(withOwnGates(t, tt.gates))
			requireErrorContaining(t, err, tt.want)
		})
	}
	t.Run("known values load", testKnownResponsesLoad)
	t.Run("the default profile loads", func(t *testing.T) {
		if _, err := load(lockOfDefault(t)); err != nil {
			t.Fatal(err)
		}
	})
}

// requireErrorContaining fails the test unless err holds every string of want.
func requireErrorContaining(t *testing.T, err error, want []string) {
	t.Helper()
	if err == nil {
		t.Fatal("load = nil, want a refusal")
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("load error = %q, want it to contain %q", err, w)
		}
	}
}

func testKnownResponsesLoad(t *testing.T) {
	level, err := load(withOwnGates(t, `    gates { key: "scope" value { max_attempts: 2 response: RESPONSE_WARN } }
    gates { key: "spec" value { max_attempts: 2 response: RESPONSE_ENFORCE } }
    gates { key: "budgets" value { max_attempts: 2 response: RESPONSE_UNSPECIFIED } }
`))
	if err != nil {
		t.Fatal(err)
	}
	r := level.Settings.Responses
	if r["scope"] != "warn" || r["spec"] != "enforce" {
		t.Errorf("responses = %v, want scope warn and spec enforce", r)
	}
	if _, ok := r["budgets"]; ok {
		t.Error("budgets has a response, want none")
	}
}
