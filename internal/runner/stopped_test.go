// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
)

// The tests of a stopped run's tree (decisions 0348 and 0351) and of the
// output files of an invocation that does not succeed.

// stoppedModes acts in the modes of these tests, and reports whether mode
// is one of them. Each mode first writes a path the invocation may write:
// internal/runner/b.go, primary.go or report.txt.
func stoppedModes(mode string, in *bufio.Reader, usage *harnessv1alpha1.Usage) (int, bool) {
	report := []string{"internal/runner/report.txt"}
	switch mode {
	case "changed then exit 1":
		write("internal/runner/b.go", "package runner\n")
		return 1, true
	case "changed then failed":
		write("internal/runner/b.go", "package runner\n")
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_FAILED, Output: `{"summary":"partial"}`, Usage: usage}), true
	case "changed then ignore stop":
		write("internal/runner/b.go", "package runner\n")
		_, _ = in.ReadString(0)
		time.Sleep(time.Hour)
		return 0, true
	case "outside then failed":
		write("internal/runner/b.go", "package runner\n")
		write("README.md", "changed outside the paths\n")
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_FAILED, Usage: usage}), true
	case "outside then exit 1":
		write("internal/runner/b.go", "package runner\n")
		write("README.md", "changed outside the paths\n")
		return 1, true
	case "limited but the fallback fails":
		// The provider's limit stops the first adapter after it wrote a
		// file; the fallback adapter writes another and fails (decision
		// 0246).
		if filepath.Base(os.Args[0]) != fallbackAdapterFile {
			write("internal/runner/primary.go", "package runner\n")
			return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_LIMITED, Usage: usage}), true
		}
		write("internal/runner/b.go", "package runner\n")
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_FAILED, Usage: usage}), true
	case "output files then failed":
		write("internal/runner/report.txt", "report\n")
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_FAILED, Output: `{"summary":"partial"}`, OutputFiles: report, Usage: usage}), true
	case "output files then stop":
		write("internal/runner/report.txt", "report\n")
		_, _ = in.ReadString(0)
		return result(&harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_STOPPED, Output: `{"summary":"partial"}`, OutputFiles: report, Usage: usage}), true
	}
	return 0, false
}

// wantStoppedTree fails the test unless the outcome is want and the result
// carries the tree that changes only internal/runner/b.go, with no output
// and no output files.
func (f *fixture) wantStoppedTree(t *testing.T, report *runnerv1alpha1.ReportRequest, want eventsv1alpha1.InvocationFinished_Outcome) {
	t.Helper()
	if report.GetOutcome() != want {
		t.Errorf("the outcome is %v, want %v; the log is\n%s", report.GetOutcome(), want, f.service.log())
	}
	tree := report.GetResult().GetTree()
	if tree == "" {
		t.Fatalf("the result carries no tree, want the workspace's; the log is\n%s", f.service.log())
	}
	if got := f.changed(t, tree); !slices.Equal(got, []string{"internal/runner/b.go"}) {
		t.Errorf("the result's tree changes %q, want internal/runner/b.go", got)
	}
	if r := report.GetResult(); r.GetOutput() != "" || len(r.GetOutputFiles()) != 0 {
		t.Errorf("the result holds the output %q and the output files %v, want neither", r.GetOutput(), r.GetOutputFiles())
	}
}

// TestAStoppedAgentRunKeepsItsTree: an agent run that changed a file and
// ends failed or cap reached carries the workspace's tree, whether the
// adapter reported failed, exited with an error and no result, was killed
// at its wall-time limit, or the gateway's totals could not be read
// (decision 0351).
//
// Verifies: SRW-001
func TestAStoppedAgentRunKeepsItsTree(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, mode string
		setup      func(f *fixture)
		want       eventsv1alpha1.InvocationFinished_Outcome
	}{
		{"exit 1 at the token cap", "changed then exit 1", func(f *fixture) { f.gateway.totals.CapReached = true }, eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED},
		{"exit 1", "changed then exit 1", func(*fixture) {}, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED},
		{"failed", "changed then failed", func(*fixture) {}, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED},
		{"killed at the wall-time limit", "changed then ignore stop", func(f *fixture) {
			f.withLimit(1)
			f.cfg.Grace = 500 * time.Millisecond
		}, eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED},
		{"the gateway's totals cannot be read", "changed then failed", func(f *fixture) {
			f.gateway.totalsErr = errors.New("the gateway lost the totals")
		}, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, tc.mode)
			tc.setup(f)
			f.wantStoppedTree(t, f.runOne(t), tc.want)
		})
	}
}

// TestAFailedFallbackKeepsItsOwnTree: when the fallback adapter of a role
// fails after the provider's limit stopped the first, the result carries
// the fallback's workspace's tree, without the first adapter's file
// (decisions 0246 and 0351).
//
// Verifies: SRW-001
func TestAFailedFallbackKeepsItsOwnTree(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "limited but the fallback fails")
	f.withFallback(t, false)
	f.wantStoppedTree(t, f.runOne(t), eventsv1alpha1.InvocationFinished_OUTCOME_FAILED)
}

// TestAStoppedRunThatWroteOutsideItsPathsKeepsNoTree: a stopped agent run
// that changed a path outside its write paths carries no tree, keeps its
// outcome, and the log names the path (decision 0351).
//
// Verifies: SRW-001
func TestAStoppedRunThatWroteOutsideItsPathsKeepsNoTree(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, mode string
		capped     bool
		want       eventsv1alpha1.InvocationFinished_Outcome
	}{
		{"failed", "outside then failed", false, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED},
		{"at the cap", "outside then exit 1", true, eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, tc.mode)
			f.gateway.totals.CapReached = tc.capped
			report := f.runOne(t)
			if report.GetOutcome() != tc.want {
				t.Errorf("the outcome is %v, want %v; the log is\n%s", report.GetOutcome(), tc.want, f.service.log())
			}
			if tree := report.GetResult().GetTree(); tree != "" {
				t.Errorf("the result carries the tree %s, want none", tree)
			}
			if !strings.Contains(f.service.log(), "README.md") {
				t.Errorf("the log does not name README.md; it is\n%s", f.service.log())
			}
		})
	}
}

// TestACancelledRunThatIsKilledKeepsNoTree: a cancelled agent run whose
// adapter is killed after the grace period, with no result, carries no tree
// (decision 0351).
//
// Verifies: SRW-001
func TestACancelledRunThatIsKilledKeepsNoTree(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "changed then ignore stop")
	f.cancelOnceWritten("pid")
	f.cfg.Grace = 500 * time.Millisecond
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED {
		t.Errorf("the outcome is %v, want cancelled; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if tree := report.GetResult().GetTree(); tree != "" {
		t.Errorf("the result carries the tree %s, want none", tree)
	}
}

// TestACancelledRunWhoseTotalsAreLostKeepsNoTree: a cancelled agent run
// whose gateway totals cannot be read fails, as before, and carries no tree
// (decision 0351).
//
// Verifies: SRW-001
func TestACancelledRunWhoseTotalsAreLostKeepsNoTree(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "changed then ignore stop")
	f.cancelOnceWritten("pid")
	f.cfg.Grace = 500 * time.Millisecond
	f.gateway.totalsErr = errors.New("the gateway lost the totals")
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
		t.Errorf("the outcome is %v, want failed; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if tree := report.GetResult().GetTree(); tree != "" {
		t.Errorf("the result carries the tree %s, want none", tree)
	}
}

// TestAFailedCheckThatChangedAFileKeepsNoTree: a check program that changed
// a file and exits with no result fails and carries no tree; only an agent
// run keeps the tree of its stop (decision 0351).
//
// Verifies: SRW-001
func TestAFailedCheckThatChangedAFileKeepsNoTree(t *testing.T) {
	t.Parallel()
	f, _ := newCheckFixture(t, "changed then exit 1")
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
		t.Errorf("the outcome is %v, want failed; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if tree := report.GetResult().GetTree(); tree != "" {
		t.Errorf("the result carries the tree %s, want none", tree)
	}
}

// TestOnlyASucceededInvocationStoresOutputFiles: an invocation that ends
// failed, cap reached or cancelled lists no output files, and the blob
// store gets only its log; one that ends failed or cap reached has no
// output either (decision 0351).
//
// Verifies: SRW-005
func TestOnlyASucceededInvocationStoresOutputFiles(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, mode string
		setup      func(f *fixture)
		want       eventsv1alpha1.InvocationFinished_Outcome
	}{
		{"failed", "output files then failed", func(*fixture) {}, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED},
		{"the wall-time limit", "output files then stop", func(f *fixture) { f.withLimit(1) }, eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED},
		{"a cancel", "output files then stop", func(f *fixture) { f.cancelOnceWritten("pid") }, eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, tc.mode)
			tc.setup(f)
			report := f.runOne(t)
			if report.GetOutcome() != tc.want {
				t.Errorf("the outcome is %v, want %v; the log is\n%s", report.GetOutcome(), tc.want, f.service.log())
			}
			if out := report.GetResult().GetOutput(); out != "" && tc.want != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED {
				t.Errorf("the result holds the output %q, want none", out)
			}
			if files := report.GetResult().GetOutputFiles(); len(files) != 0 {
				t.Errorf("the result lists the output files %v, want none", files)
			}
			if stored := f.outputBlobs(report); len(stored) != 0 {
				t.Errorf("the runner stored %q besides the log, want nothing", stored)
			}
		})
	}
}
