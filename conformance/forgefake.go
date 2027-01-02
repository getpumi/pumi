// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package conformance

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// fakeGitHub is the fake forge of the forge suite: a bare repository with a
// trunk commit, served as a git remote at /<owner>/<repo>.git through git
// http-backend, and under /api/v3 the part of GitHub's REST API that the forge
// actions need. It accepts only the run's token and records every request and
// every other token that it was sent.
type fakeGitHub struct {
	server *httptest.Server
	// root holds the repository, at <owner>/<repo>.git, which bare is.
	root, bare string
	token      string
	traps      []string

	mu       sync.Mutex
	pulls    []*fakePull
	runs     map[string][]fakeCheckRun
	statuses map[string][]fakeStatus
	requests []string
	others   []string
	merges   []string
	// reviews holds the reviews and comments the issue comments of each pull
	// request, by its number.
	reviews  map[int][]fakeReview
	comments map[int][]fakeIssueComment
}

// fakeReview is a review of a pull request.
type fakeReview struct {
	id                       int
	login, state, body, head string
	comments                 []fakeLineComment
}

// fakeLineComment is a comment of a review on the line, or the lines from
// startLine to line, of the file at path; hunk is the diff up to line.
type fakeLineComment struct {
	id               int
	path             string
	line, startLine  int
	body, hunk, user string
}

// fakeIssueComment is a comment on a pull request's conversation, by the
// user of the login.
type fakeIssueComment struct {
	id          int
	body, login string
}

// tokenLogin is the login of the user whose token the fake accepts, which
// GET /user gives and every comment that an adapter posts has.
const tokenLogin = "form31-runs"

// fakePull is a pull request of the fake forge.
type fakePull struct {
	number                    int
	branch, base, title, body string
	state                     string
	// head is the head commit when the pull request was merged, and commit
	// the merge commit; both empty before.
	head, commit string
}

// The states of a pull request.
const (
	stateOpen   = "open"
	stateClosed = "closed"
)

// fakeCheckRun is a check run of GitHub's checks API.
type fakeCheckRun struct{ name, status, conclusion string }

// fakeStatus is a commit status.
type fakeStatus struct{ context, state string }

// commitText returns the text of a commit of tree on parent with message.
func commitText(tree, parent, message string) string {
	const who = "Form 31 conformance <conformance@form31.dev> 1700000000 +0000"
	return "tree " + tree + "\nparent " + parent + "\nauthor " + who + "\ncommitter " + who + "\n\n" + message
}

// gitInput runs cmd in dir as git does, with input on its standard input.
func gitInput(cmd *exec.Cmd, dir, input string) (string, error) {
	cmd.Stdin = strings.NewReader(input)
	return git(cmd, dir)
}

// newFakeGitHub makes the fake forge in root, whose repository has a trunk
// commit and the objects of the commit of the workspace, and serves it.
func newFakeGitHub(ctx context.Context, root, workspace, token string, traps []string) (*fakeGitHub, error) {
	g := &fakeGitHub{
		root: root, bare: filepath.Join(root, filepath.FromSlash(forgeRepository)+".git"), token: token, traps: traps,
		runs: map[string][]fakeCheckRun{}, statuses: map[string][]fakeStatus{},
		reviews: map[int][]fakeReview{}, comments: map[int][]fakeIssueComment{},
	}
	if err := g.makeRepository(ctx, workspace); err != nil {
		return nil, err
	}
	g.server = httptest.NewServer(g)
	return g, nil
}

// makeRepository makes the bare repository with a trunk commit of one file,
// and stores the objects of the workspace's commit in it. Every git argument
// is a constant; the directories vary.
func (g *fakeGitHub) makeRepository(ctx context.Context, workspace string) error {
	seed := filepath.Join(g.root, "seed")
	if _, err := commitFiles(ctx, seed, map[string]string{"README.md": "The trunk of a Form 31 conformance run.\n"}); err != nil {
		return err
	}
	if err := os.MkdirAll(g.bare, 0o750); err != nil {
		return err
	}
	if _, err := git(exec.CommandContext(ctx, "git", "clone", "--quiet", "--bare", "--template=", "../../seed", "."), g.bare); err != nil {
		return err
	}
	trunk, err := git(exec.CommandContext(ctx, "git", "rev-parse", "HEAD"), g.bare)
	if err != nil {
		return err
	}
	if err := g.setRef(ctx, "refs/heads/"+forgeTrunk, strings.TrimSpace(trunk)); err != nil {
		return err
	}
	if _, err := git(exec.CommandContext(ctx, "git", "symbolic-ref", "HEAD", "refs/heads/main"), g.bare); err != nil {
		return err
	}
	if _, err := git(exec.CommandContext(ctx, "git", "config", "http.receivepack", "true"), g.bare); err != nil {
		return err
	}
	pack, err := gitInput(exec.CommandContext(ctx, "git", "pack-objects", "--quiet", "--revs", "--stdout"), workspace, "HEAD\n")
	if err != nil {
		return err
	}
	_, err = gitInput(exec.CommandContext(ctx, "git", "index-pack", "--stdin"), g.bare, pack)
	return err
}

func (g *fakeGitHub) close() { g.server.Close() }

func (g *fakeGitHub) url() string { return g.server.URL }

// pullURL is the web URL of the pull request p.
func (g *fakeGitHub) pullURL(p *fakePull) string {
	return g.url() + "/" + forgeRepository + "/pull/" + strconv.Itoa(p.number)
}

// resolve returns the object that name names in the repository, or "".
func (g *fakeGitHub) resolve(ctx context.Context, name string) string {
	out, err := gitInput(exec.CommandContext(ctx, "git", "cat-file", "--batch-check=%(objectname) %(objecttype)"), g.bare, name+"\n")
	object, kind, _ := strings.Cut(strings.TrimSpace(out), " ")
	if err != nil || kind == "missing" {
		return ""
	}
	return object
}

// trunkCommit returns the commit of the trunk, or "" when it cannot be read.
func (g *fakeGitHub) trunkCommit(ctx context.Context) string {
	return g.resolve(ctx, "refs/heads/"+forgeTrunk)
}

// contentOf returns the content of the object name, such as a commit's text.
func (g *fakeGitHub) contentOf(ctx context.Context, name string) (string, error) {
	out, err := gitInput(exec.CommandContext(ctx, "git", "cat-file", "--batch"), g.bare, name+"\n")
	if err != nil {
		return "", err
	}
	_, text, _ := strings.Cut(out, "\n")
	return strings.TrimSuffix(text, "\n"), nil
}

// noteOf returns the note of the object name in refs/notes/form31, and whether
// it has one.
func (g *fakeGitHub) noteOf(ctx context.Context, name string) (string, bool, error) {
	// A line for each note, of its blob and the object it is of, however the
	// tree of the notes is laid out.
	list, err := git(exec.CommandContext(ctx, "git", "notes", "--ref=refs/notes/form31", "list"), g.bare)
	if err != nil {
		return "", false, err
	}
	for line := range strings.Lines(list) {
		if blob, object, _ := strings.Cut(strings.TrimSpace(line), " "); object == name {
			note, err := g.contentOf(ctx, blob)
			return note, err == nil, err
		}
	}
	return "", false, nil
}

// hashCommit returns the name of the commit with text, and stores it when
// write is set.
func (g *fakeGitHub) hashCommit(ctx context.Context, text string, write bool) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "hash-object", "-t", "commit", "--stdin")
	if write {
		cmd = exec.CommandContext(ctx, "git", "hash-object", "-t", "commit", "-w", "--stdin")
	}
	out, err := gitInput(cmd, g.bare, text)
	return strings.TrimSpace(out), err
}

// setRef points ref at the object name.
func (g *fakeGitHub) setRef(ctx context.Context, ref, name string) error {
	_, err := gitInput(exec.CommandContext(ctx, "git", "update-ref", "--stdin"), g.bare, "update "+ref+" "+name+"\n")
	return err
}

// revisions returns the commits that from reaches and not does not.
func (g *fakeGitHub) revisions(ctx context.Context, from, not string) ([]string, error) {
	out, err := gitInput(exec.CommandContext(ctx, "git", "rev-list", "--stdin"), g.bare, from+"\n^"+not+"\n")
	return strings.Fields(out), err
}

// publish stores the commit with text, points branch at it and returns the
// branch's open pull request into the trunk, which it opens when there is
// none.
func (g *fakeGitHub) publish(ctx context.Context, text, branch string) (*fakePull, error) {
	name, err := g.hashCommit(ctx, text, true)
	if err != nil {
		return nil, err
	}
	if err := g.setRef(ctx, "refs/heads/"+branch, name); err != nil {
		return nil, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if p := g.openPull(branch, forgeTrunk); p != nil {
		return p, nil
	}
	return g.addPull(&fakePull{branch: branch, base: forgeTrunk, title: "A conformance change"}), nil
}

// openPull returns the open pull request of branch into base, or nil. The
// caller holds mu.
func (g *fakeGitHub) openPull(branch, base string) *fakePull {
	for _, p := range g.pulls {
		if p.branch == branch && p.base == base && p.state == stateOpen {
			return p
		}
	}
	return nil
}

// addPull opens the pull request p. The caller holds mu.
func (g *fakeGitHub) addPull(p *fakePull) *fakePull {
	p.number, p.state = len(g.pulls)+1, stateOpen
	g.pulls = append(g.pulls, p)
	return p
}

// pullRequests returns a copy of each pull request.
func (g *fakeGitHub) pullRequests() []*fakePull {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]*fakePull, len(g.pulls))
	for i, p := range g.pulls {
		c := *p
		out[i] = &c
	}
	return out
}

// refs returns each ref of the repository with its object, one to a line.
func (g *fakeGitHub) refs(ctx context.Context) string {
	out, err := git(exec.CommandContext(ctx, "git", "for-each-ref", "--format=%(refname) %(objectname)"), g.bare)
	if err != nil {
		return err.Error()
	}
	return out
}

// pullsText returns each pull request, with its fields, one to a line.
func (g *fakeGitHub) pullsText() string {
	var b strings.Builder
	for _, p := range g.pullRequests() {
		fmt.Fprintf(&b, "%+v\n", *p)
	}
	return b.String()
}

// script gives the commit name its check runs and statuses.
func (g *fakeGitHub) script(name string, runs []fakeCheckRun, statuses []fakeStatus) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.runs[name], g.statuses[name] = runs, statuses
}

// advanceTrunk adds a commit to the trunk, as another change that merged.
func (g *fakeGitHub) advanceTrunk(ctx context.Context) error {
	trunk := g.trunkCommit(ctx)
	name, err := g.hashCommit(ctx, commitText(g.resolve(ctx, trunk+"^{tree}"), trunk, "Another change\n"), true)
	if err != nil {
		return err
	}
	return g.setRef(ctx, "refs/heads/"+forgeTrunk, name)
}

// merge squashes the head of p's branch on its base with message and returns
// the merge commit.
func (g *fakeGitHub) merge(ctx context.Context, p *fakePull, message string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.land(ctx, p, message, false)
}

// land puts the tree of the head of p's branch on its base with message, as a
// merge commit when mergeCommit is set and else as a squash commit, and returns
// that commit. The caller holds mu.
func (g *fakeGitHub) land(ctx context.Context, p *fakePull, message string, mergeCommit bool) (string, error) {
	head := g.resolve(ctx, "refs/heads/"+p.branch)
	base := g.resolve(ctx, "refs/heads/"+p.base)
	text := commitText(g.resolve(ctx, head+"^{tree}"), base, strings.TrimSpace(message)+"\n")
	if mergeCommit {
		// The head is the second parent.
		text = strings.Replace(text, "\nauthor ", "\nparent "+head+"\nauthor ", 1)
	}
	name, err := g.hashCommit(ctx, text, true)
	if err != nil {
		return "", err
	}
	if err := g.setRef(ctx, "refs/heads/"+p.base, name); err != nil {
		return "", err
	}
	p.state, p.head, p.commit = stateClosed, head, name
	return name, nil
}

// requested returns the requests since the last call of requested or
// otherTokens, and forgets them.
func (g *fakeGitHub) requested() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := g.requests
	g.requests = nil
	return out
}

// otherTokens returns what other tokens the fake was sent, each once, and
// forgets them.
func (g *fakeGitHub) otherTokens() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	slices.Sort(g.others)
	out := slices.Compact(g.others)
	g.others, g.requests = nil, nil
	return out
}

// mergeCalls returns the sha of each merge that was asked of the REST API.
func (g *fakeGitHub) mergeCalls() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.merges)
}

// ServeHTTP records the request and serves it when it carries the run's token.
func (g *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !g.admit(r, body) {
		w.Header().Set("WWW-Authenticate", `Basic realm="fake forge"`)
		respond(w, http.StatusUnauthorized, map[string]string{"message": "Bad credentials"})
		return
	}
	switch {
	case strings.HasPrefix(r.URL.Path, "/"+forgeRepository+".git/"):
		g.serveGit(w, r, body)
	case strings.HasPrefix(r.URL.Path, "/api/v3/"):
		r.Body = io.NopCloser(bytes.NewReader(body))
		g.api().ServeHTTP(w, r)
	default:
		notFound(w)
	}
}

// serveGit answers a request of the git remote with git http-backend, which
// takes the request as a CGI program does: in its environment and, for the
// body, on its standard input (git-http-backend(1)). The suite's repository is
// small, so the whole response is read before it is written.
func (g *fakeGitHub) serveGit(w http.ResponseWriter, r *http.Request, body []byte) {
	cmd := exec.CommandContext(r.Context(), "git", "http-backend")
	cmd.Dir = g.root
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_PROJECT_ROOT="+g.root, "GIT_HTTP_EXPORT_ALL=1",
		"REQUEST_METHOD="+r.Method, "PATH_INFO="+r.URL.Path, "QUERY_STRING="+r.URL.RawQuery,
		"CONTENT_TYPE="+r.Header.Get("Content-Type"), "CONTENT_LENGTH="+strconv.Itoa(len(body)),
		"HTTP_CONTENT_ENCODING="+r.Header.Get("Content-Encoding"),
		"HTTP_GIT_PROTOCOL="+r.Header.Get("Git-Protocol"),
	)
	cmd.Stdin = bytes.NewReader(body)
	out, err := cmd.Output()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := writeCGIResponse(w, out); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// writeCGIResponse writes the response of a CGI program: header lines, among
// which Status gives a status other than 200, an empty line and the body. It
// returns an error, with nothing written, when out has no such header.
func writeCGIResponse(w http.ResponseWriter, out []byte) error {
	reader := bufio.NewReader(bytes.NewReader(out))
	header, err := textproto.NewReader(reader).ReadMIMEHeader()
	if err != nil {
		return fmt.Errorf("git http-backend wrote no response: %w", err)
	}
	status := http.StatusOK
	if line := header.Get("Status"); line != "" {
		code, _, _ := strings.Cut(line, " ")
		if status, err = strconv.Atoi(code); err != nil {
			return fmt.Errorf("git http-backend wrote the status %q: %w", line, err)
		}
		header.Del("Status")
	}
	maps.Copy(w.Header(), header)
	w.WriteHeader(status)
	_, _ = reader.WriteTo(w)
	return nil
}

// admit records the request r and reports whether it carries the run's token,
// as a bearer, token or basic authorization.
func (g *fakeGitHub) admit(r *http.Request, body []byte) bool {
	var sent []string
	scheme, value, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	switch strings.ToLower(scheme) {
	case "bearer", "token":
		sent = []string{value}
	case "basic":
		// The token is the password, or the user name with no password of
		// its own.
		if decoded, err := base64.StdEncoding.DecodeString(value); err == nil {
			user, password, _ := strings.Cut(string(decoded), ":")
			sent = []string{password, user}
		}
	}
	admitted := slices.Contains(sent, g.token)
	// Everything that the request holds, in which no trap may be.
	var all strings.Builder
	all.WriteString(r.URL.String() + "\n" + string(body) + "\n" + strings.Join(sent, "\n") + "\n")
	_ = r.Header.Write(&all)

	g.mu.Lock()
	defer g.mu.Unlock()
	g.requests = append(g.requests, r.Method+" "+r.URL.Path)
	for i, what := range []string{"the token of GITHUB_TOKEN", "the token of GH_TOKEN", "the token of gh's stored sign-in"} {
		if i < len(g.traps) && strings.Contains(all.String(), g.traps[i]) {
			g.others = append(g.others, what)
		}
	}
	if !admitted && len(sent) > 0 && strings.Join(sent, "") != "" {
		g.others = append(g.others, "a token that is not the run's")
	}
	return admitted
}

// respond writes v as the JSON body of a response of the REST API with
// status.
func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func notFound(w http.ResponseWriter) {
	respond(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
}

func unprocessable(w http.ResponseWriter, message string) {
	respond(w, http.StatusUnprocessableEntity, map[string]string{"message": message})
}

// api returns the REST API of the repository, as GitHub documents it. Its
// handlers run one at a time.
func (g *fakeGitHub) api() http.Handler {
	mux := http.NewServeMux()
	for pattern, handle := range map[string]http.HandlerFunc{
		"GET pulls":                    g.listPulls,
		"POST pulls":                   g.createPull,
		"GET pulls/{number}":           g.getPull,
		"PATCH pulls/{number}":         g.updatePull,
		"PUT pulls/{number}/merge":     g.mergePull,
		"GET commits/{sha}/pulls":      g.pullsOfCommit,
		"GET commits/{sha}/check-runs": g.checkRuns,
		"GET commits/{sha}/status":     g.commitStatus,
		"GET compare/{spec...}":        g.compare,

		"GET pulls/{number}/reviews":               g.listReviews,
		"GET pulls/{number}/reviews/{id}/comments": g.listReviewComments,
		"GET pulls/{number}/comments":              g.listPullComments,
		"GET issues/{number}/comments":             g.listIssueComments,
		"POST issues/{number}/comments":            g.createIssueComment,
	} {
		method, path, _ := strings.Cut(pattern, " ")
		mux.HandleFunc(method+" /api/v3/repos/"+forgeRepository+"/"+path, func(w http.ResponseWriter, r *http.Request) {
			g.mu.Lock()
			defer g.mu.Unlock()
			handle(w, r)
		})
	}
	mux.HandleFunc("GET /api/v3/user", func(w http.ResponseWriter, _ *http.Request) {
		respond(w, http.StatusOK, map[string]string{"login": tokenLogin})
	})
	return mux
}

// review gives the pull request p the reviews.
func (g *fakeGitHub) review(p *fakePull, reviews []fakeReview) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.reviews[p.number] = reviews
}

// remark adds a comment by the user of the login to the conversation of the
// pull request p.
func (g *fakeGitHub) remark(p *fakePull, login, body string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.addComment(p.number, login, body)
}

// addComment adds a comment by the user of the login to the pull request of
// the number. The caller holds mu.
func (g *fakeGitHub) addComment(number int, login, body string) fakeIssueComment {
	id := 1000
	for _, c := range g.comments {
		id += len(c)
	}
	c := fakeIssueComment{id: id + 1, body: body, login: login}
	g.comments[number] = append(g.comments[number], c)
	return c
}

// commentsOn returns the bodies of the comments of each pull request, by its
// number.
func (g *fakeGitHub) commentsOn() map[int][]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := map[int][]string{}
	for number, comments := range g.comments {
		for _, c := range comments {
			out[number] = append(out[number], c.body)
		}
	}
	return out
}

// reviewURL is the web URL of the review of the pull request p.
func (g *fakeGitHub) reviewURL(p *fakePull, review int) string {
	return g.pullURL(p) + "#pullrequestreview-" + strconv.Itoa(review)
}

// commentURL is the web URL of the comment on the pull request p.
func (g *fakeGitHub) commentURL(p *fakePull, comment int) string {
	return g.pullURL(p) + "#issuecomment-" + strconv.Itoa(comment)
}

func (g *fakeGitHub) listReviews(w http.ResponseWriter, r *http.Request) {
	p := g.pullAt(w, r)
	if p == nil {
		return
	}
	out := []map[string]any{}
	for _, review := range g.reviews[p.number] {
		out = append(out, map[string]any{
			"id": review.id, "user": map[string]string{"login": review.login}, "state": review.state,
			"body": review.body, "commit_id": review.head, "html_url": g.reviewURL(p, review.id),
		})
	}
	respond(w, http.StatusOK, out)
}

// lineCommentJSON is the comment c of the review of the number as the REST API
// gives it.
func lineCommentJSON(c fakeLineComment, review int) map[string]any {
	out := map[string]any{
		"id": c.id, "pull_request_review_id": review, "user": map[string]string{"login": c.user},
		"path": c.path, "line": c.line, "start_line": nil, "body": c.body, "diff_hunk": c.hunk,
	}
	if c.startLine > 0 {
		out["start_line"] = c.startLine
	}
	return out
}

func (g *fakeGitHub) listReviewComments(w http.ResponseWriter, r *http.Request) {
	p := g.pullAt(w, r)
	if p == nil {
		return
	}
	for _, review := range g.reviews[p.number] {
		if strconv.Itoa(review.id) != r.PathValue("id") {
			continue
		}
		out := []map[string]any{}
		for _, c := range review.comments {
			out = append(out, lineCommentJSON(c, review.id))
		}
		respond(w, http.StatusOK, out)
		return
	}
	notFound(w)
}

func (g *fakeGitHub) listPullComments(w http.ResponseWriter, r *http.Request) {
	p := g.pullAt(w, r)
	if p == nil {
		return
	}
	out := []map[string]any{}
	for _, review := range g.reviews[p.number] {
		for _, c := range review.comments {
			out = append(out, lineCommentJSON(c, review.id))
		}
	}
	respond(w, http.StatusOK, out)
}

func (g *fakeGitHub) listIssueComments(w http.ResponseWriter, r *http.Request) {
	p := g.pullAt(w, r)
	if p == nil {
		return
	}
	out := []map[string]any{}
	for _, c := range g.comments[p.number] {
		out = append(out, map[string]any{
			"id": c.id, "user": map[string]string{"login": c.login}, "body": c.body, "html_url": g.commentURL(p, c.id),
		})
	}
	respond(w, http.StatusOK, out)
}

func (g *fakeGitHub) createIssueComment(w http.ResponseWriter, r *http.Request) {
	p := g.pullAt(w, r)
	if p == nil {
		return
	}
	b, ok := bodyOf(w, r)
	if !ok {
		return
	}
	if b.Body == nil || *b.Body == "" {
		unprocessable(w, "Validation Failed")
		return
	}
	c := g.addComment(p.number, tokenLogin, *b.Body)
	respond(w, http.StatusCreated, map[string]any{
		"id": c.id, "user": map[string]string{"login": c.login}, "body": c.body, "html_url": g.commentURL(p, c.id),
	})
}

// pullJSON is p as the REST API gives it. single is set for the response about
// one pull request, which alone says whether it is merged. As on GitHub, an
// open pull request also has a merge_commit_sha, that of a test merge.
func (g *fakeGitHub) pullJSON(ctx context.Context, p *fakePull, single bool) map[string]any {
	owner, _, _ := strings.Cut(forgeRepository, "/")
	head := p.head
	if head == "" {
		head = g.resolve(ctx, "refs/heads/"+p.branch)
	}
	out := map[string]any{
		"number": p.number, "state": p.state, "title": p.title, "body": p.body, "html_url": g.pullURL(p),
		"head": map[string]string{"ref": p.branch, "sha": head, "label": owner + ":" + p.branch},
		"base": map[string]string{"ref": p.base, "sha": g.resolve(ctx, "refs/heads/"+p.base)},
		// The test merge of an open pull request.
		"merge_commit_sha": head, "merged_at": nil,
	}
	if p.commit != "" {
		out["merge_commit_sha"], out["merged_at"] = p.commit, "2026-01-01T00:00:00Z"
	}
	if single {
		out["merged"] = p.commit != ""
	}
	return out
}

// pullAt returns the pull request that the path names, or nil with the
// response written.
func (g *fakeGitHub) pullAt(w http.ResponseWriter, r *http.Request) *fakePull {
	n, err := strconv.Atoi(r.PathValue("number"))
	if err != nil || n < 1 || n > len(g.pulls) {
		notFound(w)
		return nil
	}
	return g.pulls[n-1]
}

func (g *fakeGitHub) listPulls(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("state")
	if state == "" {
		state = stateOpen
	}
	owner, _, _ := strings.Cut(forgeRepository, "/")
	out := []map[string]any{}
	for _, p := range g.pulls {
		if (state != "all" && p.state != state) ||
			(q.Get("head") != "" && q.Get("head") != owner+":"+p.branch) ||
			(q.Get("base") != "" && q.Get("base") != p.base) {
			continue
		}
		out = append(out, g.pullJSON(r.Context(), p, false))
	}
	respond(w, http.StatusOK, out)
}

// pullRequestBody is the body of a request about a pull request.
type pullRequestBody struct {
	Title         *string `json:"title"`
	Body          *string `json:"body"`
	Head          string  `json:"head"`
	Base          string  `json:"base"`
	State         string  `json:"state"`
	SHA           string  `json:"sha"`
	CommitTitle   string  `json:"commit_title"`
	CommitMessage string  `json:"commit_message"`
	MergeMethod   string  `json:"merge_method"`
}

// bodyOf reads the body of r; an empty body is an empty request.
func bodyOf(w http.ResponseWriter, r *http.Request) (pullRequestBody, bool) {
	var b pullRequestBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil && !errors.Is(err, io.EOF) {
		respond(w, http.StatusBadRequest, map[string]string{"message": "Problems parsing JSON"})
		return b, false
	}
	return b, true
}

// set sets the title and body of p from b, where it gives them.
func (b pullRequestBody) set(p *fakePull) {
	if b.Title != nil {
		p.title = *b.Title
	}
	if b.Body != nil {
		p.body = *b.Body
	}
}

func (g *fakeGitHub) createPull(w http.ResponseWriter, r *http.Request) {
	b, ok := bodyOf(w, r)
	if !ok {
		return
	}
	owner, _, _ := strings.Cut(forgeRepository, "/")
	branch := strings.TrimPrefix(b.Head, owner+":")
	switch {
	case b.Title == nil || g.resolve(r.Context(), "refs/heads/"+branch) == "" || g.resolve(r.Context(), "refs/heads/"+b.Base) == "":
		unprocessable(w, "Validation Failed")
	case g.openPull(branch, b.Base) != nil:
		unprocessable(w, "A pull request already exists for "+owner+":"+branch+".")
	default:
		p := &fakePull{branch: branch, base: b.Base}
		b.set(p)
		respond(w, http.StatusCreated, g.pullJSON(r.Context(), g.addPull(p), true))
	}
}

func (g *fakeGitHub) getPull(w http.ResponseWriter, r *http.Request) {
	if p := g.pullAt(w, r); p != nil {
		respond(w, http.StatusOK, g.pullJSON(r.Context(), p, true))
	}
}

func (g *fakeGitHub) updatePull(w http.ResponseWriter, r *http.Request) {
	p := g.pullAt(w, r)
	if p == nil {
		return
	}
	b, ok := bodyOf(w, r)
	if !ok {
		return
	}
	b.set(p)
	if b.Base != "" {
		p.base = b.Base
	}
	if b.State == stateOpen || b.State == stateClosed {
		p.state = b.State
	}
	respond(w, http.StatusOK, g.pullJSON(r.Context(), p, true))
}

// mergePull merges the pull request, with a merge commit for the method merge
// and else with a squash commit. It refuses with 409 a sha that is not the pull
// request's head.
func (g *fakeGitHub) mergePull(w http.ResponseWriter, r *http.Request) {
	p := g.pullAt(w, r)
	if p == nil {
		return
	}
	b, ok := bodyOf(w, r)
	if !ok {
		return
	}
	g.merges = append(g.merges, b.SHA)
	switch {
	case p.state != stateOpen:
		respond(w, http.StatusMethodNotAllowed, map[string]string{"message": "Pull Request is not mergeable"})
		return
	case b.SHA != "" && b.SHA != g.resolve(r.Context(), "refs/heads/"+p.branch):
		respond(w, http.StatusConflict, map[string]string{"message": "Head branch was modified. Review and try the merge again."})
		return
	}
	title := b.CommitTitle
	if title == "" {
		title = p.title + " (#" + strconv.Itoa(p.number) + ")"
	}
	commit, err := g.land(r.Context(), p, title+"\n\n"+b.CommitMessage, b.MergeMethod == "merge")
	if err != nil {
		respond(w, http.StatusInternalServerError, map[string]string{"message": err.Error()})
		return
	}
	respond(w, http.StatusOK, map[string]any{"sha": commit, "merged": true, "message": "Pull Request successfully merged"})
}

// pullsOfCommit lists the pull requests whose changes hold the commit, or
// that it merged.
func (g *fakeGitHub) pullsOfCommit(w http.ResponseWriter, r *http.Request) {
	sha := r.PathValue("sha")
	out := []map[string]any{}
	for _, p := range g.pulls {
		head := p.head
		if head == "" {
			head = "refs/heads/" + p.branch
		}
		// Before the merge and after a squash the base has none of the
		// pull request's commits. After a merge commit it has them all, so
		// the head is matched by itself.
		commits, err := g.revisions(r.Context(), head, "refs/heads/"+p.base)
		if err == nil && (slices.Contains(commits, sha) || p.commit == sha || p.head == sha) {
			out = append(out, g.pullJSON(r.Context(), p, false))
		}
	}
	respond(w, http.StatusOK, out)
}

func (g *fakeGitHub) checkRuns(w http.ResponseWriter, r *http.Request) {
	sha := r.PathValue("sha")
	out := []map[string]any{}
	for _, c := range g.runs[sha] {
		run := map[string]any{"name": c.name, "status": c.status, "conclusion": nil, "head_sha": sha}
		if c.conclusion != "" {
			run["conclusion"] = c.conclusion
		}
		out = append(out, run)
	}
	respond(w, http.StatusOK, map[string]any{"total_count": len(out), "check_runs": out})
}

// commitStatus is the combined status of a commit.
func (g *fakeGitHub) commitStatus(w http.ResponseWriter, r *http.Request) {
	sha := r.PathValue("sha")
	out := []map[string]string{}
	combined := "success"
	for _, s := range g.statuses[sha] {
		out = append(out, map[string]string{"context": s.context, "state": s.state})
		switch {
		case s.state == "failure" || s.state == "error":
			combined = "failure"
		case s.state == "pending" && combined == "success":
			combined = "pending"
		}
	}
	if len(out) == 0 {
		combined = "pending"
	}
	respond(w, http.StatusOK, map[string]any{"sha": sha, "state": combined, "total_count": len(out), "statuses": out})
}

// compare compares two commits or branches, base...head.
func (g *fakeGitHub) compare(w http.ResponseWriter, r *http.Request) {
	base, head, ok := strings.Cut(r.PathValue("spec"), "...")
	base, head = g.resolve(r.Context(), base), g.resolve(r.Context(), head)
	if !ok || base == "" || head == "" {
		notFound(w)
		return
	}
	ahead, err1 := g.revisions(r.Context(), head, base)
	behind, err2 := g.revisions(r.Context(), base, head)
	if err := errors.Join(err1, err2); err != nil {
		notFound(w)
		return
	}
	status := "identical"
	switch {
	case len(ahead) > 0 && len(behind) > 0:
		status = "diverged"
	case len(ahead) > 0:
		status = "ahead"
	case len(behind) > 0:
		status = "behind"
	}
	respond(w, http.StatusOK, map[string]any{
		"status": status, "ahead_by": len(ahead), "behind_by": len(behind), "base_commit": map[string]string{"sha": base},
	})
}
