// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	"getpumi.dev/pumi/internal/controlplane"
)

// ownCI is the workflow file of the project's CI, from this package's
// directory.
const ownCI = "../../.github/workflows/ci.yml"

// The maintainer of Pumi: the login on GitHub, and the git user.email that
// pumi approve records as the person.
const (
	maintainerLogin = "WalkingDisaster"
	maintainerEmail = "215039+WalkingDisaster@users.noreply.github.com"
)

// ciJobNames returns the name of each job of the project's CI, sorted: the
// value of each name line of a job, after the line jobs:. The names of steps
// are indented further and start a list item.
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
	var names []string
	for _, m := range regexp.MustCompile(`(?m)^    name: (\S+)$`).FindAllStringSubmatch(jobs, -1) {
		names = append(names, m[1])
	}
	if len(names) == 0 {
		t.Fatalf("%s names no job", ownCI)
	}
	slices.Sort(names)
	return names
}

// atOwnLevel returns a pumi at the level of Pumi's own runs, whose plan has a
// head commit that the DCO check reports signed.
func atOwnLevel(t *testing.T, level controlplane.Config) *pumi {
	t.Helper()
	p := newPumi(t, nil, caseSettings{}, nil, 0)
	p.level = &level
	p.startPlane()
	p.checked(dcoOutput(true), underCaps)
	return p
}

// TestTheOwnLevelRequiresTheCI: Pumi's own level enforces as outside checks
// exactly the jobs of the project's CI and warns none, so that the outside
// checks gate passes when each job passed for the head commit and is denied
// when one failed.
//
// Verifies: OMG-001
func TestTheOwnLevelRequiresTheCI(t *testing.T) {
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
			p := atOwnLevel(t, level)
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

// TestTheOwnMergeIsTheMaintainers: Pumi's own configuration names the GitHub
// adapter with the token's variable, the repository and the maintainer as a
// reviewer, and its level requires a person's approval of the merge, does not
// warn it and denies a merge that nobody approved.
//
// Verifies: OMG-002
func TestTheOwnMergeIsTheMaintainers(t *testing.T) {
	cfg, err := readConfig(ownConfig)
	if err != nil {
		t.Fatalf("readConfig = %v, want the file read", err)
	}
	f := cfg.file.GetForge()
	if filepath.Base(f.GetExecutable()) != "adapter-github" || f.GetTokenEnv() != "PUMI_GITHUB_TOKEN" ||
		f.GetRepository() != "getpumi/pumi" || f.GetReviewers()[maintainerLogin] != maintainerEmail {
		t.Errorf("the forge section is %v, want the adapter adapter-github with the token variable PUMI_GITHUB_TOKEN, "+
			"the repository getpumi/pumi and the reviewer %s as %s", f, maintainerLogin, maintainerEmail)
	}
	level := ownLevel(t)
	if !level.Settings.ApprovalRequired["mergeApproval"] {
		t.Error("the own level requires no approval for mergeApproval, want a person's")
	}
	if got := level.Settings.Responses["mergeApproval"]; got == controlplane.Warn {
		t.Errorf("the own level's response of mergeApproval is %q, want enforce", got)
	}
	got := atOwnLevel(t, level).decide("mergeApproval")
	if got.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW {
		t.Errorf("mergeApproval with no approval: allowed by %q, want it denied", got.GetDeterminingPolicies())
	}
}
