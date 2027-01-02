// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	"form31.dev/form31/internal/controlplane"
)

// ownCI is the workflow file of the project's CI, from this package's
// directory.
const ownCI = "../../.github/workflows/ci.yml"

// The maintainer of Form 31: the login on GitHub, the git user.email that form31
// approve records as the person, and the identity that forge.identities
// publishes for the maintainer.
const (
	maintainerLogin    = "WalkingDisaster"
	maintainerEmail    = "215039+WalkingDisaster@users.noreply.github.com"
	maintainerIdentity = "WalkingDisaster <215039+WalkingDisaster@users.noreply.github.com>"
)

// TestTheMaintainerIsPublishedByName: Form 31's own configuration publishes the
// maintainer's identity, which the kernel that it configures names in the
// Reviewed-by of a merge that the maintainer approves.
//
// Verifies: OMG-004
func TestTheMaintainerIsPublishedByName(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	f := cfg.file.GetForge()
	if f.GetReviewers()[maintainerLogin] != maintainerEmail || f.GetIdentities()[maintainerLogin] != maintainerIdentity {
		t.Errorf("the forge section maps %s to the reviewer %q and the identity %q, want %q and %q", maintainerLogin,
			f.GetReviewers()[maintainerLogin], f.GetIdentities()[maintainerLogin], maintainerEmail, maintainerIdentity)
	}
	if got := kernelConfig(cfg, controlplane.Config{}).Identities[maintainerEmail]; got != maintainerIdentity {
		t.Errorf("the kernel publishes %q for %s, want %q", got, maintainerEmail, maintainerIdentity)
	}
}

// ciJobNames returns the name of each job of the project's CI, sorted: the
// value of the job's name line, or its id when it has none, as GitHub names
// its check run. The jobs are the keys indented by two spaces after the line
// jobs:, up to the next line that is not indented; the names of steps are
// indented further and start a list item.
func ciJobNames(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(ownCI)
	if err != nil {
		t.Fatal(err)
	}
	_, jobs, ok := strings.Cut(string(data), "\njobs:\n")
	if !ok {
		t.Fatalf("%s has no jobs", ownCI)
	}
	if end := regexp.MustCompile(`(?m)^\S`).FindStringIndex(jobs); end != nil {
		jobs = jobs[:end[0]]
	}
	id, name := regexp.MustCompile(`^  ([\w-]+):\s*$`), regexp.MustCompile(`^    name: (.+?)\s*$`)
	var names []string
	for line := range strings.Lines(jobs) {
		line = strings.TrimRight(line, "\n")
		if m := id.FindStringSubmatch(line); m != nil {
			names = append(names, m[1])
		} else if m := name.FindStringSubmatch(line); m != nil && len(names) > 0 {
			names[len(names)-1] = m[1]
		}
	}
	if len(names) == 0 {
		t.Fatalf("%s names no job", ownCI)
	}
	slices.Sort(names)
	return names
}

// TestTheOwnLevelRequiresTheCI: Form 31's own level enforces as outside checks
// exactly the jobs of the project's CI and warns none, so that the outside
// checks gate passes when each job passed for the head commit and is denied
// when one failed.
//
// Verifies: OMG-001
func TestTheOwnLevelRequiresTheCI(t *testing.T) {
	t.Parallel()
	jobs := ciJobNames(t)
	level := ownLevel(t)
	if got := slices.Sorted(slices.Values(level.Settings.OutsideChecksEnforced)); !slices.Equal(got, jobs) {
		t.Errorf("the own level enforces the outside checks %q, want the CI jobs %q", got, jobs)
	}
	if got := level.Settings.OutsideChecksWarned; len(got) != 0 {
		t.Errorf("the own level warns the outside checks %q, want none", got)
	}
	for _, tc := range []struct {
		name, failed string
		allow        bool
	}{
		{"every CI job passed", "", true},
		{"the job test failed", "test", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := atLevel(t, level, true)
			for _, job := range jobs {
				result := eventsv1alpha1.CheckIngested_RESULT_PASSED
				if job == tc.failed {
					result = eventsv1alpha1.CheckIngested_RESULT_FAILED
				}
				ingestStep(job, result)(p)
			}
			got := p.decide("outsideChecks")
			if allowed := got.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW; allowed != tc.allow {
				t.Errorf("outsideChecks: outcome %v by %q, want allow %v", got.GetOutcome(), got.GetDeterminingPolicies(), tc.allow)
			}
		})
	}
}

// TestTheOwnMergeIsTheMaintainers: Form 31's own configuration names the GitHub
// adapter with the token's variable, the repository and the maintainer as a
// reviewer, and its level requires a person's approval of the merge, does not
// warn it and denies a merge that nobody approved.
//
// Verifies: OMG-002
func TestTheOwnMergeIsTheMaintainers(t *testing.T) {
	t.Parallel()
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	f := cfg.file.GetForge()
	if filepath.Base(f.GetExecutable()) != "adapter-github" || f.GetTokenEnv() != "FORM31_GITHUB_TOKEN" ||
		f.GetRepository() != "form31/form31" || f.GetReviewers()[maintainerLogin] != maintainerEmail {
		t.Errorf("the forge section is %v, want the adapter adapter-github with the token variable FORM31_GITHUB_TOKEN, "+
			"the repository form31/form31 and the reviewer %s as %s", f, maintainerLogin, maintainerEmail)
	}
	level := ownLevel(t)
	if !level.Settings.ApprovalRequired["mergeApproval"] {
		t.Error("the own level requires no approval for mergeApproval, want a person's")
	}
	if got := level.Settings.Responses["mergeApproval"]; got == controlplane.Warn {
		t.Errorf("the own level's response of mergeApproval is %q, want enforce", got)
	}
	got := atLevel(t, level, true).decide("mergeApproval")
	if got.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW {
		t.Errorf("mergeApproval with no approval: allowed by %q, want it denied", got.GetDeterminingPolicies())
	}
}
