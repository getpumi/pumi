// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/runner/quote"
	"getpumi.dev/pumi/internal/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
)

// fakeAdapterOutput is the environment variable that holds the structured
// output that the fake adapter writes in the mode judge.
const fakeAdapterOutput = "PUMI_FAKE_ADAPTER_OUTPUT"

// fakeAdapterWrites is the environment variable that, when it is set, makes the
// fake adapter write experimentFile into its workspace in the mode judge.
const fakeAdapterWrites = "PUMI_FAKE_ADAPTER_WRITES"

// fakeAdapterQuote is the environment variable that, when it is set, makes the
// fake adapter run pumi-quote from its PATH in the mode judge and log what it
// printed.
const fakeAdapterQuote = "PUMI_FAKE_ADAPTER_QUOTE"

// fakeAdapterFiles is the environment variable that, when it is set, makes the
// fake adapter write reportFile into its workspace in the mode judge and name it
// as an output file.
const fakeAdapterFiles = "PUMI_FAKE_ADAPTER_FILES"

// experimentFile is the file that a side's run writes as an experiment.
const experimentFile = "internal/runner/x_test.go"

// reportFile is the output file that a judge's run writes.
const reportFile = "internal/runner/report.txt"

// judged acts in the mode judge: it writes experimentFile when
// fakeAdapterWrites is set, and completes with the output that
// fakeAdapterOutput holds.
func judged(usage *harnessv1alpha1.Usage) int {
	var files []string
	if os.Getenv(fakeAdapterWrites) != "" {
		write(experimentFile, "package runner\n")
	}
	if os.Getenv(fakeAdapterFiles) != "" {
		write(reportFile, "report\n")
		files = []string{reportFile}
	}
	if os.Getenv(fakeAdapterQuote) != "" {
		// pumi-quote, found on the PATH, shows a unit of go.mod and one of
		// the handoff document, as the judged tree has them, after the run
		// changed go.mod in its workspace.
		write("go.mod", "module changed\n")
		for name, cmd := range map[string]*exec.Cmd{
			"show":    exec.CommandContext(context.Background(), "pumi-quote", "show", "go.mod", "1"),
			"handoff": exec.CommandContext(context.Background(), "pumi-quote", "show", "--handoff", "Epic narrative/1"),
		} {
			out, err := cmd.CombinedOutput()
			if err != nil {
				fmt.Fprintf(os.Stderr, "%spumi-quote %s failed: %v: %s\n", fakeAdapterPrefix, name, err, out)
				return 9
			}
			fmt.Fprintf(os.Stderr, "pumi-quote %s: %s\n", name, strings.TrimSpace(string(out)))
		}
	}
	return result(&harnessv1alpha1.Result{
		Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: os.Getenv(fakeAdapterOutput), OutputFiles: files, Usage: usage,
	})
}

// judgeFixture returns a fixture of a judge's run whose adapter writes out,
// whose input tree holds go.mod and main.go, and whose grant has the commands
// test, touch, printf, sleep and pumi-quote.
func judgeFixture(t *testing.T, out proto.Message) *fixture {
	t.Helper()
	data, err := protojson.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, "judge")
	setFake(t, fakeAdapterOutput, string(data))
	f.repo.write("go.mod", "module example.com/x\n")
	f.repo.write("main.go", "package main\n\nfunc main() {}\n\nfunc helper() {}\n")
	f.repo.commit(t)
	f.doc.Input.Tree = f.repo.tree
	f.doc.OutputMessage = string(out.ProtoReflect().Descriptor().FullName())
	// The kernel grants every judge pumi-quote (quote-index QIX-005).
	f.doc.Capabilities.Commands = []string{"test", "touch", "printf", "sleep", "pumi-quote index", "pumi-quote show"}
	f.cfg.QuoteProgram = testExecutable(t)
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

// fileQuote returns a quote of the unit of the file at path.
func fileQuote(path, unit string) *harnessv1alpha1.Evidence {
	return &harnessv1alpha1.Evidence{Quote: &harnessv1alpha1.Evidence_Quote{Path: path, Unit: unit}}
}

// fileRun returns a quote of the run of units from first to last of the file
// at path.
func fileRun(path, first, last string) *harnessv1alpha1.Evidence {
	return &harnessv1alpha1.Evidence{Quote: &harnessv1alpha1.Evidence_Quote{Path: path, Unit: first, LastUnit: last}}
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

// caseWith returns an arbitration case whose one point cites evidence.
func caseWith(evidence ...*harnessv1alpha1.Evidence) *workflowv1alpha1.ArbitrationCase {
	return &workflowv1alpha1.ArbitrationCase{Claim: "The work holds.", Points: reviewWith(evidence...).GetPoints()}
}

// checkRerun fails the test unless the check records one rerun of command, with
// the claimed and the rerun exit status.
func checkRerun(t *testing.T, check *eventsv1alpha1.InvocationResult_EvidenceCheck, command string, claimed, status int32) {
	t.Helper()
	reruns := check.GetReruns()
	if len(reruns) != 1 || reruns[0].GetCommand() != command || reruns[0].GetClaimedExitStatus() != claimed || reruns[0].GetExitStatus() != status {
		t.Errorf("the reruns are %v, want %q claimed %d and exited %d", reruns, command, claimed, status)
	}
}

// Verifies: ARB-004
func TestTheSidesExperimentsRunAgainOnTheirOwnTree(t *testing.T) {
	t.Parallel()
	const file = experimentFile
	const command = "test -f " + file
	t.Run("on the run's result tree", func(t *testing.T) {
		t.Parallel()
		setFake(t, fakeAdapterWrites, "yes")
		check := checkOf(t, judgeFixture(t, caseWith(ran(command, 0, ""))))
		checkProblems(t, check)
		checkRerun(t, check, command, 0, 0)
	})
	t.Run("the output of the rerun", func(t *testing.T) {
		t.Parallel()
		check := checkOf(t, judgeFixture(t, caseWith(ran("printf %s%s re run", 0, "other text"))))
		checkProblems(t, check)
		if got := check.GetReruns(); len(got) != 1 || got[0].GetOutput() != "rerun" {
			t.Errorf("the reruns are %v, want the output %q", got, "rerun")
		}
	})
	t.Run("on the disputed tree with no result tree", func(t *testing.T) {
		t.Parallel()
		report := judgeFixture(t, caseWith(ran(command, 0, ""))).runOne(t)
		if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
			t.Errorf("the outcome is %v, want succeeded: a side's problem is no failure", report.GetOutcome())
		}
		check := report.GetResult().GetEvidenceCheck()
		checkProblems(t, check, []string{command, "status 1"})
		checkRerun(t, check, command, 0, 1)
	})
	t.Run("a quote is checked in the disputed tree", func(t *testing.T) {
		t.Parallel()
		setFake(t, fakeAdapterWrites, "yes")
		check := checkOf(t, judgeFixture(t, caseWith(fileQuote(file, "1"))))
		checkProblems(t, check, []string{file})
	})
	t.Run("a challenge", func(t *testing.T) {
		t.Parallel()
		setFake(t, fakeAdapterWrites, "yes")
		check := checkOf(t, judgeFixture(t, &workflowv1alpha1.ArbitrationChallenge{
			Summary: "s", Points: reviewWith(ran(command, 1, "")).GetPoints(),
		}))
		checkProblems(t, check, []string{command, "status 0"})
		checkRerun(t, check, command, 1, 0)
	})
}

// Verifies: ARB-004
func TestARerunKeepsTheEndOfItsOutput(t *testing.T) {
	t.Parallel()
	check := checkOf(t, judgeFixture(t, caseWith(ran("printf %05000d%s 1 END", 0, ""))))
	checkProblems(t, check)
	reruns := check.GetReruns()
	if len(reruns) != 1 {
		t.Fatalf("the reruns are %v, want one", reruns)
	}
	if got := reruns[0].GetOutput(); len(got) != 4000 || !strings.HasSuffix(got, "1END") {
		t.Errorf("the output has %d bytes and ends %q, want the last 4000", len(got), got[max(len(got)-8, 0):])
	}
}

// Verifies: ARB-007
func TestEveryAgentRunRecordsItsModel(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		mode, want string
	}{
		"the role's model": {"success", roleModel},
		"the fallback ran": {"limited but the fallback", fallbackModel},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, tc.mode)
			f.withFallback(t, false)
			if got := f.runOne(t).GetResult().GetModel(); got != tc.want {
				t.Errorf("the result's model is %q, want %q", got, tc.want)
			}
		})
	}
	t.Run("a check has none", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t, "success")
		f.withFallback(t, false)
		f.service.claim.Invocation.Component.Kind = harnessv1alpha1.Component_KIND_CHECK
		f.service.claim.Invocation.ModelRole = ""
		f.service.claim.Invocation.Capabilities.Network.Access = harnessv1alpha1.Capabilities_Network_ACCESS_NONE
		if got := f.runOne(t).GetResult().GetModel(); got != "" {
			t.Errorf("the check's result names the model %q, want none", got)
		}
	})
}

// Verifies: ARB-005
func TestARulingIsAJudgesOutput(t *testing.T) {
	t.Parallel()
	f := judgeFixture(t, &workflowv1alpha1.ArbitrationRuling{
		Ruling: workflowv1alpha1.ArbitrationRuling_RULING_FOR_THE_WORK, Reason: "r",
		Points: reviewWith(fileQuote("main.go", "nothing")).GetPoints(),
	})
	report := f.runOne(t)
	result := report.GetResult()
	checkProblems(t, result.GetEvidenceCheck(), []string{"main.go"})
	if len(result.GetEvidenceCheck().GetReruns()) != 0 {
		t.Errorf("a judge's check records reruns: %v", result.GetEvidenceCheck().GetReruns())
	}
	if got := shared.NoVerdict(f.doc.GetOutputMessage(), result); len(got) != 1 {
		t.Errorf("NoVerdict = %q, want the problem of the quote that did not resolve", got)
	}
}

// Verifies: BSO-005
func TestTheCompareRunsEvidenceIsChecked(t *testing.T) {
	t.Parallel()
	comparison := func(e *harnessv1alpha1.Evidence) *workflowv1alpha1.AnswerComparison {
		return &workflowv1alpha1.AnswerComparison{Comparisons: []*workflowv1alpha1.AnswerComparison_Comparison{
			{QuestionId: "q1", Agree: true, Reason: "r", Evidence: []*harnessv1alpha1.Evidence{e}},
		}}
	}
	f := judgeFixture(t, comparison(fileQuote("main.go", "nothing")))
	result := f.runOne(t).GetResult()
	checkProblems(t, result.GetEvidenceCheck(), []string{"main.go"})
	if got := shared.NoVerdict(f.doc.GetOutputMessage(), result); len(got) != 1 {
		t.Errorf("NoVerdict = %q, want the problem of the quote that did not resolve", got)
	}
	f = judgeFixture(t, comparison(fileQuote("go.mod", "1")))
	result = f.runOne(t).GetResult()
	checkProblems(t, result.GetEvidenceCheck())
	if got := shared.NoVerdict(f.doc.GetOutputMessage(), result); len(got) != 0 {
		t.Errorf("NoVerdict of a comparison whose quotes hold = %q, want none", got)
	}
}

// Verifies: EVD-010
func TestTheRunnerResolvesEachQuote(t *testing.T) {
	t.Parallel()
	t.Run("a quote that holds", func(t *testing.T) {
		t.Parallel()
		check := checkOf(t, judgeFixture(t, reviewWith(fileQuote("go.mod", "1"))))
		checkProblems(t, check)
		if check.GetQuotes() != 1 || check.GetCommands() != 0 {
			t.Errorf("the check counts %d quotes and %d commands, want 1 and 0", check.GetQuotes(), check.GetCommands())
		}
	})
	for name, tc := range map[string]struct {
		evidence *harnessv1alpha1.Evidence
		want     []string
	}{
		"a unit that is not there":      {fileQuote("main.go", "nothing"), []string{"main.go", "nothing"}},
		"a last unit that is not":       {fileRun("main.go", "main", "other"), []string{"main.go", "other"}},
		"a last unit that is before":    {fileRun("main.go", "helper", "main"), []string{`"main" comes before "helper"`}},
		"a last unit of another parent": {fileRun("main.go", "main", "main/1"), []string{`is not a sibling of "main"`}},
		"the handoff as a file":         {fileQuote("--handoff", "1"), []string{"--handoff", "is not a path in the tree"}},
		"a missing path":                {fileQuote("nope.go", "1"), []string{"nope.go"}},
		"a path outside the tree":       {fileQuote("../x", "1"), []string{"../x"}},
		"the workspace's .git":          {fileQuote(".git/HEAD", "1"), []string{".git/HEAD"}},
		"no unit":                       {fileQuote("go.mod", ""), []string{`the file has no unit ""`}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkProblems(t, checkOf(t, judgeFixture(t, reviewWith(tc.evidence))), tc.want)
		})
	}
	t.Run("a parser the base commit does not hold", func(t *testing.T) {
		t.Parallel()
		f := judgeFixture(t, reviewWith(fileQuote("go.mod", "1")))
		f.cfg.QuoteParsers = []QuoteParser{{Glob: "*.mod", Module: ".pumi/mod.wasm"}}
		f.doc.BaseCommit = f.repo.head(t)
		checkProblems(t, checkOf(t, f), []string{"go.mod", ".pumi/mod.wasm"})
	})
}

// Verifies: RGT-002
func TestAJudgeWhoseBaseCommitIsMissingFails(t *testing.T) {
	t.Parallel()
	f := judgeFixture(t, reviewWith(fileQuote("go.mod", "1")))
	f.cfg.QuoteParsers = []QuoteParser{{Glob: "*.mod", Module: ".pumi/mod.wasm"}}
	f.doc.BaseCommit = absentCommit
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
		t.Errorf("the outcome is %v, want failed", report.GetOutcome())
	}
	if log := f.service.log(); !strings.Contains(log, absentCommit) {
		t.Errorf("the log does not name the base commit %s:\n%s", absentCommit, log)
	}
	// No quote is resolved without its parser module (RGT-002): the failed
	// invocation reports no evidence check and no output.
	if check := report.GetResult().GetEvidenceCheck(); check != nil {
		t.Errorf("the failed invocation reports the evidence check %v, want none", check)
	}
	if out := report.GetResult().GetOutput(); out != "" {
		t.Errorf("the failed invocation reports the output %q, want none", out)
	}
}

// reportedOutput runs the fixture's invocation and returns the output it
// reported, read into out, and its evidence check.
func reportedOutput(t *testing.T, f *fixture, out proto.Message) *eventsv1alpha1.InvocationResult_EvidenceCheck {
	t.Helper()
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Fatalf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if err := protojson.Unmarshal([]byte(report.GetResult().GetOutput()), out); err != nil {
		t.Fatal(err)
	}
	return report.GetResult().GetEvidenceCheck()
}

// TestTheRunnerWritesWhatAFilesUnitHolds: the runner writes the text, lines,
// parser and blob of a file's unit, over what the judge typed
// (judging-evidence EVD-011).
//
// Verifies: EVD-011
func TestTheRunnerWritesWhatAFilesUnitHolds(t *testing.T) {
	t.Parallel()
	typed := fileQuote("main.go", "main")
	typed.Quote.Text, typed.Quote.FirstLine, typed.Quote.LastLine = "func main", 9, 9
	f := judgeFixture(t, reviewWith(typed, fileRun("go.mod", "1/1", "1/1")))
	var got workflowv1alpha1.PlanReviewOutput
	checkProblems(t, reportedOutput(t, f, &got))
	q := got.GetPoints()[0].GetEvidence()[0].GetQuote()
	blob := strings.TrimSpace(f.repo.run(exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD:main.go")))
	if q.GetText() != "func main() {}" || q.GetFirstLine() != 3 || q.GetLastLine() != 3 || q.GetParser() != "go" ||
		q.GetParserSha256() != quote.Builtin("go").SHA256() || q.GetBlob() != blob || q.GetUnit() != "main" {
		t.Errorf("the reported quote is %v, want main's text, line 3, the go parser and the blob %s", q, blob)
	}
	if q := got.GetPoints()[0].GetEvidence()[1].GetQuote(); q.GetText() != "module example.com/x" || q.GetParser() != "lines" {
		t.Errorf("the reported run is %v", q)
	}
}

// TestTheRunnerUsesTheParserOfTheBaseCommit: the runner indexes a file with
// the project's parser of the plan's base commit, not the judged tree's
// (quote-index QIX-003).
//
// Verifies: EVD-011, QIX-003
func TestTheRunnerUsesTheParserOfTheBaseCommit(t *testing.T) {
	t.Parallel()
	f := judgeFixture(t, reviewWith(fileQuote("main.go", "1/1")))
	f.repo.write(".pumi/lines.wasm", string(quote.Builtin("lines").Module))
	f.repo.commit(t)
	f.doc.BaseCommit = f.repo.head(t)
	// The judged tree changes the module; the base commit's is used.
	f.repo.write(".pumi/lines.wasm", "not a module")
	f.repo.commit(t)
	f.doc.Input.Tree = f.repo.tree
	f.cfg.QuoteParsers = []QuoteParser{{Glob: "*.go", Module: ".pumi/lines.wasm"}}
	var got workflowv1alpha1.PlanReviewOutput
	checkProblems(t, reportedOutput(t, f, &got))
	q := got.GetPoints()[0].GetEvidence()[0].GetQuote()
	if q.GetText() != "package main" || q.GetParser() != ".pumi/lines.wasm" || q.GetParserSha256() != quote.Builtin("lines").SHA256() {
		t.Errorf("the reported quote is %v, want the first line by the project's parser", q)
	}
}

// TestTheRunnerWritesWhatAHandoffUnitHolds: the runner writes the text and
// part of each unit of the handoff document (judging-evidence EVD-011).
//
// Verifies: EVD-011, QIX-006
func TestTheRunnerWritesWhatAHandoffUnitHolds(t *testing.T) {
	t.Parallel()
	handoffQuote := func(unit string) *harnessv1alpha1.Evidence {
		return &harnessv1alpha1.Evidence{HandoffQuote: &harnessv1alpha1.Evidence_HandoffQuote{Unit: unit}}
	}
	f := judgeFixture(t, &workflowv1alpha1.RefinementCheckOutput{
		Verdict: workflowv1alpha1.RefinementCheckOutput_VERDICT_SEND_BACK,
		Points:  reviewWith(handoffQuote("E/Epic narrative/1"), handoffQuote("E/Epic narrative"), handoffQuote("nothing")).GetPoints(),
		Findings: []*workflowv1alpha1.RefinementCheckOutput_Finding{{
			Kind: workflowv1alpha1.RefinementCheckOutput_Finding_KIND_GAP, PlanCouldNot: "p",
			Quotes: []*workflowv1alpha1.RefinementCheckOutput_Quote{{Unit: "E/Background/1"}},
		}},
	})
	f.doc.Handoff = &eventsv1alpha1.PlanAdded_Handoff{
		Document:      "# E\n\n## Epic narrative\n\nA person confirms\nthe order.\n\n## Background\n\nThe order is old.\n",
		EpicNarrative: "A person confirms the order.", Background: "The order is old.",
	}
	var got workflowv1alpha1.RefinementCheckOutput
	check := reportedOutput(t, f, &got)
	checkProblems(t, check, []string{"Epic narrative", "no part"}, []string{"nothing"})
	if check.GetQuotes() != 4 {
		t.Errorf("the check counts %d quotes, want 4", check.GetQuotes())
	}
	q := got.GetPoints()[0].GetEvidence()[0].GetHandoffQuote()
	if q.GetText() != "A person confirms\nthe order." || q.GetPart() != harnessv1alpha1.Evidence_HandoffQuote_PART_EPIC_NARRATIVE || q.GetParser() != "markdown" {
		t.Errorf("the reported handoff quote is %v", q)
	}
	fq := got.GetFindings()[0].GetQuotes()[0]
	if fq.GetText() != "The order is old." || fq.GetPart() != workflowv1alpha1.RefinementCheckOutput_Quote_PART_BACKGROUND {
		t.Errorf("the reported finding's quote is %v", fq)
	}
}

// Verifies: QIX-005, QIX-006
func TestAJudgeRunsPumiQuoteFromItsPath(t *testing.T) {
	t.Parallel()
	f := judgeFixture(t, reviewWith(fileQuote("go.mod", "1")))
	setFake(t, fakeAdapterQuote, "yes")
	// The side of an arbitration may write; pumi-quote still shows the
	// judged tree.
	f.doc.Capabilities.WritePaths = append(f.doc.Capabilities.WritePaths, "go.mod")
	f.doc.Handoff = &eventsv1alpha1.PlanAdded_Handoff{Document: "## Epic narrative\n\nUnits.\n", EpicNarrative: "Units."}
	checkProblems(t, checkOf(t, f))
	for _, want := range []string{"pumi-quote show: module example.com/x", "pumi-quote handoff: Units."} {
		if !strings.Contains(f.service.log(), want) {
			t.Errorf("the log does not hold %q; it is\n%s", want, f.service.log())
		}
	}
}

// Verifies: EVD-003
func TestTheRunnerRunsEachCommandAgain(t *testing.T) {
	t.Parallel()
	t.Run("the same exit status", func(t *testing.T) {
		t.Parallel()
		check := checkOf(t, judgeFixture(t, reviewWith(ran("test -f go.mod", 0, ""))))
		checkProblems(t, check)
		if check.GetCommands() != 1 || check.GetQuotes() != 0 {
			t.Errorf("the check counts %d commands and %d quotes, want 1 and 0", check.GetCommands(), check.GetQuotes())
		}
	})
	t.Run("the same failing exit status", func(t *testing.T) {
		t.Parallel()
		checkProblems(t, checkOf(t, judgeFixture(t, reviewWith(ran("test -f missing.txt", 1, "")))))
	})
	t.Run("a different exit status", func(t *testing.T) {
		t.Parallel()
		check := checkOf(t, judgeFixture(t, reviewWith(ran("test -f missing.txt", 0, ""))))
		checkProblems(t, check, []string{"test -f missing.txt", "status 1", " 0"})
	})
	t.Run("a command the run was not granted", func(t *testing.T) {
		t.Parallel()
		check := checkOf(t, judgeFixture(t, reviewWith(
			ran("ls", 0, ""), ran("test -f a | cat", 0, ""), ran("rm go.mod", 0, ""), ran("test -f go.mod", 0, ""))))
		checkProblems(t, check, []string{"ls"}, []string{"test -f a | cat"}, []string{"rm go.mod"})
	})
	t.Run("different output", func(t *testing.T) {
		t.Parallel()
		f := judgeFixture(t, reviewWith(ran("printf %s%s re run", 0, "other text")))
		checkProblems(t, checkOf(t, f))
		if !strings.Contains(f.service.log(), "rerun") {
			t.Errorf("the log does not hold the rerun's output:\n%s", f.service.log())
		}
	})
	t.Run("in order, in one checkout", func(t *testing.T) {
		t.Parallel()
		check := checkOf(t, judgeFixture(t, reviewWith(ran("touch new.txt", 0, ""), ran("test -f new.txt", 0, ""))))
		checkProblems(t, check)
	})
	t.Run("a cancel ends the invocation", func(t *testing.T) {
		t.Parallel()
		pidDir := t.TempDir()
		marker := filepath.Join(pidDir, "rerunning")
		f := judgeFixture(t, reviewWith(ran("touch "+marker, 0, ""), ran("sleep 60", 0, "")))
		f.cfg.Grace = rerunGrace
		f.service.cancelWhen = func() bool {
			_, err := os.Stat(marker)
			return err == nil
		}
		joinGrace := f.fireTheGraceWhenItStarts(t)
		report := f.runOne(t)
		joinGrace()
		if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED || report.GetResult().GetEvidenceCheck() != nil {
			t.Errorf("the outcome is %v with the check %v, want cancelled with none; the log is\n%s",
				report.GetOutcome(), report.GetResult().GetEvidenceCheck(), f.service.log())
		}
	})
	t.Run("the wall-time limit ends the invocation", func(t *testing.T) {
		t.Parallel()
		f := judgeFixture(t, reviewWith(ran("sleep 60", 0, "")))
		f.cfg.Grace = rerunGrace
		f.doc.Budget.Seconds = 5
		// The limit is the wall time itself, which passes in real time; the
		// end of the grace period after it is fired through the seam.
		joinGrace := f.fireTheGraceWhenItStarts(t)
		report := f.runOne(t)
		joinGrace()
		if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED || report.GetResult().GetOutput() != "" {
			t.Errorf("the outcome is %v with the output %q, want cap reached with none; the log is\n%s",
				report.GetOutcome(), report.GetResult().GetOutput(), f.service.log())
		}
	})
}

// Verifies: EVD-004
func TestAJudgeOutputWithoutEvidenceIsNoVerdict(t *testing.T) {
	t.Parallel()
	both := fileQuote("go.mod", "1")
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
			t.Parallel()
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
			t.Parallel()
			f := judgeFixture(t, out)
			report := f.runOne(t)
			if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED || report.GetResult().GetEvidenceCheck() != nil {
				t.Errorf("the outcome is %v with the check %v, want succeeded with none; the log is\n%s",
					report.GetOutcome(), report.GetResult().GetEvidenceCheck(), f.service.log())
			}
		})
	}
}

// failingHeartbeats is the fake RunnerService whose heartbeats fail with err
// while when reports true.
type failingHeartbeats struct {
	*fakeService
	when func() bool
	// whenCtx, when set, is used instead of when and gets the context of the
	// call, whose deadline is the end of the lease by the runner's own count.
	whenCtx func(context.Context) bool
	err     error
}

func (s *failingHeartbeats) Heartbeat(ctx context.Context, req *runnerv1alpha1.HeartbeatRequest) (*runnerv1alpha1.HeartbeatResponse, error) {
	if s.whenCtx != nil {
		if s.whenCtx(ctx) {
			return nil, s.err
		}
	} else if s.when() {
		return nil, s.err
	}
	return s.fakeService.Heartbeat(ctx, req)
}

// rerunGrace is the grace period of the tests that stop a rerun after the
// adapter has exited. The grace period is also how long the runner waits for
// the adapter's output after it exits (WaitDelay); under the load of the other
// tests that output came more than 1 s after the exit in CI, which failed the
// invocation before any rerun, so it is several seconds.
const rerunGrace = 5 * time.Second

// exists reports whether there is a file at path.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Verifies: EVD-003
func TestTheCommandOfAnEvidenceWithMoreThanOneKindIsNotRunAgain(t *testing.T) {
	t.Parallel()
	both := fileQuote("go.mod", "1")
	both.Command = ran("test -f missing.txt", 0, "").GetCommand()
	f := judgeFixture(t, reviewWith(both))
	check := checkOf(t, f)
	checkProblems(t, check, []string{"more than one"})
	if strings.Contains(f.service.log(), "runs the command") {
		t.Errorf("the runner ran the command of an evidence with two kinds again; the log is\n%s", f.service.log())
	}
}

// TestTheWallTimeOfEachRerunCountsAgainstTheLimit takes about six seconds,
// because the limit is on wall time: two reruns of sleep 3 run against a budget
// of 5 s, which is the shortest budget that leaves each rerun alone room to
// fit, also when the fake adapter starts late under the load of the other tests
// (decisions 0583 and 0586).
//
// Verifies: EVD-003, ELM-002
func TestTheWallTimeOfEachRerunCountsAgainstTheLimit(t *testing.T) {
	t.Parallel()
	// Each rerun alone fits in the 5 s that the adapter's run leaves, so
	// only the time of both together reaches the limit.
	f := judgeFixture(t, reviewWith(ran("sleep 3", 0, ""), ran("sleep 3", 0, "")))
	f.cfg.Grace = rerunGrace
	f.doc.Budget.Seconds = 5
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED || report.GetResult().GetOutput() != "" {
		t.Errorf("the outcome is %v with the output %q, want cap reached with none; the log is\n%s",
			report.GetOutcome(), report.GetResult().GetOutput(), f.service.log())
	}
	if got := report.GetResult().GetUsage().GetSeconds(); got < 5 {
		t.Errorf("the usage has %d seconds, want at least 5", got)
	}
}

var (
	misbehaveOnce  sync.Once
	misbehaveBuilt []byte
	misbehaveErr   error
)

// misbehaveModule builds the parser module of quote/testdata/misbehave once for
// wasip1 and returns it. Given the input loop, it never ends. The quote
// package's tests have a builder of the same module (misbehaving and
// buildModule), but it is in that package's test files, which this package
// cannot import, so this one builds it for the one module these tests need. A
// failed build fails each test with the build's output.
func misbehaveModule(t *testing.T) []byte {
	t.Helper()
	misbehaveOnce.Do(func() { misbehaveBuilt, misbehaveErr = buildMisbehave() })
	if misbehaveErr != nil {
		t.Fatalf("the module of quote/testdata/misbehave did not build: %v", misbehaveErr)
	}
	return misbehaveBuilt
}

// buildMisbehave builds the module of quote/testdata/misbehave for wasip1. The
// go command gets constant arguments: the output file reaches it in GOFLAGS,
// and the package is the working directory. Its error holds the build's output.
func buildMisbehave() ([]byte, error) {
	dir, err := os.MkdirTemp("", "misbehave")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	cmd := exec.CommandContext(context.Background(), "go", "build", ".")
	cmd.Dir = filepath.Join("quote", "testdata", "misbehave")
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0",
		"GOFLAGS=-o="+filepath.Join(dir, "module.wasm")+" -buildvcs=false")
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("%w\n%s", err, out)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile("module.wasm")
}

// slowQuoteFixture returns the fixture of a judge whose output cites evidence
// and a quote of slow.txt, a file whose project parser, the module of misbehave,
// never ends: the parser module is in the base commit, and slow.txt holds loop.
// The fixture's parserTime is left zero.
func slowQuoteFixture(t *testing.T) *fixture {
	t.Helper()
	module := misbehaveModule(t)
	f := judgeFixture(t, reviewWith(fileQuote("slow.txt", "whole")))
	f.repo.write(".pumi/misbehave.wasm", string(module))
	f.repo.write("slow.txt", "loop")
	f.repo.commit(t)
	f.doc.Input.Tree = f.repo.tree
	f.doc.BaseCommit = f.repo.head(t)
	f.cfg.QuoteParsers = []QuoteParser{{Glob: "slow.txt", Module: ".pumi/misbehave.wasm"}}
	return f
}

// TestQuoteCheckingStopsAtTheWallTimeLimit takes about five seconds, because the
// rule is the wall-time limit of a budget (decisions 0583 and 0586).
//
// Verifies: ELM-001, ELM-002
func TestQuoteCheckingStopsAtTheWallTimeLimit(t *testing.T) {
	t.Parallel()
	f := slowQuoteFixture(t)
	f.doc.Budget.Seconds = 5
	started := time.Now()
	report := f.runOne(t)
	if took := time.Since(started); took > 30*time.Second {
		t.Errorf("the invocation took %v, want it to stop at its limit, long before the parser's minute", took)
	}
	r := report.GetResult()
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED || r.GetOutput() != "" || r.GetEvidenceCheck() != nil {
		t.Errorf("the outcome is %v with the output %q and the check %v, want cap reached with neither; the log is\n%s",
			report.GetOutcome(), r.GetOutput(), r.GetEvidenceCheck(), f.service.log())
	}
	if log := f.service.log(); !strings.Contains(log, "reached its wall-time limit") {
		t.Errorf("the log does not say that the invocation reached its wall-time limit:\n%s", log)
	}
	if got := r.GetUsage().GetSeconds(); got < 5 {
		t.Errorf("the usage has %d seconds, want at least 5", got)
	}
}

// TestTheAdaptersTimeCountsAgainstTheEvidenceCheck gives the check an adapter
// run that started 10 s ago, with a budget of 5 s, so that no time is left for
// the quotes however fast the machine is: the check ends cap reached before it
// resolves any quote, and the time it returns, which is the usage's, covers the
// adapter's 10 s. Counted from the start of the check instead, the quotes would
// start and the time would be near zero.
//
// Verifies: ELM-001, ELM-002
func TestTheAdaptersTimeCountsAgainstTheEvidenceCheck(t *testing.T) {
	t.Parallel()
	f := judgeFixture(t, reviewWith(fileQuote("main.go", "whole")))
	repo, err := openRepository(t.Context(), f.repo.dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := f.cfg
	cfg.Service = f.service
	r := leasedRun(f.service)
	r.cfg, r.repo, r.doc, r.budget = cfg, repo, f.doc, &harnessv1alpha1.Usage{Seconds: 5}
	t.Cleanup(r.stopKeeper)
	data, err := protojson.Marshal(reviewWith(fileQuote("main.go", "whole")))
	if err != nil {
		t.Fatal(err)
	}
	result := &eventsv1alpha1.InvocationResult{Output: string(data)}
	mt := (&workflowv1alpha1.PlanReviewOutput{}).ProtoReflect().Type()
	ex := &execution{started: time.Now().Add(-10 * time.Second), elapsed: time.Second}
	elapsed, stop, err := r.checkEvidence(t.Context(), ex, mt, t.TempDir(), result)
	if err != nil || stop == nil || !stop.capped {
		t.Fatalf("checkEvidence = %v, %v; want a capped stop; the log is\n%s", stop, err, logText(r.log))
	}
	if elapsed < 10*time.Second {
		t.Errorf("the time is %v, want at least the adapter's 10 s", elapsed)
	}
	if log := logText(r.log); !strings.Contains(log, "reached its wall-time limit of 5 s before the quotes could be resolved") ||
		strings.Contains(log, "resolves the quotes") {
		t.Errorf("the log does not say that no time was left for the quotes:\n%s", log)
	}
}

// Verifies: ELM-002
func TestACheckWithoutAStartIsAnError(t *testing.T) {
	t.Parallel()
	data, err := protojson.Marshal(reviewWith())
	if err != nil {
		t.Fatal(err)
	}
	r := leasedRun(&fakeService{leaseTimeout: time.Hour})
	r.doc.Component = &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_AGENT_RUN}
	mt := (&workflowv1alpha1.PlanReviewOutput{}).ProtoReflect().Type()
	result := &eventsv1alpha1.InvocationResult{Output: string(data)}
	_, stop, err := r.checkEvidence(t.Context(), &execution{elapsed: time.Second}, mt, t.TempDir(), result)
	if err == nil || stop != nil || !strings.Contains(err.Error(), "no start time") {
		t.Errorf("checkEvidence = %v, %v; want the error that the execution has no start time", stop, err)
	}
}

// Verifies: ELM-001
func TestAnOutputWithNoQuoteGetsNoNoteThatTheRunnerResolvesQuotes(t *testing.T) {
	t.Parallel()
	f := judgeFixture(t, reviewWith(ran("test 1 = 1", 0, "")))
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
		t.Fatalf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if log := f.service.log(); strings.Contains(log, "the runner resolves the quotes") {
		t.Errorf("the log has the note that the runner resolves the quotes, for an output with no quote:\n%s", log)
	}
}

// TestTheTimeOfTheQuotesCountsAgainstTheReruns takes about two seconds. It does
// not run the adapter, whose start under load would count against the same
// budget: the evidence check's start is set to 3 s ago, as if the adapter and
// the quotes had taken 3 s, so the time left is known, and the rerun is the
// smallest scope that shows the rule (decisions 0582, 0583 and 0586). The
// command, sleep 4, fits in the budget of 5 s alone, so only the time already
// counted can stop it. However slow the machine is, the 2 s that are left are
// fewer than the 4 s that it needs, so the outcome never depends on timing.
//
// Verifies: ELM-001
func TestTheTimeOfTheQuotesCountsAgainstTheReruns(t *testing.T) {
	t.Parallel()
	r := leasedRun(&fakeService{leaseTimeout: time.Hour})
	r.cfg.Grace = time.Second
	r.budget = &harnessv1alpha1.Usage{Seconds: 5}
	t.Cleanup(r.stopKeeper)
	c := &evidenceCheck{run: r, work: t.TempDir(), begun: time.Now().Add(-3 * time.Second)}
	ex, _, err := c.rerun(t.Context(), "sleep 4", io.Discard)
	if err != nil || ex == nil || !ex.capped {
		t.Fatalf("rerun = %v, %v; want a capped execution; the log is\n%s", ex, err, logText(r.log))
	}
	log := logText(r.log)
	if !strings.Contains(log, "runs the command `sleep 4` again") || !strings.Contains(log, "reached its wall-time limit of 5 s") ||
		strings.Contains(log, "before the command") {
		t.Errorf("the log does not say that the command started and was stopped at the limit:\n%s", log)
	}
}

// spentCheck returns an evidence check of a budget of 5 s whose adapter started
// 10 s ago, so that no wall time is left, and its log. A negative time left is no
// limit to the supervisor, so it must not reach it.
func spentCheck() (*evidenceCheck, *logBuffer) {
	log := &logBuffer{}
	r := &run{budget: &harnessv1alpha1.Usage{Seconds: 5}, log: log, doc: &runnerv1alpha1.Invocation{Invocation: "plan-1/1"}}
	return &evidenceCheck{run: r, begun: time.Now().Add(-10 * time.Second)}, log
}

// logText returns the whole log.
func logText(l *logBuffer) string {
	l.end()
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.all.String()
}

// Verifies: ELM-001
func TestNoWallTimeIsLeftWhenTheAdapterStartedLongAgo(t *testing.T) {
	t.Parallel()
	c, _ := spentCheck()
	if left, ok := c.timeLeft(); ok || left != 0 {
		t.Errorf("timeLeft = %v, %v; want 0, false", left, ok)
	}
	c.run.budget.Seconds = 0
	if left, ok := c.timeLeft(); !ok || left != 0 {
		t.Errorf("timeLeft with no limit = %v, %v; want 0, true", left, ok)
	}
}

// Verifies: ELM-001
func TestTheQuotesDoNotStartWhenNoWallTimeIsLeft(t *testing.T) {
	t.Parallel()
	c, log := spentCheck()
	ex, err := c.superviseQuotes(t.Context(), &workflowv1alpha1.PlanReviewOutput{}, nil, &eventsv1alpha1.InvocationResult{})
	if err != nil || ex == nil || !ex.capped {
		t.Errorf("superviseQuotes = %v, %v; want a capped execution", ex, err)
	}
	if got := logText(log); !strings.Contains(got, "reached its wall-time limit of 5 s before the quotes could be resolved") ||
		strings.Contains(got, "resolves the quotes") {
		t.Errorf("the log is\n%s", got)
	}
}

// Verifies: ELM-001
func TestARerunDoesNotStartWhenNoWallTimeIsLeft(t *testing.T) {
	t.Parallel()
	c, log := spentCheck()
	marker := filepath.Join(t.TempDir(), "ran")
	ex, _, err := c.rerun(t.Context(), "touch "+marker, io.Discard)
	if err != nil || ex == nil || !ex.capped {
		t.Errorf("rerun = %v, %v; want a capped execution", ex, err)
	}
	if exists(marker) {
		t.Error("the runner ran the command although no time was left")
	}
	if got := logText(log); !strings.Contains(got, "reached its wall-time limit of 5 s before the command `touch "+marker+"` could run again") ||
		strings.Contains(got, "runs the command") {
		t.Errorf("the log is\n%s", got)
	}
}

// TestTheUsageSecondsCountTheEvidenceCheck takes about three seconds in each of
// its cases, because the seconds are of real time (decisions 0583 and 0586).
//
// Verifies: ELM-002
func TestTheUsageSecondsCountTheEvidenceCheck(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fixture func(t *testing.T) *fixture
		seconds int64
	}{
		"slow quotes": {func(t *testing.T) *fixture {
			f := slowQuoteFixture(t)
			f.cfg.parserTime = 3 * time.Second
			return f
		}, 3},
		"a rerun": {func(t *testing.T) *fixture { return judgeFixture(t, reviewWith(ran("sleep 2", 0, ""))) }, 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := tc.fixture(t)
			report := f.runOne(t)
			if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
				t.Fatalf("the outcome is %v, want succeeded; the log is\n%s", report.GetOutcome(), f.service.log())
			}
			u := report.GetResult().GetUsage()
			if u.GetSeconds() < tc.seconds {
				t.Errorf("the usage has %d seconds, want at least %d", u.GetSeconds(), tc.seconds)
			}
			if u.GetTokens() != gatewayTokens || u.GetCostMicrodollars() != gatewayCost {
				t.Errorf("the usage has %d tokens and %d microdollars, want the gateway's %d and %d",
					u.GetTokens(), u.GetCostMicrodollars(), gatewayTokens, gatewayCost)
			}
		})
	}
}

// TestACancelDuringQuoteCheckingKeepsNoOutput: a cancel while the runner
// resolves the quotes ends the invocation cancelled with no structured output,
// no output files and no evidence check, and the blob store gets only the log.
// The cancel is sent four seconds after the log says that the runner resolves
// the quotes, so that the usage's seconds show that the check counts until the
// cancel (requirement ELM-002): they exceed those four seconds. It
// takes as long as the cancel takes to reach the parser, which runs for its
// minute if the cancel does not stop it (decisions 0583 and 0586).
//
// Verifies: ELM-002, ELM-003
func TestACancelDuringQuoteCheckingKeepsNoOutput(t *testing.T) {
	t.Parallel()
	setFake(t, fakeAdapterFiles, "yes")
	f := slowQuoteFixture(t)
	// The grace period is also how long the runner waits for the adapter's output
	// after it exits (WaitDelay), which is longer than a short grace period under
	// the load of the other tests (see rerunGrace).
	f.cfg.Grace = rerunGrace
	const delay = 4 * time.Second
	// The service holds its lock when it calls the hook, so the hook reads the
	// log directly and needs none of its own.
	var seen time.Time
	f.service.cancelWhen = func() bool {
		if !strings.Contains(string(f.service.logs), "the runner resolves the quotes") {
			return false
		}
		if seen.IsZero() {
			seen = time.Now()
		}
		return time.Since(seen) >= delay
	}
	report := f.runOne(t)
	r := report.GetResult()
	// The adapter's run ended before the quote note, and the cancel came delay
	// after it, so the seconds from the adapter's start to the end exceed delay by
	// the adapter's time, and round up past it: delay's 4 s alone, which the
	// adapter's own run would hardly reach, gives at most 4.
	if got := r.GetUsage().GetSeconds(); got <= int64(delay/time.Second) {
		t.Errorf("the usage has %d seconds, want more than %v: the check counts until the cancel", got, delay)
	}
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED || r.GetOutput() != "" ||
		len(r.GetOutputFiles()) != 0 || r.GetEvidenceCheck() != nil {
		t.Errorf("the outcome is %v with the output %q, the output files %v and the check %v, want cancelled with none; the log is\n%s",
			report.GetOutcome(), r.GetOutput(), r.GetOutputFiles(), r.GetEvidenceCheck(), f.service.log())
	}
	if stored := f.outputBlobs(report); len(stored) != 0 {
		t.Errorf("the runner stored %q besides the log, want nothing", stored)
	}
}

// TestALeaseThatEndsDuringARerunEndsTheInvocationWithoutAReport fires the end of
// the grace period of the rerun that it stops through the seam of timers.go, so
// that the rerun is not left to run out rerunGrace (decisions 0583 and 0586).
//
// Verifies: EVD-003
func TestALeaseThatEndsDuringARerunEndsTheInvocationWithoutAReport(t *testing.T) {
	t.Parallel()
	marker := filepath.Join(t.TempDir(), "rerunning")
	f := judgeFixture(t, reviewWith(ran("touch "+marker, 0, ""), ran("sleep 60", 0, "")))
	f.cfg.Grace = rerunGrace
	f.cfg.Service = &failingHeartbeats{fakeService: f.service, when: func() bool { return exists(marker) },
		err: connect.NewError(connect.CodeAborted, "the lease is not current")}
	joinGrace := f.fireTheGraceWhenItStarts(t)
	claimed, err := RunOne(t.Context(), f.cfg)
	joinGrace()
	if !claimed || err == nil || !strings.Contains(err.Error(), "the lease is not current") {
		t.Errorf("RunOne = %v, %v; want true and the heartbeat's error; the log is\n%s", claimed, err, f.service.log())
	}
	if len(f.service.reports) != 0 {
		t.Errorf("the runner reported %v after it lost the lease during a rerun", f.service.reports)
	}
}

// TestALeaseLostAfterTheJudgeExitsStartsNoMoreWork: when a heartbeat after the
// adapter exited says that the lease is not current, the runner runs no
// command again, checks no tree out for the evidence and resolves no quote, and
// reports nothing. The runner's output, which holds each line of the log as it
// is written, shows that no check began: the check writes the line of its
// outcome, with the number of the quotes and the commands it checked, only after
// a checkout and its quotes and commands.
//
// Verifies: END-001
func TestALeaseLostAfterTheJudgeExitsStartsNoMoreWork(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		// fixture returns the judge's fixture. For a quote it is the fixture
		// whose quote setup fails, naming the missing base commit in the log
		// when it runs, so that the output shows whether the quote setup began.
		fixture func(t *testing.T) *fixture
		// lines are what the output must not hold: the line that only the
		// check of this kind of evidence writes, and the line that ends the
		// evidence check.
		lines []string
	}{
		{"a command", func(t *testing.T) *fixture { return judgeFixture(t, reviewWith(ran("test -f go.mod", 0, ""))) },
			[]string{"runs the command", "1 commands", "checked the evidence"}},
		{"a quote", failingEvidenceCheck, []string{absentCommit, "checked the evidence"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := c.fixture(t)
			f.loseTheLeaseAfterTheAdapterExits(t, leaseNotCurrent)
			var out syncBuffer
			f.cfg.Output = &out
			claimed, err := RunOne(t.Context(), f.cfg)
			if !claimed || err == nil || !strings.Contains(err.Error(), "the lease is not current") {
				t.Errorf("RunOne = %v, %v; want true and the heartbeat's error", claimed, err)
			}
			if len(f.service.reports) != 0 {
				t.Errorf("the runner reported %v after it lost the lease", f.service.reports)
			}
			for _, line := range c.lines {
				if strings.Contains(out.String(), line) {
					t.Errorf("the output holds %q, a line of the evidence check, want none; it is\n%s", line, out.String())
				}
			}
		})
	}
}

// afterLine is the output of a run that calls hold, once, when a line that holds
// text is written to it. The runner writes its log to it with the log's lock
// held, so the run stands still until hold returns.
type afterLine struct {
	syncBuffer
	text string
	hold func()
	once sync.Once
}

func (w *afterLine) Write(p []byte) (int, error) {
	n, err := w.syncBuffer.Write(p)
	if strings.Contains(string(p), w.text) {
		w.once.Do(w.hold)
	}
	return n, err
}

// TestALeaseLostBetweenTwoEvidenceCommandsRunsNoMoreOfThem: when the keeper finds
// the lease lost after the first of two commands ended, the second does not run
// and nothing is reported. The output stands still after the first command's
// last line until a heartbeat has failed, so that the keeper, which the runner
// starts when the command's supervision ends, has found the lease lost before the
// second command is due.
//
// Verifies: END-001
func TestALeaseLostBetweenTwoEvidenceCommandsRunsNoMoreOfThem(t *testing.T) {
	t.Parallel()
	second := filepath.Join(t.TempDir(), "second")
	f := judgeFixture(t, reviewWith(ran("test -f go.mod", 0, ""), ran("touch "+second, 0, "")))
	f.cfg.Output = &afterLine{text: "exited with status", hold: f.leaseLoser(t, leaseNotCurrent)}
	claimed, err := RunOne(t.Context(), f.cfg)
	if !claimed || err == nil || !strings.Contains(err.Error(), "the lease is not current") {
		t.Errorf("RunOne = %v, %v; want true and the heartbeat's error", claimed, err)
	}
	if exists(second) {
		t.Error("the runner ran the second command after it lost the lease")
	}
	if len(f.service.reports) != 0 {
		t.Errorf("the runner reported %v after it lost the lease", f.service.reports)
	}
}

// TestACancelDuringARerunKeepsNoOutput: the command that the cancel stops,
// sleep 60, ignores the request to stop, and the runner kills it when the grace
// period ends, which the test fires through the seam of timers.go instead of
// waiting out rerunGrace (decisions 0583 and 0586).
//
// A cancel while the runner runs an evidence command again ends the invocation
// cancelled with no structured output and no output files, and the blob store
// gets only the log. The cancel is sent once the log says that the command is
// running, so it arrives during the command and not between two.
//
// Verifies: END-005
func TestACancelDuringARerunKeepsNoOutput(t *testing.T) {
	t.Parallel()
	setFake(t, fakeAdapterFiles, "yes")
	f := judgeFixture(t, reviewWith(ran("sleep 60", 0, "")))
	f.cfg.Grace = rerunGrace
	f.cancelOnceLogged("runs the command `sleep 60` again")
	joinGrace := f.fireTheGraceWhenItStarts(t)
	report := f.runOne(t)
	joinGrace()
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED {
		t.Errorf("the outcome is %v, want cancelled; the log is\n%s", report.GetOutcome(), f.service.log())
	}
	if r := report.GetResult(); r.GetOutput() != "" || len(r.GetOutputFiles()) != 0 {
		t.Errorf("the result holds the output %q and the output files %v, want neither", r.GetOutput(), r.GetOutputFiles())
	}
	if stored := f.outputBlobs(report); len(stored) != 0 {
		t.Errorf("the runner stored %q besides the log, want nothing", stored)
	}
}

// failingEvidenceCheck returns the fixture of a judge whose run completes, and
// whose evidence check then fails: it is granted no pumi-quote, which would read
// the parser modules before the run, and its base commit is missing.
func failingEvidenceCheck(t *testing.T) *fixture {
	t.Helper()
	f := judgeFixture(t, reviewWith(fileQuote("go.mod", "1")))
	f.doc.Capabilities.Commands = []string{"test"}
	f.cfg.QuoteParsers = []QuoteParser{{Glob: "*.mod", Module: ".pumi/mod.wasm"}}
	f.doc.BaseCommit = absentCommit
	return f
}

// TestAFailedEvidenceCheckEndsAsAFailedRun: a judge whose evidence check fails
// the invocation ends failed as any failed agent run does: with no structured
// output, no output files, and the workspace's tree.
//
// Verifies: END-006
func TestAFailedEvidenceCheckEndsAsAFailedRun(t *testing.T) {
	t.Parallel()
	t.Run("the base commit is missing and the judge wrote an output file", func(t *testing.T) {
		t.Parallel()
		setFake(t, fakeAdapterFiles, "yes")
		f := failingEvidenceCheck(t)
		report := f.runOne(t)
		if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
			t.Errorf("the outcome is %v, want failed; the log is\n%s", report.GetOutcome(), f.service.log())
		}
		if r := report.GetResult(); r.GetOutput() != "" || len(r.GetOutputFiles()) != 0 {
			t.Errorf("the result holds the output %q and the output files %v, want neither", r.GetOutput(), r.GetOutputFiles())
		}
		if stored := f.outputBlobs(report); len(stored) != 0 {
			t.Errorf("the runner stored %q besides the log, want nothing", stored)
		}
	})
	t.Run("the judge changed a file within its write paths", func(t *testing.T) {
		t.Parallel()
		setFake(t, fakeAdapterWrites, "yes")
		f := failingEvidenceCheck(t)
		report := f.runOne(t)
		if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED {
			t.Errorf("the outcome is %v, want failed; the log is\n%s", report.GetOutcome(), f.service.log())
		}
		r := report.GetResult()
		if r.GetOutput() != "" {
			t.Errorf("the result holds the output %q, want none", r.GetOutput())
		}
		if got := f.changed(t, r.GetTree()); !slices.Equal(got, []string{experimentFile}) {
			t.Errorf("the result's tree changes %q, want %s", got, experimentFile)
		}
	})
}

// Verifies: EVD-003
func TestACancelReachesACommandThatEndsBeforeTheNextHeartbeat(t *testing.T) {
	t.Parallel()
	f := judgeFixture(t, reviewWith(ran("test -f go.mod", 0, "")))
	// No heartbeat is due for 10 s, so only the heartbeat at the start of
	// the rerun can carry the cancel.
	f.service.claim.LeaseTimeout = durationpb.New(30 * time.Second)
	f.service.leaseTimeout = 30 * time.Second
	f.service.cancelWhen = func() bool {
		checkouts, err := filepath.Glob(filepath.Join(f.cfg.WorkDir, "*", "evidence"))
		return err == nil && len(checkouts) > 0
	}
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED || report.GetResult().GetEvidenceCheck() != nil {
		t.Errorf("the outcome is %v with the check %v, want cancelled with none; the log is\n%s",
			report.GetOutcome(), report.GetResult().GetEvidenceCheck(), f.service.log())
	}
}

// Verifies: EVD-010
func TestTheRunnerKeepsTheLeaseWhileItResolvesTheQuotes(t *testing.T) {
	t.Parallel()
	// The quotes are resolved under the lease, as a rerun runs: a heartbeat
	// at the start carries the cancel that arrived since the last one, and
	// the check stops.
	f := judgeFixture(t, reviewWith(fileQuote("go.mod", "1")))
	f.service.claim.LeaseTimeout = durationpb.New(30 * time.Second)
	f.service.leaseTimeout = 30 * time.Second
	f.service.cancelWhen = func() bool {
		checkouts, err := filepath.Glob(filepath.Join(f.cfg.WorkDir, "*", "evidence"))
		return err == nil && len(checkouts) > 0
	}
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED || report.GetResult().GetEvidenceCheck() != nil {
		t.Errorf("the outcome is %v with the check %v, want cancelled with none; the log is\n%s",
			report.GetOutcome(), report.GetResult().GetEvidenceCheck(), f.service.log())
	}
}

// TestARerunKeepsTheLeaseThatEarlierHeartbeatsRenewed takes about two seconds,
// because the rule is a lease that ends in real time while a rerun sleeps; the
// times are the shortest that leave the fake adapter room to start under the
// load of the other tests (decisions 0583 and 0586).
//
// Verifies: EVD-003
func TestARerunKeepsTheLeaseThatEarlierHeartbeatsRenewed(t *testing.T) {
	t.Parallel()
	// The claim's lease of 1 s has ended when the last command runs again,
	// while the heartbeats during the first rerun renewed it for 3 s.
	marker := filepath.Join(t.TempDir(), "unreachable")
	f := judgeFixture(t, reviewWith(ran("sleep 2", 0, ""), ran("touch "+marker, 0, ""), ran("test -f go.mod", 0, "")))
	f.service.claim.LeaseTimeout = durationpb.New(time.Second)
	f.service.leaseTimeout = 3 * time.Second
	f.cfg.Service = &failingHeartbeats{fakeService: f.service, when: func() bool { return exists(marker) }, err: unreachable}
	checkProblems(t, checkOf(t, f))
}

// Verifies: ARB-004
func TestARerunsRecordedOutputHasItsCredentialsMasked(t *testing.T) {
	t.Parallel()
	check := checkOf(t, judgeFixture(t, caseWith(ran("printf %s "+testToken, 0, ""))))
	reruns := check.GetReruns()
	if len(reruns) != 1 {
		t.Fatalf("the reruns are %v, want one", reruns)
	}
	if got := reruns[0].GetOutput(); strings.Contains(got, testToken) || !strings.Contains(got, maskedCredential) {
		t.Errorf("the recorded output is %q, want the gateway token masked", got)
	}
}

// Verifies: EVD-011
func TestAQuoteThatDoesNotResolveKeepsNothingTheJudgeTyped(t *testing.T) {
	t.Parallel()
	typed := fileQuote("main.go", "nothing")
	typed.Quote.Text, typed.Quote.FirstLine, typed.Quote.LastLine, typed.Quote.Parser, typed.Quote.Blob = "func main", 3, 3, "go", "b"
	handoff := &harnessv1alpha1.Evidence{HandoffQuote: &harnessv1alpha1.Evidence_HandoffQuote{
		Unit: "nothing", Text: "typed", Part: harnessv1alpha1.Evidence_HandoffQuote_PART_BACKGROUND, SubNarrative: "s",
	}}
	f := judgeFixture(t, reviewWith(typed, handoff))
	f.doc.Handoff = &eventsv1alpha1.PlanAdded_Handoff{Document: "## Epic narrative\n\nUnits.\n", EpicNarrative: "Units."}
	var got workflowv1alpha1.PlanReviewOutput
	checkProblems(t, reportedOutput(t, f, &got), []string{"main.go", "nothing"}, []string{"the handoff document", "nothing"})
	// The log names each problem, so that a person reading it sees why.
	if want := `the evidence of the output does not hold: the quote of main.go "nothing"`; !strings.Contains(f.service.log(), want) {
		t.Errorf("the log does not hold %q; it is\n%s", want, f.service.log())
	}
	ev := got.GetPoints()[0].GetEvidence()
	if q := ev[0].GetQuote(); q.GetText() != "" || q.GetFirstLine() != 0 || q.GetLastLine() != 0 || q.GetParser() != "" || q.GetBlob() != "" || q.GetUnit() != "nothing" {
		t.Errorf("the reported quote is %v, want only its path and unit", q)
	}
	if q := ev[1].GetHandoffQuote(); q.GetText() != "" || q.GetPart() != harnessv1alpha1.Evidence_HandoffQuote_PART_UNSPECIFIED || q.GetSubNarrative() != "" || q.GetUnit() != "nothing" {
		t.Errorf("the reported handoff quote is %v, want only its unit", q)
	}
}

// TestACheckWithAJudgesOutputHasNoEvidenceCheck: only an agent run's output has
// its evidence checked, so a check whose program reports a judge's message has
// none, though its quote would not hold.
//
// Verifies: GRD-008
func TestACheckWithAJudgesOutputHasNoEvidenceCheck(t *testing.T) {
	t.Parallel()
	out := reviewWith(fileQuote("main.go", "nothing"))
	data, err := protojson.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := newCheckFixture(t, "judge")
	setFake(t, fakeAdapterOutput, string(data))
	f.doc.OutputMessage = string(out.ProtoReflect().Descriptor().FullName())
	report := f.runOne(t)
	if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED || report.GetResult().GetOutput() == "" {
		t.Fatalf("the outcome is %v with the output %q, want succeeded with an output; the runner's lines are\n%s",
			report.GetOutcome(), report.GetResult().GetOutput(), runnerLines(f.service.log()))
	}
	if check := report.GetResult().GetEvidenceCheck(); check != nil {
		t.Errorf("the check's result has the evidence check %v, want none", check)
	}
}

// TestAJudgeThatIsNoSideCountsACommandAndRecordsNoRerun: the evidence check of a
// judge that is not a side of an arbitration runs the command again and counts
// it, and records no rerun (arbitration ARB-004).
//
// Verifies: GRD-008
func TestAJudgeThatIsNoSideCountsACommandAndRecordsNoRerun(t *testing.T) {
	t.Parallel()
	f := judgeFixture(t, reviewWith(ran("test -f go.mod", 0, "")))
	check := checkOf(t, f)
	checkProblems(t, check)
	if check.GetCommands() != 1 || len(check.GetReruns()) != 0 {
		t.Errorf("the check counts %d commands and records the reruns %v, want 1 and none", check.GetCommands(), check.GetReruns())
	}
}

// TestAQuoteOfALabelledDoneWhenLineHoldsTheTextWithoutTheLabel: a handoff quote
// of the paragraph `Done when: the tests pass` holds `the tests pass`, which is
// what the sub-narrative's done-when part holds.
//
// Verifies: GRD-008
func TestAQuoteOfALabelledDoneWhenLineHoldsTheTextWithoutTheLabel(t *testing.T) {
	t.Parallel()
	f := judgeFixture(t, reviewWith(&harnessv1alpha1.Evidence{HandoffQuote: &harnessv1alpha1.Evidence_HandoffQuote{Unit: "E/Sub-narratives/One/2"}}))
	f.doc.Handoff = &eventsv1alpha1.PlanAdded_Handoff{
		Document:      "# E\n\n## Epic narrative\n\nE.\n\n## Background\n\nB.\n\n## Sub-narratives\n\n### One\n\nN.\n\nDone when: the tests pass\n",
		EpicNarrative: "E.", Background: "B.",
		SubNarratives: []*eventsv1alpha1.PlanAdded_SubNarrative{{Title: "One", Narrative: "N.", DoneWhen: "the tests pass"}},
	}
	var got workflowv1alpha1.PlanReviewOutput
	checkProblems(t, reportedOutput(t, f, &got))
	q := got.GetPoints()[0].GetEvidence()[0].GetHandoffQuote()
	if q.GetText() != "the tests pass" || q.GetPart() != harnessv1alpha1.Evidence_HandoffQuote_PART_DONE_WHEN || q.GetSubNarrative() != "One" {
		t.Errorf("the reported handoff quote is %v, want the text without its label, in the done-when part of One", q)
	}
}

// Verifies: GRD-008, QIX-005
func TestOnlyARunGrantedPumiQuoteHasIt(t *testing.T) {
	t.Parallel()
	t.Run("a run not granted it", func(t *testing.T) {
		t.Parallel()
		f := judgeFixture(t, reviewWith(ran("test -f go.mod", 0, "")))
		f.doc.Capabilities.Commands = []string{"test"}
		setFake(t, fakeAdapterQuote, "yes")
		report := f.runOne(t)
		if report.GetOutcome() == eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED || !strings.Contains(f.service.log(), `"pumi-quote": executable file not found`) {
			t.Errorf("the run's outcome is %v and its log\n%s\nwant pumi-quote not found", report.GetOutcome(), f.service.log())
		}
	})
	t.Run("a run granted it with no program", func(t *testing.T) {
		t.Parallel()
		f := judgeFixture(t, reviewWith(fileQuote("go.mod", "1")))
		f.cfg.QuoteProgram = ""
		report := f.runOne(t)
		if report.GetOutcome() != eventsv1alpha1.InvocationFinished_OUTCOME_FAILED || !strings.Contains(f.service.log(), "the runner has no pumi-quote program") {
			t.Errorf("the run's outcome is %v and its runner's lines\n%s\nwant a failure that says the runner has no pumi-quote program", report.GetOutcome(), runnerLines(f.service.log()))
		}
	})
}
