// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package attestation_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	"form31.dev/form31/api/events"
	attestationv1alpha1 "form31.dev/form31/api/gen/form31/attestation/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/controlplane/attestation"
	"form31.dev/form31/internal/controlplane/embeddedlog"
)

const (
	attested     = attestationv1alpha1.TrunkReport_Commit_STATUS_ATTESTED
	unattested   = attestationv1alpha1.TrunkReport_Commit_STATUS_UNATTESTED
	beforeForm31 = attestationv1alpha1.TrunkReport_Commit_STATUS_BEFORE_FORM31
)

// fakeRepository is a trunk in memory: its first-parent history, newest first,
// the level of each commit that has one, the start and the profile.
type fakeRepository struct {
	start   string
	history []attestation.Commit
	levels  map[string]controlplane.Config
	profile string
	// histories counts the calls of History, and read the levels read.
	histories, read int
}

func (f *fakeRepository) Trunk(context.Context) (string, string, error) {
	return "main", f.history[0].Name, nil
}

func (f *fakeRepository) Start(context.Context) (string, error) { return f.start, nil }

func (f *fakeRepository) History(_ context.Context, head, reached string) ([]attestation.Commit, error) {
	f.histories++
	if head != f.history[0].Name {
		return nil, fmt.Errorf("the history of %s, want %s", head, f.history[0].Name)
	}
	history := slices.Clone(f.history)
	// The commits from reached back carry only their names.
	if at := slices.IndexFunc(history, func(c attestation.Commit) bool { return c.Name == reached }); at >= 0 {
		for i := at; i < len(history); i++ {
			history[i] = attestation.Commit{Name: history[i].Name}
		}
	}
	return history, nil
}

func (f *fakeRepository) Level(_ context.Context, commit string) (controlplane.Config, bool, error) {
	f.read++
	level, ok := f.levels[commit]
	return level, ok, nil
}

func (f *fakeRepository) Profile(_ context.Context, head string) (string, error) {
	if head != f.history[0].Name {
		return "", fmt.Errorf("the profile of %s, want %s", head, f.history[0].Name)
	}
	return f.profile, nil
}

// levelA is the level that the decisions of the tests are made with, and levelB
// another one.
func levelA() controlplane.Config {
	return controlplane.Config{Project: controlplane.Project{Name: "form31"}, HardCaps: policy.DefaultHardCaps()}
}

func levelB() controlplane.Config {
	level := levelA()
	level.Lock = controlplane.PolicyFile{Name: "lock", Text: "another"}
	return level
}

// merge says how a merge commit of the tests is made; each field can be
// changed to make it invalid.
type merge struct {
	tree     string
	trailers map[string]string
	made     *eventsv1alpha1.DecisionMade
	id       string
	verified bool
}

// newMerge returns the merge commit of Form 31 that the decision d-<name> allowed
// at levelA for the tree tree-<name>.
func newMerge(name string) *merge {
	tree := "tree-" + name
	return &merge{
		tree: tree, id: "d-" + name, verified: true,
		trailers: map[string]string{
			"Form31-Decision": "d-" + name, "Form31-Tree": tree, "Form31-Log-Head": "head-" + name,
			"Form31-Mode": "enforced", "Form31-Kernel": "v1",
		},
		made: &eventsv1alpha1.DecisionMade{
			PolicySetDigest: controlplane.Digest(levelA()), Outcome: eventsv1alpha1.DecisionMade_OUTCOME_ALLOW,
			LogHead: "head-" + name, Mode: eventsv1alpha1.DecisionMade_MODE_ENFORCED, Action: "merge", Plan: "plan-" + name,
		},
	}
}

// event returns the decision.made CloudEvent of the merge, with the basis that
// allows it, or that holds verify.passed false.
func (m *merge) event(t *testing.T) *cloudeventsv1.CloudEvent {
	t.Helper()
	made := proto.CloneOf(m.made)
	basis := &eventsv1alpha1.Basis{}
	for _, fact := range []proto.Message{
		&factsv1alpha1.VerifyPassed{Tree: m.tree, GateVersion: "v1", Value: m.verified},
		&factsv1alpha1.PathsProtected{BaseTree: "base", HeadTree: m.tree},
		&factsv1alpha1.HeadState{Change: "1", Value: &factsv1alpha1.HeadState_State{Commit: "c", Tree: m.tree, UpToDate: true}},
		&factsv1alpha1.Usage{Invocation: "i", Plan: made.GetPlan(), Value: &factsv1alpha1.Usage_Totals{}},
	} {
		packed, err := anypb.New(fact)
		if err != nil {
			t.Fatal(err)
		}
		basis.Facts = append(basis.Facts, packed)
	}
	made.Basis = basis
	e, err := events.New(made, events.Attributes{ID: m.id, Source: "/controlplane", Tenant: embeddedlog.Tenant})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// message returns the message of the merge commit.
func (m *merge) message() string {
	var lines []string
	for _, key := range []string{"Form31-Decision", "Form31-Tree", "Form31-Log-Head", "Form31-Mode", "Form31-Kernel"} {
		if v, ok := m.trailers[key]; ok {
			lines = append(lines, key+": "+v)
		}
	}
	return "Plan\n\nSummary.\n\n" + strings.Join(lines, "\n") + "\n"
}

// commit returns the merge commit named name, with its note.
func (m *merge) commit(t *testing.T, name string) attestation.Commit {
	t.Helper()
	note, err := protojson.Marshal(m.event(t))
	if err != nil {
		t.Fatal(err)
	}
	return attestation.Commit{Name: name, Date: date(name), Message: m.message(), Tree: m.tree, Note: note}
}

// date returns a committer date that differs by name.
func date(name string) time.Time {
	return time.Date(2026, 12, 1, 0, 0, int(name[len(name)-1]), 0, time.UTC)
}

// plain returns a commit with no trailers.
func plain(name string) attestation.Commit {
	return attestation.Commit{Name: name, Date: date(name), Message: "Work by hand\n", Tree: "tree-" + name}
}

// repository returns a repository whose history is commits, newest first,
// whose start is the oldest one and whose levels are all levelA.
func repository(commits ...attestation.Commit) *fakeRepository {
	r := &fakeRepository{start: commits[len(commits)-1].Name, history: commits, levels: map[string]controlplane.Config{}}
	for _, c := range commits {
		r.levels[c.Name] = levelA()
	}
	return r
}

// check returns the report of r, with no decision from a log.
func check(t *testing.T, r *fakeRepository) *attestationv1alpha1.TrunkReport {
	t.Helper()
	report, err := attestation.Check(t.Context(), r, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	return report
}

// TestTheReportOfATrunk: the report names the trunk, its head, the start and
// the profile, counts the commits, and lists them newest first with their
// dates, statuses, reasons and decisions.
//
// Verifies: TRK-001, TRK-003
func TestTheReportOfATrunk(t *testing.T) {
	t.Parallel()
	r := repository(plain("c3"), newMerge("2").commit(t, "c2"), plain("c1"))
	r.profile = "self-development@1.2.0"
	got := check(t, r)
	if got.GetTrunk() != "main" || got.GetTrunkCommit() != "c3" || got.GetStart() != "c1" || got.GetProfile() != "self-development@1.2.0" {
		t.Errorf("the report names %q at %q, start %q, profile %q", got.GetTrunk(), got.GetTrunkCommit(), got.GetStart(), got.GetProfile())
	}
	if got.GetAttested() != 1 || got.GetUnattested() != 1 || got.GetBeforeForm31() != 1 {
		t.Errorf("counts %d, %d, %d, want 1 of each", got.GetAttested(), got.GetUnattested(), got.GetBeforeForm31())
	}
	if len(got.GetCommits()) != 3 {
		t.Fatalf("%d commits, want 3", len(got.GetCommits()))
	}
	for i, want := range []struct {
		name     string
		status   attestationv1alpha1.TrunkReport_Commit_Status
		reason   bool
		decision string
	}{
		{"c3", unattested, true, ""},
		{"c2", attested, false, "d-2"},
		{"c1", beforeForm31, false, ""},
	} {
		c := got.GetCommits()[i]
		if c.GetCommit() != want.name || c.GetStatus() != want.status || (c.GetReason() != "") != want.reason ||
			c.GetDecision() != want.decision || !c.GetDate().AsTime().Equal(date(want.name)) {
			t.Errorf("commit %d is %v, want %+v", i, c, want)
		}
	}
}

// TestTheStartOfTheTrunkCheck: the start and the older commits are before
// Form 31, and a repository without a start, or with one off the history, fails.
//
// Verifies: TRK-002
func TestTheStartOfTheTrunkCheck(t *testing.T) {
	t.Parallel()
	r := repository(plain("c4"), plain("c3"), plain("c2"), plain("c1"))
	r.start = "c2"
	var statuses []attestationv1alpha1.TrunkReport_Commit_Status
	for _, c := range check(t, r).GetCommits() {
		statuses = append(statuses, c.GetStatus())
	}
	if want := []attestationv1alpha1.TrunkReport_Commit_Status{unattested, unattested, beforeForm31, beforeForm31}; !slices.Equal(statuses, want) {
		t.Errorf("statuses %v, want %v", statuses, want)
	}
	for start, names := range map[string][]string{"": {"refs/form31/start"}, "elsewhere": {"refs/form31/start", "elsewhere"}} {
		r.start = start
		report, err := attestation.Check(t.Context(), r, nil, "")
		if err == nil || report != nil {
			t.Fatalf("start %q: report %v, error %v, want only an error", start, report, err)
		}
		for _, name := range names {
			if !strings.Contains(err.Error(), name) {
				t.Errorf("start %q: the error %q does not name %s", start, err, name)
			}
		}
	}
}

// reasonOf returns the status and the reason of the commit m of a trunk with
// the start s before it.
func reasonOf(t *testing.T, m attestation.Commit) (attestationv1alpha1.TrunkReport_Commit_Status, string) {
	t.Helper()
	c := check(t, repository(m, plain("s"))).GetCommits()[0]
	return c.GetStatus(), c.GetReason()
}

// TestWhatAttestsACommit: a commit that fails any part of the attestation is
// unattested with the reason of the first part that fails.
//
// Verifies: TRK-003, TRK-004
func TestWhatAttestsACommit(t *testing.T) {
	t.Parallel()
	changed := func(change func(m *merge)) func(*testing.T) attestation.Commit {
		return func(t *testing.T) attestation.Commit {
			t.Helper()
			m := newMerge("m")
			change(m)
			return m.commit(t, "m")
		}
	}
	valid := changed(func(*merge) {})
	for name, tt := range map[string]struct {
		commit func(*testing.T) attestation.Commit
		reason []string
	}{
		"no trailer block": {
			func(*testing.T) attestation.Commit { return plain("m") },
			[]string{"no attestation trailers"},
		},
		"four trailers": {
			changed(func(m *merge) { delete(m.trailers, "Form31-Kernel") }),
			[]string{"no attestation trailers", "Form31-Kernel"},
		},
		"trailers not in the last paragraph": {
			func(t *testing.T) attestation.Commit {
				t.Helper()
				c := valid(t)
				c.Message += "\nOne more paragraph.\n"
				return c
			},
			[]string{"no attestation trailers"},
		},
		"another tree": {
			func(t *testing.T) attestation.Commit {
				t.Helper()
				c := valid(t)
				c.Tree = "tree-other"
				return c
			},
			[]string{"tree-other", "tree-m"},
		},
		"no note": {
			func(t *testing.T) attestation.Commit {
				t.Helper()
				c := valid(t)
				c.Note = nil
				return c
			},
			[]string{"no note", "refs/notes/form31"},
		},
		"a note that is not a decision": {
			func(t *testing.T) attestation.Commit {
				t.Helper()
				c := valid(t)
				c.Note = []byte("hello")
				return c
			},
			[]string{"decision.made"},
		},
		"another id":       {changed(func(m *merge) { m.id = "d-other" }), []string{"d-other", "d-m"}},
		"another log head": {changed(func(m *merge) { m.made.LogHead = "head-other" }), []string{"head-other", "head-m"}},
		"another mode": {
			changed(func(m *merge) { m.made.Mode = eventsv1alpha1.DecisionMade_MODE_SHADOW }),
			[]string{"shadow", "enforced"},
		},
		"no mode": {
			changed(func(m *merge) { m.made.Mode = eventsv1alpha1.DecisionMade_MODE_UNSPECIFIED }),
			[]string{"no mode"},
		},
		"another action": {changed(func(m *merge) { m.made.Action = "checks" }), []string{"checks", "merge"}},
		"a deny":         {changed(func(m *merge) { m.made.Outcome = eventsv1alpha1.DecisionMade_OUTCOME_DENY }), []string{"allow"}},
		"a basis that does not allow it": {
			changed(func(m *merge) { m.verified = false }),
			[]string{"invariant.verify"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			status, reason := reasonOf(t, tt.commit(t))
			if status != unattested {
				t.Fatalf("status %v, want unattested", status)
			}
			for _, want := range tt.reason {
				if !strings.Contains(reason, want) {
					t.Errorf("the reason %q does not name %q", reason, want)
				}
			}
		})
	}
	if status, reason := reasonOf(t, valid(t)); status != attested || reason != "" {
		t.Errorf("a merge by Form 31 is %v with %q, want attested", status, reason)
	}
}

// TestTheLevelIsSearchedFromTheFirstParentBack: the decision is evaluated with
// the level of the first commit, from the merge's first parent back, whose
// digest is the decision's.
//
// Verifies: TRK-004
func TestTheLevelIsSearchedFromTheFirstParentBack(t *testing.T) {
	t.Parallel()
	a, b := levelA(), levelB()
	for name, tt := range map[string]struct {
		levels map[string]controlplane.Config
		want   attestationv1alpha1.TrunkReport_Commit_Status
	}{
		"changed after the merge":  {map[string]controlplane.Config{"m": b, "p": a, "pp": b}, attested},
		"changed before the merge": {map[string]controlplane.Config{"m": b, "p": b, "pp": a}, attested},
		"only the merge matches":   {map[string]controlplane.Config{"m": a, "p": b, "pp": b}, unattested},
		"no level matches":         {map[string]controlplane.Config{"p": b, "pp": b}, unattested},
		"only before the start":    {map[string]controlplane.Config{"p": b, "pp": b, "old": a}, unattested},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := repository(newMerge("m").commit(t, "m"), plain("p"), plain("pp"), plain("old"))
			r.start = "pp"
			r.levels = tt.levels
			c := check(t, r).GetCommits()[0]
			if c.GetStatus() != tt.want {
				t.Fatalf("status %v (%q), want %v", c.GetStatus(), c.GetReason(), tt.want)
			}
			if tt.want == unattested && !strings.Contains(c.GetReason(), controlplane.Digest(a)) {
				t.Errorf("the reason %q does not name the digest", c.GetReason())
			}
		})
	}
}

// TestALaterCheckJudgesOnlyTheCommitsAfterTheOneItReached: given the trunk
// commit that the last check reached, a check reports only the commits after
// it, and still finds their level back to the start.
//
// Verifies: TRK-006
func TestALaterCheckJudgesOnlyTheCommitsAfterTheOneItReached(t *testing.T) {
	t.Parallel()
	r := repository(newMerge("m2").commit(t, "m2"), plain("h"), newMerge("m1").commit(t, "m1"), plain("s"))
	report, err := attestation.Check(t.Context(), r, nil, "h")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range report.GetCommits() {
		got = append(got, c.GetCommit()+" "+c.GetStatus().String())
	}
	if want := []string{"m2 STATUS_ATTESTED"}; !slices.Equal(got, want) {
		t.Errorf("the report lists %q, want %q", got, want)
	}
	if report.GetTrunkCommit() != "m2" || report.GetAttested() != 1 || report.GetUnattested() != 0 || report.GetBeforeForm31() != 0 {
		t.Errorf("the report is %v, want the trunk commit m2 and one attested commit", report)
	}
}

// TestACheckOfATrunkThatHasNotMovedReadsNothing: when the trunk's head is the
// commit the last check reached, the check reports no commit and reads no
// history and no level.
//
// Verifies: TRK-006
func TestACheckOfATrunkThatHasNotMovedReadsNothing(t *testing.T) {
	t.Parallel()
	r := repository(newMerge("m").commit(t, "m"), plain("s"))
	report, err := attestation.Check(t.Context(), r, nil, "m")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.GetCommits()) != 0 || report.GetTrunkCommit() != "m" || r.histories != 0 || r.read != 0 {
		t.Errorf("the report is %v after %d histories and %d levels read, want no commit and nothing read", report, r.histories, r.read)
	}
}

// TestAReachedCommitOffTheHistoryChecksItAll: when the commit the last check
// reached is no longer on the trunk's history, as after a force push, every
// commit is checked again.
//
// Verifies: TRK-006
func TestAReachedCommitOffTheHistoryChecksItAll(t *testing.T) {
	t.Parallel()
	r := repository(newMerge("m").commit(t, "m"), plain("h"), plain("s"))
	report, err := attestation.Check(t.Context(), r, nil, "gone")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.GetCommits()) != 3 || report.GetAttested() != 1 || report.GetUnattested() != 1 || report.GetBeforeForm31() != 1 {
		t.Errorf("the report is %v, want all three commits", report)
	}
}

// TestADecisionTheCloneLacksComesFromTheLog: with no note, the decision that
// the caller gives from its log for the commit is used, and without one the
// commit is unattested.
//
// Verifies: TRK-009
func TestADecisionTheCloneLacksComesFromTheLog(t *testing.T) {
	t.Parallel()
	m := newMerge("m")
	commit := m.commit(t, "m")
	commit.Note = nil
	r := repository(commit, plain("s"))
	report, err := attestation.Check(t.Context(), r, map[string]*cloudeventsv1.CloudEvent{"m": m.event(t)}, "")
	if err != nil {
		t.Fatal(err)
	}
	if c := report.GetCommits()[0]; c.GetStatus() != attested {
		t.Errorf("with the log's decision m is %v (%q), want attested", c.GetStatus(), c.GetReason())
	}
	if c := check(t, r).GetCommits()[0]; c.GetStatus() != unattested {
		t.Errorf("with no decision m is %v, want unattested", c.GetStatus())
	}
}
