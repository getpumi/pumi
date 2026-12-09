// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

// Package attestation is the trunk check: it says, from the repository alone,
// which commits of the trunk's first-parent history Pumi attests, with the
// decision that allowed each, evaluated again (trunk-check TRK-001 to
// TRK-004).
package attestation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	attestationv1alpha1 "getpumi.dev/pumi/api/gen/pumi/attestation/v1alpha1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	"getpumi.dev/pumi/internal/controlplane"
	"getpumi.dev/pumi/internal/shared"
)

// The refs of the repository that the trunk check reads.
const (
	startRef = "refs/pumi/start"
	notesRef = "refs/notes/pumi"
)

// The trailers of the attestation of a merge commit.
const (
	decisionTrailer = "Pumi-Decision"
	treeTrailer     = "Pumi-Tree"
	logHeadTrailer  = "Pumi-Log-Head"
	modeTrailer     = "Pumi-Mode"
	kernelTrailer   = "Pumi-Kernel"
)

// Commit is a commit of the trunk's first-parent history.
type Commit struct {
	// Name is the commit.
	Name string
	// Date is its committer date.
	Date time.Time
	// Message is its message.
	Message string
	// Tree is its tree.
	Tree string
	// Note is its note in refs/notes/pumi, or nil when it has none.
	Note []byte
}

// Repository is what the trunk check reads of a repository.
type Repository interface {
	// Trunk returns the trunk branch's name and head commit.
	Trunk(ctx context.Context) (name, head string, err error)
	// Start returns the commit that refs/pumi/start names, or "" when the
	// repository has no such ref.
	Start(ctx context.Context) (string, error)
	// History returns the trunk's first-parent history from its head, newest
	// first.
	History(ctx context.Context) ([]Commit, error)
	// Level returns the level of strictness at the commit. ok is false when
	// the commit holds no level that loads.
	Level(ctx context.Context, commit string) (level controlplane.Config, ok bool, err error)
	// Profile returns the profile of the lock on the trunk's head commit, as
	// <profile>@<version>, or "" for a configuration with no lock.
	Profile(ctx context.Context) (string, error)
}

// Memory is what a Repository may also be, to keep the verdicts of the commits
// that a check checked, which a later check does not check again (trunk-check
// TRK-006).
type Memory interface {
	// Recall returns the verdict of the commit, when it was remembered.
	Recall(commit string) (*attestationv1alpha1.TrunkReport_Commit, bool)
	// Remember keeps the verdicts of the commits that a check that succeeded
	// checked.
	Remember(commits []*attestationv1alpha1.TrunkReport_Commit)
}

// Check checks the trunk of repo and returns the report of it. A commit whose
// verdict repo remembers, when it is a Memory, is not checked again. A commit with no
// note takes its decision from logDecisions, which maps commits to
// decision.made events and may be nil (trunk-check TRK-009). It fails when the
// repository has no start, or one off the trunk's first-parent history
// (TRK-002).
func Check(ctx context.Context, repo Repository, logDecisions map[string]*cloudeventsv1.CloudEvent) (*attestationv1alpha1.TrunkReport, error) {
	name, head, err := repo.Trunk(ctx)
	if err != nil {
		return nil, fmt.Errorf("cannot read the trunk: %w", err)
	}
	start, err := repo.Start(ctx)
	if err != nil {
		return nil, err
	}
	if start == "" {
		return nil, fmt.Errorf("the repository has no %s, the start of the trunk check: fetch it from the forge", startRef)
	}
	history, err := repo.History(ctx)
	if err != nil {
		return nil, fmt.Errorf("cannot read the first-parent history of the trunk %s: %w", name, err)
	}
	at := slices.IndexFunc(history, func(c Commit) bool { return c.Name == start })
	if at < 0 {
		return nil, fmt.Errorf("%s names the commit %s, which is not on the first-parent history of the trunk %s", startRef, start, name)
	}
	profile, err := repo.Profile(ctx)
	if err != nil {
		return nil, err
	}
	report := &attestationv1alpha1.TrunkReport{Trunk: name, TrunkCommit: head, Start: start, Profile: profile}
	c := &checker{repo: repo, history: history, start: at, logDecisions: logDecisions, levels: map[string]*level{}}
	memory, _ := repo.(Memory)
	for i, commit := range history {
		out := &attestationv1alpha1.TrunkReport_Commit{Commit: commit.Name, Date: timestamppb.New(commit.Date)}
		if i >= at {
			out.Status = attestationv1alpha1.TrunkReport_Commit_STATUS_BEFORE_PUMI
		} else if known, ok := recall(memory, commit.Name); ok {
			out = known
		} else if err := c.judge(ctx, i, out); err != nil {
			return nil, err
		}
		count(report, out.GetStatus())
		report.Commits = append(report.Commits, out)
	}
	if memory != nil {
		memory.Remember(report.GetCommits()[:at])
	}
	return report, nil
}

// recall returns the verdict that memory, which may be nil, holds of the
// commit.
func recall(memory Memory, commit string) (*attestationv1alpha1.TrunkReport_Commit, bool) {
	if memory == nil {
		return nil, false
	}
	return memory.Recall(commit)
}

// count counts a commit of the status in the report.
func count(report *attestationv1alpha1.TrunkReport, status attestationv1alpha1.TrunkReport_Commit_Status) {
	switch status {
	case attestationv1alpha1.TrunkReport_Commit_STATUS_ATTESTED:
		report.Attested++
	case attestationv1alpha1.TrunkReport_Commit_STATUS_UNATTESTED:
		report.Unattested++
	case attestationv1alpha1.TrunkReport_Commit_STATUS_BEFORE_PUMI:
		report.BeforePumi++
	case attestationv1alpha1.TrunkReport_Commit_STATUS_UNSPECIFIED:
	}
}

// level is the level of a commit, with its digest; ok is false when the commit
// has none.
type level struct {
	config controlplane.Config
	digest string
	ok     bool
}

// checker checks the commits of one history, reading each commit's level once.
type checker struct {
	repo    Repository
	history []Commit
	// start is the index of the start in history; the search for a level
	// stops there (decision 0542).
	start        int
	logDecisions map[string]*cloudeventsv1.CloudEvent
	levels       map[string]*level
}

// judge sets the status of the commit at index i of the history, and its
// reason or decision.
func (c *checker) judge(ctx context.Context, i int, out *attestationv1alpha1.TrunkReport_Commit) error {
	decision, err := c.attested(ctx, i)
	var why reason
	switch {
	case errors.As(err, &why):
		out.Status, out.Reason = attestationv1alpha1.TrunkReport_Commit_STATUS_UNATTESTED, string(why)
	case err != nil:
		return err
	default:
		out.Status, out.Decision = attestationv1alpha1.TrunkReport_Commit_STATUS_ATTESTED, decision
	}
	return nil
}

// reason is why a commit is unattested.
type reason string

func (r reason) Error() string { return string(r) }

func unattested(format string, args ...any) reason { return reason(fmt.Sprintf(format, args...)) }

// attested returns the Pumi-Decision of the commit at index i when it is
// attested, and a reason of the first part of the attestation that fails when
// it is not (trunk-check TRK-003).
func (c *checker) attested(ctx context.Context, i int) (string, error) {
	commit := c.history[i]
	trailers, err := attestationTrailers(commit.Message)
	if err != nil {
		return "", err
	}
	if tree := trailers[treeTrailer]; commit.Tree != tree {
		return "", unattested("the commit's tree %s is not its %s %s", commit.Tree, treeTrailer, tree)
	}
	event, err := c.published(commit)
	if err != nil {
		return "", err
	}
	made, err := decisionOf(event, trailers)
	if err != nil {
		return "", err
	}
	return trailers[decisionTrailer], c.allowedAgain(ctx, i, made, trailers[treeTrailer])
}

// attestationTrailers returns the five Pumi- trailers of the message's trailer
// block, by key.
func attestationTrailers(message string) (map[string]string, error) {
	trailers := map[string]string{}
	for _, t := range shared.Trailers(message) {
		trailers[t.GetKey()] = t.GetValue()
	}
	var missing []string
	for _, key := range []string{decisionTrailer, treeTrailer, logHeadTrailer, modeTrailer, kernelTrailer} {
		if trailers[key] == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return nil, unattested("it has no attestation trailers: its last paragraph lacks %s", strings.Join(missing, ", "))
	}
	return trailers, nil
}

// published returns the decision.made that the commit's note holds, or, with no
// note, the one that the log holds for the commit.
func (c *checker) published(commit Commit) (*cloudeventsv1.CloudEvent, error) {
	if commit.Note == nil {
		if e := c.logDecisions[commit.Name]; e != nil {
			return e, nil
		}
		return nil, unattested("it has no note in %s", notesRef)
	}
	e := &cloudeventsv1.CloudEvent{}
	if err := protojson.Unmarshal(commit.Note, e); err != nil {
		return nil, unattested("its note in %s is not the CloudEvent of a decision.made: %v", notesRef, err)
	}
	return e, nil
}

// decisionOf returns the data of the decision.made e when it is the one that
// the trailers name and it allowed a merge.
func decisionOf(e *cloudeventsv1.CloudEvent, trailers map[string]string) (*eventsv1alpha1.DecisionMade, error) {
	made := &eventsv1alpha1.DecisionMade{}
	if e.GetType() != events.TypeDecisionMade {
		return nil, unattested("its published event %s is a %s, not a decision.made", e.GetId(), e.GetType())
	}
	if err := e.GetProtoData().UnmarshalTo(made); err != nil {
		return nil, unattested("its published event %s does not hold a decision.made: %v", e.GetId(), err)
	}
	mode := "enforced"
	if made.GetMode() == eventsv1alpha1.DecisionMade_MODE_SHADOW {
		mode = "shadow"
	}
	switch {
	case e.GetId() != trailers[decisionTrailer]:
		return nil, unattested("its decision.made has the id %s, not its %s %s", e.GetId(), decisionTrailer, trailers[decisionTrailer])
	case made.GetLogHead() != trailers[logHeadTrailer]:
		return nil, unattested("its decision.made has the log head %s, not its %s %s", made.GetLogHead(), logHeadTrailer, trailers[logHeadTrailer])
	case mode != trailers[modeTrailer]:
		return nil, unattested("its decision.made has the mode %s, not its %s %s", mode, modeTrailer, trailers[modeTrailer])
	case made.GetAction() != "merge":
		return nil, unattested("its decision.made is of the action %s, not merge", made.GetAction())
	case made.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_ALLOW:
		return nil, unattested("its decision.made did not allow the merge")
	}
	return made, nil
}

// allowedAgain evaluates the decision of the commit at index i again with the
// level of the first commit, from its first parent back to the start, whose
// policy set digest is the decision's (trunk-check TRK-004, decision 0542).
func (c *checker) allowedAgain(ctx context.Context, i int, made *eventsv1alpha1.DecisionMade, tree string) error {
	for _, parent := range c.history[i+1 : c.start+1] {
		l, err := c.level(ctx, parent.Name)
		if err != nil {
			return err
		}
		if !l.ok || l.digest != made.GetPolicySetDigest() {
			continue
		}
		d, err := controlplane.Reevaluate(l.config, made, tree)
		if err != nil {
			return unattested("its decision cannot be evaluated again: %v", err)
		}
		if !d.Allow {
			return unattested("its decision, evaluated again, denies the merge by %s: %s",
				strings.Join(d.DeterminingPolicies, ", "), strings.Join(d.Reasons, "; "))
		}
		return nil
	}
	return unattested("no commit before it, back to the start, has a level with the policy set digest %s of its decision", made.GetPolicySetDigest())
}

// level returns the level of the commit, which it reads once.
func (c *checker) level(ctx context.Context, commit string) (*level, error) {
	if l, ok := c.levels[commit]; ok {
		return l, nil
	}
	config, ok, err := c.repo.Level(ctx, commit)
	if err != nil {
		return nil, fmt.Errorf("cannot read the level of strictness at %s: %w", commit, err)
	}
	l := &level{config: config, ok: ok}
	if ok {
		l.digest = controlplane.Digest(config)
	}
	c.levels[commit] = l
	return l, nil
}
