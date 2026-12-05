// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// fakeAdapterOutput is the environment variable that holds the structured
// output that the fake adapter writes in the mode judge.
const fakeAdapterOutput = "PUMI_FAKE_ADAPTER_OUTPUT"

// judged acts in the mode judge: it completes with the output that
// fakeAdapterOutput holds.
func judged(usage *harnessv1alpha1.Usage) int {
	return result(&harnessv1alpha1.Result{
		Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: os.Getenv(fakeAdapterOutput), Usage: usage,
	})
}

// judgeFixture returns a fixture of a judge's run whose adapter writes out,
// whose input tree holds go.mod and main.go, and whose grant has the commands
// test, touch, printf and sleep.
func judgeFixture(t *testing.T, out proto.Message) *fixture {
	t.Helper()
	data, err := protojson.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, "judge")
	t.Setenv(fakeAdapterOutput, string(data))
	f.repo.write("go.mod", "module example.com/x\n")
	f.repo.write("main.go", "package main\n\nfunc main() {}\n")
	f.repo.run(exec.CommandContext(t.Context(), "git", "add", "--all"))
	f.repo.run(exec.CommandContext(t.Context(), "git", "-c", "user.name=Test", "-c", "user.email=test@example.com",
		"commit", "--quiet", "--message=second"))
	f.repo.tree = strings.TrimSpace(f.repo.run(exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD^{tree}")))
	f.doc.Input.Tree = f.repo.tree
	f.doc.OutputMessage = string(out.ProtoReflect().Descriptor().FullName())
	f.doc.Capabilities.Commands = []string{"test", "touch", "printf", "sleep"}
	return f
}

// reviewWith returns a passing plan review whose one point cites evidence.
func reviewWith(evidence ...*harnessv1alpha1.Evidence) *workflowv1alpha1.PlanReviewOutput {
	return &workflowv1alpha1.PlanReviewOutput{
		Verdict: workflowv1alpha1.PlanReviewOutput_VERDICT_PASS,
		Points: []*harnessv1alpha1.Point{{
			Point: "The plan holds.", Outcome: harnessv1alpha1.Point_OUTCOME_PASS, Evidence: evidence,
		}},
	}
}

func fileQuote(path string, first, last int32, text string) *harnessv1alpha1.Evidence {
	return &harnessv1alpha1.Evidence{Quote: &harnessv1alpha1.Evidence_Quote{Path: path, FirstLine: first, LastLine: last, Text: text}}
}

func ran(command string, status int32, output string) *harnessv1alpha1.Evidence {
	return &harnessv1alpha1.Evidence{Command: &harnessv1alpha1.Evidence_Command{Command: command, ExitStatus: status, Output: output}}
}

// checkOf runs the fixture's invocation, which succeeds, and returns its
// evidence check.
func checkOf(t *testing.T, f *fixture) *eventsv1alpha1.InvocationResult_EvidenceCheck {
	t.Helper()
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Fatalf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	check := report.GetResult().GetEvidenceCheck()
	if check == nil {
		t.Fatalf("the result has no evidence check; the log is\n%s", f.service.log())
	}
	checkEmpty(t, f.cfg.WorkDir)
	return check
}

// checkProblems fails the test unless the check has one problem for each of
// want, in order, that holds each of its words.
func checkProblems(t *testing.T, check *eventsv1alpha1.InvocationResult_EvidenceCheck, want ...[]string) {
	t.Helper()
	problems := check.GetProblems()
	if len(problems) != len(want) {
		t.Fatalf("the problems are %q, want %d", problems, len(want))
	}
	for i, words := range want {
		for _, w := range words {
			if !strings.Contains(problems[i], w) {
				t.Errorf("the problem %q does not hold %q", problems[i], w)
			}
		}
	}
}

// Verifies: EVD-002
func TestTheRunnerChecksEachQuote(t *testing.T) {
	t.Run("a quote that holds", func(t *testing.T) {
		check := checkOf(t, judgeFixture(t, reviewWith(fileQuote("go.mod", 1, 1, "  example.com/x "))))
		checkProblems(t, check)
		if check.GetQuotes() != 1 || check.GetCommands() != 0 {
			t.Errorf("the check counts %d quotes and %d commands, want 1 and 0", check.GetQuotes(), check.GetCommands())
		}
	})
	for name, tc := range map[string]struct {
		evidence *harnessv1alpha1.Evidence
		want     []string
	}{
		"not on its lines":          {fileQuote("main.go", 1, 1, "func main"), []string{"main.go", "1-1"}},
		"a missing path":            {fileQuote("nope.go", 1, 1, "package"), []string{"nope.go"}},
		"a path outside the tree":   {fileQuote("../x", 1, 1, "package"), []string{"../x"}},
		"the workspace's .git":      {fileQuote(".git/HEAD", 1, 1, "ref:"), []string{".git/HEAD"}},
		"a last line after the end": {fileQuote("go.mod", 1, 2, "module"), []string{"go.mod", "1-2"}},
		"a first line 0":            {fileQuote("go.mod", 0, 1, "module"), []string{"go.mod", "0-1"}},
		"a first after the last":    {fileQuote("main.go", 3, 1, "package"), []string{"main.go", "3-1"}},
		"no words":                  {fileQuote("go.mod", 1, 1, "  "), []string{"go.mod"}},
	} {
		t.Run(name, func(t *testing.T) {
			checkProblems(t, checkOf(t, judgeFixture(t, reviewWith(tc.evidence))), tc.want)
		})
	}
	t.Run("a handoff quote", func(t *testing.T) {
		handoffQuote := func(text string) *harnessv1alpha1.Evidence {
			return &harnessv1alpha1.Evidence{HandoffQuote: &harnessv1alpha1.Evidence_HandoffQuote{
				Part: harnessv1alpha1.Evidence_HandoffQuote_PART_EPIC_NARRATIVE, Text: text,
			}}
		}
		f := judgeFixture(t, &workflowv1alpha1.RefinementCheckOutput{
			Verdict: workflowv1alpha1.RefinementCheckOutput_VERDICT_PASS,
			Points:  reviewWith(handoffQuote("confirms the order."), handoffQuote("the order is fixed")).GetPoints(),
		})
		f.doc.Handoff = &eventsv1alpha1.PlanAdded_Handoff{EpicNarrative: "A person confirms the order."}
		check := checkOf(t, f)
		checkProblems(t, check, []string{"the order is fixed"})
		if check.GetQuotes() != 2 {
			t.Errorf("the check counts %d quotes, want 2", check.GetQuotes())
		}
		if strings.Contains(f.service.log(), "A person confirms the order.") {
			t.Error("the adapter got the handoff document")
		}
	})
}

// Verifies: EVD-003
func TestTheRunnerRunsEachCommandAgain(t *testing.T) {
	t.Run("the same exit status", func(t *testing.T) {
		check := checkOf(t, judgeFixture(t, reviewWith(ran("test -f go.mod", 0, ""))))
		checkProblems(t, check)
		if check.GetCommands() != 1 || check.GetQuotes() != 0 {
			t.Errorf("the check counts %d commands and %d quotes, want 1 and 0", check.GetCommands(), check.GetQuotes())
		}
	})
	t.Run("the same failing exit status", func(t *testing.T) {
		checkProblems(t, checkOf(t, judgeFixture(t, reviewWith(ran("test -f missing.txt", 1, "")))))
	})
	t.Run("a different exit status", func(t *testing.T) {
		check := checkOf(t, judgeFixture(t, reviewWith(ran("test -f missing.txt", 0, ""))))
		checkProblems(t, check, []string{"test -f missing.txt", "status 1", " 0"})
	})
	t.Run("a command the run was not granted", func(t *testing.T) {
		check := checkOf(t, judgeFixture(t, reviewWith(
			ran("ls", 0, ""), ran("test -f a | cat", 0, ""), ran("rm go.mod", 0, ""), ran("test -f go.mod", 0, ""))))
		checkProblems(t, check, []string{"ls"}, []string{"test -f a | cat"}, []string{"rm go.mod"})
	})
	t.Run("different output", func(t *testing.T) {
		f := judgeFixture(t, reviewWith(ran("printf %s%s re run", 0, "other text")))
		checkProblems(t, checkOf(t, f))
		if !strings.Contains(f.service.log(), "rerun") {
			t.Errorf("the log does not hold the rerun's output:\n%s", f.service.log())
		}
	})
	t.Run("in order, in one checkout", func(t *testing.T) {
		check := checkOf(t, judgeFixture(t, reviewWith(ran("touch new.txt", 0, ""), ran("test -f new.txt", 0, ""))))
		checkProblems(t, check)
	})
	t.Run("a cancel ends the invocation", func(t *testing.T) {
		pidDir := t.TempDir()
		marker := filepath.Join(pidDir, "rerunning")
		f := judgeFixture(t, reviewWith(ran("touch "+marker, 0, ""), ran("sleep 60", 0, "")))
		f.cfg.Grace = time.Second
		f.service.cancelWhen = func() bool {
			_, err := os.Stat(marker)
			return err == nil
		}
		report := f.runOne(t)
		if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED || report.GetResult().GetEvidenceCheck() != nil {
			t.Errorf("the outcome is %v with the check %v, want cancelled with none; the log is\n%s",
				report.GetOutcome(), report.GetResult().GetEvidenceCheck(), f.service.log())
		}
	})
	t.Run("the wall-time limit ends the invocation", func(t *testing.T) {
		f := judgeFixture(t, reviewWith(ran("sleep 60", 0, "")))
		f.cfg.Grace = time.Second
		f.doc.Budget.Seconds = 5
		report := f.runOne(t)
		if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED || report.GetResult().GetOutput() != "" {
			t.Errorf("the outcome is %v with the output %q, want cap reached with none; the log is\n%s",
				report.GetOutcome(), report.GetResult().GetOutput(), f.service.log())
		}
	})
}

// Verifies: EVD-004
func TestAJudgeOutputWithoutEvidenceIsNoVerdict(t *testing.T) {
	both := fileQuote("go.mod", 1, 1, "module")
	both.Command = ran("test -f go.mod", 0, "").GetCommand()
	for name, tc := range map[string]struct {
		out  proto.Message
		want [][]string
	}{
		"no evidence anywhere": {reviewWith(), [][]string{{"cites no evidence"}}},
		"two kinds":            {reviewWith(both), [][]string{{"more than one"}}},
		"no kind":              {reviewWith(&harnessv1alpha1.Evidence{}), [][]string{{"no quote"}}},
	} {
		t.Run(name, func(t *testing.T) {
			checkProblems(t, checkOf(t, judgeFixture(t, tc.out)), tc.want...)
		})
	}
	for name, out := range map[string]proto.Message{
		"command requests": &workflowv1alpha1.PlanReviewOutput{
			CommandRequests: []*harnessv1alpha1.CommandRequest{{Command: "make license", Reason: "r", Task: "1.1"}},
		},
		"an implementing run": &workflowv1alpha1.ImplementationOutput{Summary: "done"},
	} {
		t.Run(name, func(t *testing.T) {
			f := judgeFixture(t, out)
			report := f.runOne(t)
			if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED || report.GetResult().GetEvidenceCheck() != nil {
				t.Errorf("the outcome is %v with the check %v, want succeeded with none; the log is\n%s",
					report.GetOutcome(), report.GetResult().GetEvidenceCheck(), f.service.log())
			}
		})
	}
}
