// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/cedar-policy/cedar-go"

	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane/blobstore"
	"form31.dev/form31/internal/controlplane/projections"
)

// Config is how the wiring sets up the embedded control plane: the
// policies of the pinned sets, the lock that pins them, the profile
// settings, the hard caps and the project.
type Config struct {
	// Policies are the policy files beside the core invariants and the core
	// policies of the workflow actions, which the control plane always adds
	// (decisions 0142 and 0169): the policies of the pinned sets, the
	// public set's first (choose-how-strict LVL-001).
	Policies []PolicyFile
	// Lock is the lock file that chose the level, or none, named by its
	// path in the repository. The policy set digest covers it
	// (choose-how-strict LVL-006).
	Lock PolicyFile
	// Settings are the profile settings that the actions read.
	Settings Settings
	// Shadow are the settings of the shadow profile that the lock names, or nil
	// when it names none. With them each decision of a gate is followed by a
	// decision that the control plane only records (shadow-profile SHD-002).
	// Only the control plane reads them.
	Shadow *Settings
	// HardCaps are the project's hard caps (decision 0147).
	HardCaps policy.Caps
	// Project is the project that the plans are in.
	Project Project
	// Clock is the source of time of the lease timers and of Claim's wait;
	// the operating system's clock when it is nil. It is not the clock of the
	// event log's time attribute: the wiring that sets it gives the same clock
	// to embeddedlog.Open with embeddedlog.WithClock (requirement WAI-004).
	Clock Clock
	// LeaseTimeout is how long a lease lasts unless a heartbeat renews it;
	// DefaultLeaseTimeout when it is 0.
	LeaseTimeout time.Duration
	// ExpireLeasesAtStart makes New expire at once each lease that the log
	// holds as current, with the lease.expired that its timeout would
	// write, instead of setting its timer again. The wiring sets it when the
	// only runner runs in the control plane's own process, as in embedded
	// mode, and the process holds the log's exclusive lock, so that a lease
	// in the log belonged to a runner that has ended (decision 0588).
	ExpireLeasesAtStart bool
	// Stopping is closed when the process of the control plane begins to stop,
	// or nil. No lease expires from then on, because its runner stops with the
	// process, so the next start expires it as one whose process ended
	// (requirement SVC-008, decision 0761).
	Stopping <-chan struct{}
	// Logger takes the errors that a call goes on after, such as a
	// usage.recorded that the log failed to append (decision 0686); the
	// default logger when it is nil.
	Logger *slog.Logger
	// ClaimWait is how long Claim waits for an invocation before it returns
	// none; DefaultClaimWait when it is 0.
	ClaimWait time.Duration
	// Blobs is the blob store from which ReadLog reads an invocation's
	// stored log, or nil (decision 0232).
	Blobs blobstore.Store
	// Workflow is the definition of the workflow that the kernel runs,
	// which GetWorkflow returns, or nil.
	Workflow *workflowv1alpha1.Workflow
	// RefinementWorkflow is the definition of the refinement workflow,
	// which a refinement plan runs and GetWorkflow returns beside the
	// workflow (decision 0337), or nil.
	RefinementWorkflow *workflowv1alpha1.Workflow
	// ExtraProjections are projections of facts of the catalog that no
	// projection of the projections package gives. New refuses one for a fact
	// that a registered projection gives or that the catalog does not have.
	// The wiring of f31 gives none; tests give fixed facts with them.
	ExtraProjections []projections.Projection
}

// DefaultLeaseTimeout is the lease timeout when the wiring sets none.
const DefaultLeaseTimeout = 30 * time.Second

// DefaultClaimWait is how long Claim waits when the wiring sets no wait.
const DefaultClaimWait = 20 * time.Second

// Project is the project of the Cedar resource Plan (decision 0141).
type Project struct {
	// Name is the project's name, the id of its Cedar entity, and the key
	// of the facts kept per project, such as warnings.open.
	Name string
	// ProtectedPaths are the project's protected path patterns.
	ProtectedPaths []string
}

// Settings are the profile settings that the actions of the Cedar schema
// read, one field for each setting of policy.Settings, and the
// parallelism setting, which the kernel reads.
type Settings struct {
	// MaxAttempts is maxAttempts for each gate, by the gate's Cedar action,
	// such as planReview (decision 0044), and, by "in-doubt", for the retry
	// of an invocation in doubt from a state with no gate (decision 0201). A
	// gate with no entry has no maxAttempts, so a decision that reads it
	// denies (decision 0143).
	MaxAttempts map[string]int64
	// OutsideChecksEnforced is outsideChecksEnforced.
	OutsideChecksEnforced []string
	// OutsideChecksWarned is outsideChecksWarned.
	OutsideChecksWarned []string
	// Reviewers is reviewers for each gate, by the gate's Cedar action
	// (decision 0138). A gate with no entry needs 0.
	Reviewers map[string]int64
	// UsageBudget is usageBudget for each gate, by the gate's Cedar action.
	// A gate with no entry has a budget of 0.
	UsageBudget map[string]policy.Caps
	// WarningsCap is warningsCap.
	WarningsCap int64
	// Responses is response for each settable gate, by the gate's Cedar
	// action: enforce or warn. A gate with no entry enforces
	// (warn-instead-of-stop WRN-001).
	Responses map[string]string
	// ApprovalRequired is approvalRequired for each settable gate, by the
	// gate's Cedar action. A gate with no entry requires no approval
	// (warn-instead-of-stop WRN-006).
	ApprovalRequired map[string]bool
	// OtherMaker is otherMaker for the gates planReview, ambiguity and
	// conformance, by the gate's Cedar action: enforce or warn. A gate with no
	// entry has it off, and the configuration file's settings section gives
	// none (judge-from-another-maker MKR-001).
	OtherMaker map[string]string
	// DistinctMakers is distinctMakers for the gates planReview and
	// conformance, by the gate's Cedar action. A gate with no entry has it
	// false (judge-from-another-maker MKR-001).
	DistinctMakers map[string]bool
	// MetricThresholds are the thresholds of the metrics that the level
	// checks, by metric name: a value over its threshold breaches it. Its
	// names are metricsChecked, which the budgets gate reads (metrics
	// MTR-004 and MTR-008). The wiring gives the thresholds to the kernel,
	// which puts them in the document of a measurement (MTR-006).
	MetricThresholds map[string]int64
	// Parallelism is the parallelism setting: how many plans run at once
	// across all tracks (decisions 0172 and 0189). No action of the Cedar
	// schema reads it; the wiring gives it to the kernel. 0 counts as 1.
	Parallelism int
	// AnswersShown is the show_answers setting of the gate ambiguity: whether
	// the second opinion's task shows the planning agent's answers. No action
	// of the Cedar schema reads it; the wiring gives it to the kernel. False is
	// blind (blind-second-opinion BSO-002, decision 0432).
	AnswersShown bool
}

// hardCaps is the name of the context attribute that holds the hard caps.
const hardCaps = "hardCaps"

// Enforce is the response of a gate that the profile gives none, and Warn
// the response of a gate that warns instead of stopping
// (warn-instead-of-stop WRN-001). Warn is also the value of the @response
// annotation of the policy that passes a warned gate.
const (
	Enforce = "enforce"
	Warn    = "warn"
)

// Off is the otherMaker of a gate that the profile gives no requirement of
// another maker (judge-from-another-maker MKR-001). Enforce and Warn are its
// other values.
const Off = "off"

// values returns the settings of a decision about gate as Cedar values, by
// their context names. maxAttempts, reviewers, usageBudget, response,
// approvalRequired, otherMaker and distinctMakers are the gate's own;
// maxAttempts is left out when the gate has none, otherMaker is off and
// distinctMakers false when the gate has none. A retry's gate is the gate it retries, so a retry reads
// that gate's approvalRequired, and the in-doubt retry reads none.
func (s Settings) values(gate string) map[string]cedar.Value {
	response := s.Responses[gate]
	if response == "" {
		response = Enforce
	}
	otherMaker := s.OtherMaker[gate]
	if otherMaker == "" {
		otherMaker = Off
	}
	values := map[string]cedar.Value{
		"approvalRequired":      cedar.Boolean(s.ApprovalRequired[gate]),
		"distinctMakers":        cedar.Boolean(s.DistinctMakers[gate]),
		"metricsChecked":        stringSet(slices.Sorted(maps.Keys(s.MetricThresholds))),
		"otherMaker":            cedar.String(otherMaker),
		"outsideChecksEnforced": stringSet(s.OutsideChecksEnforced),
		"outsideChecksWarned":   stringSet(s.OutsideChecksWarned),
		"response":              cedar.String(response),
		"reviewers":             cedar.Long(s.Reviewers[gate]),
		"usageBudget":           capsRecord(s.UsageBudget[gate]),
		"warningsCap":           cedar.Long(s.WarningsCap),
	}
	if n, ok := s.MaxAttempts[gate]; ok {
		values["maxAttempts"] = cedar.Long(n)
	}
	return values
}

// stringSet returns the strings as a Cedar set.
func stringSet(in []string) cedar.Set {
	values := make([]cedar.Value, 0, len(in))
	for _, s := range in {
		values = append(values, cedar.String(s))
	}
	return cedar.NewSet(values...)
}

// capsRecord returns caps as the Cedar record of the Usage type.
func capsRecord(c policy.Caps) cedar.Record {
	m := cedar.RecordMap{}
	for name, v := range c.Context() {
		m[cedar.String(name)] = cedar.Long(v)
	}
	return cedar.NewRecord(m)
}
