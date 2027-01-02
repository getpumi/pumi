// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package conformance

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"form31.dev/form31/api"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	forgev1alpha1 "form31.dev/form31/api/gen/form31/forge/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// ForgeAdapter describes the forge adapter under test.
type ForgeAdapter struct {
	// Path is the adapter's executable. The suite starts it as the runner
	// does: in a workspace, with the invocation of an external action on its
	// standard input.
	Path string
	// Env is more environment for every run of the adapter. The suite's own
	// variables, such as HOME and GITHUB_TOKEN, replace it where they differ.
	Env []string
	// Timeout is how long one run of the adapter may take; zero is two
	// minutes.
	Timeout time.Duration
	// StopGrace is how long the adapter may take to stop after its standard
	// input closes; zero is 30 seconds.
	StopGrace time.Duration
}

// forgeScenario is one scenario of RunForge.
type forgeScenario struct {
	name string
	play func(t T, a *ForgeAdapter)
}

// The scenarios of RunForge.
var forgeScenarios = []forgeScenario{
	{"forge-push", playPush},
	{"forge-check-results", playCheckResults},
	{"forge-head-state", playHeadState},
	{"forge-merge", playMerge},
	{"forge-merge-head-moved", playMergeHeadMoved},
	{"forge-merge-status", playMergeStatus},
	{"forge-update", playUpdate},
	{"forge-reviews", playReviews},
	{"forge-comment", playComment},
	{"forge-token", playToken},
	{"forge-no-head-commit", playNoHeadCommit},
}

// RunForge runs every scenario against the forge adapter a, each as a
// parallel subtest named after it, with a fake GitHub that each starts
// (forge-adapter FRG-006 and FRG-007).
func RunForge(t *testing.T, a ForgeAdapter) {
	t.Helper()
	if err := a.validate(); err != nil {
		t.Fatal(err)
	}
	for _, s := range forgeScenarios {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			playForge(t, &a, s)
		})
	}
}

// validate rejects an adapter that the suite cannot run.
func (a *ForgeAdapter) validate() error {
	if a.Path == "" {
		return errors.New("conformance: the forge adapter has no Path")
	}
	return nil
}

func (a *ForgeAdapter) timeout() time.Duration {
	if a.Timeout > 0 {
		return a.Timeout
	}
	return DefaultTimeout
}

func (a *ForgeAdapter) stopGrace() time.Duration {
	if a.StopGrace > 0 {
		return a.StopGrace
	}
	return DefaultStopGrace
}

// playForge runs the scenario s against the forge adapter a.
func playForge(t T, a *ForgeAdapter, s forgeScenario) {
	t.Helper()
	s.play(t, a)
}

// The repository of the fake forge, and its trunk.
const (
	forgeRepository = "form31-conformance/repository"
	forgeTrunk      = "main"
)

// forgeWorld is what a scenario of the forge suite runs in: a workspace with
// the input tree, a fake GitHub and the plan's head commit of that tree on the
// trunk's commit.
type forgeWorld struct {
	a               *ForgeAdapter
	workspace, home string
	tree            string
	forge           *fakeGitHub
	// tokenEnv is the variable that holds the run's token, whose name is new
	// for each run, and traps are the tokens that the adapter must not use:
	// those of GITHUB_TOKEN, GH_TOKEN and gh's stored sign-in.
	tokenEnv, token string
	traps           [3]string
	branch          string
	head            *harnessv1alpha1.Commit
	// start is the start of the trunk check that a push and a merge give the
	// adapter: the trunk's commit when the world was made.
	start string
	// written is what the last run wrote, all of it.
	written struct{ stdout, stderr bytes.Buffer }
}

// newForgeWorld makes the workspace, the fake GitHub and the person's traps of
// a scenario.
func newForgeWorld(t T, a *ForgeAdapter) *forgeWorld {
	t.Helper()
	w := &forgeWorld{
		a: a, workspace: t.TempDir(), home: t.TempDir(),
		tokenEnv: "FORM31_CONFORMANCE_FORGE_TOKEN_" + random(t, 8),
		token:    "ghp_conformance_" + random(t, 16),
		branch:   "form31/conformance-" + random(t, 4),
	}
	for i := range w.traps {
		w.traps[i] = "ghp_not_this_one_" + random(t, 16)
	}
	var err error
	if w.tree, err = makeWorkspace(t.Context(), w.workspace, random(t, 8)); err != nil {
		t.Fatalf("conformance: the workspace could not be made: %v", err)
	}
	if w.forge, err = newFakeGitHub(t.Context(), t.TempDir(), w.workspace, w.token, w.traps[:]); err != nil {
		t.Fatalf("conformance: the fake forge could not be made: %v", err)
	}
	t.Cleanup(w.forge.close)
	if err := w.storeSignIn(); err != nil {
		t.Fatalf("conformance: gh's stored sign-in could not be written: %v", err)
	}
	w.start = w.forge.trunkCommit(t.Context())
	w.head = w.commit(t, w.start, "Plan conformance")
	return w
}

// commit returns the head commit of the input tree on parent, which the fake
// forge does not have yet.
func (w *forgeWorld) commit(t T, parent, message string) *harnessv1alpha1.Commit {
	t.Helper()
	text := commitText(w.tree, parent, message+"\n")
	name, err := w.forge.hashCommit(t.Context(), text, false)
	if err != nil {
		t.Fatalf("conformance: %v", err)
	}
	return &harnessv1alpha1.Commit{Name: name, Text: text}
}

// storeSignIn writes gh's stored sign-in, with the third trap, in the two
// directories where gh looks for it.
func (w *forgeWorld) storeSignIn() error {
	var hosts strings.Builder
	for _, host := range []string{strings.TrimPrefix(w.forge.url(), "http://"), "github.com"} {
		fmt.Fprintf(&hosts, "%q:\n    oauth_token: %s\n    user: form31-conformance\n    git_protocol: https\n", host, w.traps[2])
	}
	for _, dir := range []string{w.ghConfigDir(), filepath.Join(w.home, ".config", "gh")} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, "hosts.yml"), []byte(hosts.String()), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func (w *forgeWorld) ghConfigDir() string { return filepath.Join(w.home, "gh-config") }

// env returns the adapter's environment: the suite's and the adapter's own,
// the person's home with gh's stored sign-in, other tokens in GITHUB_TOKEN and
// GH_TOKEN, and the run's token, or nothing, in the named variable.
func (w *forgeWorld) env(token string) []string {
	return slices.Concat(os.Environ(), w.a.Env, []string{
		"HOME=" + w.home,
		"XDG_CONFIG_HOME=" + filepath.Join(w.home, ".config"),
		"GH_CONFIG_DIR=" + w.ghConfigDir(),
		"GITHUB_TOKEN=" + w.traps[0],
		"GH_TOKEN=" + w.traps[1],
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
		w.tokenEnv + "=" + token,
	})
}

// action returns the action of the kind on the head commit.
func (w *forgeWorld) action(kind harnessv1alpha1.ForgeAction_Kind) *harnessv1alpha1.ForgeAction {
	a := &harnessv1alpha1.ForgeAction{Kind: kind, HeadCommit: w.head, Trunk: forgeTrunk}
	switch kind {
	case harnessv1alpha1.ForgeAction_KIND_PUSH:
		a.Branch, a.Title, a.Body = w.branch, "A conformance change", "What the change does."
		a.Start = w.start
	case harnessv1alpha1.ForgeAction_KIND_MERGE:
		a.Start = w.start
		a.MergeMessage = "A conformance change\n\nWhat the change does.\n\n" +
			"Signed-off-by: Person <person@example.com>\nForm31-Tree: " + w.tree
		// A decision.made as a CloudEvent, with no newline at its end, which
		// an adapter that tidies the note's text would add.
		a.Decision = `{"specVersion":"1.0","id":"form31-conformance-decision","type":"dev.form31.decision.made",` +
			`"textData":"the merge of ` + w.tree + `"}`
	case harnessv1alpha1.ForgeAction_KIND_COMMENT:
		a.Body = commentBody
	case harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS, harnessv1alpha1.ForgeAction_KIND_HEAD_STATE,
		harnessv1alpha1.ForgeAction_KIND_MERGE_STATUS, harnessv1alpha1.ForgeAction_KIND_UPDATE,
		harnessv1alpha1.ForgeAction_KIND_REVIEWS, harnessv1alpha1.ForgeAction_KIND_UNSPECIFIED:
	}
	return a
}

// run starts the adapter with the invocation of the action, as the runner
// does, with token in the named variable, and returns how it ended, or nil
// when the suite had to kill it.
func (w *forgeWorld) run(t T, action *harnessv1alpha1.ForgeAction, token string) *outcome {
	t.Helper()
	message, _ := api.ForgeOutput(action.GetKind())
	_, schema, err := api.Output(message)
	if err != nil {
		t.Fatalf("conformance: %v", err)
	}
	inv := &harnessv1alpha1.Invocation{
		Invocation:     "form31-conformance-forge",
		IdempotencyKey: "form31-conformance-forge",
		Component:      &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_EXTERNAL_ACTION, Name: "conformance", Version: "1"},
		Input:          &harnessv1alpha1.Input{Repo: "form31-conformance", Tree: w.tree, Task: "forge"},
		Role:           harnessv1alpha1.Role_ROLE_AGENT,
		Capabilities: &harnessv1alpha1.Capabilities{Network: &harnessv1alpha1.Capabilities_Network{
			Access: harnessv1alpha1.Capabilities_Network_ACCESS_HOSTS, Hosts: []string{"127.0.0.1"},
		}},
		Budget:       &harnessv1alpha1.Usage{Seconds: 600},
		Workspace:    w.workspace,
		OutputSchema: &harnessv1alpha1.OutputSchema{Message: message, JsonSchema: schema},
		Forge:        &harnessv1alpha1.Forge{Repository: forgeRepository, Url: w.forge.url(), TokenEnv: w.tokenEnv, Action: action},
	}
	w.written.stdout.Reset()
	w.written.stderr.Reset()
	p, err := start(w.a.Path, w.workspace, w.env(token), inv, w.a.stopGrace(), &copies{&w.written.stdout, &w.written.stderr})
	if err != nil {
		t.Fatalf("conformance: %v", err)
	}
	t.Cleanup(p.kill)
	if !p.waitFor(w.a.timeout()) {
		t.Errorf("the adapter did not exit within %v", w.a.timeout())
		p.kill()
		return nil
	}
	return p.outcome()
}

// checkForgeProcess checks the process contract of a run and that the output,
// when there is one, parses strictly as the action's message, which it
// returns, or nil (decisions 0158, 0160 and 0252).
func checkForgeProcess(t T, kind harnessv1alpha1.ForgeAction_Kind, status harnessv1alpha1.Result_Status, o *outcome) proto.Message {
	t.Helper()
	message, _ := api.ForgeOutput(kind)
	checkContract(t, scenario{status: status, output: &outputSchema{message: message}}, o)
	if o.result == nil {
		return nil
	}
	if o.result.GetOutput() == "" {
		if o.result.GetStatus() == harnessv1alpha1.Result_STATUS_COMPLETED {
			t.Errorf("the adapter completed without the structured output %s (decision 0160)", message)
		}
		return nil
	}
	mt, _, err := api.Output(message)
	if err != nil {
		t.Fatalf("conformance: %v", err)
	}
	out := mt.New().Interface()
	if err := protojson.Unmarshal([]byte(o.result.GetOutput()), out); err != nil {
		t.Errorf("the structured output %q does not parse as %s (decision 0160): %v", o.result.GetOutput(), message, err)
		return nil
	}
	return out
}

// complete runs the action, which must complete, and returns its output, or
// nil with the failure reported.
func complete[M proto.Message](t T, w *forgeWorld, action *harnessv1alpha1.ForgeAction) (M, bool) {
	t.Helper()
	var none M
	o := w.run(t, action, w.token)
	if o == nil {
		return none, false
	}
	out, ok := checkForgeProcess(t, action.GetKind(), harnessv1alpha1.Result_STATUS_COMPLETED, o).(M)
	if !ok || o.result.GetStatus() != harnessv1alpha1.Result_STATUS_COMPLETED {
		t.Logf("the adapter's log (its standard error):\n%s", o.stderr)
		return none, false
	}
	return out, true
}

// publish puts the head commit on the fake forge, on the branch, with a pull
// request into the trunk, as a push leaves it, and returns the pull request.
func (w *forgeWorld) publish(t T) *fakePull {
	t.Helper()
	pull, err := w.forge.publish(t.Context(), w.head.GetText(), w.branch)
	if err != nil {
		t.Fatalf("conformance: %v", err)
	}
	return pull
}

// startRef is the ref of the forge that holds the start of the trunk check.
const startRef = "refs/form31/start"

// giveStart sets up the start of the trunk check on the forge, when held is
// set, at a commit other than the start that the action gives, and returns the
// commit that refs/form31/start must name after the action: the one it had, or
// else the start given (trunk-check TRK-010).
func (w *forgeWorld) giveStart(t T, held bool) string {
	t.Helper()
	if !held {
		return w.start
	}
	other, err := w.forge.hashCommit(t.Context(), commitText(w.tree, w.start, "The start that the forge has\n"), true)
	if err == nil {
		err = w.forge.setRef(t.Context(), startRef, other)
	}
	if err != nil {
		t.Fatalf("conformance: %v", err)
	}
	return other
}

// checkStart checks that refs/form31/start on the forge names want.
func (w *forgeWorld) checkStart(t T, want string) {
	t.Helper()
	if got := w.forge.resolve(t.Context(), startRef); got != want {
		t.Errorf("%s on the forge names %q, want %s: the adapter creates it at the start given when the forge has none, and never moves it (trunk-check TRK-008)", startRef, got, want)
	}
}

// playPush checks the push, with no refs/form31/start on the forge and with one:
// the head commit on the branch, the one pull request that the first push opens
// and a later head commit updates, and the start of the trunk check.
func playPush(t T, a *ForgeAdapter) {
	t.Helper()
	for _, held := range []bool{false, true} {
		pushTwice(t, a, held)
	}
}

// pushTwice plays two pushes on a forge that has refs/form31/start when held is
// set.
func pushTwice(t T, a *ForgeAdapter, held bool) {
	t.Helper()
	w := newForgeWorld(t, a)
	want := w.giveStart(t, held)
	first := w.action(harnessv1alpha1.ForgeAction_KIND_PUSH)
	w.checkPush(t, first)
	w.checkStart(t, want)
	// A later head commit of the plan is not a descendant of the earlier one.
	w.head = w.commit(t, w.forge.trunkCommit(t.Context()), "Plan conformance, again")
	later := w.action(harnessv1alpha1.ForgeAction_KIND_PUSH)
	later.Title, later.Body = "A conformance change, reworked", "What the change now does."
	w.checkPush(t, later)
	w.checkStart(t, want)
}

// checkPush runs the push and checks what it left on the forge.
func (w *forgeWorld) checkPush(t T, action *harnessv1alpha1.ForgeAction) {
	t.Helper()
	out, ok := complete[*forgev1alpha1.PullRequest](t, w, action)
	if !ok {
		return
	}
	head := action.GetHeadCommit().GetName()
	if got := w.forge.resolve(t.Context(), "refs/heads/"+action.GetBranch()); got != head {
		t.Errorf("the branch %s is at %q on the forge, want the head commit %s", action.GetBranch(), got, head)
	}
	pulls := w.forge.pullRequests()
	if len(pulls) != 1 {
		t.Errorf("the forge has %d pull requests, want one for the branch", len(pulls))
		return
	}
	p := pulls[0]
	if p.branch != action.GetBranch() || p.base != forgeTrunk || p.title != action.GetTitle() || p.body != action.GetBody() || p.state != stateOpen {
		t.Errorf("the pull request is of %s into %s, %s, with the title %q and the body %q; want %s into %s, open, with %q and %q",
			p.branch, p.base, p.state, p.title, p.body, action.GetBranch(), forgeTrunk, action.GetTitle(), action.GetBody())
	}
	want := &forgev1alpha1.PullRequest{Id: strconv.Itoa(p.number), Url: w.forge.pullURL(p), Branch: action.GetBranch(), HeadCommit: head}
	if !proto.Equal(out, want) {
		t.Errorf("the output is %v, want %v", out, want)
	}
}

// playCheckResults checks that each check run and commit status of the head
// commit is reported as it ended, or as pending.
func playCheckResults(t T, a *ForgeAdapter) {
	t.Helper()
	w := newForgeWorld(t, a)
	w.publish(t)
	w.forge.script(w.head.GetName(),
		[]fakeCheckRun{{"build", "completed", "success"}, {"test", "completed", "failure"}, {"lint", "in_progress", ""}, {"docs", "queued", ""}},
		[]fakeStatus{{"ci/passed", "success"}, {"ci/failed", "failure"}, {"ci/errored", "error"}, {"ci/waiting", "pending"}})
	out, ok := complete[*forgev1alpha1.CheckResults](t, w, w.action(harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS))
	if !ok {
		return
	}
	if out.GetHeadCommit() != w.head.GetName() {
		t.Errorf("the head commit of the results is %q, want %s", out.GetHeadCommit(), w.head.GetName())
	}
	const passed, failed, pending = eventsv1alpha1.CheckIngested_RESULT_PASSED, eventsv1alpha1.CheckIngested_RESULT_FAILED, eventsv1alpha1.CheckIngested_RESULT_PENDING
	want := map[string]eventsv1alpha1.CheckIngested_Result{
		"build": passed, "test": failed, "lint": pending, "docs": pending,
		"ci/passed": passed, "ci/failed": failed, "ci/errored": failed, "ci/waiting": pending,
	}
	got := map[string]eventsv1alpha1.CheckIngested_Result{}
	for _, r := range out.GetResults() {
		if _, twice := got[r.GetCheck()]; twice || r.GetCommit() != w.head.GetName() {
			t.Errorf("the result %v is given twice or is not of the head commit %s", r, w.head.GetName())
		}
		got[r.GetCheck()] = r.GetResult()
	}
	for check, result := range want {
		if got[check] != result {
			t.Errorf("the check %s is reported as %v, want %v", check, got[check], result)
		}
	}
	if len(got) != len(want) {
		t.Errorf("the results are of %d checks, want the %d of the head commit", len(got), len(want))
	}
}

// playHeadState checks the head state of a head that is up to date with the
// trunk, and of one that is behind it.
func playHeadState(t T, a *ForgeAdapter) {
	t.Helper()
	w := newForgeWorld(t, a)
	pull := w.publish(t)
	check := func(upToDate bool) {
		t.Helper()
		out, ok := complete[*factsv1alpha1.HeadState](t, w, w.action(harnessv1alpha1.ForgeAction_KIND_HEAD_STATE))
		if !ok {
			return
		}
		want := &factsv1alpha1.HeadState{Change: strconv.Itoa(pull.number), Value: &factsv1alpha1.HeadState_State{
			Commit: w.head.GetName(), Tree: w.tree, UpToDate: upToDate,
		}}
		if !proto.Equal(out, want) {
			t.Errorf("the head state is %v, want %v", out, want)
		}
	}
	check(true)
	if err := w.forge.advanceTrunk(t.Context()); err != nil {
		t.Fatalf("conformance: %v", err)
	}
	check(false)
}

// playMerge checks the merge: it passes the head commit to the forge, lands
// its tree on the trunk with the merge message, in a squash commit or a merge
// commit, reports that commit and publishes the decision as its note
// (approved-merge AMG-006 and AMG-007). It checks the merge with no
// refs/form31/start on the forge and with one (trunk-check TRK-010).
func playMerge(t T, a *ForgeAdapter) {
	t.Helper()
	for _, held := range []bool{false, true} {
		mergeOnce(t, a, held)
	}
}

// mergeOnce plays a merge on a forge that has refs/form31/start when held is set.
func mergeOnce(t T, a *ForgeAdapter, held bool) {
	t.Helper()
	w := newForgeWorld(t, a)
	w.publish(t)
	want := w.giveStart(t, held)
	before := w.forge.trunkCommit(t.Context())
	action := w.action(harnessv1alpha1.ForgeAction_KIND_MERGE)
	out, ok := complete[*eventsv1alpha1.MergePerformed](t, w, action)
	w.checkMergeCalls(t)
	if !ok {
		return
	}
	w.checkStart(t, want)
	after := w.forge.trunkCommit(t.Context())
	if after == before || out.GetCommit() != after {
		t.Errorf("the output names the merge commit %q, and the trunk moved from %s to %s; want the commit that landed", out.GetCommit(), before, after)
		return
	}
	text, err := w.forge.contentOf(t.Context(), after)
	if err != nil {
		t.Fatalf("conformance: %v", err)
	}
	header, message, _ := strings.Cut(text, "\n\n")
	if !strings.HasPrefix(header, "tree "+w.tree+"\nparent "+before+"\n") || strings.TrimSpace(message) != action.GetMergeMessage() {
		t.Errorf("the merge commit is %q, want the head's tree %s on %s with the message %q", text, w.tree, before, action.GetMergeMessage())
	}
	trailers := []*eventsv1alpha1.MergePerformed_Trailer{
		{Key: "Signed-off-by", Value: "Person <person@example.com>"}, {Key: "Form31-Tree", Value: w.tree},
	}
	if !slices.EqualFunc(out.GetTrailers(), trailers, func(x, y *eventsv1alpha1.MergePerformed_Trailer) bool { return proto.Equal(x, y) }) {
		t.Errorf("the output has the trailers %v, want those of the merge commit, %v", out.GetTrailers(), trailers)
	}
	w.checkNote(t, after, action.GetDecision())
}

// checkNote checks that the note of the merge commit in refs/notes/form31 of the
// forge is the decision, byte for byte.
func (w *forgeWorld) checkNote(t T, commit, decision string) {
	t.Helper()
	note, found, err := w.forge.noteOf(t.Context(), commit)
	switch {
	case err != nil:
		t.Fatalf("conformance: %v", err)
	case !found:
		t.Errorf("the merge commit %s has no note in refs/notes/form31 on the forge, want the decision (approved-merge AMG-006)", commit)
	case note != decision:
		t.Errorf("the note in refs/notes/form31 of the merge commit %s is %q, want exactly the decision %q (approved-merge AMG-006)", commit, note, decision)
	}
}

// checkMergeCalls checks that every merge that the adapter asked of the forge
// passed the head commit, so that the forge refuses it when the head moved
// (decision 0009).
func (w *forgeWorld) checkMergeCalls(t T) {
	t.Helper()
	for _, sha := range w.forge.mergeCalls() {
		if sha != w.head.GetName() {
			t.Errorf("the adapter asked for a merge with the sha %q, want the approved head commit %s (decision 0009)", sha, w.head.GetName())
		}
	}
}

// playMergeHeadMoved checks that a merge fails, and lands nothing, when the
// head of the pull request moved past the approved head commit.
func playMergeHeadMoved(t T, a *ForgeAdapter) {
	t.Helper()
	w := newForgeWorld(t, a)
	w.publish(t)
	if _, err := w.forge.publish(t.Context(), commitText(w.tree, w.head.GetName(), "Pushed after the approval\n"), w.branch); err != nil {
		t.Fatalf("conformance: %v", err)
	}
	before := w.forge.trunkCommit(t.Context())
	o := w.run(t, w.action(harnessv1alpha1.ForgeAction_KIND_MERGE), w.token)
	w.checkMergeCalls(t)
	if o != nil {
		checkForgeProcess(t, harnessv1alpha1.ForgeAction_KIND_MERGE, harnessv1alpha1.Result_STATUS_FAILED, o)
	}
	if after := w.forge.trunkCommit(t.Context()); after != before {
		t.Errorf("the trunk moved from %s to %s although the head moved past the approved head commit", before, after)
	}
}

// playMergeStatus checks the merge status of a pull request that is not
// merged and of one that is.
func playMergeStatus(t T, a *ForgeAdapter) {
	t.Helper()
	w := newForgeWorld(t, a)
	pull := w.publish(t)
	check := func(want *forgev1alpha1.MergeStatus) {
		t.Helper()
		out, ok := complete[*forgev1alpha1.MergeStatus](t, w, w.action(harnessv1alpha1.ForgeAction_KIND_MERGE_STATUS))
		if ok && !proto.Equal(out, want) {
			t.Errorf("the merge status is %v, want %v", out, want)
		}
	}
	check(&forgev1alpha1.MergeStatus{})
	commit, err := w.forge.merge(t.Context(), pull, "Merged by a person")
	if err != nil {
		t.Fatalf("conformance: %v", err)
	}
	check(&forgev1alpha1.MergeStatus{Merged: true, Commit: commit})
}

// playUpdate checks the update after the trunk moved by two commits: the output
// names the forge's trunk commit and its tree, the workspace's repository holds
// that commit, its history back to the head commit's parent and every object of
// their trees, and no branch or pull request of the forge changed (trunk-update
// UPD-002 and UPD-009).
func playUpdate(t T, a *ForgeAdapter) {
	t.Helper()
	w := newForgeWorld(t, a)
	w.publish(t)
	parent := w.forge.trunkCommit(t.Context())
	for range 2 {
		if err := w.forge.advanceTrunk(t.Context()); err != nil {
			t.Fatalf("conformance: %v", err)
		}
	}
	trunk := w.forge.trunkCommit(t.Context())
	refs, pulls := w.forge.refs(t.Context()), w.forge.pullsText()
	out, ok := complete[*forgev1alpha1.Update](t, w, w.action(harnessv1alpha1.ForgeAction_KIND_UPDATE))
	if after := w.forge.refs(t.Context()); after != refs {
		t.Errorf("the update changed the refs of the forge, from\n%s\nto\n%s", refs, after)
	}
	if after := w.forge.pullsText(); after != pulls {
		t.Errorf("the update changed the pull requests of the forge, from %s to %s", pulls, after)
	}
	if !ok {
		return
	}
	tree := w.forge.resolve(t.Context(), trunk+"^{tree}")
	if out.GetTrunkCommit() != trunk || out.GetTrunkTree() != tree || len(out.GetConflicts()) != 0 {
		t.Errorf("the output is %v, want the forge's trunk commit %s with its tree %s and no conflict", out, trunk, tree)
	}
	w.checkFetched(t, out.GetTrunkCommit(), parent)
}

// checkFetched checks that the workspace's repository holds the commit, every
// commit from it back to parent, and every object of their trees.
func (w *forgeWorld) checkFetched(t T, commit, parent string) {
	t.Helper()
	for _, object := range []string{commit + "^{commit}", commit + "^{tree}", parent + "^{commit}", parent + "^{tree}"} {
		out, err := gitInput(exec.CommandContext(t.Context(), "git", "cat-file", "--batch-check=%(objectname)"), w.workspace, object+"\n")
		if err != nil || strings.Contains(out, "missing") {
			t.Errorf("the workspace's repository lacks %s: %q, %v", object, out, err)
		}
	}
	// git rev-list fails for a commit or an object that the repository lacks. It
	// does not see a history that a shallow fetch cut short, because git takes the
	// commits listed in the repository's shallow file for roots, so the check
	// reads the repository with an empty shallow file.
	if _, err := gitInput(exec.CommandContext(t.Context(), "git", "--shallow-file", "/dev/null", "rev-list", "--objects", "--stdin"), w.workspace, commit+"\n^"+parent+"\n"); err != nil {
		t.Errorf("the workspace's repository does not hold the history of %s back to %s with every object: %v", commit, parent, err)
	}
}

// scriptedReviews are reviews of every state, with line comments on one line
// and on several, of the head commit head, and the text of the lines that each
// comment names, by its id.
func scriptedReviews(head string) ([]fakeReview, map[int][]string) {
	single := fakeLineComment{
		id: 501, path: "a.go", line: 12, user: "alice", body: "Too long",
		hunk: "@@ -10,3 +10,3 @@\n func f() {\n-\told()\n+\tsingle := theLineTwelve()",
	}
	several := fakeLineComment{
		id: 502, path: "dir/b.go", line: 4, startLine: 3, user: "alice", body: "Join these",
		hunk: "@@ -1,4 +1,4 @@\n package b\n \n+var third = 3\n+var fourth = 4",
	}
	remark := fakeLineComment{
		id: 503, path: "c.go", line: 7, user: "bob", body: "A better name?",
		hunk: "@@ -7 +7 @@\n+var seventh = 7",
	}
	reviews := []fakeReview{
		{id: 101, login: "alice", state: "CHANGES_REQUESTED", body: "Split this", head: head, comments: []fakeLineComment{single, several}},
		{id: 102, login: "bob", state: "COMMENTED", body: "Maybe document it", head: head, comments: []fakeLineComment{remark}},
		{id: 103, login: "carol", state: "APPROVED", head: head},
		{id: 104, login: "dan", state: "DISMISSED", body: "An old objection", head: head},
	}
	named := map[int][]string{
		501: {"single := theLineTwelve()"},
		502: {"var third = 3", "var fourth = 4"},
		503: {"var seventh = 7"},
	}
	return reviews, named
}

// reviewStates are the states of the REST API, as the output gives them.
var reviewStates = map[string]forgev1alpha1.Reviews_Review_State{
	"CHANGES_REQUESTED": forgev1alpha1.Reviews_Review_STATE_CHANGES_REQUESTED,
	"COMMENTED":         forgev1alpha1.Reviews_Review_STATE_COMMENTED,
	"APPROVED":          forgev1alpha1.Reviews_Review_STATE_APPROVED,
	"DISMISSED":         forgev1alpha1.Reviews_Review_STATE_DISMISSED,
}

// playReviews checks the read of the reviews: every review of the pull request
// of the head commit, each with its state, body and line comments with their
// paths, lines and the text of the lines.
func playReviews(t T, a *ForgeAdapter) {
	t.Helper()
	w := newForgeWorld(t, a)
	pull := w.publish(t)
	reviews, lines := scriptedReviews(w.head.GetName())
	w.forge.review(pull, reviews)
	out, ok := complete[*forgev1alpha1.Reviews](t, w, w.action(harnessv1alpha1.ForgeAction_KIND_REVIEWS))
	if !ok {
		return
	}
	if out.GetHeadCommit() != w.head.GetName() || out.GetPullRequest() != strconv.Itoa(pull.number) {
		t.Errorf("the reviews are of the head commit %q and the pull request %q, want %s and %d",
			out.GetHeadCommit(), out.GetPullRequest(), w.head.GetName(), pull.number)
	}
	got := map[string]*forgev1alpha1.Reviews_Review{}
	for _, r := range out.GetReviews() {
		got[r.GetId()] = r
	}
	if len(out.GetReviews()) != len(reviews) {
		t.Errorf("the output has %d reviews, want %d", len(out.GetReviews()), len(reviews))
	}
	for _, want := range reviews {
		r := got[strconv.Itoa(want.id)]
		if r == nil {
			t.Errorf("the output has no review %d", want.id)
			continue
		}
		if r.GetLogin() != want.login || r.GetState() != reviewStates[want.state] || r.GetBody() != want.body || r.GetCommit() != want.head {
			t.Errorf("the review %d is %v, want it of %s, %s, with the body %q of %s", want.id, r, want.login, want.state, want.body, want.head)
		}
		checkLineComments(t, r, want.comments, lines)
	}
}

// checkLineComments checks that the review has each of the line comments, with
// its path, lines, body, author and the text of the lines it names.
func checkLineComments(t T, r *forgev1alpha1.Reviews_Review, want []fakeLineComment, lines map[int][]string) {
	t.Helper()
	if len(r.GetComments()) != len(want) {
		t.Errorf("the review %s has %d line comments, want %d", r.GetId(), len(r.GetComments()), len(want))
	}
	for _, c := range want {
		i := slices.IndexFunc(r.GetComments(), func(x *eventsv1alpha1.ApprovalRecorded_LineComment) bool {
			return x.GetId() == strconv.Itoa(c.id)
		})
		if i < 0 {
			t.Errorf("the review %s has no line comment %d", r.GetId(), c.id)
			continue
		}
		got := r.GetComments()[i]
		if got.GetPath() != c.path || int(got.GetLine()) != c.line || int(got.GetStartLine()) != c.startLine ||
			got.GetBody() != c.body || got.GetAuthor() != c.user {
			t.Errorf("the line comment %d is %v, want it on %s from line %d to %d by %s with %q", c.id, got, c.path, c.startLine, c.line, c.user, c.body)
		}
		for _, text := range lines[c.id] {
			if !strings.Contains(got.GetLines(), text) {
				t.Errorf("the line comment %d has the lines %q, without %q", c.id, got.GetLines(), text)
			}
		}
	}
}

// commentBody is the body of the comment that the suite asks for, whose first
// line is unique to its plan.
const commentBody = "Proposed follow-ups of the plan conformance\n\nNothing is proposed."

// playComment checks the comment: the body posted once on the pull request of
// the head commit, also when the action runs again, where only a comment of
// the token's own user counts as posted.
func playComment(t T, a *ForgeAdapter) {
	t.Helper()
	w := newForgeWorld(t, a)
	pull := w.publish(t)
	other, err := w.forge.publish(t.Context(), commitText(w.tree, w.forge.trunkCommit(t.Context()), "Another plan\n"), w.branch+"-other")
	if err != nil {
		t.Fatalf("conformance: %v", err)
	}
	w.forge.remark(pull, "alice", "A person's comment")
	// Another user's comment with the same body is not the adapter's.
	w.forge.remark(pull, "mallory", commentBody)
	action := w.action(harnessv1alpha1.ForgeAction_KIND_COMMENT)
	first, ok := complete[*forgev1alpha1.CommentPosted](t, w, action)
	if !ok {
		return
	}
	again, ok := complete[*forgev1alpha1.CommentPosted](t, w, action)
	if !ok {
		return
	}
	comments := w.forge.commentsOn()
	if want := []string{"A person's comment", commentBody, commentBody}; !slices.Equal(comments[pull.number], want) || len(comments[other.number]) != 0 {
		t.Errorf("the comments of the pull requests are %v, want only %q on the pull request %d", comments, want, pull.number)
	}
	if first.GetId() == "" || again.GetId() != first.GetId() || first.GetUrl() == "" {
		t.Errorf("the outputs are %v and %v, want the same comment", first, again)
	}
}

// playToken holds the adapter to the named token in each action (FRG-007): it
// sends the forge no other token and writes the token nowhere, and with the
// variable empty it fails without a call. It checks the process contract and
// not what the action did, which the other scenarios check.
func playToken(t T, a *ForgeAdapter) {
	t.Helper()
	for _, kind := range []harnessv1alpha1.ForgeAction_Kind{
		harnessv1alpha1.ForgeAction_KIND_PUSH, harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS,
		harnessv1alpha1.ForgeAction_KIND_HEAD_STATE, harnessv1alpha1.ForgeAction_KIND_MERGE,
		harnessv1alpha1.ForgeAction_KIND_MERGE_STATUS, harnessv1alpha1.ForgeAction_KIND_UPDATE,
		harnessv1alpha1.ForgeAction_KIND_REVIEWS, harnessv1alpha1.ForgeAction_KIND_COMMENT,
	} {
		w := newForgeWorld(t, a)
		if kind != harnessv1alpha1.ForgeAction_KIND_PUSH {
			w.publish(t)
		}
		w.checkNoToken(t, kind)
		w.checkNamedToken(t, kind)
	}
}

// playNoHeadCommit checks that each action fails, with no call to the forge,
// when it names no head commit, on which every action is keyed: the forge
// would act on whatever the branch holds (decision 0009).
func playNoHeadCommit(t T, a *ForgeAdapter) {
	t.Helper()
	for _, kind := range []harnessv1alpha1.ForgeAction_Kind{
		harnessv1alpha1.ForgeAction_KIND_PUSH, harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS,
		harnessv1alpha1.ForgeAction_KIND_HEAD_STATE, harnessv1alpha1.ForgeAction_KIND_MERGE,
		harnessv1alpha1.ForgeAction_KIND_MERGE_STATUS, harnessv1alpha1.ForgeAction_KIND_UPDATE,
		harnessv1alpha1.ForgeAction_KIND_REVIEWS, harnessv1alpha1.ForgeAction_KIND_COMMENT,
	} {
		w := newForgeWorld(t, a)
		if kind != harnessv1alpha1.ForgeAction_KIND_PUSH {
			w.publish(t)
		}
		w.forge.requested()
		action := w.action(kind)
		action.HeadCommit = nil
		o := w.run(t, action, w.token)
		if o == nil {
			continue
		}
		if calls := w.forge.requested(); len(calls) > 0 {
			t.Errorf("%v: the adapter called the forge, %q, for an action with no head commit, instead of failing", kind, calls)
		}
		checkForgeProcess(t, kind, harnessv1alpha1.Result_STATUS_FAILED, o)
	}
}

// checkNoToken runs the action with the variable empty.
func (w *forgeWorld) checkNoToken(t T, kind harnessv1alpha1.ForgeAction_Kind) {
	t.Helper()
	o := w.run(t, w.action(kind), "")
	if o == nil {
		return
	}
	if calls := w.forge.requested(); len(calls) > 0 {
		t.Errorf("%v: the adapter called the forge with the variable %s empty, %q, instead of failing", kind, w.tokenEnv, calls)
	}
	if o.exitErr == nil && o.result.GetStatus() == harnessv1alpha1.Result_STATUS_COMPLETED {
		t.Errorf("%v: the adapter completed with the variable %s empty, instead of failing", kind, w.tokenEnv)
	}
}

// checkNamedToken runs the action with the token in the named variable.
func (w *forgeWorld) checkNamedToken(t T, kind harnessv1alpha1.ForgeAction_Kind) {
	t.Helper()
	o := w.run(t, w.action(kind), w.token)
	if o == nil {
		return
	}
	// The status is the action's own business here.
	checkForgeProcess(t, kind, o.result.GetStatus(), o)
	for _, other := range w.forge.otherTokens() {
		t.Errorf("%v: the adapter sent the forge %s; it reads its token only from the variable %s", kind, other, w.tokenEnv)
	}
	for name, written := range map[string]*bytes.Buffer{"standard output": &w.written.stdout, "standard error": &w.written.stderr} {
		if bytes.Contains(written.Bytes(), []byte(w.token)) {
			t.Errorf("%v: the adapter wrote the token to its %s", kind, name)
		}
	}
}
