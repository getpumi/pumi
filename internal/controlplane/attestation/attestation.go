// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package attestation is the trunk check: it says, from the repository alone,
// which commits of the trunk's first-parent history Form 31 attests, with the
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

	"form31.dev/form31/api/events"
	attestationv1alpha1 "form31.dev/form31/api/gen/form31/attestation/v1alpha1"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/shared"
)

// The refs of the repository that the trunk check reads.
const (
	startRef = "refs/form31/start"
	notesRef = "refs/notes/form31"
)

// The trailers of the attestation of a merge commit.
const (
	decisionTrailer = "Form31-Decision"
	treeTrailer     = "Form31-Tree"
	logHeadTrailer  = "Form31-Log-Head"
	modeTrailer     = "Form31-Mode"
	kernelTrailer   = "Form31-Kernel"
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
	// Note is its note in refs/notes/form31, or nil when it has none.
	Note []byte
}

// Repository is what the trunk check reads of a repository.
type Repository interface {
	// Trunk returns the trunk branch's name and head commit.
	Trunk(ctx context.Context) (name, head string, err error)
	// Start returns the commit that refs/form31/start names, or "" when the
	// repository has no such ref.
	Start(ctx context.Context) (string, error)
	// History returns the trunk's first-parent history from head, newest
	// first. The commits from reached back, when reached is on it, carry only
	// their names.
	History(ctx context.Context, head, reached string) ([]Commit, error)
	// Level returns the level of strictness at the commit. ok is false when
	// the commit holds no level that loads.
	Level(ctx context.Context, commit string) (level controlplane.Config, ok bool, err error)
	// Profile returns the profile of the lock on the commit head, as
	// <profile>@<version>, or "" for a configuration with no lock.
	Profile(ctx context.Context, head string) (string, error)
}

// Check checks the trunk of repo and returns the report of it. reached is the
// trunk commit that the last check reached, or "" for none: the report then
// lists only the commits after it, and none when the trunk's head is reached
// (trunk-check TRK-006, decision 0544). When reached is not on the trunk's
// first-parent history, every commit is checked. A commit with no note takes
// its decision from logDecisions, which maps commits to decision.made events
// and may be nil (TRK-009). It fails when the repository has no start, or one
// off the trunk's first-parent history (TRK-002).
func Check(ctx context.Context, repo Repository, logDecisions map[string]*cloudeventsv1.CloudEvent, reached string) (*attestationv1alpha1.TrunkReport, error) {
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
	if head == reached {
		return &attestationv1alpha1.TrunkReport{Trunk: name, TrunkCommit: head, Start: start}, nil
	}
	history, err := repo.History(ctx, head, reached)
	if err != nil {
		return nil, fmt.Errorf("cannot read the first-parent history of the trunk %s at %s: %w", name, head, err)
	}
	at := slices.IndexFunc(history, func(c Commit) bool { return c.Name == start })
	if at < 0 {
		return nil, fmt.Errorf("%s names the commit %s, which is not on the first-parent history of the trunk %s", startRef, start, name)
	}
	// The commits from the one the last check reached back are not listed.
	end := slices.IndexFunc(history, func(c Commit) bool { return c.Name == reached })
	if end < 0 {
		end = len(history)
	}
	profile, err := repo.Profile(ctx, head)
	if err != nil {
		return nil, err
	}
	report := &attestationv1alpha1.TrunkReport{Trunk: name, TrunkCommit: head, Start: start, Profile: profile}
	c := &checker{repo: repo, history: history, start: at, logDecisions: logDecisions, levels: map[string]*level{}}
	for i, commit := range history[:end] {
		out := &attestationv1alpha1.TrunkReport_Commit{Commit: commit.Name, Date: timestamppb.New(commit.Date)}
		if i >= at {
			out.Status = attestationv1alpha1.TrunkReport_Commit_STATUS_BEFORE_FORM31
		} else if err := c.judge(ctx, i, out); err != nil {
			return nil, err
		}
		count(report, out.GetStatus())
		report.Commits = append(report.Commits, out)
	}
	return report, nil
}

// count counts a commit of the status in the report.
func count(report *attestationv1alpha1.TrunkReport, status attestationv1alpha1.TrunkReport_Commit_Status) {
	switch status {
	case attestationv1alpha1.TrunkReport_Commit_STATUS_ATTESTED:
		report.Attested++
	case attestationv1alpha1.TrunkReport_Commit_STATUS_UNATTESTED:
		report.Unattested++
	case attestationv1alpha1.TrunkReport_Commit_STATUS_BEFORE_FORM31:
		report.BeforeForm31++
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

// attested returns the Form31-Decision of the commit at index i when it is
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

// attestationTrailers returns the five Form 31- trailers of the message's trailer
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
	// Form 31 writes every decision with its mode, so a decision with none is
	// not one that Form 31 published.
	var mode string
	switch made.GetMode() {
	case eventsv1alpha1.DecisionMade_MODE_ENFORCED:
		mode = "enforced"
	case eventsv1alpha1.DecisionMade_MODE_SHADOW:
		mode = "shadow"
	case eventsv1alpha1.DecisionMade_MODE_UNSPECIFIED:
		return nil, unattested("its decision.made %s has no mode", e.GetId())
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
