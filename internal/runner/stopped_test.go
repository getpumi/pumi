// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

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

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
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
		// The test fires the wall-time limit once the file is written.
		root, err := os.OpenRoot(os.Getenv(fakeAdapterPIDDir))
		if err != nil {
			panic(err)
		}
		if err := root.WriteFile("written", nil, 0o600); err != nil {
			panic(err)
		}
		_ = root.Close()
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
		// run runs the invocation: the row that ignores the stop passes the
		// wall-time limit once the adapter wrote its file, and kills the adapter
		// when the end of the grace period fires, both through the seam.
		run  func(f *fixture, t *testing.T) *runnerv1alpha1.ReportRequest
		want eventsv1alpha1.InvocationFinished_Outcome
	}{
		{"exit 1 at the token cap", "changed then exit 1", func(f *fixture) { f.gateway.totals.CapReached = true }, (*fixture).runOne, eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED},
		{"exit 1", "changed then exit 1", func(*fixture) {}, (*fixture).runOne, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED},
		{"failed", "changed then failed", func(*fixture) {}, (*fixture).runOne, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED},
		{"killed at the wall-time limit", "changed then ignore stop", func(f *fixture) {
			f.withLimit(3_600)
		}, (*fixture).runOneKilledAtTheLimit, eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED},
		{"the gateway's totals cannot be read", "changed then failed", func(f *fixture) {
			f.gateway.totalsErr = errors.New("the gateway lost the totals")
		}, (*fixture).runOne, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, tc.mode)
			tc.setup(f)
			f.wantStoppedTree(t, tc.run(f, t), tc.want)
		})
	}
}

// runOneKilledAtTheLimit runs one invocation whose adapter writes a file and
// ignores the request to stop. The test passes the wall-time limit once the
// adapter wrote its file, which it signals by the file written, and fires the end
// of the grace period after the supervisor took the limit, both through the seam.
func (f *fixture) runOneKilledAtTheLimit(t *testing.T) *runnerv1alpha1.ReportRequest {
	t.Helper()
	wall, grace := newFiredByTest(), newFiredByTest()
	f.cfg.timers = timers{wall: wall.make, grace: grace.make}
	return f.runOneDriven(t, func() {
		fireTheLimitThenTheGrace(t, wall, grace, func() bool { return exists(filepath.Join(f.pidDir, "written")) })
	})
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
	report := f.runOneKilledAfter(t, "asked to cancel the invocation")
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
	f.gateway.totalsErr = errors.New("the gateway lost the totals")
	report := f.runOneKilledAfter(t, "asked to cancel the invocation")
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
// store gets only its log; an agent run that does not succeed has no output
// either, a cancelled one included (decision 0351, requirement END-005).
//
// Verifies: SRW-005, END-005
func TestOnlyASucceededInvocationStoresOutputFiles(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, mode string
		setup      func(f *fixture)
		want       eventsv1alpha1.InvocationFinished_Outcome
	}{
		{"failed", "output files then failed", func(*fixture) {}, eventsv1alpha1.InvocationFinished_OUTCOME_FAILED},
		{"the wall-time limit", "output files then stop", (*fixture).withLimitPassedAtOnce, eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED},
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
			if out := report.GetResult().GetOutput(); out != "" {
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
