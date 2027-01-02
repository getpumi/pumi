// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"slices"
	"strings"
	"testing"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

const (
	limitsHeading = "## What this run may do\n"
	// closingWords is the end of every section on what a run may do.
	closingWords = "\nA refused command or write stops only that command or write, not your run. Go on with what you may do: run one command at a time, with paths relative to the root of the repository. Do not give up your work because of a refusal.\n"
	// askingWords is the paragraph that the section of a run that can stop to
	// ask has before its closing words (requirement ASK-002).
	askingWords = "\nIf the work needs a command that the list above does not hold, stop and list each such command in `commandRequests` of your output, " +
		"with the reason you need it and the task of the change's `tasks.md` that it serves, each as one simple command. A person answers your request. " +
		"After a yes you run again from the work you left, with the command for the rest of the plan; after a no you run again without it and with the person's reason.\n"
	// arbitratedWords is the paragraphs that the section of a run whose state
	// tries arbitrate on asked has before its closing words: an arbitration
	// answers a command within the ceiling, and how to ask for an exception
	// (requirements ASK-002 and EXC-002).
	arbitratedWords = "\nIf the work needs a command that the list above does not hold, stop and list each such command in `commandRequests` of your output, " +
		"with the reason you need it and the task of the change's `tasks.md` that it serves, each as one simple command. " +
		"An arbitration answers a command within the project's ceiling and a person any other. " +
		"After a yes you run again from the work you left, with the command for the rest of the plan; after a no you run again without it and with the reason.\n" +
		"\nIf the work needs to be let off a rule, such as deferring part of it, adding a dependency the project does not yet allow, " +
		"accepting a license, adding an agent identity or loosening a check, stop and ask in `exceptionRequest` of your output, " +
		"with the kind, the rule, the reason, the task of the change's `tasks.md` that it serves and the proof as points with evidence, " +
		"the deferred work for a deferral, and for any other kind each entry as a path at a protected path with the file's whole new content. " +
		"An arbitration decides the request, and a granted entry at a protected path also waits for a person. " +
		"Ask for commands and for an exception in separate runs. " +
		"After a yes you run again from the work you left, with the exception granted for this plan only; after a no you run again without it and with the reason, and you do not ask for it again.\n"
	// noCommands is what the section tells a run with neither the tool for
	// running commands nor the tool for reading files (requirement LIM-003).
	noCommands = "\nYou may run no commands, because you have no tool for running commands.\n"
	// readThroughAShell is what the section tells a run that reads files but
	// has no tool for running commands, because some harnesses, such as
	// Codex, read files only through a shell (requirement LIM-005).
	readThroughAShell = "\nYou have no tool for running commands. If you read files through a shell, run only commands that read, " +
		"such as `cat`, `sed -n`, `grep`, `ls`, `find`, `git show` and `git diff`, and no other command.\n"
	// emptyLimits is the section of a run whose capabilities are empty.
	emptyLimits = limitsHeading +
		"\nThe commands you may run:\n\n- none\n" +
		noCommands +
		"\nThe paths you may write:\n\n- none\n" +
		"\nThe tools you may use:\n\n- none\n" +
		"\nYour network access:\n\n- you may reach no network\n" +
		closingWords
	// quoteLimits is the section of a judge's run whose grant is empty: it may
	// run only form31-quote (quote-index QIX-005).
	quoteLimits = limitsHeading +
		"\nThe commands you may run:\n\n- `form31-quote index`\n- `form31-quote show`\n" +
		"\nA command is allowed when it begins with one of these entries. An entry that begins with NAME=value assignments allows a command only with exactly those assignments.\n" +
		"\nThe paths you may write:\n\n- none\n" +
		"\nThe tools you may use:\n\n- running the commands above\n- not using the web\n" +
		"\nYour network access:\n\n- you may reach no network\n" +
		closingWords
)

const (
	toolRead = harnessv1alpha1.Capabilities_TOOL_KIND_READ
	toolEdit = harnessv1alpha1.Capabilities_TOOL_KIND_EDIT
	toolRun  = harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS
)

// testCapabilities are base capabilities with every list.
func testCapabilities() *harnessv1alpha1.Capabilities {
	return &harnessv1alpha1.Capabilities{
		Commands:   []string{"make test", "GOWORK=off go vet"},
		WritePaths: []string{"internal/**", "go.mod"},
		Tools:      []harnessv1alpha1.Capabilities_ToolKind{toolRead, toolEdit, toolRun},
		Network: &harnessv1alpha1.Capabilities_Network{
			Access: harnessv1alpha1.Capabilities_Network_ACCESS_HOSTS,
			Hosts:  []string{"proxy.golang.org"},
		},
	}
}

// limitsOf returns the section on what the run may do of task, up to its end
// or the next section, and whether the task has it.
func limitsOf(task string) (string, bool) {
	// The section ends at the next heading, whichever it is.
	section, ok := sectionOf(task, strings.TrimSuffix(limitsHeading, "\n"))
	if !ok {
		return "", false
	}
	return limitsHeading + section, true
}

// Verifies: LIM-001
func TestEveryAgentStateOfTheFirstWorkflowGetsTheLimitsRightAfterTheProjectSection(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, testProject, treeFiles{"AGENTS.md": true})
	k.cfg.Base.Capabilities = testCapabilities()
	for name, inv := range agentStates(t, k.cfg.Workflow) {
		task := taskOf(t, mustRequest(t, r, name, inv))
		i, j := strings.Index(task, "## The project\n"), strings.Index(task, "\n"+limitsHeading)
		if i < 0 || j < i {
			t.Errorf("the task of %s has no section after the project section:\n%s", name, task)
			continue
		}
		between := task[i:j]
		if strings.Contains(between, "\n## ") {
			t.Errorf("the task of %s has a section between the project section and the limits:\n%s", name, between)
		}
	}
}

// Verifies: LIM-001
func TestACheckAndAnExternalActionGetOnlyTheirTaskText(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, testProject, treeFiles{"AGENTS.md": true})
	k.cfg.Base.Capabilities = testCapabilities()
	checkOtherTasks(t, r)
}

// Verifies: LIM-001
func TestTheRetryOfAStoppedRunHasTheLimitsAndEndsWithEarlierWork(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	k.cfg.Base.Capabilities = testCapabilities()
	r.stopped = &stoppedRun{
		invocation: "p1/1", tree: inputTree, state: "implementing",
		outcome: eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED,
	}
	task := taskOf(t, mustRequest(t, r, "implementing", k.states["implementing"].GetInvoke()))
	if _, ok := limitsOf(task); !ok {
		t.Fatalf("the retry's task has no section on what the run may do:\n%s", task)
	}
	if p := strings.Index(task, "## The project\n"); p < 0 || p > strings.Index(task, limitsHeading) {
		t.Errorf("the section is not after the project section:\n%s", task)
	}
	if got := task[strings.LastIndex(task, "\n## "):]; !strings.HasPrefix(got, "\n## Earlier work\n") {
		t.Errorf("the retry's task ends with %q, want the section on earlier work", got)
	}
}

// Verifies: LIM-002
func TestTheConfiguredCommandsPathsAndHostsAppearAsWrittenAndInOrder(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	k.cfg.Base.Capabilities = testCapabilities()
	// Planning keeps the commands of its capabilities; the implementing state
	// replaces them with the checks and the plan's commands (decision 0356).
	task := taskOf(t, mustRequest(t, r, "planning", k.states["planning"].GetInvoke()))
	got, _ := limitsOf(task)
	want := limitsHeading +
		"\nThe commands you may run:\n\n- `make test`\n- `GOWORK=off go vet`\n" +
		"\nA command is allowed when it begins with one of these entries. An entry that begins with NAME=value assignments allows a command only with exactly those assignments.\n" +
		"\nThe paths you may write:\n\n- `internal/**`\n- `go.mod`\n" +
		"\nThe tools you may use:\n\n- reading files\n- editing files\n- running the commands above\n- not using the web\n" +
		"\nYour network access:\n\n- you may reach your models\n- you may reach the host `proxy.golang.org`\n" +
		arbitratedWords + closingWords
	if got != want {
		t.Errorf("the section =\n%s\nwant\n%s", got, want)
	}
}

// Verifies: LIM-002
func TestTheSectionMatchesTheCapabilitiesOfTheRecordedDocument(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	k.cfg.Base.Capabilities = testCapabilities()
	for name, inv := range agentStates(t, k.cfg.Workflow) {
		req := mustRequest(t, r, name, inv)
		var data eventsv1alpha1.InvocationRequested
		if err := unpack(req, &data); err != nil {
			t.Fatal(err)
		}
		doc, err := events.Document(&data)
		if err != nil {
			t.Fatal(err)
		}
		section, ok := limitsOf(doc.GetInput().GetTask())
		if !ok {
			t.Fatalf("the task of %s has no section", name)
		}
		// A run of an arbitration cannot ask for commands, and a run whose state
		// tries arbitrate on asked is told that an arbitration decides.
		canAsk := !isArbitration(inv.GetOutputMessage()) && canAskIn(inv.GetOutputMessage())
		if want := limitsSection(doc.GetCapabilities(), doc.GetFixedPaths(), askMode{canAsk, canAsk && r.canArbitrate(name)}); section != want {
			t.Errorf("the section of %s =\n%s\nwant the one written from the recorded capabilities:\n%s", name, section, want)
		}
		want := slices.Concat(doc.GetCapabilities().GetCommands(), doc.GetCapabilities().GetWritePaths(), doc.GetCapabilities().GetNetwork().GetHosts())
		if entries := listedEntries(section); !slices.Equal(entries, want) {
			t.Errorf("the section of %s lists %v, want %v", name, entries, want)
		}
	}
}

// listedEntries returns the commands, write paths and hosts that section
// lists, in order.
func listedEntries(section string) []string {
	var entries []string
	for line := range strings.SplitSeq(section, "\n") {
		line = strings.TrimPrefix(line, "- you may reach the host ")
		if item, ok := strings.CutPrefix(strings.TrimPrefix(line, "- "), "`"); ok {
			entries = append(entries, strings.TrimSuffix(item, "`"))
		}
	}
	return entries
}

// Verifies: LIM-002
func TestThePathsFixedByPlanReviewAppearOnlyAfterIt(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	k.cfg.Base.Capabilities = testCapabilities()
	fixedText := "Plan review has fixed these paths, which you may not write, even where the paths above cover them:\n\n- `openspec/changes/p1/specs/**`\n"
	task := taskOf(t, mustRequest(t, r, "planning", k.states["planning"].GetInvoke()))
	if strings.Contains(task, "Plan review has fixed") || strings.Contains(task, "specs/**") {
		t.Errorf("the task before plan review names fixed paths:\n%s", task)
	}
	r.reviewed = true
	task = taskOf(t, mustRequest(t, r, "implementing", k.states["implementing"].GetInvoke()))
	section, _ := limitsOf(task)
	if !strings.Contains(section, fixedText) {
		t.Errorf("the section after plan review lacks the fixed paths:\n%s", section)
	}
}

// Verifies: LIM-003
func TestTheSectionSaysTheRuleOfTheEntries(t *testing.T) {
	t.Parallel()
	rule := "A command is allowed when it begins with one of these entries. An entry that begins with NAME=value assignments allows a command only with exactly those assignments."
	with := limitsSection(&harnessv1alpha1.Capabilities{
		Commands: []string{"go test"}, Tools: []harnessv1alpha1.Capabilities_ToolKind{toolRun},
	}, nil, askMode{})
	if !strings.Contains(with, rule) {
		t.Errorf("the section with a command and the tool does not say the rule:\n%s", with)
	}
}

// Verifies: LIM-003
func TestTheSectionNamesEachKindOfTool(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		tools []harnessv1alpha1.Capabilities_ToolKind
		want  string
	}{
		{[]harnessv1alpha1.Capabilities_ToolKind{toolRead, toolEdit, toolRun}, "- reading files\n- editing files\n- running the commands above\n- not using the web\n"},
		{[]harnessv1alpha1.Capabilities_ToolKind{toolRead, harnessv1alpha1.Capabilities_TOOL_KIND_WEB}, "- reading files\n- using the web\n"},
	} {
		got := limitsSection(&harnessv1alpha1.Capabilities{Tools: c.tools}, nil, askMode{})
		if !strings.Contains(got, "The tools you may use:\n\n"+c.want) {
			t.Errorf("the section for the tools %v =\n%s\nwant the tools %q", c.tools, got, c.want)
		}
	}
}

// Verifies: LIM-003
func TestTheSectionSaysEachKindOfNetworkAccess(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		network *harnessv1alpha1.Capabilities_Network
		want    string
	}{
		{nil, "- you may reach no network\n"},
		{&harnessv1alpha1.Capabilities_Network{Access: harnessv1alpha1.Capabilities_Network_ACCESS_NONE}, "- you may reach no network\n"},
		{&harnessv1alpha1.Capabilities_Network{Access: harnessv1alpha1.Capabilities_Network_ACCESS_GATEWAY}, "- you may reach only your models\n"},
		{&harnessv1alpha1.Capabilities_Network{Access: harnessv1alpha1.Capabilities_Network_ACCESS_HOSTS, Hosts: []string{"a.example", "b.example"}},
			"- you may reach your models\n- you may reach the host `a.example`\n- you may reach the host `b.example`\n"},
	} {
		got := limitsSection(&harnessv1alpha1.Capabilities{Network: c.network}, nil, askMode{})
		if !strings.Contains(got, "Your network access:\n\n"+c.want) {
			t.Errorf("the section for the network %v =\n%s\nwant %q", c.network, got, c.want)
		}
	}
}

// Verifies: LIM-003
func TestTheSectionSaysNoneForEachEmptyList(t *testing.T) {
	t.Parallel()
	if got := limitsSection(&harnessv1alpha1.Capabilities{}, nil, askMode{}); got != emptyLimits {
		t.Errorf("the section for empty capabilities =\n%s\nwant\n%s", got, emptyLimits)
	}
	if got := limitsSection(nil, nil, askMode{}); got != emptyLimits {
		t.Errorf("the section for no capabilities =\n%s\nwant\n%s", got, emptyLimits)
	}
}

// Verifies: LIM-003
func TestCommandsWithoutTheToolToRunThemAreNotListed(t *testing.T) {
	t.Parallel()
	got := limitsSection(&harnessv1alpha1.Capabilities{
		Commands: []string{"make test"}, Tools: []harnessv1alpha1.Capabilities_ToolKind{toolRead, toolEdit},
	}, nil, askMode{})
	for _, want := range []string{"The commands you may run:\n\n- none\n", readThroughAShell} {
		if !strings.Contains(got, want) {
			t.Errorf("the section does not hold %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "make test") || strings.Contains(got, "A command is allowed") {
		t.Errorf("the section lists a command or the rule of the entries without the tool:\n%s", got)
	}
}

// Verifies: LIM-005
func TestARunThatReadsButRunsNoCommandsMayReadThroughAShell(t *testing.T) {
	t.Parallel()
	readOnly := limitsSection(&harnessv1alpha1.Capabilities{
		Tools: []harnessv1alpha1.Capabilities_ToolKind{toolRead},
	}, nil, askMode{})
	if !strings.Contains(readOnly, readThroughAShell) || strings.Contains(readOnly, noCommands) {
		t.Errorf("the section of a run that only reads does not let it read through a shell:\n%s", readOnly)
	}
	noRead := limitsSection(&harnessv1alpha1.Capabilities{
		Tools: []harnessv1alpha1.Capabilities_ToolKind{toolEdit},
	}, nil, askMode{})
	if !strings.Contains(noRead, noCommands) || strings.Contains(noRead, readThroughAShell) {
		t.Errorf("the section of a run that does not read lets it read through a shell:\n%s", noRead)
	}
	runs := limitsSection(testCapabilities(), nil, askMode{})
	if strings.Contains(runs, readThroughAShell) || strings.Contains(runs, noCommands) {
		t.Errorf("the section of a run that runs commands speaks of having no tool for them:\n%s", runs)
	}
}

// Verifies: LIM-004
func TestTheSectionEndsByTellingTheAgentARefusalStopsOnlyWhatWasRefused(t *testing.T) {
	t.Parallel()
	k, r := firstWorkflowKernel(t, Project{}, treeFiles{})
	k.cfg.Base.Capabilities = testCapabilities()
	for name, inv := range agentStates(t, k.cfg.Workflow) {
		section, ok := limitsOf(taskOf(t, mustRequest(t, r, name, inv)))
		if !ok || !strings.HasSuffix(section, closingWords) {
			t.Errorf("the section of %s does not end with the closing words:\n%s", name, section)
		}
	}
}
