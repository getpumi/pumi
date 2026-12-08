// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	factsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/facts/v1alpha1"
	forgev1alpha1 "getpumi.dev/pumi/api/gen/pumi/forge/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	"getpumi.dev/pumi/internal/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// checkHeadState refuses the output of a read of the head state that does not
// parse or that is the state of another commit than the document's head commit
// (approved-merge AMG-001).
func (r *run) checkHeadState(output string) error {
	var out factsv1alpha1.HeadState
	if err := protojson.Unmarshal([]byte(output), &out); err != nil {
		return fmt.Errorf("the head state does not parse: %w", err)
	}
	head := r.doc.GetForgeAction().GetHeadCommit().GetName()
	if got := out.GetValue().GetCommit(); got != head {
		return fmt.Errorf("the head state is of another commit, %q, than the head commit %s", got, head)
	}
	return nil
}

// mergePerformed returns the merge.performed of the output of a merge, whose
// subject is the invocation, so that it is no trigger of the plan. It returns an
// error for an output that has no commit, or trailers other than those of the
// merge message, in order (approved-merge AMG-008).
func (r *run) mergePerformed(output string) ([]*cloudeventsv1.CloudEvent, error) {
	var out eventsv1alpha1.MergePerformed
	if err := protojson.Unmarshal([]byte(output), &out); err != nil {
		return nil, fmt.Errorf("the merge's output does not parse: %w", err)
	}
	if out.GetCommit() == "" {
		return nil, errors.New("the merge's output has no merge commit")
	}
	want := shared.Trailers(r.doc.GetForgeAction().GetMergeMessage())
	same := func(a, b *eventsv1alpha1.MergePerformed_Trailer) bool { return proto.Equal(a, b) }
	if !slices.EqualFunc(out.GetTrailers(), want, same) {
		return nil, fmt.Errorf("the merge's output has the trailers %v, and the merge message has the trailers %v", out.GetTrailers(), want)
	}
	e, err := events.New(&out, events.Attributes{
		ID: r.doc.GetInvocation() + "/merge-performed", Source: switchSource,
		Subject: r.doc.GetInvocation(), Tenant: switchTenant,
	})
	if err != nil {
		return nil, fmt.Errorf("the merge could not be written: %w", err)
	}
	return []*cloudeventsv1.CloudEvent{e}, nil
}

// MergeStatus asks the forge adapter of cfg whether the merge of doc, the
// document of a merge, happened, and returns whether it did and the merge
// commit (approved-merge AMG-009). It starts the adapter as for an invocation,
// after checking its SHA-256 and with the variable of the forge's token, with
// the document's forge action changed to merge status and the output
// pumi.forge.v1alpha1.MergeStatus. The log of the run goes to cfg.Output,
// masked as an invocation's is. It claims no lease and reports nothing, so it
// uses neither cfg.Service nor cfg.Blobs. It returns an error when the adapter
// is not started or does not complete, and for an output that does not parse or
// that says merged with no commit.
func MergeStatus(ctx context.Context, cfg Config, doc *runnerv1alpha1.Invocation) (merged bool, commit string, err error) {
	cfg.Service = noLease{}
	if err := cfg.check(); err != nil {
		return false, "", err
	}
	if doc.GetComponent().GetKind() != harnessv1alpha1.Component_KIND_EXTERNAL_ACTION || doc.GetForgeAction() == nil {
		return false, "", fmt.Errorf("runner: the invocation %s is no external action with a forge action", doc.GetInvocation())
	}
	if cfg.Forge != nil {
		if err := hideEnvironment(); err != nil {
			return false, "", fmt.Errorf("runner: the runner's environment, which holds the forge's token, could not be hidden: %w", err)
		}
	}
	repo, err := openRepository(ctx, cfg.Repository)
	if err != nil {
		return false, "", err
	}
	if cfg.Forge != nil {
		repo.hide = cfg.Forge.TokenEnv
	}
	status := proto.CloneOf(doc)
	status.ForgeAction.Kind = harnessv1alpha1.ForgeAction_KIND_MERGE_STATUS
	status.OutputMessage = string((&forgev1alpha1.MergeStatus{}).ProtoReflect().Descriptor().FullName())
	log := &logBuffer{}
	if cfg.Output != nil {
		log.out = &lineWriter{out: cfg.Output, prefix: status.GetInvocation() + ": "}
		defer log.flush()
	}
	r := &run{
		cfg: cfg, repo: repo, claim: &runnerv1alpha1.ClaimResponse{Invocation: status}, claimed: time.Now(),
		doc: status, log: log, budget: status.GetBudget(),
	}
	log.mask(r.forgeToken())
	out, err := r.mergeStatus(ctx)
	if err != nil {
		log.note("the merge status of %s could not be read: %v", status.GetInvocation(), err)
		return false, "", fmt.Errorf("runner: the merge status of %s: %w", status.GetInvocation(), err)
	}
	if !out.GetMerged() {
		return false, "", nil
	}
	return true, out.GetCommit(), nil
}

// mergeStatus runs the forge adapter for the run's merge status in a new
// directory, which it removes after, and returns its answer.
func (r *run) mergeStatus(ctx context.Context) (*forgev1alpha1.MergeStatus, error) {
	dir, err := os.MkdirTemp(r.cfg.WorkDir, "invocation-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	ex, mt, err := r.start(ctx, filepath.Join(dir, "workspace"), filepath.Join(dir, "index"))
	switch {
	case err != nil:
		return nil, err
	case ex.ended != nil:
		return nil, ex.ended
	case ex.capped:
		return nil, errors.New("the forge adapter reached the wall-time limit")
	}
	res, err := resultOf(ex)
	if err != nil {
		return nil, err
	}
	if res.GetStatus() != harnessv1alpha1.Result_STATUS_COMPLETED {
		return nil, fmt.Errorf("the forge adapter ended with the status %v", res.GetStatus())
	}
	parsed, err := r.outputOf(mt, res)
	if err != nil {
		return nil, err
	}
	out := &forgev1alpha1.MergeStatus{}
	if err := protojson.Unmarshal([]byte(parsed), out); err != nil {
		return nil, fmt.Errorf("the output does not parse: %w", err)
	}
	if out.GetMerged() && out.GetCommit() == "" {
		return nil, errors.New("the output says merged and has no merge commit")
	}
	return out, nil
}

// noLease is the RunnerService of a run of the forge adapter that is no
// invocation of the log, such as a merge status: there is no lease to renew and
// no log to send beside the output.
type noLease struct{}

// Claim claims nothing.
func (noLease) Claim(context.Context, *runnerv1alpha1.ClaimRequest) (*runnerv1alpha1.ClaimResponse, error) {
	return &runnerv1alpha1.ClaimResponse{}, nil
}

// Heartbeat renews nothing and cancels nothing.
func (noLease) Heartbeat(context.Context, *runnerv1alpha1.HeartbeatRequest) (*runnerv1alpha1.HeartbeatResponse, error) {
	return &runnerv1alpha1.HeartbeatResponse{}, nil
}

// SendLog drops the batch.
func (noLease) SendLog(context.Context, *runnerv1alpha1.SendLogRequest) (*runnerv1alpha1.SendLogResponse, error) {
	return &runnerv1alpha1.SendLogResponse{}, nil
}

// Report drops the report.
func (noLease) Report(context.Context, *runnerv1alpha1.ReportRequest) (*runnerv1alpha1.ReportResponse, error) {
	return &runnerv1alpha1.ReportResponse{}, nil
}
