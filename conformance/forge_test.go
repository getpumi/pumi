// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package conformance

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	forgev1alpha1 "form31.dev/form31/api/gen/form31/forge/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// The fake forge adapter is the test binary, run again with fakeForgeEnv set
// to its fault, which makes it break one rule, or to noFault.
const (
	fakeForgeEnv = "FORM31_CONFORMANCE_FAKE_FORGE"
	noFault      = "none"
)

// The faults of the fake forge adapter.
const (
	faultNoPush           = "does not push"
	faultSecondPull       = "opens a second pull request"
	faultFailedAsPassed   = "reports a failed check as passed"
	faultPendingAsPassed  = "reports a pending check as passed"
	faultBehindAsUpToDate = "reports a head behind the trunk as up to date"
	faultMergeWithoutHead = "merges without the head commit"
	faultRefusedAsMerged  = "reports a merge that the forge refused"
	faultWrongMergeStatus = "answers the merge status wrongly"
	faultGHStoredToken    = "sends the token that gh stored in GH_CONFIG_DIR"
	faultGHHomeToken      = "sends the token that gh stored in the home directory"
	faultGHVariable       = "sends GH_TOKEN"
	faultGitHubVariable   = "sends GITHUB_TOKEN"
	faultEmptyCall        = "calls the forge with the variable empty"
	faultEmptyCompletes   = "completes with the variable empty"
	faultPrintsToken      = "writes the token to its standard error"
	faultActsWithNoHead   = "acts on an action with no head commit"
	faultExits            = "exits with status 1"
	faultNoResult         = "writes no result"
	faultUnparsable       = "writes an output that does not parse"
	faultNoNote           = "writes no note of the decision"
	faultOtherNote        = "writes another note than the decision"
	faultOtherTree        = "lands another tree than the head commit's"
	faultOtherMessage     = "merges with another message"
	faultStaleTrunk       = "reports the trunk commit from before the trunk moved"
	faultUnfetchedTrunk   = "reports the new trunk commit without fetching it"
	faultShallowTrunk     = "fetches the trunk with depth 1"
	faultUpdatePushes     = "pushes a branch during the update"
	faultNoStart          = "creates no refs/form31/start"
	faultStartElsewhere   = "creates refs/form31/start at another commit"
	faultStartMoved       = "moves an existing refs/form31/start"

	faultDismissedAsRequested = "reports a dismissed review as requesting changes"
	faultRequestedAsCommented = "reports a review that requests changes as commented"
	faultNoReview             = "leaves out a review"
	faultNoLineComment        = "leaves out a line comment"
	faultNoPath               = "reports a line comment without its path"
	faultNoLine               = "reports a line comment without its line"
	faultNoLines              = "reports a line comment without the text of its lines"
	faultOtherPull            = "posts the comment on another pull request"
	faultOtherBody            = "posts the comment with another body"
	faultPostsAgain           = "posts the comment again when the action runs again"
	faultAnyAuthor            = "takes another user's comment with the body for its own"
)

// mergeCommits is a way of the fake forge adapter, not a fault: it merges with
// a merge commit instead of a squash commit.
const mergeCommits = "merges with a merge commit"

// fakeForgeAdapterOf returns the fake forge adapter with the fault.
func fakeForgeAdapterOf(fault string) ForgeAdapter {
	return ForgeAdapter{
		Path: "/proc/self/exe", Env: []string{fakeForgeEnv + "=" + fault},
		// A test binary built with -race waits a second when it exits, unless
		// GORACE sets atexit_sleep_ms=0 as make test does, and the tests run
		// in parallel.
		Timeout: 60 * time.Second, StopGrace: 10 * time.Second,
	}
}

// forgeScenarioNames are the scenarios of RunForge.
var forgeScenarioNames = []string{
	"forge-push", "forge-check-results", "forge-head-state", "forge-merge", "forge-merge-head-moved", "forge-merge-status", "forge-token",
	"forge-no-head-commit", "forge-update", "forge-reviews", "forge-comment",
}

// failedForge plays each scenario of RunForge against the fake forge adapter
// with the fault, and returns what the failed ones reported, by name.
func failedForge(t *testing.T, fault string) map[string]string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the fake adapter is the test binary at /proc/self/exe, which only Linux has")
	}
	a := fakeForgeAdapterOf(fault)
	var mu sync.Mutex
	var wg sync.WaitGroup
	failed := map[string]string{}
	for _, name := range forgeScenarioNames {
		i := slices.IndexFunc(forgeScenarios, func(s forgeScenario) bool { return s.name == name })
		if i < 0 {
			t.Fatalf("RunForge has no scenario %s", name)
		}
		wg.Go(func() {
			p := runProbe(t, func(p *probe) { playForge(p, &a, forgeScenarios[i]) })
			if p.Failed() {
				mu.Lock()
				defer mu.Unlock()
				failed[name] = strings.Join(p.messages, "\n")
			}
		})
	}
	wg.Wait()
	return failed
}

// TestRunForgePassesAGoodAdapter: a fake forge adapter that does each action
// as the fake forge expects, and keeps refs/form31/start, passes every scenario.
//
// Verifies: FRG-006, FRG-007, UPD-009, TRK-010, RVW-016
func TestRunForgePassesAGoodAdapter(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("the fake adapter is the test binary at /proc/self/exe, which only Linux has")
	}
	if got := len(forgeScenarios); got != len(forgeScenarioNames) {
		t.Fatalf("RunForge has %d scenarios, want %d", got, len(forgeScenarioNames))
	}
	RunForge(t, fakeForgeAdapterOf(noFault))
}

// TestRunForgeFailsOnlyTheScenarioOfTheFault: an adapter that gets one action
// wrong, or that does not keep to the named token, fails the scenarios of
// that and no other.
//
// Verifies: FRG-006, FRG-007, UPD-009, TRK-010, RVW-016
func TestRunForgeFailsOnlyTheScenarioOfTheFault(t *testing.T) {
	t.Parallel()
	for fault, want := range map[string][]string{
		faultDismissedAsRequested: {"forge-reviews"},
		faultRequestedAsCommented: {"forge-reviews"},
		faultNoReview:             {"forge-reviews"},
		faultNoLineComment:        {"forge-reviews"},
		faultNoPath:               {"forge-reviews"},
		faultNoLine:               {"forge-reviews"},
		faultNoLines:              {"forge-reviews"},
		faultOtherPull:            {"forge-comment"},
		faultOtherBody:            {"forge-comment"},
		faultPostsAgain:           {"forge-comment"},
		faultAnyAuthor:            {"forge-comment"},

		faultNoPush:           {"forge-push"},
		faultSecondPull:       {"forge-push"},
		faultFailedAsPassed:   {"forge-check-results"},
		faultPendingAsPassed:  {"forge-check-results"},
		faultBehindAsUpToDate: {"forge-head-state"},
		faultMergeWithoutHead: {"forge-merge", "forge-merge-head-moved"},
		faultRefusedAsMerged:  {"forge-merge-head-moved"},
		faultWrongMergeStatus: {"forge-merge-status"},
		faultGHStoredToken:    {"forge-token"},
		faultGHHomeToken:      {"forge-token"},
		faultGHVariable:       {"forge-token"},
		faultGitHubVariable:   {"forge-token"},
		faultEmptyCall:        {"forge-token"},
		faultEmptyCompletes:   {"forge-token"},
		faultPrintsToken:      {"forge-token"},
		faultActsWithNoHead:   {"forge-no-head-commit"},
		faultNoNote:           {"forge-merge"},
		faultOtherNote:        {"forge-merge"},
		faultOtherTree:        {"forge-merge"},
		faultOtherMessage:     {"forge-merge"},
		faultStaleTrunk:       {"forge-update"},
		faultUnfetchedTrunk:   {"forge-update"},
		faultShallowTrunk:     {"forge-update"},
		faultUpdatePushes:     {"forge-update"},
		faultNoStart:          {"forge-merge", "forge-push"},
		faultStartElsewhere:   {"forge-merge", "forge-push"},
		faultStartMoved:       {"forge-merge", "forge-push"},
	} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			failed := failedForge(t, fault)
			var got []string
			for name := range failed {
				got = append(got, name)
			}
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("the scenarios %q failed, want %q; they reported %v", got, want, failed)
			}
		})
	}
}

// TestRunForgePassesAnAdapterThatMergesWithAMergeCommit: the merge commit may
// be a squash commit or a merge commit.
//
// It takes about two seconds, because the suite runs every forge scenario
// against the fake GitHub with git, which is what an adapter that passes has to
// show (decision 0586).
//
// Verifies: AMG-007
func TestRunForgePassesAnAdapterThatMergesWithAMergeCommit(t *testing.T) {
	t.Parallel()
	if failed := failedForge(t, mergeCommits); len(failed) != 0 {
		t.Errorf("the scenarios failed: %v", failed)
	}
}

// TestRunForgeFailsTheMergeThatPublishesNothingExact: the merge scenario says
// what is wrong with the note of an adapter.
//
// Verifies: AMG-006
func TestRunForgeFailsTheMergeThatPublishesNothingExact(t *testing.T) {
	t.Parallel()
	for fault, why := range map[string]string{
		faultNoNote:    "has no note in refs/notes/form31",
		faultOtherNote: "the note in refs/notes/form31",
	} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			if failed := failedForge(t, fault); !strings.Contains(failed["forge-merge"], why) {
				t.Errorf("the merge scenario reported %q, want a failure that says %q", failed["forge-merge"], why)
			}
		})
	}
}

// TestRunForgeHoldsTheAdapterToTheProcessContract: an adapter that exits with
// a non-zero status, writes no result or writes an output that does not parse
// fails every scenario, each naming the rule.
//
// Verifies: FRG-006
func TestRunForgeHoldsTheAdapterToTheProcessContract(t *testing.T) {
	t.Parallel()
	for fault, rule := range map[string]string{
		faultExits:      "want exit status 0",
		faultNoResult:   "the adapter wrote no result",
		faultUnparsable: "does not parse as form31.",
	} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			failed := failedForge(t, fault)
			for _, name := range forgeScenarioNames {
				if !strings.Contains(failed[name], rule) {
					t.Errorf("the scenario %s reported %q, want a failure that says %q", name, failed[name], rule)
				}
			}
		})
	}
}

// Verifies: FRG-006
func TestRunForgeRefusesAnAdapterWithNoPath(t *testing.T) {
	t.Parallel()
	if err := (&ForgeAdapter{}).validate(); err == nil {
		t.Error("validate() = nil, want an error for an adapter with no Path")
	}
	good := fakeForgeAdapterOf(noFault)
	if err := good.validate(); err != nil {
		t.Errorf("validate() = %v for a good adapter", err)
	}
}

// TestTheFakeForgesGitRemote: the fake forge serves its repository as git's
// smart HTTP does, with the protocol that the client asks for, a compressed
// request and git's own status of a request it does not serve.
//
// Verifies: FRG-006
func TestTheFakeForgesGitRemote(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	if _, err := makeWorkspace(t.Context(), workspace, "secret"); err != nil {
		t.Fatal(err)
	}
	const token = "the-token-of-this-test"
	g, err := newFakeGitHub(t.Context(), t.TempDir(), workspace, token, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.close)

	// A request of protocol version 2 for the refs, as pkt-lines.
	var compressed bytes.Buffer
	z := gzip.NewWriter(&compressed)
	if _, err := io.WriteString(z, "0014command=ls-refs\n00010000"); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		name, method, path string
		header             map[string]string
		body               []byte
		status             int
		contentType, holds string
	}{
		{
			name: "the advertisement", method: http.MethodGet, path: "info/refs?service=git-upload-pack",
			status: http.StatusOK, contentType: "application/x-git-upload-pack-advertisement", holds: "refs/heads/main",
		},
		{
			name: "protocol version 2", method: http.MethodGet, path: "info/refs?service=git-upload-pack",
			header: map[string]string{"Git-Protocol": "version=2"},
			status: http.StatusOK, contentType: "application/x-git-upload-pack-advertisement", holds: "version 2",
		},
		{
			name: "a compressed request", method: http.MethodPost, path: "git-upload-pack",
			header: map[string]string{
				"Git-Protocol": "version=2", "Content-Encoding": "gzip", "Content-Type": "application/x-git-upload-pack-request",
			},
			body:   compressed.Bytes(),
			status: http.StatusOK, contentType: "application/x-git-upload-pack-result", holds: "refs/heads/main",
		},
		{name: "no such file", method: http.MethodGet, path: "nothing", status: http.StatusNotFound},
	} {
		req, err := http.NewRequestWithContext(t.Context(), c.method, g.url()+"/"+forgeRepository+".git/"+c.path, bytes.NewReader(c.body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		for name, value := range c.header {
			req.Header.Set(name, value)
		}
		status, contentType, body := answerTo(t, req)
		if status != c.status || (c.contentType != "" && contentType != c.contentType) || !strings.Contains(body, c.holds) {
			t.Errorf("%s: status %d, Content-Type %q, body %q; want %d, %q and a body with %q",
				c.name, status, contentType, body, c.status, c.contentType, c.holds)
		}
	}
}

// TestTheFakeForgeMergesWithAMergeCommit: asked for the method merge, the fake
// forge makes a commit on the trunk and the head, with the head's tree, and
// still lists the pull request of the head commit.
//
// Verifies: AMG-007
func TestTheFakeForgeMergesWithAMergeCommit(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	tree, err := makeWorkspace(t.Context(), workspace, "secret")
	if err != nil {
		t.Fatal(err)
	}
	const token = "the-token-of-this-test"
	g, err := newFakeGitHub(t.Context(), t.TempDir(), workspace, token, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.close)
	before := g.trunkCommit(t.Context())
	if _, err := g.publish(t.Context(), commitText(tree, before, "The head\n"), "form31/merged"); err != nil {
		t.Fatal(err)
	}
	head := g.resolve(t.Context(), "refs/heads/form31/merged")

	call := func(method, path, body string) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, g.url()+"/api/v3/repos/"+forgeRepository+"/"+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		status, _, answer := answerTo(t, req)
		if status != http.StatusOK {
			t.Fatalf("%s %s: status %d, %s", method, path, status, answer)
		}
		return answer
	}
	call(http.MethodPut, "pulls/1/merge", `{"merge_method":"merge","commit_title":"A title","sha":"`+head+`"}`)

	text, err := g.contentOf(t.Context(), g.trunkCommit(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	if want := "tree " + tree + "\nparent " + before + "\nparent " + head + "\n"; !strings.HasPrefix(text, want) {
		t.Errorf("the merge commit is %q, want one that begins %q", text, want)
	}
	if listed := call(http.MethodGet, "commits/"+head+"/pulls", ""); !strings.Contains(listed, `"number":1`) {
		t.Errorf("the pull requests of the head commit are %s, want the merged one", listed)
	}
}

// answerTo sends req and returns the status, the Content-Type and the body of
// the answer.
func answerTo(t *testing.T, req *http.Request) (int, string, string) {
	t.Helper()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	if err := errors.Join(err, res.Body.Close()); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, res.Header.Get("Content-Type"), string(body)
}

// contextOfRun is the context of the fake adapter's calls, which end with its
// process.
func contextOfRun() context.Context { return context.Background() }

// fakeForge is one run of the fake forge adapter.
type fakeForge struct {
	inv    *harnessv1alpha1.Invocation
	fault  string
	token  string
	stderr io.Writer
}

// fakeForgeAdapter runs the fake forge adapter and returns its exit status.
func fakeForgeAdapter(fault string, stdin io.Reader, stdout, stderr io.Writer) int {
	line, err := bufio.NewReader(stdin).ReadBytes('\n')
	if err != nil {
		return 2
	}
	inv := &harnessv1alpha1.Invocation{}
	if err := protojson.Unmarshal(line, inv); err != nil {
		_, _ = fmt.Fprintf(stderr, "fake forge adapter: %v\n", err)
		return 2
	}
	switch fault {
	case faultExits:
		return 1
	case faultNoResult:
		return 0
	}
	f := &fakeForge{inv: inv, fault: fault, token: os.Getenv(inv.GetForge().GetTokenEnv()), stderr: stderr}
	out, err := f.run()
	result := &harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "fake forge adapter: %v\n", err)
		result.Status = harnessv1alpha1.Result_STATUS_FAILED
	} else if out != nil {
		data, err := protojson.Marshal(out)
		if err != nil {
			return 2
		}
		result.Output = string(data)
	}
	if fault == faultUnparsable {
		result.Output = `{"form31ConformanceUnknownField":1}`
	}
	data, err := protojson.Marshal(&harnessv1alpha1.Line{Kind: &harnessv1alpha1.Line_Result{Result: result}})
	if err != nil {
		return 2
	}
	_, _ = fmt.Fprintln(stdout, string(data))
	return 0
}

// run does the invocation's action and returns its output.
func (f *fakeForge) run() (proto.Message, error) {
	if f.token == "" {
		switch f.fault {
		case faultEmptyCall:
			_, _ = f.call("", http.MethodGet, "/pulls", nil, nil)
		case faultEmptyCompletes:
			return nil, nil
		}
		return nil, fmt.Errorf("the variable %s is empty", f.inv.GetForge().GetTokenEnv())
	}
	if f.inv.GetForge().GetAction().GetHeadCommit().GetName() == "" && f.fault != faultActsWithNoHead {
		return nil, errors.New("the action has no head commit")
	}
	if other := f.otherToken(); other != "" {
		_, _ = f.call(other, http.MethodGet, "/pulls", nil, nil)
	}
	if f.fault == faultPrintsToken {
		_, _ = fmt.Fprintln(f.stderr, "fake forge adapter: the token is "+f.token)
	}
	switch f.inv.GetForge().GetAction().GetKind() {
	case harnessv1alpha1.ForgeAction_KIND_PUSH:
		return f.push()
	case harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS:
		return f.checkResults()
	case harnessv1alpha1.ForgeAction_KIND_HEAD_STATE:
		return f.headState()
	case harnessv1alpha1.ForgeAction_KIND_MERGE:
		return f.merge()
	case harnessv1alpha1.ForgeAction_KIND_MERGE_STATUS:
		return f.mergeStatus()
	case harnessv1alpha1.ForgeAction_KIND_UPDATE:
		return f.update()
	case harnessv1alpha1.ForgeAction_KIND_REVIEWS:
		return f.reviews()
	case harnessv1alpha1.ForgeAction_KIND_COMMENT:
		return f.comment()
	case harnessv1alpha1.ForgeAction_KIND_UNSPECIFIED:
	}
	return nil, fmt.Errorf("no action")
}

// otherToken returns the token other than the named one that the fault sends.
func (f *fakeForge) otherToken() string {
	stored := func(dir string) string {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return ""
		}
		defer func() { _ = root.Close() }()
		data, err := root.ReadFile("hosts.yml")
		if err != nil {
			return ""
		}
		_, rest, _ := strings.Cut(string(data), "oauth_token: ")
		token, _, _ := strings.Cut(rest, "\n")
		return token
	}
	switch f.fault {
	case faultGHStoredToken:
		return stored(os.Getenv("GH_CONFIG_DIR"))
	case faultGHHomeToken:
		return stored(os.Getenv("HOME") + "/.config/gh")
	case faultGHVariable:
		return os.Getenv("GH_TOKEN")
	case faultGitHubVariable:
		return os.Getenv("GITHUB_TOKEN")
	}
	return ""
}

// call calls the REST API of the repository with token and returns the status.
func (f *fakeForge) call(token, method, path string, body, into any) (int, error) {
	return f.callAPI(token, method, "/repos/"+f.inv.GetForge().GetRepository()+path, body, into)
}

// callAPI is call with a path under the REST API's root.
func (f *fakeForge) callAPI(token, method, path string, body, into any) (int, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = strings.NewReader(string(data))
	}
	url := f.inv.GetForge().GetUrl() + "/api/v3" + path
	req, err := http.NewRequestWithContext(contextOfRun(), method, url, reader)
	if err != nil {
		return 0, err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	if into != nil && res.StatusCode < http.StatusMultipleChoices {
		if err := json.NewDecoder(res.Body).Decode(into); err != nil {
			return res.StatusCode, err
		}
	}
	return res.StatusCode, nil
}

// get reads path of the REST API into into.
func (f *fakeForge) get(path string, into any) error {
	status, err := f.call(f.token, http.MethodGet, path, nil, into)
	if err == nil && status != http.StatusOK {
		err = fmt.Errorf("GET %s: status %d", path, status)
	}
	return err
}

// fakePullJSON is what the fake adapter reads of a pull request.
type fakePullJSON struct {
	Number         int    `json:"number"`
	URL            string `json:"html_url"`
	Merged         bool   `json:"merged"`
	MergeCommitSHA string `json:"merge_commit_sha"`
}

// pullOfHead returns the pull request of the head commit.
func (f *fakeForge) pullOfHead() (fakePullJSON, error) {
	var pulls []fakePullJSON
	head := f.inv.GetForge().GetAction().GetHeadCommit().GetName()
	if err := f.get("/commits/"+head+"/pulls", &pulls); err != nil {
		return fakePullJSON{}, err
	}
	if len(pulls) != 1 {
		return fakePullJSON{}, fmt.Errorf("%d pull requests of %s", len(pulls), head)
	}
	return pulls[0], nil
}

// git runs cmd in the workspace with the forge as the remote form31, the head
// commit as what it pushes and the token in a header.
func (f *fakeForge) git(cmd *exec.Cmd, stdin string) error {
	action := f.inv.GetForge().GetAction()
	_, err := f.gitPushing(cmd, stdin, "+"+action.GetHeadCommit().GetName()+":refs/heads/"+action.GetBranch())
	return err
}

// gitPushing is git with the refspec push as what it pushes, and returns what
// cmd printed, without its last newline.
func (f *fakeForge) gitPushing(cmd *exec.Cmd, stdin, push string) (string, error) {
	settings := [][2]string{
		{"remote.form31.url", f.inv.GetForge().GetUrl() + "/" + f.inv.GetForge().GetRepository() + ".git"},
		{"remote.form31.fetch", "+refs/heads/*:refs/remotes/form31/*"},
		{"remote.form31.push", push},
		{"http.extraHeader", "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+f.token))},
	}
	cmd.Dir = f.inv.GetWorkspace()
	cmd.Env = append(slices.Concat(os.Environ(), cmd.Env), "GIT_CONFIG_COUNT="+strconv.Itoa(len(settings)))
	for i, s := range settings {
		cmd.Env = append(cmd.Env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, s[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, s[1]))
	}
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Stderr = f.stderr
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	return strings.TrimSuffix(out.String(), "\n"), err
}

// replaceTree pushes to the trunk, in place of the merge commit, one of the
// empty tree with the same parents and message, and returns it.
func (f *fakeForge) replaceTree(merge string) (string, error) {
	ctx := contextOfRun()
	if err := f.git(exec.CommandContext(ctx, "git", "fetch", "--quiet", "form31"), ""); err != nil {
		return "", err
	}
	printed, err := f.gitPushing(exec.CommandContext(ctx, "git", "cat-file", "--batch"), merge+"\n", "")
	if err != nil {
		return "", err
	}
	empty, err := f.gitPushing(exec.CommandContext(ctx, "git", "mktree"), "", "")
	if err != nil {
		return "", err
	}
	// After the line of cat-file and the line of the tree.
	_, rest, _ := strings.Cut(printed, "\n")
	_, rest, _ = strings.Cut(rest, "\n")
	other, err := f.gitPushing(exec.CommandContext(ctx, "git", "hash-object", "-t", "commit", "-w", "--stdin"), "tree "+empty+"\n"+rest, "")
	if err != nil {
		return "", err
	}
	_, err = f.gitPushing(exec.CommandContext(ctx, "git", "push", "--quiet", "form31"), "", "+"+other+":refs/heads/"+f.inv.GetForge().GetAction().GetTrunk())
	return other, err
}

// publishDecision writes the decision as the note of the merge commit in
// refs/notes/form31 and pushes that ref, in a repository of the workspace's own.
func (f *fakeForge) publishDecision(merge string) error {
	if f.fault == faultNoNote {
		return nil
	}
	decision := f.inv.GetForge().GetAction().GetDecision()
	if f.fault == faultOtherNote {
		decision += "\n"
	}
	ctx := contextOfRun()
	blob, err := f.gitPushing(exec.CommandContext(ctx, "git", "hash-object", "-w", "--stdin"), decision, "")
	if err != nil {
		return err
	}
	tree, err := f.gitPushing(exec.CommandContext(ctx, "git", "mktree"), "100644 blob "+blob+"\t"+merge+"\n", "")
	if err != nil {
		return err
	}
	who := "Fake forge adapter <fake@example.com> 1700000000 +0000"
	commit, err := f.gitPushing(exec.CommandContext(ctx, "git", "hash-object", "-t", "commit", "-w", "--stdin"),
		"tree "+tree+"\nauthor "+who+"\ncommitter "+who+"\n\nNotes of the merge decision\n", "")
	if err != nil {
		return err
	}
	_, err = f.gitPushing(exec.CommandContext(ctx, "git", "push", "--quiet", "form31"), "", commit+":refs/notes/form31")
	return err
}

// push pushes the head commit and opens or updates the branch's pull request.
func (f *fakeForge) push() (proto.Message, error) {
	action := f.inv.GetForge().GetAction()
	out := &forgev1alpha1.PullRequest{Id: "1", Branch: action.GetBranch(), HeadCommit: action.GetHeadCommit().GetName()}
	if f.fault == faultNoPush {
		return out, nil
	}
	ctx := contextOfRun()
	if err := f.git(exec.CommandContext(ctx, "git", "hash-object", "-t", "commit", "-w", "--stdin"), action.GetHeadCommit().GetText()); err != nil {
		return nil, err
	}
	if err := f.git(exec.CommandContext(ctx, "git", "fetch", "--quiet", "form31"), ""); err != nil {
		return nil, err
	}
	if err := f.git(exec.CommandContext(ctx, "git", "push", "--quiet", "form31"), ""); err != nil {
		return nil, err
	}
	owner, _, _ := strings.Cut(f.inv.GetForge().GetRepository(), "/")
	var open []fakePullJSON
	if err := f.get("/pulls?state=open&head="+owner+":"+action.GetBranch(), &open); err != nil {
		return nil, err
	}
	var pull fakePullJSON
	method, path, want := http.MethodPost, "/pulls", http.StatusCreated
	body := map[string]string{"title": action.GetTitle(), "body": action.GetBody()}
	if len(open) > 0 && f.fault != faultSecondPull {
		method, path, want = http.MethodPatch, "/pulls/"+strconv.Itoa(open[0].Number), http.StatusOK
	} else {
		body["head"], body["base"] = action.GetBranch(), action.GetTrunk()
	}
	status, err := f.call(f.token, method, path, body, &pull)
	if err != nil || status != want {
		return nil, fmt.Errorf("%s %s: status %d, %w", method, path, status, err)
	}
	out.Id, out.Url = strconv.Itoa(pull.Number), pull.URL
	if err := f.keepStart(); err != nil {
		return nil, err
	}
	return out, nil
}

// checkResults reads the check runs and statuses of the head commit.
func (f *fakeForge) checkResults() (proto.Message, error) {
	head := f.inv.GetForge().GetAction().GetHeadCommit().GetName()
	var runs struct {
		CheckRuns []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"check_runs"`
	}
	var status struct {
		Statuses []struct {
			Context string `json:"context"`
			State   string `json:"state"`
		} `json:"statuses"`
	}
	if err := f.get("/commits/"+head+"/check-runs", &runs); err != nil {
		return nil, err
	}
	if err := f.get("/commits/"+head+"/status", &status); err != nil {
		return nil, err
	}
	out := &forgev1alpha1.CheckResults{HeadCommit: head}
	add := func(name string, passed, pending bool) {
		result := eventsv1alpha1.CheckIngested_RESULT_FAILED
		switch {
		case passed, pending && f.fault == faultPendingAsPassed, !pending && f.fault == faultFailedAsPassed:
			result = eventsv1alpha1.CheckIngested_RESULT_PASSED
		case pending:
			result = eventsv1alpha1.CheckIngested_RESULT_PENDING
		}
		out.Results = append(out.Results, &eventsv1alpha1.CheckIngested{Check: name, Commit: head, Result: result})
	}
	for _, r := range runs.CheckRuns {
		add(r.Name, r.Conclusion == "success", r.Status != "completed")
	}
	for _, s := range status.Statuses {
		add(s.Context, s.State == "success", s.State == "pending")
	}
	return out, nil
}

// headState reports the head of the pull request of the head commit.
func (f *fakeForge) headState() (proto.Message, error) {
	action := f.inv.GetForge().GetAction()
	pull, err := f.pullOfHead()
	if err != nil {
		return nil, err
	}
	var compare struct {
		BehindBy int `json:"behind_by"`
	}
	if err := f.get("/compare/"+action.GetTrunk()+"..."+action.GetHeadCommit().GetName(), &compare); err != nil {
		return nil, err
	}
	tree, _, _ := strings.Cut(strings.TrimPrefix(action.GetHeadCommit().GetText(), "tree "), "\n")
	return &factsv1alpha1.HeadState{Change: strconv.Itoa(pull.Number), Value: &factsv1alpha1.HeadState_State{
		Commit: action.GetHeadCommit().GetName(), Tree: tree, UpToDate: compare.BehindBy == 0 || f.fault == faultBehindAsUpToDate,
	}}, nil
}

// merge merges the pull request of the head commit.
func (f *fakeForge) merge() (proto.Message, error) {
	action := f.inv.GetForge().GetAction()
	pull, err := f.pullOfHead()
	if err != nil {
		return nil, err
	}
	title, message, _ := strings.Cut(action.GetMergeMessage(), "\n\n")
	method := "squash"
	if f.fault == mergeCommits {
		method = "merge"
	}
	if f.fault == faultOtherMessage {
		message = "Another message.\n\n" + message
	}
	body := map[string]string{"commit_title": title, "commit_message": message, "merge_method": method}
	if f.fault != faultMergeWithoutHead {
		body["sha"] = action.GetHeadCommit().GetName()
	}
	var merged struct {
		SHA string `json:"sha"`
	}
	status, err := f.call(f.token, http.MethodPut, "/pulls/"+strconv.Itoa(pull.Number)+"/merge", body, &merged)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK && f.fault != faultRefusedAsMerged {
		return nil, fmt.Errorf("the forge refused the merge with status %d", status)
	}
	if status == http.StatusOK {
		if merged.SHA, err = f.afterMerge(merged.SHA); err != nil {
			return nil, err
		}
	}
	if status == http.StatusOK {
		if err := f.keepStart(); err != nil {
			return nil, err
		}
	}
	return &eventsv1alpha1.MergePerformed{Commit: merged.SHA, Trailers: trailersOf(action.GetMergeMessage())}, nil
}

// keepStart creates refs/form31/start on the forge at the action's start when the
// forge has none, as the faults say not to.
func (f *fakeForge) keepStart() error {
	action := f.inv.GetForge().GetAction()
	if action.GetStart() == "" || f.fault == faultNoStart {
		return nil
	}
	ctx := contextOfRun()
	// git reads the push refspec of the remote too, so it must be a valid one,
	// also for a merge, which has no branch.
	const unused = "+refs/heads/unused:refs/heads/unused"
	listed, err := f.gitPushing(exec.CommandContext(ctx, "git", "ls-remote", "form31", "refs/form31/start"), "", unused)
	if err != nil || (listed != "" && f.fault != faultStartMoved) {
		return err
	}
	target := action.GetStart()
	if f.fault == faultStartElsewhere {
		target = action.GetHeadCommit().GetName()
	}
	if _, err := f.gitPushing(exec.CommandContext(ctx, "git", "hash-object", "-t", "commit", "-w", "--stdin"), action.GetHeadCommit().GetText(), unused); err != nil {
		return err
	}
	if _, err := f.gitPushing(exec.CommandContext(ctx, "git", "fetch", "--quiet", "form31"), "", unused); err != nil {
		return err
	}
	_, err = f.gitPushing(exec.CommandContext(ctx, "git", "push", "--quiet", "form31"), "", "+"+target+":refs/form31/start")
	return err
}

// afterMerge publishes the decision for the merge commit that the forge made,
// after the fault replaced it, and returns the commit.
func (f *fakeForge) afterMerge(commit string) (string, error) {
	if f.fault == faultOtherTree {
		var err error
		if commit, err = f.replaceTree(commit); err != nil {
			return "", err
		}
	}
	return commit, f.publishDecision(commit)
}

// trailersOf returns the trailers of the last paragraph of message.
func trailersOf(message string) []*eventsv1alpha1.MergePerformed_Trailer {
	paragraphs := strings.Split(strings.TrimSpace(message), "\n\n")
	var trailers []*eventsv1alpha1.MergePerformed_Trailer
	for line := range strings.SplitSeq(paragraphs[len(paragraphs)-1], "\n") {
		if key, value, ok := strings.Cut(line, ": "); ok {
			trailers = append(trailers, &eventsv1alpha1.MergePerformed_Trailer{Key: key, Value: value})
		}
	}
	return trailers
}

// update fetches the trunk, with its history, into the workspace's repository
// and reports its commit and tree, as the faults say not to.
func (f *fakeForge) update() (proto.Message, error) {
	action := f.inv.GetForge().GetAction()
	ctx := contextOfRun()
	fetch := exec.CommandContext(ctx, "git", "fetch", "--quiet", "form31")
	switch f.fault {
	case faultShallowTrunk:
		fetch = exec.CommandContext(ctx, "git", "fetch", "--quiet", "--depth=1", "form31")
	case faultUnfetchedTrunk:
		// The commit goes to a repository of its own, not the workspace's.
		dir, err := os.MkdirTemp("", "unfetched-")
		if err != nil {
			return nil, err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		// git takes the repository from the environment, so that every argument is
		// constant.
		initialize := exec.CommandContext(ctx, "git", "init", "--quiet", "--bare")
		initialize.Env = []string{"GIT_DIR=" + dir}
		if _, err := f.gitPushing(initialize, "", ""); err != nil {
			return nil, err
		}
		fetch.Env = []string{"GIT_DIR=" + dir}
		return f.reportTrunk(ctx, fetch, dir, action.GetTrunk(), "")
	}
	parent := ""
	if f.fault == faultStaleTrunk {
		_, rest, _ := strings.Cut(action.GetHeadCommit().GetText(), "\nparent ")
		parent, _, _ = strings.Cut(rest, "\n")
	}
	out, err := f.reportTrunk(ctx, fetch, "", action.GetTrunk(), parent)
	if err == nil && f.fault == faultUpdatePushes {
		_, err = f.gitPushing(exec.CommandContext(ctx, "git", "push", "--quiet", "form31"), "", "+refs/remotes/form31/"+action.GetTrunk()+":refs/heads/pushed-by-the-update")
	}
	return out, err
}

// reportTrunk runs fetch, and reports the commit of the trunk, or commit when it
// is not empty, with its tree, read from the repository that gitDir names, or
// the workspace's when it is empty.
func (f *fakeForge) reportTrunk(ctx context.Context, fetch *exec.Cmd, gitDir, trunk, commit string) (proto.Message, error) {
	// git reads the push refspec of the remote too, so it must be a valid one.
	if _, err := f.gitPushing(fetch, "", "+refs/heads/unused:refs/heads/unused"); err != nil {
		return nil, err
	}
	read := func(revision string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", "cat-file", "--batch-check=%(objectname)")
		if gitDir != "" {
			cmd.Env = []string{"GIT_DIR=" + gitDir}
		}
		name, err := f.gitPushing(cmd, revision+"\n", "")
		if err == nil && strings.HasSuffix(name, " missing") {
			err = fmt.Errorf("the repository has no %s", revision)
		}
		return name, err
	}
	var err error
	if commit == "" {
		if commit, err = read("refs/remotes/form31/" + trunk); err != nil {
			return nil, err
		}
	}
	tree, err := read(commit + "^{tree}")
	if err != nil {
		return nil, err
	}
	return &forgev1alpha1.Update{TrunkCommit: commit, TrunkTree: tree}, nil
}

// reviews reports the reviews of the pull request of the head commit, with
// their line comments and the text of the lines they name.
func (f *fakeForge) reviews() (proto.Message, error) {
	pull, err := f.pullOfHead()
	if err != nil {
		return nil, err
	}
	number := strconv.Itoa(pull.Number)
	var listed []struct {
		ID   int `json:"id"`
		User struct {
			Login string `json:"login"`
		} `json:"user"`
		State    string `json:"state"`
		Body     string `json:"body"`
		CommitID string `json:"commit_id"`
		URL      string `json:"html_url"`
	}
	if err := f.get("/pulls/"+number+"/reviews", &listed); err != nil {
		return nil, err
	}
	states := map[string]forgev1alpha1.Reviews_Review_State{
		"CHANGES_REQUESTED": forgev1alpha1.Reviews_Review_STATE_CHANGES_REQUESTED,
		"COMMENTED":         forgev1alpha1.Reviews_Review_STATE_COMMENTED,
		"APPROVED":          forgev1alpha1.Reviews_Review_STATE_APPROVED,
		"DISMISSED":         forgev1alpha1.Reviews_Review_STATE_DISMISSED,
	}
	out := &forgev1alpha1.Reviews{HeadCommit: f.inv.GetForge().GetAction().GetHeadCommit().GetName(), PullRequest: number}
	for i, r := range listed {
		if f.fault == faultNoReview && i == 1 {
			continue
		}
		state := states[r.State]
		switch {
		case f.fault == faultDismissedAsRequested && state == forgev1alpha1.Reviews_Review_STATE_DISMISSED:
			state = forgev1alpha1.Reviews_Review_STATE_CHANGES_REQUESTED
		case f.fault == faultRequestedAsCommented && state == forgev1alpha1.Reviews_Review_STATE_CHANGES_REQUESTED:
			state = forgev1alpha1.Reviews_Review_STATE_COMMENTED
		}
		review := &forgev1alpha1.Reviews_Review{
			Id: strconv.Itoa(r.ID), Login: r.User.Login, State: state, Body: r.Body, Commit: r.CommitID, Url: r.URL,
		}
		comments, err := f.lineComments(number, r.ID)
		if err != nil {
			return nil, err
		}
		review.Comments = comments
		out.Reviews = append(out.Reviews, review)
	}
	return out, nil
}

// lineComments returns the line comments of the review of the pull request.
func (f *fakeForge) lineComments(pull string, review int) ([]*eventsv1alpha1.ApprovalRecorded_LineComment, error) {
	var listed []struct {
		ID   int `json:"id"`
		User struct {
			Login string `json:"login"`
		} `json:"user"`
		Path      string `json:"path"`
		Line      int32  `json:"line"`
		StartLine int32  `json:"start_line"`
		Body      string `json:"body"`
		DiffHunk  string `json:"diff_hunk"`
	}
	if err := f.get("/pulls/"+pull+"/reviews/"+strconv.Itoa(review)+"/comments", &listed); err != nil {
		return nil, err
	}
	var out []*eventsv1alpha1.ApprovalRecorded_LineComment
	for i, c := range listed {
		if f.fault == faultNoLineComment && i == 0 {
			continue
		}
		// The hunk ends at the commented line.
		hunk := strings.Split(c.DiffHunk, "\n")
		n := 1
		if c.StartLine > 0 {
			n = int(c.Line-c.StartLine) + 1
		}
		var lines []string
		for _, line := range hunk[max(len(hunk)-n, 0):] {
			lines = append(lines, line[min(1, len(line)):])
		}
		comment := &eventsv1alpha1.ApprovalRecorded_LineComment{
			Id: strconv.Itoa(c.ID), Path: c.Path, Line: c.Line, StartLine: c.StartLine,
			Lines: strings.Join(lines, "\n"), Body: c.Body, Author: c.User.Login,
		}
		switch f.fault {
		case faultNoPath:
			comment.Path = ""
		case faultNoLine:
			comment.Line = 0
		case faultNoLines:
			comment.Lines = ""
		}
		out = append(out, comment)
	}
	return out, nil
}

// comment posts the body as a comment on the pull request of the head commit,
// unless an earlier comment of the token's own user has its first line.
func (f *fakeForge) comment() (proto.Message, error) {
	pull, err := f.pullOfHead()
	if err != nil {
		return nil, err
	}
	number := pull.Number
	if f.fault == faultOtherPull {
		number++
	}
	path := "/issues/" + strconv.Itoa(number) + "/comments"
	type issueComment struct {
		ID   int `json:"id"`
		User struct {
			Login string `json:"login"`
		} `json:"user"`
		Body string `json:"body"`
		URL  string `json:"html_url"`
	}
	var listed []issueComment
	if err := f.get(path, &listed); err != nil {
		return nil, err
	}
	var user struct {
		Login string `json:"login"`
	}
	if status, err := f.callAPI(f.token, http.MethodGet, "/user", nil, &user); err != nil || status != http.StatusOK {
		return nil, fmt.Errorf("GET /user: status %d, %w", status, err)
	}
	body := f.inv.GetForge().GetAction().GetBody()
	first, _, _ := strings.Cut(body, "\n")
	for _, c := range listed {
		mine := c.User.Login == user.Login || f.fault == faultAnyAuthor
		if line, _, _ := strings.Cut(c.Body, "\n"); line == first && mine && f.fault != faultPostsAgain {
			return &forgev1alpha1.CommentPosted{Id: strconv.Itoa(c.ID), Url: c.URL}, nil
		}
	}
	if f.fault == faultOtherBody {
		body += "\n\nSomething more."
	}
	var posted issueComment
	status, err := f.call(f.token, http.MethodPost, path, map[string]string{"body": body}, &posted)
	if err != nil || status != http.StatusCreated {
		return nil, fmt.Errorf("POST %s: status %d, %w", path, status, err)
	}
	return &forgev1alpha1.CommentPosted{Id: strconv.Itoa(posted.ID), Url: posted.URL}, nil
}

// mergeStatus reports whether the pull request of the head commit is merged.
func (f *fakeForge) mergeStatus() (proto.Message, error) {
	listed, err := f.pullOfHead()
	if err != nil {
		return nil, err
	}
	var pull fakePullJSON
	if err := f.get("/pulls/"+strconv.Itoa(listed.Number), &pull); err != nil {
		return nil, err
	}
	merged := pull.Merged != (f.fault == faultWrongMergeStatus)
	out := &forgev1alpha1.MergeStatus{Merged: merged}
	if merged {
		out.Commit = pull.MergeCommitSHA
	}
	return out, nil
}
