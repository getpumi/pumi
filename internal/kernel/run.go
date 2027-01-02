// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package kernel

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"form31.dev/form31/api/events"
	attestationv1alpha1 "form31.dev/form31/api/gen/form31/attestation/v1alpha1"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	"form31.dev/form31/api/gen/form31/controlplane/v1alpha1/controlplanev1alpha1connect"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	forgev1alpha1 "form31.dev/form31/api/gen/form31/forge/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/kernel/workflow"
	"form31.dev/form31/internal/shared"
)

// Source is the source attribute of the events that the kernel appends
// (decision 0133).
const Source = "/kernel"

// InDoubt is the trigger that a transition.fired names when the kernel
// recovers an invocation in doubt, whose last lease ended with no result
// (decisions 0191, 0199 and 0200).
const InDoubt = string(workflow.InDoubt)

// escalate is the Cedar action of the transitions that escalate a plan to a
// person; firing one appends escalation.raised (decision 0169).
const escalate = "escalate"

// Config is what the wiring gives the kernel to run the plans of the log
// (decisions 0180 and 0198).
type Config struct {
	// Client is the kernel's client of the control plane, with the
	// kernel's identity.
	Client controlplanev1alpha1connect.ControlPlaneServiceClient
	// Workflow is the workflow the plans run on.
	Workflow *workflow.Workflow
	// Refinement is the refinement workflow, which a plan added with a
	// handoff document runs in place of Workflow (decision 0337). It is
	// required only when the log has such a plan.
	Refinement *workflow.Workflow
	// Base is the part of each invocation document that the wiring sets,
	// such as the component's name and version, the repository and its
	// tree, the image, the capabilities and the budget. The kernel sets the
	// invocation, the idempotency key, the role, the kind of component, the
	// task and the output message from the state that invokes.
	//
	// Base's capabilities are the ceiling: checks and external actions keep
	// them, and an agent run gets the grant of its model role instead
	// (decision 0355).
	Base *runnerv1alpha1.Invocation
	// Grants is the capabilities of each agent role, by the name of its model
	// role (decision 0355). When it is not nil, an agent run whose model role
	// it does not name fails to be requested, with an error that names the
	// role. When it is nil, as in a wiring with no configuration file, agent
	// runs keep Base's capabilities. A state that sets plan_grants replaces
	// the commands of the grant with the project's check commands and the
	// plan's commands, and keeps the rest (decision 0356).
	Grants map[string]*harnessv1alpha1.Capabilities
	// Models is the model and maker of each configured model role, by the
	// role's name, from which the kernel chooses the model role of an
	// arbitration's challenger and arbitrator (arbitration ARB-006, decision
	// 0428). With none, no dispute is argued, and each goes to a person.
	Models map[string]Model
	// Parallelism is the parallelism setting of the control plane: how many
	// plans run at once across all tracks (decisions 0172 and 0189). 0
	// counts as 1.
	Parallelism int
	// AnswersShown is the show_answers setting of the ambiguity gate: whether
	// the second opinion's task lists the planning agent's answers. False is
	// blind (blind-second-opinion BSO-001 and BSO-002, decision 0432).
	AnswersShown bool
	// Resolve asks the adapter of an external action in doubt whether the
	// action happened (decision 0202). The forge adapter of epic E11 gives
	// the first answer; the golden cases give a fake one.
	Resolve func(ctx context.Context, invocation *runnerv1alpha1.Invocation) (happened bool, commit string, err error)
	// KernelVersion is the version of the kernel, which the Form31-Kernel trailer
	// of a merge names (approved-merge AMG-004).
	KernelVersion string
	// Idle, when set, is called each time the kernel has handled every
	// event up to head, the head of the log, and waits for more. The golden
	// cases use it to know when the kernel waits (decision 0183).
	Idle func(head uint64)
	// Trunk, when set, returns the tree and commit of the trunk branch.
	// The kernel calls it when it starts a plan, and that tree is the
	// plan's base tree and the input tree of its first invocation, in place
	// of Base's (decision 0209); the commit is its base commit (decision
	// 0313). After a restart a plan keeps the base tree and commit of its
	// first invocation.requested.
	Trunk func(ctx context.Context) (TrunkHead, error)
	// TrunkBranch is the name of the trunk branch, such as main, which the
	// kernel puts in the forge action of an external action (forge-adapter
	// FRG-003).
	TrunkBranch string
	// HeadCommit, when set, writes the plan's head commit for a tree in the
	// clone and returns its name and its text (merge gates MRG-001). The
	// kernel gives the commit to a check whose state sets head_commit and to
	// the forge action of an external action, and names it in each decision of
	// the dco and outsideChecks gates (MRG-004). A plan with no base commit,
	// or a wiring that sets none, has no head commit.
	HeadCommit func(ctx context.Context, c PlanCommit) (name, text string, err error)
	// Project is the project section of the configuration, which the
	// kernel adds to the task of every agent run (decision 0250).
	Project Project
	// AddChange returns the tree of tree with the files of change, a tree
	// that holds only a plan's change folder, added. The kernel calls it
	// when it starts a plan that was added with a change tree, whose base
	// tree is the trunk's tree with its change folder (decisions 0320 and
	// 0343). It is required only when the log has such a plan.
	AddChange func(ctx context.Context, tree, change string) (string, error)
	// HasFile reports whether the tree holds a file at path, relative to
	// the root of the repository. The kernel asks it about each convention
	// file of Project in the input tree of an agent run, so that it can
	// name a missing one as missing. It is required when Project lists
	// convention files.
	HasFile func(ctx context.Context, tree, path string) (bool, error)
	// ChangedPaths returns the paths of the files that differ between the trees
	// from and to, from which the kernel names the living specs that the archive
	// step changed in a push and a merge (merge-message MSG-004). Without it
	// they name none.
	ChangedPaths func(ctx context.Context, from, to string) ([]string, error)
	// Identities holds, by person, the name and address that Form 31 publishes for
	// the person in the Reviewed-by trailer of a merge (merge-message MSG-006).
	Identities map[string]string
	// Reviewers holds, by gate, the reviewers setting of the profile: how many
	// results a round of the runs of a state with that gate needs before the
	// kernel fires the state's result transition. A gate with no entry, or an
	// entry below 1, needs one (requirement JDG-008).
	Reviewers map[string]int64
	// MetricThresholds holds the level's metric thresholds, by metric name
	// (metrics MTR-004). The kernel gives them to the invocation of each
	// state that sets metric_thresholds, as the document's thresholds. When
	// there are none, it starts no invocation for such a state and decides
	// the state's transitions as the plan enters it (MTR-006).
	MetricThresholds map[string]int64
	// Wrote, when set, is called after each write of the kernel to the log,
	// an Append or a Decide, with the position of its last event. The
	// golden cases restart at each of them (decision 0182).
	Wrote func(position uint64)
	// CheckTrunk, when set, checks the trunk and returns its report, with the
	// decision.made of each merge that the log holds, by commit, for the
	// commits whose note the clone lacks. The kernel calls it when it starts,
	// before it starts a plan from the trunk and after each merge.performed,
	// with the trunk commit that its last check that succeeded reached, or ""
	// before the first, so that the report lists only the commits after it,
	// and records the unattested commits that no trunk.unattested of the log
	// names (trunk-check TRK-006, TRK-007 and TRK-009, decision 0544).
	CheckTrunk func(ctx context.Context, logDecisions map[string]*cloudeventsv1.CloudEvent, reached string) (*attestationv1alpha1.TrunkReport, error)
	// TrunkCheckFailed, when set, is given the error of a trunk check that
	// failed. The next check checks the same commits.
	TrunkCheckFailed func(error)
	// Start, when set, returns the start of the trunk check, which it writes
	// first when the clone has none. The kernel puts it in the forge action of
	// a push and of a merge (trunk-check TRK-008).
	Start func(ctx context.Context) (string, error)
}

// fired is what the kernel keeps of a transition.fired of a plan.
type fired struct {
	id   string
	plan string
	to   string
}

// decision is what the kernel keeps of a decision.made.
type decision struct {
	id     string
	action string
	allow  bool
	// policies are the ids of the policies that determined the outcome,
	// which an escalation's question names (warn-instead-of-stop WRN-012).
	policies []string
}

// kernel is the state of the run of every plan of the log, which the
// kernel projects from the log (decision 0018).
type kernel struct {
	cfg    Config
	states map[string]*workflowv1alpha1.State
	// refinementStates are the states of the refinement workflow, or nil
	// when the wiring gives none (decision 0337).
	refinementStates map[string]*workflowv1alpha1.State

	// plans holds the plans that the log adds, by name, and order the same
	// plans in the order they were added.
	plans map[string]*planRun
	order []*planRun
	// invocations holds the plan of each invocation that the log requests,
	// and finished the invocations that finished.
	invocations map[string]*planRun
	finished    map[string]bool
	// refusals holds the refusals that the harness reported in the
	// invocation.result of each invocation that has any (decision 0249).
	refusals map[string][]*harnessv1alpha1.Refusal
	// trees holds the tree of each invocation's result that carries one,
	// until its invocation.finished says whether it moves the plan's tree
	// (decision 0315).
	trees map[string]string
	// requestedIn holds the state of the plan at each invocation.requested
	// of its invocations, until the invocation's invocation.finished says
	// whether it is a stopped run (decision 0348).
	requestedIn map[string]string
	// ruledIn holds, for each arbitrator's invocation, the state in which it was
	// requested, which is the state that ruled, where a person's reversal of its
	// ruling finds the state to go back to (requirement RVS-005).
	ruledIn map[string]string
	// grantRequests holds each grant.requested of the log by its event id, so
	// that the answer to it finds its commands, and grantAsked the invocations
	// of agent runs that have one, so that a restart does not append it again
	// (decisions 0356, 0357 and 0361).
	grantRequests map[string]*eventsv1alpha1.GrantRequested
	grantAsked    map[string]bool
	// asks holds the request of each agent run whose output asks for commands,
	// by invocation (decision 0357).
	asks map[string]*ask
	// excs holds the exception request of each agent run whose output asks for
	// one, by invocation, exceptionRequests each exception.requested of the log by
	// its event id, and exceptionAsked the invocations that have one, so that a
	// restart does not append it again (requirements EXC-001 and EXC-004).
	excs              map[string]*excAsk
	exceptionRequests map[string]*eventsv1alpha1.ExceptionRequested
	exceptionAsked    map[string]bool
	// stops holds the stop of each agent run whose output has one, by
	// invocation (decision 0631).
	stops map[string]*workflowv1alpha1.Stop
	// appliedRulings holds the arbitrators' invocations whose ruling of a request
	// the kernel has applied, so that it applies each once (requirement EXC-008).
	appliedRulings map[string]bool
	// rulingEvents holds each arbitration.ruled of the log by its event id, which
	// a person's reversal names, and appliedReversals the ids of the
	// ruling.reversed events whose reverse the kernel has applied, so that it
	// applies each once (requirements RVS-004 and RVS-005).
	rulingEvents     map[string]*eventsv1alpha1.ArbitrationRuled
	appliedReversals map[string]bool
	// requestOfRun holds the request that the log records for each run that asked,
	// and ruledBy the arbitration.ruled of each arbitrator's run, by invocation,
	// as the kernel indexes the log before it handles it, so that a restart that
	// finds the request or the ruling already written knows them when it handles
	// the event they follow (requirements EXC-004, EXC-006 and EXC-008).
	requestOfRun map[string]*openRequest
	ruledBy      map[string]*eventsv1alpha1.ArbitrationRuled
	// ruled holds the invocations of arbitrators whose arbitration.ruled the
	// log has, so that a restart does not append it again (arbitration
	// ARB-008).
	ruled map[string]bool
	// results holds the invocation.result of each invocation of a plan, which
	// says whether a judge's result is a verdict (requirement EVD-004).
	results map[string]*eventsv1alpha1.InvocationResult
	// bases holds the base tree and commit of each plan's first
	// invocation.requested in the log, which a plan keeps after a restart
	// (decisions 0209 and 0313).
	bases map[string]TrunkHead
	// updates holds the output of each update that the log has a result of,
	// which a plan takes as its new base when the update succeeds (trunk-update
	// UPD-004).
	updates map[string]*forgev1alpha1.Update
	// denied holds, by plan and gate, whether the plan's last decision of the
	// gate denied its tree. After a denial of the conformance gate the next
	// implementing task gets the audit's findings (requirement JDG-003), and
	// after a denial of the scope gate the paths outside the plan (SCP-006),
	// so that the rule of each gate lives only in the policies.
	denied map[planGate]bool
	// documents holds the document of each invocation that the log
	// requests, and resolved the external actions in doubt whose
	// invocation.finished the kernel appended.
	documents map[string]*runnerv1alpha1.Invocation
	resolved  map[string]bool
	// countedReads holds the reads of the reviews that a plan's requests count,
	// and cancelledReads those that the kernel cancelled or gave up on.
	countedReads, cancelledReads map[string]bool
	// replaying is whether the kernel reads the log again as it starts, when it
	// requests and cancels no read of the reviews.
	replaying bool
	// ended holds the invocations whose last lease ended, released or
	// expired, by the event that ended it.
	ended map[string]bool
	// processEnded holds the invocations whose last lease expired because the
	// process that held it ended, as its lease.expired says (requirement
	// SVC-008).
	processEnded map[string]bool
	// firedBy holds the transitions of the plans by the id of their cause,
	// and requestedBy the ids of the causes of the kernel's
	// invocation.requested events.
	firedBy     map[string]fired
	requestedBy map[string]bool
	// decisions holds the decisions by the id of their cause, in log
	// order, and positionOf the position of each event the kernel has read.
	decisions  map[string][]decision
	positionOf map[string]uint64
	// last is the position of the last event the kernel has handled.
	last uint64
	// merges holds the Form31-Decision of each merge.performed by its commit,
	// and recorded the commits that a trunk.unattested of the log names.
	// live is set once the kernel has handled the log it started on,
	// after which a merge.performed runs the trunk check.
	merges   map[string]string
	recorded map[string]bool
	live     bool
	// reached is the trunk commit that the last trunk check that succeeded
	// reached, kept in memory only (decision 0544).
	reached string
}

// planGate names a gate's decisions about one plan: the plan and the gate's
// Cedar action.
type planGate struct{ plan, action string }

// planRun is the state of the run of one plan: the plan's state and what
// the log says about it.
type planRun struct {
	k *kernel
	m *workflow.Machine
	// wf is the workflow the plan runs and states its states by name: the
	// kernel's, or the refinement workflow's when refinement is true, for
	// a plan that a handoff document added (decision 0337).
	wf         *workflow.Workflow
	states     map[string]*workflowv1alpha1.State
	refinement bool
	// handoff is the handoff document that a refinement plan's plan.added
	// keeps, whose parts the tasks of its agent runs get when the state asks
	// for them (decisions 0317 and 0322), or nil for another plan.
	handoff *eventsv1alpha1.PlanAdded_Handoff
	// person is the person who handed a refinement plan's document over,
	// whom the source of its plan.added names, or empty (decision 0342).
	person string
	// changeTree is the tree of the plan's change folder that its
	// plan.added names, or empty (decision 0343).
	changeTree string
	// signedOffBy is the sign-off of the person who added the plan, which its
	// plan.added names, or empty (merge gates MRG-001).
	signedOffBy string
	// commits holds the plan's head commits that headCommit wrote, by parent,
	// tree and title. The plan, its track and its sign-off, the other inputs of
	// the commit, do not change while the plan runs, but its base commit, the
	// parent, moves to the trunk's when an update succeeds (trunk-update
	// UPD-004), and its title changes with a later planning output.
	commits map[commitKey]*harnessv1alpha1.Commit
	// title is the title that the plan's last planning output that asks for
	// nothing gave, as it gave it, or empty (merge-message MSG-002).
	title string
	// trunkMoved is the trunk's head that the plan's last update that succeeded
	// reported, until settleBase takes it as the plan's base (trunk-update
	// UPD-004), and conflicts the paths that update left in conflict, until an
	// implementing run that succeeds resolves them (UPD-006).
	trunkMoved *TrunkHead
	conflicts  []*forgev1alpha1.Update_Conflict
	// review is what the log says of the reviews of the plan's pull request
	// (review-comments RVW-001 to RVW-010 and RVW-012 to RVW-016).
	review reviewState

	// plan, track and dependsOn are what its plan.added says, and added
	// is the id of that event.
	plan      string
	track     string
	dependsOn []string
	added     string
	// state is the plan's state. started is whether the kernel has started
	// the plan: handled the entry into its initial state, which it does
	// only when the plans it depends on have merged and a slot is free
	// (decision 0189).
	state   string
	started bool
	// invocation is the plan's last invocation and requested the id of its
	// invocation.requested; requests counts the plan's invocations.
	invocation string
	requested  string
	requests   int
	// tree is the plan's base tree: the trunk's tree when the plan started
	// (decision 0209) or, after an update of the plan, the trunk's tree that
	// the update merged in (settleBase), in both with the plan's change folder
	// added when the plan was added with a change tree (decision 0343). It is
	// empty when the wiring gives no trunk. commit is the trunk's commit under
	// that tree (decision 0313).
	tree   string
	commit string
	// head is the newest tree that a result of the plan carries, the input
	// tree of its later invocations, or empty before any (decision 0315).
	head string
	// stopped is the last agent run of the plan that ended failed or cap
	// reached, or succeeded and stopped to ask for commands, with a tree in its
	// result, until an invocation of the plan succeeds or another agent run
	// stops with a tree: the retry of its state starts from that tree
	// (decisions 0348, 0351 and 0357). It is nil when there is none.
	stopped *stoppedRun
	// declared are the declared paths of the plan's last planning output,
	// and planned is whether it has one (decision 0250).
	declared []string
	planned  bool
	// noTest are the requirements that the plan's last planning output
	// gives no test, with the reasons (decision 0295).
	noTest []*workflowv1alpha1.PlanningOutput_NoTest
	// narratives is the output of the plan's last spec check, whose
	// narratives the kernel adds to the tasks that ask for them, and
	// coverage the last coverage report, or nil when there is none yet
	// (decisions 0279 and 0294).
	narratives *workflowv1alpha1.SpecCheckOutput
	coverage   *workflowv1alpha1.CoverageReport
	// doorNarratives is the output of the plan's last door check, which the
	// narratives come from when there is one (decision 0333).
	doorNarratives *workflowv1alpha1.NarrativesCheckOutput
	// specFailed is whether the plan's last spec check reported spec.valid
	// false, and findings its findings, which the next planning invocation's
	// task lists (decision 0331).
	specFailed bool
	findings   []string
	// archived is the tree that the plan's last archive step that succeeded
	// left: the tree of the last succeeded check whose state returns the
	// workspace's tree (decisions 0278 and 0282), or the input tree of a later
	// archive round that left no tree (decision 0444). A check whose input tree is
	// that tree is given the plan's change as archived (decision 0378).
	archived string
	// tasksForAPerson are the tasks for a person of the plan's last planning
	// output; personAsked is whether the plan has waited for them, and
	// waitingForPerson whether it waits for them now; personChanges are the
	// paths that the tree of the person's answer changed, which the checks
	// are given (decision 0470).
	tasksForAPerson  []*workflowv1alpha1.PlanningOutput_TaskForAPerson
	personAsked      bool
	waitingForPerson bool
	personChanges    []*harnessv1alpha1.PersonChange
	// checksFailed is whether the plan's last checking result did not pass its
	// input tree, and checkFindings its findings, which the next implementing
	// task lists (decision 0375).
	checksFailed  bool
	checkFindings []string
	// outside are the paths of the plan's last checking result's paths.outside,
	// which the next implementing task lists after the scope gate denied the
	// plan's tree (requirement SCP-006).
	outside []string
	// breaches are the breaches of the thresholds by the plan's last metrics
	// report, which the next implementing task lists after the budgets gate
	// denied the plan's tree (requirement MTR-009).
	breaches []shared.MetricBreach
	// breachesHead is the plan's head tree when the report of breaches
	// arrived. The findings list breaches only while the head is still that
	// tree, so a denial of a newer tree that was not measured lists no unit
	// of an older measurement.
	breachesHead string
	// summary and followUps are those of the plan's last implementation output
	// that asks for nothing, which the push gives the pull request (pull-request
	// PUL-003) and the task of a later implementing run gives that run to
	// rewrite (decision 0682).
	summary   string
	followUps []*workflowv1alpha1.FollowUp
	// writers are the harnesses and models of the agent runs whose result's
	// tree became the plan's tree, in order, each once, and answers follows, by
	// tree, whether each person's last answer about it that counts approved it:
	// what the trailers of the merge message name (decision 0572). mergeDecision is the decision.made of
	// merge that allowed the plan's last move to merge, or empty (approved-merge
	// AMG-004 and AMG-006).
	writers       []codeWriter
	answers       shared.Rejections
	mergeDecision string
	// planText is the plan of the plan's last planning output, and changes
	// its list of changes to the rough definition of done and the
	// background (decision 0326).
	planText string
	changes  []*workflowv1alpha1.PlanningOutput_Change
	// withdrawn are the changes that an earlier planning output of the plan
	// made and its last left out or worded otherwise (decision 0457).
	withdrawn []*workflowv1alpha1.PlanningOutput_Change
	// commands are the commands of the plan's last planning output, which
	// the invocation commandsBy gave, and allowed the commands that a person
	// allowed for the plan, each exactly as written, and refused those that
	// a person refused, with the reasons (decisions 0356 and 0361). Only the
	// requests that name no model role count here.
	commands   []*workflowv1alpha1.PlanningOutput_Command
	commandsBy string
	allowed    []string
	refused    []refusedCommand
	// roleAllowed holds, by model role, the commands that a person allowed to
	// the role's runs for the rest of the plan, each exactly as written, and
	// roleRefused the commands refused to the role, with the reasons, whether
	// by a person's no or because they could not be granted (decision 0357).
	// A command is in at most one of the two for a role: allowRole and
	// refuseRole each take it from the other, so that the later answer wins
	// (requirement ASK-009).
	roleAllowed map[string][]string
	roleRefused map[string][]refusedCommand
	// reviewed is whether the plan has fired a planReview transition, after
	// which an agent run of the plan may not write the requirements of its
	// change (decision 0328), and reopened whether a replan answer has sent the
	// plan back to planning since (decision 0768).
	reviewed, reopened bool
	// round holds the invocations that the plan requested since its last
	// transition.fired, in order, and roundTree the input tree of the first:
	// the runs of one entry into a state, which a state judged by an agent run
	// in the gate role repeats until it has as many results as its reviewers
	// setting (requirement JDG-008).
	round     []string
	roundTree string
	// audit holds the verdicts of the plan's last conformance audit round, each
	// with its reason, which the next implementing task lists after the
	// conformance gate denied the plan's tree. startAuditRound clears it when
	// the first run of an audit round is requested (requirement JDG-003).
	audit []*eventsv1alpha1.VerdictRecorded
	// questions are the open questions of the plan's last planning output,
	// opinion the output of the plan's last second opinion after it whose
	// result was a verdict, and comparison the output of the plan's last compare
	// run. comparisonFresh is whether the comparison is later than the last
	// planning output, so that the next planning task gives the answers with
	// whether they agree (requirements BSO-004, JDG-004 and JDG-007).
	questions       []*workflowv1alpha1.PlanningOutput_Question
	opinion         *workflowv1alpha1.SecondOpinion
	comparison      *workflowv1alpha1.AnswerComparison
	comparisonFresh bool
	// asked holds the questions that a second opinion already answered, so that a
	// planning output that restates one does not ask it again; questions holds
	// only the new ones (shared.NewQuestions, decision 0601).
	asked map[string]bool
	// reviews are the outputs of the plan reviews since the plan's last
	// planning output, whose reasons the next planning task lists (decision
	// 0388).
	reviews []*workflowv1alpha1.PlanReviewOutput
	// uncounted holds, by state, the problems of the state's last result that
	// was no verdict, which the task of its next run lists, until that run is
	// requested (requirement EVD-005).
	uncounted map[string][]string
	// answer is a person's answer to the plan's last escalation, which the
	// tasks of the plan's agent runs give until one of them reports an output,
	// so that the retry of a run that stopped also gets it (decision 0170).
	answer string
	// stopQuestion is the question of the plan's last implementing run that
	// stopped with one, which the tasks give with the answer until an agent run
	// reports an output (decisions 0631 and 0632), and replan whether the
	// plan's last answer sends it back to planning (decision 0632).
	stopQuestion string
	replan       bool
	// planAnswers are the answers that a person gave while the plan was open,
	// oldest first, which every planning task gives until plan review passes the
	// plan (decision 0768).
	planAnswers []planAnswer
	// declaredSinceCheck is true from a planning output until the next check
	// reports the paths outside the plan: the scope gate's findings were about
	// the declared paths that the output replaced (decision 0632).
	declaredSinceCheck bool
	// runs are the plan's invocations, in the order they were requested.
	runs []string
	// dispute is the plan's last arbitration, or nil before any (arbitration
	// ARB-003).
	dispute *dispute
	// rework is the ruling against the work, which the tasks of the plan's
	// agent runs give until one of them reports an output, as a person's
	// answer (arbitration ARB-011).
	rework *workflowv1alpha1.ArbitrationRuling
	// open is the plan's last request, a grant request of an agent run or an
	// exception request, which the plan goes back to the state that asked after
	// (requirements EXC-005 to EXC-007).
	open *openRequest
	// rulings holds the arbitration.ruled of each matter, by matter, and
	// rulingRefused the commands that an arbitration refused for the plan, which
	// are not argued again (requirement EXC-008).
	rulings       map[string]*eventsv1alpha1.ArbitrationRuled
	rulingRefused map[string]bool
	// granted are the exceptions granted for the plan, and excRefused those
	// refused to the runs of each model role, with the reasons (requirements
	// EXC-009 and EXC-012).
	granted    []grantedException
	excRefused map[string][]refusedException
	// waitingApproval is whether the plan waits in a state for a person's yes or
	// no to a granted exception (requirement EXC-010).
	waitingApproval bool
	// reversing is the plan's last ruling.reversed that names a ruling of the
	// plan, which the transitions for a reversal only read, and reversed the
	// reversal that the plan's next agent tasks carry until one reports an
	// output (requirements RVS-005 and RVS-006).
	reversing, reversed *reversal
	// reversedExc are the exceptions that a person's reversal granted, which no
	// agent asks for again, and rulingReversed the
	// commands whose ruling a person reversed, which are not argued again
	// (requirement RVS-003).
	reversedExc    []grantedException
	rulingReversed map[string]bool
}

// refusedCommand is a command that a person refused for a plan, with the
// person's reason (decision 0361).
type refusedCommand struct {
	command, reason string
}

// stoppedRun is a stopped invocation whose tree a retry continues from: the
// invocation, its tree, how it ended and the state it ran in. A run that
// stopped to ask for commands is one (decision 0357).
type stoppedRun struct {
	invocation string
	tree       string
	outcome    eventsv1alpha1.InvocationFinished_Outcome
	state      string
	// asked is whether the run succeeded and stopped to ask for commands
	// (decision 0357).
	asked bool
	// stop is the stop of a run that succeeded and stopped with a question or
	// with what is left, or nil (decision 0631).
	stop *workflowv1alpha1.Stop
	// questioned is whether the stop's question went to a person, which it
	// does only in a state with a transition on questioned (decision 0631).
	questioned bool
}

// TrunkHead is the head of the trunk branch: its commit and the commit's
// tree (decisions 0209 and 0313).
type TrunkHead struct {
	Tree, Commit string
}

// PlanCommit is what the wiring writes the plan's head commit from: the plan,
// its track and its sign-off, `Name <email>` or empty, from its plan.added,
// the plan's base commit as the parent, the tree and the plan's title, which
// shared.PlanTitle gives (merge gates MRG-001, merge-message MSG-002).
type PlanCommit struct {
	Plan, Track, SignedOffBy, Parent, Tree, Title string
}

// commitKey is the parent, the tree and the title of a head commit of a plan.
type commitKey struct{ parent, tree, title string }

// settleBase takes the trunk commit and tree that the plan's last update
// reported as the plan's base commit and base tree, with the plan's change
// folder added when the plan was added with a change tree (trunk-update
// UPD-004).
func (r *planRun) settleBase(ctx context.Context) error {
	if r.trunkMoved == nil {
		return nil
	}
	base := *r.trunkMoved
	if r.changeTree != "" {
		if r.k.cfg.AddChange == nil {
			return fmt.Errorf("the plan %s has a change tree and the kernel cannot add it to the trunk's tree (decision 0343)", r.plan)
		}
		tree, err := r.k.cfg.AddChange(ctx, base.Tree, r.changeTree)
		if err != nil {
			return fmt.Errorf("cannot add the change of the plan %s to the trunk's tree: %w", r.plan, err)
		}
		base.Tree = tree
	}
	r.tree, r.commit = base.Tree, base.Commit
	r.trunkMoved = nil
	return nil
}

// followUpdate takes the update whose output is u, which succeeded with the
// merged tree, as the plan's new base and keeps its conflicts (trunk-update
// UPD-004 and UPD-006). A plan whose change was archived takes the merged tree
// as the tree the archive step left, so that the next archive round compares
// the workspace's openspec folder with the trunk's changes merged in, not with
// the tree from before the update (decisions 0443, 0537 and 0552).
func (r *planRun) followUpdate(u *forgev1alpha1.Update, merged string) {
	r.trunkMoved = &TrunkHead{Tree: u.GetTrunkTree(), Commit: u.GetTrunkCommit()}
	r.conflicts = u.GetConflicts()
	if r.archived != "" && merged != "" {
		r.archived = merged
	}
}

// headCommit returns the plan's head commit of tree, on the plan's base
// commit, which handle settles after each event (see settleBase), or nil when
// the wiring writes none, the plan has no base commit or tree is empty (merge
// gates MRG-004). It asks the wiring for the commit of each parent, tree and
// title once (see commits).
func (r *planRun) headCommit(ctx context.Context, tree string) (*harnessv1alpha1.Commit, error) {
	if r.k.cfg.HeadCommit == nil || r.commit == "" || tree == "" {
		return nil, nil
	}
	title := shared.PlanTitle(r.title, r.plan)
	key := commitKey{r.commit, tree, title}
	if c, ok := r.commits[key]; ok {
		return c, nil
	}
	name, text, err := r.k.cfg.HeadCommit(ctx, PlanCommit{Plan: r.plan, Track: r.track, SignedOffBy: r.signedOffBy, Parent: r.commit, Tree: tree, Title: title})
	if err != nil {
		return nil, fmt.Errorf("cannot write the head commit of the tree %s of the plan %s: %w", tree, r.plan, err)
	}
	c := &harnessv1alpha1.Commit{Name: name, Text: text}
	if r.commits == nil {
		r.commits = map[commitKey]*harnessv1alpha1.Commit{}
	}
	r.commits[key] = c
	return c, nil
}

// Run runs every plan that a plan.added of the log adds on the workflow
// until ctx is done, and returns ctx's error (decisions 0169, 0170, 0182,
// 0189 and 0198). It reads the log with Subscribe. On start it reads the
// log up to its head and rebuilds each plan's state from it, handling any
// trigger that has no transition yet. Then it handles each new event in
// log order. It recovers an invocation in doubt, one whose lease ended
// with no result, when it starts and when the lease ends (decisions 0191
// and 0200 to 0202).
//
// A plan starts when every plan it depends on is in a final state that has
// merged (decision 0197) and fewer plans than the parallelism setting run,
// where a plan runs from its start until it is final; when more plans are
// ready, they start in the order they were added. Starting a plan handles
// the entry into its initial state: invocation.requested when the state
// invokes, caused by the plan.added, and the state's transitions on entry.
// The slots are counted from the log, with no lease events (decision
// 0190). The kernel handles no trigger of a plan that has not started,
// except a cancel.requested, which cancels a plan that waits to start
// (decision 0192).
//
// For a trigger of a plan's state the kernel asks the control plane to
// decide each of the state's transitions for it in file order and fires
// the first one allowed: it appends transition.fired, with the trigger as
// its cause, and, on entry to a state that invokes, invocation.requested
// naming the plan, and, for a transition guarded by escalate,
// escalation.raised. Each event fires at most once: an event is the cause
// of at most one transition.fired, a decision already made for a trigger
// is not made again, and a plan.added is the cause of at most one
// invocation.requested.
func Run(ctx context.Context, cfg Config) error {
	k, err := newKernel(cfg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	head, err := k.head(ctx)
	if err != nil {
		return err
	}
	stream, err := cfg.Client.Subscribe(ctx, &controlplanev1alpha1.SubscribeRequest{})
	if err != nil {
		return fmt.Errorf("cannot subscribe to the log: %w", err)
	}
	defer func() { _ = stream.Close() }()
	known, err := k.receiveUpTo(ctx, stream, head)
	if err != nil {
		return err
	}
	if err := k.start(ctx, known); err != nil {
		return err
	}
	for {
		if err := k.reportIdle(ctx); err != nil {
			return err
		}
		res, err := stream.Receive()
		if err != nil {
			return k.streamError(ctx, err)
		}
		k.index(res.GetEntry())
		if err := k.handle(ctx, res.GetEntry()); err != nil {
			return err
		}
	}
}

// receiveUpTo receives the events of stream up to the position head.
func (k *kernel) receiveUpTo(ctx context.Context, stream controlplanev1alpha1connect.ControlPlaneServiceSubscribeClientStream,
	head uint64,
) ([]*controlplanev1alpha1.Entry, error) {
	var known []*controlplanev1alpha1.Entry
	for head > 0 && (len(known) == 0 || known[len(known)-1].GetPosition() < head) {
		res, err := stream.Receive()
		if err != nil {
			return nil, k.streamError(ctx, err)
		}
		known = append(known, res.GetEntry())
	}
	return known, nil
}

// newKernel returns the kernel of cfg, which has not read the log yet.
func newKernel(cfg Config) (*kernel, error) {
	switch {
	case cfg.Client == nil:
		return nil, errors.New("the kernel has no client of the control plane")
	case cfg.Workflow == nil:
		return nil, errors.New("the kernel has no workflow")
	case cfg.Parallelism < 0:
		return nil, fmt.Errorf("the parallelism setting is %d, want 0 or more", cfg.Parallelism)
	case len(cfg.Project.Conventions) > 0 && cfg.HasFile == nil:
		return nil, errors.New("the project lists convention files and the kernel has no HasFile to read whether the input tree holds them (decision 0250)")
	}
	for i, rule := range cfg.Project.JudgingRules {
		if err := CheckJudgingRule(rule); err != nil {
			return nil, fmt.Errorf("the project's judging_rules[%d] %q: %w (decision 0447)", i, rule, err)
		}
	}
	k := &kernel{
		countedReads: map[string]bool{}, cancelledReads: map[string]bool{},
		cfg: cfg, states: map[string]*workflowv1alpha1.State{}, plans: map[string]*planRun{},
		invocations: map[string]*planRun{}, finished: map[string]bool{}, refusals: map[string][]*harnessv1alpha1.Refusal{},
		trees: map[string]string{}, requestedIn: map[string]string{}, bases: map[string]TrunkHead{}, denied: map[planGate]bool{}, updates: map[string]*forgev1alpha1.Update{},
		grantRequests: map[string]*eventsv1alpha1.GrantRequested{}, grantAsked: map[string]bool{}, asks: map[string]*ask{},
		results: map[string]*eventsv1alpha1.InvocationResult{}, documents: map[string]*runnerv1alpha1.Invocation{}, resolved: map[string]bool{}, ended: map[string]bool{}, processEnded: map[string]bool{}, firedBy: map[string]fired{},
		requestedBy: map[string]bool{}, decisions: map[string][]decision{}, positionOf: map[string]uint64{}, ruled: map[string]bool{},
		excs: map[string]*excAsk{}, stops: map[string]*workflowv1alpha1.Stop{}, exceptionRequests: map[string]*eventsv1alpha1.ExceptionRequested{}, exceptionAsked: map[string]bool{},
		appliedRulings: map[string]bool{}, requestOfRun: map[string]*openRequest{}, ruledBy: map[string]*eventsv1alpha1.ArbitrationRuled{},
		rulingEvents: map[string]*eventsv1alpha1.ArbitrationRuled{}, appliedReversals: map[string]bool{},
		ruledIn: map[string]string{},
		merges:  map[string]string{}, recorded: map[string]bool{},
	}
	for _, s := range cfg.Workflow.Definition().GetStates() {
		k.states[s.GetName()] = s
	}
	if cfg.Refinement != nil {
		k.refinementStates = map[string]*workflowv1alpha1.State{}
		for _, s := range cfg.Refinement.Definition().GetStates() {
			k.refinementStates[s.GetName()] = s
		}
	}
	return k, nil
}

// newPlan returns the run of the plan that a's plan.added, the event id,
// adds, in the workflow's initial state.
//
// A plan.added with a handoff document adds a refinement plan, which runs
// the refinement workflow in place of the workflow (decision 0337). It
// returns an error when the wiring gives the kernel no refinement
// workflow.
func (k *kernel) newPlan(a *eventsv1alpha1.PlanAdded, id, source string) (*planRun, error) {
	r := &planRun{
		k: k, plan: a.GetPlan(), track: a.GetTrack(), dependsOn: a.GetDependsOn(), added: id,
		wf: k.cfg.Workflow, states: k.states, changeTree: a.GetChangeTree(), signedOffBy: a.GetSignedOffBy(),
		roleAllowed: map[string][]string{}, roleRefused: map[string][]refusedCommand{}, uncounted: map[string][]string{},
		excRefused: map[string][]refusedException{}, rulingRefused: map[string]bool{}, rulings: map[string]*eventsv1alpha1.ArbitrationRuled{},
		rulingReversed: map[string]bool{},
	}
	if a.GetHandoff() != nil {
		if k.cfg.Refinement == nil {
			return nil, fmt.Errorf("the plan %s has a handoff document and the kernel has no refinement workflow (decision 0337)", a.GetPlan())
		}
		r.refinement, r.wf, r.states = true, k.cfg.Refinement, k.refinementStates
		r.handoff = a.GetHandoff()
		r.person, _ = strings.CutPrefix(source, personSource)
	}
	r.state = r.wf.Definition().GetInitial()
	// The plan moves only on the transitions that hold under the project's
	// archive step (decision 0296).
	r.m = r.wf.NewMachine(k.cfg.Project.ArchiveStep,
		func(context.Context) (string, error) { return r.state, nil },
		func(_ context.Context, s string) error { r.state = s; return nil },
	)
	return r, nil
}

// streamError returns the error that ends the run when the stream of
// Subscribe ends with err: ctx's error when ctx is done.
func (k *kernel) streamError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("the subscription to the log ended: %w", err)
}

// head returns the head of the log.
func (k *kernel) head(ctx context.Context) (uint64, error) {
	res, err := k.cfg.Client.Query(ctx, &controlplanev1alpha1.QueryRequest{Limit: 1})
	if err != nil {
		return 0, fmt.Errorf("cannot read the head of the log: %w", err)
	}
	return res.GetHead(), nil
}

// reportIdle calls Idle when the kernel has handled every event of the log.
func (k *kernel) reportIdle(ctx context.Context) error {
	if k.cfg.Idle == nil {
		return nil
	}
	head, err := k.head(ctx)
	if err != nil {
		return err
	}
	if head == k.last {
		k.cfg.Idle(head)
	}
	return nil
}

// wrote calls Wrote with position.
func (k *kernel) wrote(position uint64) {
	if k.cfg.Wrote != nil {
		k.cfg.Wrote(position)
	}
}

// final reports whether the plan is in a final state.
func (r *planRun) final() bool {
	return r.states[r.state].GetFinal() != nil
}

// merged reports whether the plan is in a final state that has merged
// (decision 0197).
func (r *planRun) merged() bool {
	return r.states[r.state].GetFinal().GetMerged()
}

// running reports whether the plan holds a slot: it started and is not
// final (decision 0189). A refinement plan holds none (decision 0338).
func (r *planRun) running() bool {
	return r.started && !r.final() && !r.refinement
}

// start handles the events of the log up to its head, known, which it
// indexes first, so that it knows which triggers already fired a
// transition. It then recovers each invocation in doubt that handling
// the log did not.
func (k *kernel) start(ctx context.Context, known []*controlplanev1alpha1.Entry) error {
	for _, e := range known {
		k.index(e)
	}
	// The trunk is checked before any plan can start.
	if err := k.checkTrunk(ctx); err != nil {
		return err
	}
	k.replaying = true
	for _, e := range known {
		if err := k.handle(ctx, e); err != nil {
			return err
		}
	}
	k.replaying = false
	for _, r := range k.order {
		if err := r.recoverInDoubt(ctx); err != nil {
			return err
		}
		if err := r.recoverRead(ctx); err != nil {
			return err
		}
		if err := r.settleReviews(ctx); err != nil {
			return err
		}
	}
	k.live = true
	return k.schedule(ctx)
}

// index records what the kernel needs to know of e ahead of handling it:
// its position, and, for a transition.fired, an invocation.requested of
// the kernel and a decision, the event that caused it, and, for a decision,
// whether it denied its plan's tree, by gate, and, for an
// invocation.finished of the kernel, that it resolved the invocation, so
// that the lease.expired before it does not ask the adapter again, and, for
// a grant.requested, that its invocation has a request, so that the kernel
// does not append one again after a restart (decision 0361).
func (k *kernel) index(entry *controlplanev1alpha1.Entry) {
	e := entry.GetEvent()
	if _, seen := k.positionOf[e.GetId()]; seen {
		return
	}
	k.positionOf[e.GetId()] = entry.GetPosition()
	k.indexTrunk(e)
	cause := e.GetAttributes()[events.ExtensionCause].GetCeString()
	if cause == "" {
		return
	}
	switch e.GetType() {
	case events.TypeTransitionFired:
		var tf eventsv1alpha1.TransitionFired
		if e.GetSource() == Source && unpack(e, &tf) == nil {
			k.firedBy[cause] = fired{id: e.GetId(), plan: tf.GetPlan(), to: tf.GetToState()}
		}
	case events.TypeInvocationRequested:
		if e.GetSource() == Source {
			k.requestedBy[cause] = true
		}
		k.indexBase(e)
	case events.TypeInvocationFinished, events.TypeGrantRequested, events.TypeArbitrationRuled, events.TypeExceptionRequested:
		k.indexOfKernel(e)
	case events.TypeDecisionMade:
		var d eventsv1alpha1.DecisionMade
		// A shadow decision is only a record: it is no denial and no decision
		// for anything that the kernel does (shadow-profile SHD-003).
		if unpack(e, &d) == nil && d.GetMode() != eventsv1alpha1.DecisionMade_MODE_SHADOW {
			k.decisions[cause] = append(k.decisions[cause], decision{
				id: e.GetId(), action: d.GetAction(), allow: d.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW,
				policies: d.GetDeterminingPolicies(),
			})
			k.denied[planGate{d.GetPlan(), d.GetAction()}] = d.GetOutcome() != eventsv1alpha1.DecisionMade_OUTCOME_ALLOW
		}
	}
}

// indexOfKernel records that an invocation.finished of the kernel resolved
// its invocation, that an arbitration.ruled exists for its arbitrator's
// invocation, and that a grant.requested of the kernel exists for its
// invocation. The request comes after the result it is for, so a restart
// that reads the log in order must know of it before it handles that result
// (decision 0361).
func (k *kernel) indexOfKernel(e *cloudeventsv1.CloudEvent) {
	if e.GetSource() != Source {
		return
	}
	switch e.GetType() {
	case events.TypeInvocationFinished:
		var f eventsv1alpha1.InvocationFinished
		if unpack(e, &f) == nil {
			k.resolved[f.GetInvocation()] = true
		}
	case events.TypeGrantRequested:
		var g eventsv1alpha1.GrantRequested
		if unpack(e, &g) == nil {
			k.grantAsked[g.GetInvocation()] = true
			k.requestOfRun[g.GetInvocation()] = &openRequest{id: e.GetId(), grant: &g}
		}
	case events.TypeArbitrationRuled:
		var a eventsv1alpha1.ArbitrationRuled
		if unpack(e, &a) == nil {
			k.ruled[a.GetRulingInvocation()] = true
			k.ruledBy[a.GetRulingInvocation()] = &a
		}
	case events.TypeExceptionRequested:
		var x eventsv1alpha1.ExceptionRequested
		if unpack(e, &x) == nil {
			k.exceptionAsked[x.GetInvocation()] = true
			k.requestOfRun[x.GetInvocation()] = &openRequest{id: e.GetId(), exception: &x}
		}
	}
}

// indexBase records the base tree and commit of the invocation.requested
// e when it is its plan's first: its base tree, or its input tree in a log
// written before decision 0285, and its base commit.
func (k *kernel) indexBase(e *cloudeventsv1.CloudEvent) {
	var req eventsv1alpha1.InvocationRequested
	if unpack(e, &req) != nil {
		return
	}
	if _, ok := k.bases[req.GetPlan()]; ok {
		return
	}
	doc, err := events.Document(&req)
	if err != nil {
		return
	}
	in := doc.GetInput()
	base := TrunkHead{Tree: in.GetBaseTree(), Commit: doc.GetBaseCommit()}
	if base.Tree == "" {
		base.Tree = in.GetTree()
	}
	k.bases[req.GetPlan()] = base
}

// subjectOf returns the subject attribute of e.
func subjectOf(e *cloudeventsv1.CloudEvent) string {
	return e.GetAttributes()["subject"].GetCeString()
}

// unpack reads the data of e into data.
func unpack(e *cloudeventsv1.CloudEvent, data proto.Message) error {
	return e.GetProtoData().UnmarshalTo(data)
}

// handle handles the event of entry in log order: it follows the plans,
// their states and invocations, fires the transition of a trigger of a
// started plan's state, and then starts the plans that may start. A
// trigger that already fired a transition moves the plan to its target at
// once, as when the kernel fired it.
func (k *kernel) handle(ctx context.Context, entry *controlplanev1alpha1.Entry) error {
	if entry.GetPosition() <= k.last {
		return nil
	}
	k.last = entry.GetPosition()
	e := entry.GetEvent()
	if err := k.follow(e); err != nil {
		return err
	}
	if err := k.settleAfter(ctx, e); err != nil {
		return err
	}
	if err := k.fireFor(ctx, e); err != nil {
		return err
	}
	if err := k.recoverEnded(ctx, e); err != nil {
		return err
	}
	if err := k.schedule(ctx); err != nil {
		return err
	}
	return k.settleReviews(ctx)
}

// settleAfter does what the kernel's state needs after it followed e, before
// it fires a transition: it settles each plan's base, gathers the other
// rejections of a read's report, and checks the trunk after a merge once the
// kernel is live.
func (k *kernel) settleAfter(ctx context.Context, e *cloudeventsv1.CloudEvent) error {
	for _, r := range k.order {
		if err := r.settleBase(ctx); err != nil {
			return err
		}
	}
	if r, ok := k.plans[subjectOf(e)]; ok && e.GetSource() != Source {
		if err := r.gatherRejections(ctx, e); err != nil {
			return err
		}
	}
	if k.live && e.GetType() == events.TypeMergePerformed {
		return k.checkTrunk(ctx)
	}
	return nil
}

// recoverEnded recovers the invocation whose lease e ends, when e is a
// lease.released or a lease.expired and the invocation has no result: the
// invocation is in doubt.
func (k *kernel) recoverEnded(ctx context.Context, e *cloudeventsv1.CloudEvent) error {
	if e.GetType() != events.TypeLeaseReleased && e.GetType() != events.TypeLeaseExpired {
		return nil
	}
	r, ok := k.invocations[subjectOf(e)]
	if !ok {
		return nil
	}
	if subjectOf(e) == r.review.read && !k.replaying {
		return r.recoverRead(ctx)
	}
	return r.recoverInDoubt(ctx)
}

// settleReviews settles the reads of the reviews of every plan, unless the
// kernel reads the log again as it starts.
func (k *kernel) settleReviews(ctx context.Context) error {
	if k.replaying {
		return nil
	}
	for _, r := range k.order {
		if err := r.settleReviews(ctx); err != nil {
			return err
		}
	}
	return nil
}

// fireFor fires the transition of the trigger that e is, if any.
func (k *kernel) fireFor(ctx context.Context, e *cloudeventsv1.CloudEvent) error {
	if e.GetType() == events.TypePlanAdded {
		return nil
	}
	if f, ok := k.firedBy[e.GetId()]; ok {
		if r, ok := k.plans[f.plan]; ok {
			r.state = f.to
		}
		return nil
	}
	r, trigger, ok := k.triggerOf(e)
	if !ok {
		return nil
	}
	// A state that has nothing to measure starts no invocation, so its result
	// transitions are decided as the plan enters it (metrics MTR-006). Only
	// the entry becomes a result: one of those transitions always fires at
	// once, so no other trigger finds the plan resting in such a state today,
	// and the check keeps a later change that lets a plan rest there from
	// turning a cancel into a result.
	if inv := r.states[r.state].GetInvoke(); trigger == workflow.Entered && k.skipsMeasurement(inv) {
		trigger = workflow.Result
	} else if trigger == workflow.Result {
		var err error
		if trigger, err = r.checkResult(ctx, e); err != nil || trigger == "" {
			return err
		}
	}
	ts, err := r.m.Transitions(ctx, trigger)
	if err != nil || len(ts) == 0 {
		return err
	}
	return r.fire(ctx, e, string(trigger), ts)
}

// skipsMeasurement reports whether inv is the invocation of a state that
// measures the code against the level's thresholds, and the level has none:
// there is nothing to measure, so the kernel starts no invocation for it
// (metrics MTR-006). It is not the policy gate.budgets.unmeasured, which
// denies a level that has thresholds and no measurement.
func (k *kernel) skipsMeasurement(inv *workflowv1alpha1.Invoke) bool {
	return inv.GetMetricThresholds() && len(k.cfg.MetricThresholds) == 0
}

// thresholdsOf returns a copy of the level's metric thresholds for the
// invocation inv when its state sets metric_thresholds, and none otherwise, so
// that no other adapter gets them (metrics MTR-004 and MTR-006).
func (k *kernel) thresholdsOf(inv *workflowv1alpha1.Invoke) map[string]int64 {
	if !inv.GetMetricThresholds() {
		return nil
	}
	return maps.Clone(k.cfg.MetricThresholds)
}

// checkResult checks the result e of the plan's last invocation and returns
// the trigger to fire: what checkAsk and checkCommands say; in-doubt for a
// judge's result that is no verdict, so that the judge runs again (decisions
// 0201 and 0424, requirement EVD-004); and, for a state judged by several runs
// whose round is not complete, none, after it asked for the next run. A state
// judged by several runs fires its result transition on the last result only
// (requirement JDG-008). An arbitrator's ruling that is a verdict is recorded
// first (arbitration ARB-008).
func (r *planRun) checkResult(ctx context.Context, e *cloudeventsv1.CloudEvent) (workflow.Trigger, error) {
	// A run that stopped with a question or with what is left asks for nothing
	// else (decision 0631).
	if s := r.k.stops[r.invocation]; s != nil {
		return r.checkStop(s), nil
	}
	trigger, err := r.checkAsk(ctx, e)
	if err != nil || trigger != workflow.Result {
		return trigger, err
	}
	if trigger, err = r.checkCommands(ctx, e); err != nil || trigger != workflow.Result {
		return trigger, err
	}
	// A run that does not propose exactly once for each comment to triage
	// failed (review-comments RVW-010).
	if protoreflect.FullName(r.k.documents[r.invocation].GetOutputMessage()) == proposalsOutput {
		if _, ok := r.proposalsOf(r.invocation); !ok {
			return workflow.Failed, nil
		}
	}
	if len(r.k.noVerdict(r.invocation)) > 0 {
		return workflow.InDoubt, nil
	}
	// The arbitrator's ruling is recorded before the transitions are decided
	// on it (arbitration ARB-008).
	if err := r.recordRuling(ctx, e); err != nil {
		return "", err
	}
	more, err := r.requestJudge(ctx, e)
	if err != nil || more {
		return "", err
	}
	return workflow.Result, nil
}

// noVerdict returns the problems that make the result of the invocation no
// verdict, or none (requirement EVD-004).
func (k *kernel) noVerdict(invocation string) []string {
	return shared.NoVerdict(k.documents[invocation].GetOutputMessage(), k.results[invocation])
}

// checkAsk checks whether the result e of the plan's last invocation is an
// agent run that stopped to ask for commands, and returns the trigger to fire
// (decision 0357, requirements ASK-004 and ASK-010). It returns result for an
// output that does not ask. It returns failed when a command cannot be granted:
// one that is not one simple command, or any when the run's state has no
// transition on asked; it appends nothing then. Otherwise it appends
// grant.requested, caused by e, with the plan, the run, its model role and
// state and each command once, unless the log has the invocation's request,
// and returns asked.
func (r *planRun) checkAsk(ctx context.Context, e *cloudeventsv1.CloudEvent) (workflow.Trigger, error) {
	if x := r.k.excs[r.invocation]; x != nil {
		return r.checkException(ctx, e, x)
	}
	a := r.k.asks[r.invocation]
	if a == nil {
		return workflow.Result, nil
	}
	if len(a.refused) > 0 {
		return workflow.Failed, nil
	}
	if r.k.grantAsked[r.invocation] {
		r.takeRequestOfRun(r.invocation)
		return workflow.Asked, nil
	}
	req := &eventsv1alpha1.GrantRequested{Plan: r.plan, Invocation: r.invocation, ModelRole: a.role, State: a.state}
	listed := map[string]bool{}
	for _, c := range a.commands {
		if listed[c.GetCommand()] {
			continue
		}
		listed[c.GetCommand()] = true
		req.Commands = append(req.Commands, &eventsv1alpha1.GrantRequested_Command{
			Command: c.GetCommand(), Reason: c.GetReason(), Task: c.GetTask(),
		})
	}
	ev, err := r.event(req, e.GetId())
	if err != nil {
		return "", err
	}
	if err := r.append(ctx, []*cloudeventsv1.CloudEvent{ev}); err != nil {
		return "", err
	}
	r.k.grantAsked[r.invocation] = true
	r.k.grantRequests[ev.GetId()] = req
	r.openGrant(ev.GetId(), req)
	return workflow.Asked, nil
}

// checkCommands checks the commands of a planning output for the result e of
// the plan's last invocation, and returns the trigger to fire (decisions 0356
// and 0361). It returns failed when the plan is not a refinement plan, the
// invocation is a planning invocation and one of its commands is not one
// simple command, so that the plan goes back to planning by retry or
// escalates, and appends nothing. Otherwise it appends grant.requested, caused
// by e, when some command is beyond the ceiling, the capabilities of Base, and
// no person allowed it for the plan, unless the log has the invocation's
// request, and returns result.
func (r *planRun) checkCommands(ctx context.Context, e *cloudeventsv1.CloudEvent) (workflow.Trigger, error) {
	doc := r.k.documents[r.invocation]
	if r.refinement || protoreflect.FullName(doc.GetOutputMessage()) != planningOutput || r.commandsBy != r.invocation {
		return workflow.Result, nil
	}
	if len(r.notSimple()) > 0 {
		return workflow.Failed, nil
	}
	ceiling := r.k.cfg.Base.GetCapabilities().GetCommands()
	req := &eventsv1alpha1.GrantRequested{Plan: r.plan, Invocation: r.invocation}
	listed := map[string]bool{}
	for _, c := range r.commands {
		if listed[c.GetCommand()] || CommandWithin(c.GetCommand(), ceiling) || slices.Contains(r.allowed, c.GetCommand()) {
			continue
		}
		listed[c.GetCommand()] = true
		req.Commands = append(req.Commands, &eventsv1alpha1.GrantRequested_Command{
			Command: c.GetCommand(), Reason: c.GetReason(), Task: c.GetTask(),
		})
	}
	if len(req.Commands) == 0 || r.k.grantAsked[r.invocation] {
		return workflow.Result, nil
	}
	ev, err := r.event(req, e.GetId())
	if err != nil {
		return "", err
	}
	if err := r.append(ctx, []*cloudeventsv1.CloudEvent{ev}); err != nil {
		return "", err
	}
	r.k.grantAsked[r.invocation] = true
	return workflow.Result, nil
}

// planGrants gives the capabilities of the document of an agent run the
// project's check commands and then each command of the plan's last planning
// output that is one simple command within the ceiling or allowed for the plan
// by a person, without repeats, in place of the commands of the run's grant
// (decision 0356). Its write paths, tools and network stay.
func (r *planRun) planGrants(doc *runnerv1alpha1.Invocation) {
	ceiling := r.k.cfg.Base.GetCapabilities().GetCommands()
	commands := slices.Clone(r.k.cfg.Project.Commands)
	for _, c := range r.commands {
		name := c.GetCommand()
		within := PlanCommandWithin(name, ceiling) || (SimpleCommand(name) && slices.Contains(r.allowed, name))
		if within && !slices.Contains(commands, name) {
			commands = append(commands, name)
		}
	}
	caps := proto.CloneOf(doc.GetCapabilities())
	if caps == nil {
		caps = &harnessv1alpha1.Capabilities{}
	}
	caps.Commands = commands
	doc.Capabilities = caps
}

// follow follows the plans' additions, their invocations, the ends of the
// invocations and their leases.
func (k *kernel) follow(e *cloudeventsv1.CloudEvent) error {
	f, ok := followers[e.GetType()]
	if !ok {
		return nil
	}
	if err := f(k, e); err != nil {
		return fmt.Errorf("the data of the event %s: %w", e.GetId(), err)
	}
	return nil
}

// followers give, by event type, what the kernel follows of an event.
var followers = map[string]func(k *kernel, e *cloudeventsv1.CloudEvent) error{
	events.TypePlanAdded: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var a eventsv1alpha1.PlanAdded
		if err := unpack(e, &a); err != nil {
			return err
		}
		if _, ok := k.plans[a.GetPlan()]; !ok && a.GetPlan() != "" {
			r, err := k.newPlan(&a, e.GetId(), e.GetSource())
			if err != nil {
				return err
			}
			k.plans[r.plan] = r
			k.order = append(k.order, r)
		}
		return nil
	},
	events.TypeInvocationRequested: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var req eventsv1alpha1.InvocationRequested
		if err := unpack(e, &req); err != nil {
			return err
		}
		doc, err := events.Document(&req)
		if err != nil {
			return err
		}
		k.documents[req.GetInvocation()] = doc
		// A read of the reviews beside a wait state is not the state's
		// invocation (review-comments RVW-001).
		if r, ok := k.plans[req.GetPlan()]; ok && doc.GetRejections() != nil {
			r.followRead(req.GetInvocation(), e.GetId())
		} else if ok {
			r.invocation, r.requested = req.GetInvocation(), e.GetId()
			r.requests++
			r.runs = append(r.runs, req.GetInvocation())
			if r.dispute != nil {
				r.dispute.followRun(req.GetInvocation(), doc.GetOutputMessage())
			}
			k.invocations[req.GetInvocation()] = r
			k.requestedIn[req.GetInvocation()] = r.state
			if protoreflect.FullName(doc.GetOutputMessage()) == rulingOutput {
				k.ruledIn[req.GetInvocation()] = r.state
			}
			// The run that was just requested has the problems of the last
			// verdict in its task (requirement EVD-005).
			delete(r.uncounted, r.state)
			r.startAuditRound(doc)
			r.followRound(req.GetInvocation(), doc)
		}
		return nil
	},
	events.TypeEscalationResolved: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var a eventsv1alpha1.EscalationResolved
		if err := unpack(e, &a); err != nil {
			return err
		}
		// The person's answer goes into the task of the plan's next agent
		// run (decision 0170).
		if r, ok := k.plans[subjectOf(e)]; ok {
			r.answer = a.GetAnswer()
			r.followReplan(&a)
			r.keepAnswer(&a)
			r.followPersonAnswer(&a)
			r.followApprovalAnswer(&a)
		}
		return nil
	},
	events.TypeInvocationFinished: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var f eventsv1alpha1.InvocationFinished
		if err := unpack(e, &f); err != nil {
			return err
		}
		k.finished[f.GetInvocation()] = true
		// Only a result that fires the result trigger moves the plan's
		// tree (decisions 0235 and 0315).
		tree, ok := k.trees[f.GetInvocation()]
		delete(k.trees, f.GetInvocation())
		state := k.requestedIn[f.GetInvocation()]
		delete(k.requestedIn, f.GetInvocation())
		r, found := k.invocations[f.GetInvocation()]
		if !found {
			return nil
		}
		if k.documents[f.GetInvocation()].GetRejections() != nil {
			r.followReadEnd(f.GetInvocation(), e.GetId())
			return nil
		}
		// The tree of a run that proposes follow-ups is never the plan's head
		// or a stopped run's tree (review-comments RVW-010).
		if protoreflect.FullName(k.documents[f.GetInvocation()].GetOutputMessage()) == proposalsOutput {
			if proposals, valid := r.proposalsOf(f.GetInvocation()); valid && f.GetOutcome() == eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED {
				r.review.proposals = proposals
			}
			return nil
		}
		// The tree of a run of an arbitration, such as a copy that a side ran
		// experiments on, is never the plan's head or a stopped run's tree
		// (arbitration ARB-002).
		if isArbitration(k.documents[f.GetInvocation()].GetOutputMessage()) {
			if len(k.noVerdict(f.GetInvocation())) == 0 {
				delete(r.uncounted, state)
			}
			return nil
		}
		switch f.GetOutcome() {
		case eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED:
			// The tree that a succeeded archive step left, which the checks
			// that start from it need to know (decision 0378).
			doc := k.documents[f.GetInvocation()]
			switch {
			case ok && doc.GetReturnsTree():
				r.archived = tree
			case doc.GetReturnsTree() && doc.GetArchivedTree() != "":
				// A later archive round that leaves no tree found the
				// workspace's openspec/ folder equal to the archived
				// tree's, but for the ticks of the archived tasks.md
				// (decision 0443), so the tree it passed is archived too
				// (decision 0444). The kernel relies on the archive
				// step's program for that comparison.
				r.archived = doc.GetInput().GetTree()
			}
			// A run that stopped with a question or with what is left is a
			// stopped run whose tree the next run of its state continues from;
			// its tree is not the plan's tree (decisions 0631 and 0633).
			if r.markStopped(f.GetInvocation(), state, tree, ok) {
				return nil
			}
			if r.markAsked(f.GetInvocation(), state, tree, ok) {
				// A run that asks for commands or for an exception stopped: its
				// tree is not the plan's tree, and a run with no tree changes
				// nothing (decisions 0357 and 0348, requirement ASK-008).
				// The request's role, state and tree, the commands that cannot
				// be granted, which are refused to the role, and why an
				// exception cannot be argued are decided here, so that a
				// restart decides them again (requirements ASK-010 and
				// EXC-003).
				if ok {
					r.stopped = &stoppedRun{
						invocation: f.GetInvocation(), tree: tree, outcome: f.GetOutcome(), state: state, asked: true,
					}
				}
				return nil
			}
			// A result that is no verdict leaves the plan's tree and the
			// stopped record as they were, as a run in doubt does
			// (requirement EVD-004).
			if len(k.noVerdict(f.GetInvocation())) > 0 {
				return nil
			}
			// A retry that started from the stopped run's tree continued its
			// work (decision 0348): the stopped run wrote code in the plan's
			// tree, whether or not the retry added to it (decision 0532,
			// approved-merge AMG-004). A retry that added nothing leaves that
			// work as the plan's tree.
			if r.stopped != nil && k.documents[f.GetInvocation()].GetInput().GetTree() == r.stopped.tree {
				r.head = r.stopped.tree
				r.credit(r.stopped.invocation)
			}
			if ok {
				r.head = tree
				r.credit(f.GetInvocation())
			}
			// An update that succeeded moves the plan's base to the trunk's
			// head, and an implementing run that succeeded resolved the
			// conflicts that the update left (trunk-update UPD-004 and
			// UPD-006).
			if u, isUpdate := k.updates[f.GetInvocation()]; isUpdate {
				r.followUpdate(u, tree)
			} else if doc.GetOutputMessage() == string(implementationOutput) {
				r.conflicts = nil
				r.review.sentBack = ""
			} else if doc.GetForgeAction().GetKind() == harnessv1alpha1.ForgeAction_KIND_REVIEWS {
				r.followComments(f.GetInvocation())
			}
			r.stopped = nil
		case eventsv1alpha1.InvocationFinished_OUTCOME_FAILED, eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED:
			// The runner checks the evidence only of a run that succeeded,
			// so a run that did not succeed is not told that its verdict was
			// not counted (requirement EVD-005).
			delete(r.uncounted, state)
			// Only an agent run's stop with a tree is work that a retry
			// continues; a stop with no tree, or a check's, does not
			// replace the stopped record (decision 0351).
			if ok && k.documents[f.GetInvocation()].GetComponent().GetKind() == harnessv1alpha1.Component_KIND_AGENT_RUN {
				r.stopped = &stoppedRun{invocation: f.GetInvocation(), tree: tree, outcome: f.GetOutcome(), state: state}
			}
		// An external action resolved on recovery carries no result and
		// leaves the stopped record as it is.
		case eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED, eventsv1alpha1.InvocationFinished_OUTCOME_RESOLVED_ON_RECOVERY,
			eventsv1alpha1.InvocationFinished_OUTCOME_UNSPECIFIED:
			delete(r.uncounted, state)
		}
		return nil
	},
	events.TypeInvocationResult: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var res eventsv1alpha1.InvocationResult
		if err := unpack(e, &res); err != nil {
			return err
		}
		if len(res.GetRefusals()) > 0 {
			k.refusals[res.GetInvocation()] = res.GetRefusals()
		}
		if res.GetTree() != "" {
			k.trees[res.GetInvocation()] = res.GetTree()
		}
		return k.followOutput(&res)
	},
	events.TypeTransitionFired: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var tf eventsv1alpha1.TransitionFired
		if err := unpack(e, &tf); err != nil {
			return err
		}
		k.followMove(&tf)
		// Before the round ends: a dispute keeps the round's judges.
		k.followArbitration(&tf, e.GetAttributes()[events.ExtensionCause].GetCeString())
		// A new entry into a state starts a new round of its runs.
		if r, ok := k.plans[tf.GetPlan()]; ok {
			r.round, r.roundTree = nil, ""
			r.followPersonWait(tf.GetToState())
			r.waitingApproval = r.waitsForApproval(tf.GetToState())
			if r.readsReviews(tf.GetToState()) {
				r.review.readCause = e.GetId()
			}
			if tf.GetAction() == mergeAction {
				r.mergeDecision = tf.GetDecision()
			}
		}
		return nil
	},
	events.TypeApprovalRecorded: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var a eventsv1alpha1.ApprovalRecorded
		if err := unpack(e, &a); err != nil {
			return err
		}
		if r, ok := k.plans[subjectOf(e)]; ok && r.answers.Follow(&a) {
			r.followRejection(e.GetId(), &a)
		}
		return nil
	},
	// A cancelled read of the reviews is not the plan's running read.
	events.TypeCancelRequested: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var c eventsv1alpha1.CancelRequested
		if err := unpack(e, &c); err != nil {
			return err
		}
		if r, ok := k.invocations[c.GetInvocation()]; ok && r.review.read == c.GetInvocation() {
			r.forgetRead(c.GetInvocation())
		}
		return nil
	},
	events.TypeGrantRequested: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var g eventsv1alpha1.GrantRequested
		if err := unpack(e, &g); err != nil {
			return err
		}
		k.grantRequests[e.GetId()] = &g
		if r, ok := k.plans[g.GetPlan()]; ok {
			r.openGrant(e.GetId(), &g)
		}
		return nil
	},
	events.TypeExceptionRequested: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var x eventsv1alpha1.ExceptionRequested
		if err := unpack(e, &x); err != nil {
			return err
		}
		k.exceptionRequests[e.GetId()] = &x
		if r, ok := k.plans[x.GetPlan()]; ok {
			r.openException(e.GetId(), &x)
		}
		return nil
	},
	events.TypeArbitrationRuled: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var a eventsv1alpha1.ArbitrationRuled
		if err := unpack(e, &a); err != nil {
			return err
		}
		k.rulingEvents[e.GetId()] = &a
		if r, ok := k.plans[a.GetPlan()]; ok {
			r.applyRuling(&a)
		}
		return nil
	},
	// A person's reversal names a ruling of the plan whose subject it is, and
	// the transitions for a reversal only read it (requirement RVS-005).
	events.TypeRulingReversed: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var a eventsv1alpha1.RulingReversed
		if err := unpack(e, &a); err != nil {
			return err
		}
		if r, ok := k.plans[subjectOf(e)]; ok {
			r.followReversal(e.GetId(), &a)
		}
		return nil
	},
	events.TypeGrantAllowed: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var a eventsv1alpha1.GrantAllowed
		if err := unpack(e, &a); err != nil {
			return err
		}
		// The commands of the request count as allowed for that plan, each
		// exactly as written (decision 0361); those of an agent's request,
		// which names a model role, are allowed to that role's runs only
		// (decision 0357).
		if r, ok := k.plans[a.GetPlan()]; ok {
			req := k.requestOf(a.GetPlan(), a.GetRequest())
			if role := req.GetModelRole(); role != "" {
				r.allowRole(role, req.GetCommands())
				return nil
			}
			for _, c := range req.GetCommands() {
				if !slices.Contains(r.allowed, c.GetCommand()) {
					r.allowed = append(r.allowed, c.GetCommand())
				}
			}
		}
		return nil
	},
	events.TypeGrantRefused: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var f eventsv1alpha1.GrantRefused
		if err := unpack(e, &f); err != nil {
			return err
		}
		if r, ok := k.plans[f.GetPlan()]; ok {
			req := k.requestOf(f.GetPlan(), f.GetRequest())
			for _, c := range req.GetCommands() {
				refused := refusedCommand{command: c.GetCommand(), reason: f.GetReason()}
				if role := req.GetModelRole(); role != "" {
					r.refuseRole(role, refused)
					continue
				}
				r.refused = append(r.refused, refused)
			}
		}
		return nil
	},
	events.TypeLeaseGranted: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var g eventsv1alpha1.LeaseGranted
		if err := unpack(e, &g); err != nil {
			return err
		}
		k.ended[g.GetLease()] = false
		return nil
	},
	events.TypeLeaseReleased: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var l eventsv1alpha1.LeaseReleased
		if err := unpack(e, &l); err != nil {
			return err
		}
		k.ended[l.GetLease()] = true
		k.processEnded[l.GetLease()] = false
		return nil
	},
	events.TypeLeaseExpired: func(k *kernel, e *cloudeventsv1.CloudEvent) error {
		var l eventsv1alpha1.LeaseExpired
		if err := unpack(e, &l); err != nil {
			return err
		}
		k.ended[l.GetLease()] = true
		k.processEnded[l.GetLease()] = l.GetProcessEnded()
		return nil
	},
}

// triggerOf returns the started plan and the trigger of its state that e
// is, if any (decision 0170): the result of the state's invocation, or its
// failed or cap_reached by the invocation's outcome (decisions 0203 and
// 0235), the
// entry into the state, as the transition.fired that entered it, or an
// event about the plan from someone other than the kernel. The entry into
// the initial state is handled when the plan starts. Of a plan that has
// not started, only a cancel.requested is a trigger: a person may cancel a
// plan that waits to start (decision 0192).
func (k *kernel) triggerOf(e *cloudeventsv1.CloudEvent) (*planRun, workflow.Trigger, bool) {
	var r *planRun
	trigger := workflow.Trigger("")
	switch e.GetType() {
	case events.TypeInvocationFinished:
		r, trigger = k.resultOf(e), resultTrigger(e)
	case events.TypeTransitionFired:
		r, trigger = k.enteredBy(e), workflow.Entered
	default:
		if p, ok := k.plans[subjectOf(e)]; ok && e.GetSource() != Source && k.answersItsPlan(e) {
			r, trigger = p, workflow.Event(e.GetType())
		}
	}
	if r == nil || trigger == "" || (!r.started && trigger != workflow.Event(events.TypeCancelRequested)) {
		return nil, "", false
	}
	return r, trigger, true
}

// requestOf returns the grant.requested whose id is request when it is a
// request of plan, and nil otherwise, so that an answer never applies one
// plan's request to another plan (decision 0361, PGR-007).
func (k *kernel) requestOf(plan, request string) *eventsv1alpha1.GrantRequested {
	if g := k.grantRequests[request]; g.GetPlan() == plan {
		return g
	}
	return nil
}

// answersItsPlan reports whether e, when it is a grant.allowed or a
// grant.refused, names the plan of its subject and a request of that plan.
// Any other event reports true.
func (k *kernel) answersItsPlan(e *cloudeventsv1.CloudEvent) bool {
	var plan, request string
	switch e.GetType() {
	case events.TypeGrantAllowed:
		var a eventsv1alpha1.GrantAllowed
		if unpack(e, &a) != nil {
			return false
		}
		plan, request = a.GetPlan(), a.GetRequest()
	case events.TypeGrantRefused:
		var f eventsv1alpha1.GrantRefused
		if unpack(e, &f) != nil {
			return false
		}
		plan, request = f.GetPlan(), f.GetRequest()
	default:
		return true
	}
	return plan == subjectOf(e) && k.requestOf(plan, request) != nil
}

// resultTrigger returns the trigger that the invocation.finished e is, by
// its outcome: result when the invocation succeeded, or when it is an
// external action that happened, resolved on recovery (decisions 0202 and
// 0235); failed when it failed (decision 0235); and cap_reached when the
// runner stopped it at its wall-time limit or the model gateway refused
// its calls at its token or cost cap (decisions 0203 and 0228). A cancelled
// invocation is no trigger: its plan was cancelled first (decision 0192).
func resultTrigger(e *cloudeventsv1.CloudEvent) workflow.Trigger {
	var f eventsv1alpha1.InvocationFinished
	if unpack(e, &f) != nil {
		return ""
	}
	switch f.GetOutcome() {
	case eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, eventsv1alpha1.InvocationFinished_OUTCOME_RESOLVED_ON_RECOVERY:
		return workflow.Result
	case eventsv1alpha1.InvocationFinished_OUTCOME_FAILED:
		return workflow.Failed
	case eventsv1alpha1.InvocationFinished_OUTCOME_CAP_REACHED:
		return workflow.CapReached
	case eventsv1alpha1.InvocationFinished_OUTCOME_CANCELLED, eventsv1alpha1.InvocationFinished_OUTCOME_UNSPECIFIED:
		return ""
	}
	return ""
}

// resultOf returns the plan whose current invocation the
// invocation.finished e ends, or nil.
func (k *kernel) resultOf(e *cloudeventsv1.CloudEvent) *planRun {
	var f eventsv1alpha1.InvocationFinished
	if unpack(e, &f) != nil || f.GetInvocation() == "" {
		return nil
	}
	if r, ok := k.invocations[f.GetInvocation()]; ok && r.invocation == f.GetInvocation() {
		return r
	}
	return nil
}

// enteredBy returns the plan whose current state the kernel's
// transition.fired e entered, or nil.
func (k *kernel) enteredBy(e *cloudeventsv1.CloudEvent) *planRun {
	var tf eventsv1alpha1.TransitionFired
	if e.GetSource() != Source || unpack(e, &tf) != nil {
		return nil
	}
	if r, ok := k.plans[tf.GetPlan()]; ok && tf.GetToState() == r.state {
		return r
	}
	return nil
}

// schedule starts, in the order they were added, the plans that may start
// while fewer plans than the parallelism setting run (decisions 0189 and
// 0190). A plan may start when every plan it depends on has merged. A plan
// that was cancelled before it started never starts.
func (k *kernel) schedule(ctx context.Context) error {
	limit := max(k.cfg.Parallelism, 1)
	for _, r := range k.order {
		if r.started || r.final() || !k.mergedAll(r.dependsOn) {
			continue
		}
		// A refinement plan starts as soon as it is added and holds no
		// slot (decision 0338).
		if !r.refinement && k.runningCount() >= limit {
			continue
		}
		if err := r.begin(ctx); err != nil {
			return err
		}
	}
	return nil
}

// runningCount returns how many plans hold a slot.
func (k *kernel) runningCount() int {
	n := 0
	for _, r := range k.order {
		if r.running() {
			n++
		}
	}
	return n
}

// mergedAll reports whether every plan of plans has merged.
func (k *kernel) mergedAll(plans []string) bool {
	for _, p := range plans {
		if r, ok := k.plans[p]; !ok || !r.merged() {
			return false
		}
	}
	return true
}

// begin starts the plan: it handles the entry into its initial state, with
// the plan.added as its trigger. When the state invokes, it appends the
// invocation.requested of its first invocation, caused by the plan.added,
// unless the log has it; then it fires the state's transitions on entry,
// as for any trigger. A state that has nothing to measure starts no
// invocation and fires its transitions on the result instead.
func (r *planRun) begin(ctx context.Context) error {
	r.started = true
	if err := r.readTrunk(ctx); err != nil {
		return err
	}
	initial := r.states[r.state]
	skips := r.k.skipsMeasurement(initial.GetInvoke())
	if inv, ok := initial.GetEntry().(*workflowv1alpha1.State_Invoke); ok && !skips && !r.k.requestedBy[r.added] {
		req, err := r.request(ctx, r.state, inv.Invoke, r.added)
		if err != nil {
			return err
		}
		if err := r.append(ctx, []*cloudeventsv1.CloudEvent{req}); err != nil {
			return err
		}
		r.k.requestedBy[r.added] = true
	}
	if f, ok := r.k.firedBy[r.added]; ok {
		r.state = f.to
		return nil
	}
	// An initial state that has nothing to measure starts no invocation, so
	// its result transitions are decided as the plan starts, as on any entry
	// (metrics MTR-006).
	trigger := workflow.Entered
	if skips {
		trigger = workflow.Result
	}
	ts, err := r.m.Transitions(ctx, trigger)
	if err != nil || len(ts) == 0 {
		return err
	}
	return r.fire(ctx, &cloudeventsv1.CloudEvent{Id: r.added}, string(trigger), ts)
}

// readTrunk reads the trunk's tree and commit for the plan, unless the
// wiring gives no trunk or the plan has its tree. A plan that the log has
// an invocation.requested of keeps that invocation's base, also when the
// trunk moved before a restart (decisions 0209 and 0313).
func (r *planRun) readTrunk(ctx context.Context) error {
	if r.tree != "" || (r.k.cfg.Trunk == nil && r.changeTree == "") {
		return nil
	}
	if base, ok := r.k.bases[r.plan]; ok {
		r.tree, r.commit = base.Tree, base.Commit
		return nil
	}
	// With no trunk, a plan with a change tree adds it to Base's tree.
	head := TrunkHead{Tree: r.k.cfg.Base.GetInput().GetTree()}
	var err error
	if r.k.cfg.Trunk != nil {
		// A commit that reached the trunk since the last check is checked
		// before the plan starts from it (trunk-check TRK-006).
		if err := r.k.checkTrunk(ctx); err != nil {
			return err
		}
		if head, err = r.k.cfg.Trunk(ctx); err != nil {
			return fmt.Errorf("cannot read the trunk's tree for the plan %s: %w", r.plan, err)
		}
	}
	if head.Tree == "" {
		return fmt.Errorf("the trunk has no tree for the plan %s", r.plan)
	}
	// A plan added with a change tree starts from the trunk's tree with its
	// change folder, and its base commit stays the trunk's (decision 0343).
	if r.changeTree != "" {
		if r.k.cfg.AddChange == nil {
			return fmt.Errorf("the plan %s has a change tree and the kernel cannot add it to the trunk's tree (decision 0343)", r.plan)
		}
		if head.Tree, err = r.k.cfg.AddChange(ctx, head.Tree, r.changeTree); err != nil {
			return fmt.Errorf("cannot add the change of the plan %s to the trunk's tree: %w", r.plan, err)
		}
	}
	r.tree, r.commit = head.Tree, head.Commit
	return nil
}

// fire decides the transitions ts for the trigger e in order and fires the
// first one allowed. A decision that the log already has for e is used
// instead of a new one, so that a kernel that stopped between a decision
// and its transition makes no decision twice (decision 0187). When every
// transition is denied, nothing fires. Each denied action is named with
// the policies that denied it, for the question of an escalation
// (warn-instead-of-stop WRN-012). It does not ask for
// arbitrate when the state's gate is not judged by a model or no model role may
// challenge and rule the dispute, and names why in place of a denial, so that
// the next transition fires (arbitration ARB-001 and ARB-006).
func (r *planRun) fire(ctx context.Context, e *cloudeventsv1.CloudEvent, trigger string, ts []workflow.Transition) error {
	var denials, denyingPolicies []string
	made := r.k.madeFor(e.GetId())
	i := 0
	for _, t := range ts {
		var d decision
		switch {
		// The wait for the tasks for a person is taken only when the plan
		// has tasks for a person that it has not waited for (requirement
		// PRS-002); the log says which, so a replay skips the same. It
		// comes before the logged decisions, which hold none for a skipped
		// transition: after it, a restart would give the wait the decision
		// of the next transition.
		case r.skipsPersonWait(t.Target):
			continue
		// A transition for a reversal only is taken only to the reversed
		// ruling's return state (requirement RVS-005). When the kernel finds
		// no such state, it tries none of them, and the question of the
		// escalation that follows says why.
		case r.skipsReversal(t):
			if why := r.noReturnState(); why != "" && !slices.Contains(denials, why) {
				denials = append(denials, why)
			}
			continue
		// A transition for the requester only, to a state other than the one
		// whose run asked, and the wait for a person's approval of an exception
		// that no ruling calls for, are skipped in the same way (requirements
		// EXC-007 and EXC-010).
		// A transition for pending checks is taken only after a read that
		// reported a pending result or none (ci-results CIR-004); the log holds
		// the read's output, so a replay skips the same.
		// A transition for a head that is behind is taken only after a read that
		// reported it, and one for a conflict only after an update that listed
		// conflicts, which also leave only escalate of the state's other result
		// transitions (trunk-update UPD-001 and UPD-006).
		// A transition for an answer that sends the plan back to planning is
		// taken only for such an answer, which skips the others but escalate
		// (decision 0632).
		case r.skipsRequestMove(t), r.skipsChecksPending(t), r.skipsBehind(t), r.skipsForUpdate(t), r.skipsTriage(t),
			r.skipsReplan(t, trigger):
			continue
		case i < len(made) && (t.Action != arbitrateAction || made[i].action == arbitrateAction):
			d = made[i]
			i++
		// Whether to ask for arbitrate is not in the log: it is worked out
		// again from the configuration's models on a replay, so a restart
		// with other model roles between a result's decisions and its
		// transition may ask where the first run did not.
		case t.Action == arbitrateAction && r.noArbitrationFor(trigger) != "":
			denials = append(denials, r.noArbitrationFor(trigger))
			continue
		default:
			var err error
			if d, err = r.decide(ctx, t.Action, e.GetId()); err != nil {
				return err
			}
		}
		if d.allow {
			return r.transition(ctx, e, trigger, t, d, denials, denyingPolicies)
		}
		denials = append(denials, denial(t.Action, d.policies))
		denyingPolicies = append(denyingPolicies, d.policies...)
	}
	return nil
}

// skipsChecksPending reports whether t is a transition for pending checks and
// the result of the plan's last invocation, a read of the check results, holds
// neither a pending result nor no result at all (ci-results CIR-004). A result
// with no output that parses counts as neither.
func (r *planRun) skipsChecksPending(t workflow.Transition) bool {
	if !t.ChecksPending {
		return false
	}
	var out forgev1alpha1.CheckResults
	if parseOutput(r.k.results[r.invocation], &out, "check results") != nil {
		return true
	}
	return len(out.GetResults()) > 0 && !slices.ContainsFunc(out.GetResults(), func(c *eventsv1alpha1.CheckIngested) bool {
		return c.GetResult() == eventsv1alpha1.CheckIngested_RESULT_PENDING
	})
}

// skipsBehind reports whether t is a transition for a head that is behind and
// the result of the plan's last invocation, a read of the head state, does not
// report the head commit not up to date with the trunk. A result with no
// output that parses, or with no state, reports nothing (trunk-update UPD-001).
func (r *planRun) skipsBehind(t workflow.Transition) bool {
	if !t.Behind {
		return false
	}
	var out factsv1alpha1.HeadState
	if parseOutput(r.k.results[r.invocation], &out, "head state") != nil {
		return true
	}
	return out.GetValue() == nil || out.GetValue().GetUpToDate()
}

// skipsForUpdate reports whether t is skipped for the result of the plan's last
// invocation, an update: a transition for a conflict unless the result lists
// conflicting paths, and, after a result that lists any, every other transition
// on the result but escalate (trunk-update UPD-006).
func (r *planRun) skipsForUpdate(t workflow.Transition) bool {
	if !t.Conflict && (t.Trigger != workflow.Result || t.Action == escalate) {
		return false
	}
	if r.k.documents[r.invocation].GetForgeAction().GetKind() != harnessv1alpha1.ForgeAction_KIND_UPDATE {
		return false
	}
	var out forgev1alpha1.Update
	conflicts := parseOutput(r.k.results[r.invocation], &out, "update") == nil && len(out.GetConflicts()) > 0
	return conflicts != t.Conflict
}

// denial returns the words that name the denial of action by the
// policies, for the question of an escalation (warn-instead-of-stop
// WRN-012). With no policy, nothing permitted the action.
func denial(action string, policies []string) string {
	switch len(policies) {
	case 0:
		return action + " denied, as no policy permits it"
	case 1:
		return action + " denied by " + policies[0]
	}
	return action + " denied by " + strings.Join(policies[:len(policies)-1], ", ") + " and " + policies[len(policies)-1]
}

// madeFor returns the decisions that the log has for the trigger id, made
// after it. A permission's decision names the event it allows and comes
// before it, so it is not one of them (decision 0156).
func (k *kernel) madeFor(id string) []decision {
	var out []decision
	at := k.positionOf[id]
	for _, d := range k.decisions[id] {
		if k.positionOf[d.id] > at {
			out = append(out, d)
		}
	}
	return out
}

// decide asks the control plane to decide action for the plan, with the
// plan's last invocation and its input tree, as the head tree, as the keys
// of its facts (decision 0300) and cause as the decision's cause, and
// returns the decision.
func (r *planRun) decide(ctx context.Context, action, cause string) (decision, error) {
	invocation := r.invocation
	if disputed := r.decidedOn(action); disputed != "" {
		invocation = disputed
	}
	keys := &controlplanev1alpha1.FactKeys{
		Invocation: invocation,
		HeadTree:   r.k.documents[invocation].GetInput().GetTree(),
	}
	// The decisions of the dco and outsideChecks gates and of the merge name the
	// plan's head commit of the head tree, which their facts are keyed by (merge
	// gates MRG-004, approved-merge AMG-002).
	if action == dcoAction || action == outsideChecksAction || action == mergeAction {
		head, err := r.headCommit(ctx, keys.HeadTree)
		if err != nil {
			return decision{}, err
		}
		keys.HeadCommit = head.GetName()
	}
	res, err := r.k.cfg.Client.Decide(ctx, &controlplanev1alpha1.DecideRequest{
		Action: action, Plan: r.plan, Cause: cause, Keys: keys,
	})
	if err != nil {
		return decision{}, fmt.Errorf("cannot decide %s for the plan %s: %w", action, r.plan, err)
	}
	// The write of a decision is at most three events: the decision, its warning
	// and its shadow decision (see writeEnd).
	q, err := r.k.cfg.Client.Query(ctx, &controlplanev1alpha1.QueryRequest{After: res.GetPosition() - 1, Limit: 3})
	if err != nil {
		return decision{}, fmt.Errorf("cannot read the decision of %s at %d: %w", action, res.GetPosition(), err)
	}
	if len(q.GetEvents()) == 0 || q.GetEvents()[0].GetPosition() != res.GetPosition() {
		return decision{}, fmt.Errorf("the log has no decision of %s at %d", action, res.GetPosition())
	}
	r.k.wrote(writeEnd(q.GetEvents()))
	r.k.index(q.GetEvents()[0])
	return decision{
		id: q.GetEvents()[0].GetEvent().GetId(), action: action, allow: res.GetOutcome() == eventsv1alpha1.DecisionMade_OUTCOME_ALLOW,
		policies: res.GetDeterminingPolicies(),
	}, nil
}

// writeEnd returns the position where the write of the decision.made that
// starts entries ended: at the shadow decision that the control plane
// appends last in the same write when the lock names a shadow profile
// (shadow-profile SHD-002), or else at the warning.raised that it appends in
// the same write as a warned gate's decision, right after it and caused by it
// (decision 0352), and otherwise at the decision. The shadow decision comes
// after the warning, if there is one, and is caused by the decision.
func writeEnd(entries []*controlplanev1alpha1.Entry) uint64 {
	made := entries[0]
	end := made.GetPosition()
	caused := func(e *cloudeventsv1.CloudEvent) bool {
		return e.GetAttributes()[events.ExtensionCause].GetCeString() == made.GetEvent().GetId()
	}
	rest := entries[1:]
	if len(rest) > 0 && rest[0].GetEvent().GetType() == events.TypeWarningRaised && caused(rest[0].GetEvent()) {
		end, rest = rest[0].GetPosition(), rest[1:]
	}
	if len(rest) > 0 && isShadow(rest[0].GetEvent()) && caused(rest[0].GetEvent()) {
		end = rest[0].GetPosition()
	}
	return end
}

// isShadow reports whether e is a decision.made with MODE_SHADOW.
func isShadow(e *cloudeventsv1.CloudEvent) bool {
	var d eventsv1alpha1.DecisionMade
	return e.GetType() == events.TypeDecisionMade && unpack(e, &d) == nil && d.GetMode() == eventsv1alpha1.DecisionMade_MODE_SHADOW
}

// transition fires t for the trigger e, allowed by d: it appends
// transition.fired with e as its cause, invocation.requested when the
// target invokes, cancel.requested for the plan's running invocation when
// the target is final, and escalation.raised when t escalates, and moves
// the plan to the target. The runner stops an invocation whose cancel it
// learns of in a heartbeat and reports it cancelled, and a result that
// comes after the plan is final fires nothing (decisions 0035 and 0192).
func (r *planRun) transition(ctx context.Context, e *cloudeventsv1.CloudEvent, trigger string, t workflow.Transition,
	d decision, denials, denyingPolicies []string,
) error {
	target := r.states[t.Target]
	waitCause := r.waitCause(trigger, t, denyingPolicies)
	tf, err := r.event(&eventsv1alpha1.TransitionFired{
		Plan: r.plan, FromState: r.state, ToState: t.Target, Trigger: trigger, Decision: d.id, Gate: target.GetGate(), Action: t.Action,
		ChecksPending: t.ChecksPending, WaitCause: waitCause,
		LostRun: r.runsLostAgain(trigger, t),
	}, e.GetId())
	if err != nil {
		return err
	}
	// The invocation that this transition requests is the first that may not
	// write the requirements, or that plans again (decisions 0328 and 0768).
	r.followPlanMove(t)
	// The merge that this transition requests names the decision that allowed it
	// (approved-merge AMG-006).
	if t.Action == mergeAction {
		r.mergeDecision = d.id
	}
	// The invocation that this transition requests is the first that is told
	// of the dispute, or of the ruling against the work (arbitration ARB-003
	// and ARB-011).
	r.openFor(t.Action, trigger, r.state, e.GetId())
	r.enterReviews(t.Target, tf.GetId())
	evs := []*cloudeventsv1.CloudEvent{tf}
	if inv, ok := target.GetEntry().(*workflowv1alpha1.State_Invoke); ok && !r.k.skipsMeasurement(inv.Invoke) {
		req, err := r.request(ctx, t.Target, inv.Invoke, tf.GetId())
		if err != nil {
			return err
		}
		evs = append(evs, req)
	}
	if target.GetFinal() != nil && r.runningInvocation() {
		stop, err := r.event(&eventsv1alpha1.CancelRequested{
			Invocation: r.invocation, Plan: r.plan, RequestedBy: requestedBy(e),
		}, tf.GetId())
		if err != nil {
			return err
		}
		evs = append(evs, stop)
	}
	if t.Action == escalate {
		raised, err := r.event(&eventsv1alpha1.EscalationRaised{
			Plan: r.plan, Question: r.escalationQuestion(trigger, t.Target, denials), WaitCause: waitCause,
		}, tf.GetId())
		if err != nil {
			return err
		}
		evs = append(evs, raised)
	}
	if err := r.append(ctx, evs); err != nil {
		return err
	}
	r.k.firedBy[e.GetId()] = fired{id: tf.GetId(), plan: r.plan, to: t.Target}
	return r.m.Fire(ctx, t.Index)
}

// runsLostAgain reports whether the transition t on trigger runs again an agent
// run that a stop of Form 31 cut off, which uses no attempt (requirement SVC-008). A
// forge action that runs again uses one.
func (r *planRun) runsLostAgain(trigger string, t workflow.Transition) bool {
	return trigger == InDoubt && t.Action == "retry" && t.Target == r.state && r.k.processEnded[r.invocation] &&
		r.k.documents[r.invocation].GetComponent().GetKind() == harnessv1alpha1.Component_KIND_AGENT_RUN
}

// escalationQuestion returns the question of an escalation into the state
// target: the tasks for a person when target waits for them (requirement
// PRS-002), and otherwise what question says of trigger and denials.
func (r *planRun) escalationQuestion(trigger, target string, denials []string) string {
	if r.waitsForPerson(target) {
		return r.personQuestion()
	}
	if r.waitsForApproval(target) {
		return r.approvalQuestion()
	}
	// A run's question is the escalation's question (decision 0631).
	if trigger == string(workflow.Questioned) {
		return r.stopReason(trigger, target)
	}
	return r.question(trigger, denials) + r.stopReason(trigger, target)
}

// runningInvocation reports whether the plan's last invocation was
// requested and has not finished.
func (r *planRun) runningInvocation() bool {
	inv := r.invocation
	return inv != "" && !r.k.finished[inv] && !r.k.resolved[inv]
}

// requestedBy returns who asked for the cancel that the trigger e is, for
// the kernel's cancel of the plan's running invocation: the person who
// cancelled the plan, or the kernel when e is not a cancel.requested.
func requestedBy(e *cloudeventsv1.CloudEvent) string {
	var c eventsv1alpha1.CancelRequested
	if e.GetType() == events.TypeCancelRequested && unpack(e, &c) == nil && c.GetRequestedBy() != "" {
		return c.GetRequestedBy()
	}
	return "kernel"
}

// question returns the question of the escalation of the plan from its
// state on trigger, after the denials. When the result of the plan's last
// invocation has refusals that the harness reported, it names them
// (decision 0249).
func (r *planRun) question(trigger string, denials []string) string {
	q := r.reason(trigger, denials)
	if bad := r.notSimple(); trigger == string(workflow.Failed) && r.commandsBy == r.invocation && len(bad) > 0 {
		q += " Its planning output lists a command that is not one simple command: " + strings.Join(quoted(bad), ", ") + " (decision 0361)."
	}
	if a := r.k.asks[r.invocation]; a != nil && len(a.refused) > 0 && trigger == string(workflow.Failed) {
		names := make([]string, 0, len(a.refused))
		for _, f := range a.refused {
			names = append(names, code(f.command)+": "+f.reason)
		}
		q += " The run asked for commands that cannot be granted: " + strings.Join(names, "; ") + " (decision 0357)."
	}
	q += r.exceptionQuestion(trigger) + r.proposalsQuestion(trigger)
	if a := r.k.asks[r.invocation]; a != nil && trigger == string(workflow.Asked) {
		names := make([]string, 0, len(a.commands))
		for _, c := range a.commands {
			if n := code(c.GetCommand()); !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
		q += " The run asked for the commands " + strings.Join(names, ", ") + " (decision 0357)."
	}
	if refused := shared.Refusals(r.k.refusals[r.invocation]); refused != "" && trigger != InDoubt {
		q += " The harness refused: " + refused + " (decision 0249)."
	}
	return q
}

// reason returns the question of the escalation without the refusals.
func (r *planRun) reason(trigger string, denials []string) string {
	if problems := r.k.noVerdict(r.invocation); trigger == InDoubt && len(problems) > 0 {
		q := fmt.Sprintf("The verdict of the invocation %s of the state %s was not counted: %s (decision 0424).",
			r.invocation, r.state, strings.Join(problems, "; "))
		if len(denials) > 0 {
			q += " Running it again was denied: " + strings.Join(denials, ", then ") + " (decision 0201)."
		}
		return q
	}
	if trigger == InDoubt {
		if len(denials) == 0 {
			return fmt.Sprintf("The lease of the invocation %s of the state %s ended with no result, so it may have run (decisions 0191 and 0199).",
				r.invocation, r.state)
		}
		return fmt.Sprintf("The lease of the invocation %s of the state %s ended with no result, so it may have run, and running it again was denied: %s (decisions 0191 and 0201).",
			r.invocation, r.state, strings.Join(denials, ", then "))
	}
	if trigger == string(workflow.CapReached) {
		return fmt.Sprintf("The invocation %s of the state %s reached a cap of its budget: its wall-time limit, at which the runner stopped it, or its token or cost cap, at which the model gateway refused its calls (decisions 0193, 0203 and 0228).",
			r.invocation, r.state)
	}
	if trigger == string(workflow.Failed) {
		if len(denials) == 0 {
			return fmt.Sprintf("The invocation %s of the state %s failed (decision 0235).", r.invocation, r.state)
		}
		return fmt.Sprintf("The invocation %s of the state %s failed, and running it again was denied: %s (decision 0235).",
			r.invocation, r.state, strings.Join(denials, ", then "))
	}
	if len(denials) == 0 {
		return fmt.Sprintf("The plan escalated from the state %s on %s.", r.state, trigger)
	}
	return fmt.Sprintf("The plan escalated from the state %s on %s: %s.", r.state, trigger, strings.Join(denials, ", then "))
}

// request returns the invocation.requested of the plan's next invocation,
// which the state starts with inv, caused by cause (decisions 0165 and
// 0175). The invocation is <plan>/<n> for the plan's nth invocation, and its
// idempotency key is the invocation, both derived from the log (decision
// 0019). The task of an agent run is the workflow's task text followed by
// the project section, so the text stays the same for every project
// (decision 0250), then the section on what the run may do (decision 0354),
// then the narratives and the coverage report when the
// state asks for them (decision 0298); an external action gets the text
// alone, and a check its task id, which names the check program's
// operation (decision 0297). The retry of the state of the plan's stopped
// agent run starts from that run's tree instead of the plan's, and its task
// ends with the section on earlier work (decision 0348).
func (r *planRun) request(ctx context.Context, state string, inv *workflowv1alpha1.Invoke, cause string) (*cloudeventsv1.CloudEvent, error) {
	return r.requestOn(ctx, state, inv, cause, "")
}

// archivedTreeFor returns the tree that the plan's last archive step that
// succeeded left when doc is the archive step's, against which a later
// round compares the workspace, and "" for any other document (decision
// 0443).
func (r *planRun) archivedTreeFor(doc *runnerv1alpha1.Invocation) string {
	if !doc.GetReturnsTree() {
		return ""
	}
	return r.archived
}

// requestOn returns the invocation.requested of request, on the input tree
// tree when it is not empty: the later runs of a round start from the tree of
// the round's first run, whatever the plan's tree became (requirement JDG-008).
func (r *planRun) requestOn(ctx context.Context, state string, inv *workflowv1alpha1.Invoke, cause, tree string) (*cloudeventsv1.CloudEvent, error) {
	task, ok := r.wf.Task(inv.GetTask())
	if !ok {
		return nil, fmt.Errorf("the state %s names the task %q, which the workflow does not have", state, inv.GetTask())
	}
	doc := proto.CloneOf(r.k.cfg.Base)
	if doc == nil {
		doc = &runnerv1alpha1.Invocation{}
	}
	id := fmt.Sprintf("%s/%d", r.plan, r.requests+1)
	doc.Invocation, doc.IdempotencyKey = id, id
	doc.Role = roleOf[inv.GetRole()]
	if doc.Component == nil {
		doc.Component = &harnessv1alpha1.Component{}
	}
	doc.Component.Kind = kindOf[inv.GetKind()]
	if inv.GetKind() == workflowv1alpha1.Invoke_KIND_CHECK {
		// A check runs the program that the configuration names for its
		// component, whose version is the program's own (decision 0272).
		doc.Component.Name, doc.Component.Version = inv.GetComponent(), ""
		// The archive step's result carries the workspace's tree, and the
		// runner drops the file changes of any other check (decision 0282).
		doc.ReturnsTree = inv.GetReturnsTree()
		doc.ArchivedTree = r.archivedTreeFor(doc)
	}
	if doc.Input == nil {
		doc.Input = &harnessv1alpha1.Input{}
	}
	// An invocation starts from the plan's last result tree, or from its
	// base tree before any result carries one (decisions 0209 and 0315).
	switch {
	case r.head != "":
		doc.Input.Tree = r.head
	case r.tree != "":
		doc.Input.Tree = r.tree
	}
	// The retry of the state that a stopped invocation ran in continues from
	// that invocation's tree; another state starts from the plan's tree
	// (decision 0348).
	var earlier *stoppedRun
	if r.stopped != nil && r.stopped.state == state {
		earlier = r.stopped
		doc.Input.Tree = earlier.tree
	}
	if tree != "" && earlier == nil {
		doc.Input.Tree = tree
	}
	if disputed := r.disputedTree(inv.GetOutputMessage()); disputed != "" {
		doc.Input.Tree = disputed
	}
	// The base tree is the plan's tree, which a check such as the archive
	// step reads from the workspace's .git (decision 0285), and the base
	// commit its trunk commit, the parent of f31 branch (decision 0313).
	doc.Input.BaseTree, doc.BaseCommit = r.tree, r.commit
	doc.Input.Task = task
	if err := r.askedInput(ctx, doc, inv); err != nil {
		return nil, fmt.Errorf("the invocation of the state %s: %w", state, err)
	}
	// An agent run may not write the requirements of the change once plan
	// review has passed the plan, and a check never gets the field (decision
	// 0328).
	doc.FixedPaths = nil
	if inv.GetKind() == workflowv1alpha1.Invoke_KIND_HARNESS {
		if err := r.prepareAgent(ctx, doc, task, state, inv, earlier); err != nil {
			return nil, fmt.Errorf("the invocation of the state %s: %w", state, err)
		}
	}
	doc.OutputMessage = inv.GetOutputMessage()
	return r.requestedEvent(state, inv, doc, cause)
}

// requestedEvent returns the invocation.requested of the document doc of the
// invocation that state starts with inv, caused by cause, with the model role
// of the run: the state's own, except for a challenger's and an arbitrator's
// run, which takes the model role that the kernel chooses and keeps the grant
// of the state's own (arbitration ARB-006).
func (r *planRun) requestedEvent(state string, inv *workflowv1alpha1.Invoke, doc *runnerv1alpha1.Invocation, cause string) (*cloudeventsv1.CloudEvent, error) {
	modelRole, err := r.arbiterOf(inv.GetOutputMessage(), inv.GetModelRole())
	if err != nil {
		return nil, fmt.Errorf("the invocation of the state %s: %w", state, err)
	}
	doc.ModelRole = modelRole
	data, err := events.InvocationRequested(r.plan, doc)
	if err != nil {
		return nil, fmt.Errorf("the invocation of the state %s: %w", state, err)
	}
	return r.event(data, cause)
}

// askedInput sets what only an invocation of a state that asks for it gets, so
// that an adapter that does not know a field never receives it: the project's
// checks (decision 0377), the level's thresholds, which Form 31 compares the
// report to (metrics MTR-004 and MTR-006), the handoff document, which stays
// in the runner's document (requirement EVD-010), the plan's head commit of
// the input tree (merge gates MRG-004), and the forge action of an external
// action (forge-adapter FRG-003).
func (r *planRun) askedInput(ctx context.Context, doc *runnerv1alpha1.Invocation, inv *workflowv1alpha1.Invoke) error {
	doc.Input.ProjectChecks = nil
	if inv.GetProjectChecks() {
		doc.Input.ProjectChecks = r.projectChecks(doc.Input.Tree)
	}
	doc.MetricThresholds = r.k.thresholdsOf(inv)
	// The runner checks the quotes of the handoff document that the run's
	// output cites (requirement EVD-010).
	doc.Handoff = nil
	if inv.GetHandoff() {
		doc.Handoff = proto.CloneOf(r.handoff)
	}
	doc.Input.HeadCommit = nil
	if inv.GetHeadCommit() {
		head, err := r.headCommit(ctx, doc.Input.Tree)
		if err != nil {
			return err
		}
		doc.Input.HeadCommit = head
	}
	return r.forgeAction(ctx, doc, inv)
}

// branchPrefix starts the name of the branch that a plan is pushed to, before
// the plan's name (pull-request PUL-002).
const branchPrefix = "form31/"

// forgeAction sets the forge action of the document of an external action: the
// state's kind of action, the plan's head commit of the input tree, on which
// every action is keyed, and the trunk. A push also gets the plan's branch,
// which is the same for every push of the plan, and the title and the body of
// its pull request, which ends with the merge message as it stands
// (pull-request PUL-002 and PUL-003, approved-merge AMG-005). A merge gets its
// merge message and the decision that allowed it (AMG-003 and AMG-006). Any
// other document has none (forge-adapter FRG-003).
func (r *planRun) forgeAction(ctx context.Context, doc *runnerv1alpha1.Invocation, inv *workflowv1alpha1.Invoke) error {
	doc.ForgeAction, doc.Rejections = nil, nil
	if inv.GetKind() != workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION {
		return nil
	}
	head, err := r.headCommit(ctx, doc.Input.Tree)
	if err != nil {
		return err
	}
	doc.ForgeAction = &harnessv1alpha1.ForgeAction{Kind: inv.GetForgeAction(), HeadCommit: head, Trunk: r.k.cfg.TrunkBranch}
	switch inv.GetForgeAction() {
	case harnessv1alpha1.ForgeAction_KIND_PUSH:
		return r.setPush(ctx, doc.ForgeAction, head, doc.Input.Tree)
	case harnessv1alpha1.ForgeAction_KIND_MERGE:
		if err := r.setStart(ctx, doc.ForgeAction); err != nil {
			return err
		}
		return r.setMerge(ctx, doc.ForgeAction, titleOf(head), doc.Input.Tree)
	case harnessv1alpha1.ForgeAction_KIND_REVIEWS:
		if inv.GetTask() == workflow.ReadReviewsTask {
			doc.Rejections = r.rejectionsOfDocument()
		}
	case harnessv1alpha1.ForgeAction_KIND_COMMENT:
		doc.ForgeAction.Body = r.followUpsBody()
	case harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS, harnessv1alpha1.ForgeAction_KIND_HEAD_STATE,
		harnessv1alpha1.ForgeAction_KIND_MERGE_STATUS, harnessv1alpha1.ForgeAction_KIND_UPDATE,
		harnessv1alpha1.ForgeAction_KIND_UNSPECIFIED:
	}
	return nil
}

// setStart gives the forge action of a push or a merge the start of the trunk
// check, when the wiring gives it (trunk-check TRK-008).
func (r *planRun) setStart(ctx context.Context, action *harnessv1alpha1.ForgeAction) error {
	if r.k.cfg.Start == nil {
		return nil
	}
	start, err := r.k.cfg.Start(ctx)
	if err != nil {
		return fmt.Errorf("cannot read the start of the trunk check for the plan %s: %w", r.plan, err)
	}
	action.Start = start
	return nil
}

// setPush gives the forge action of a push of tree, whose head commit is head,
// the plan's branch, the title and the body of its pull request, which ends with
// the merge message as it stands, and the start of the trunk check
// (pull-request PUL-002 and PUL-003, approved-merge AMG-005).
func (r *planRun) setPush(ctx context.Context, action *harnessv1alpha1.ForgeAction, head *harnessv1alpha1.Commit, tree string) error {
	specsLine, err := r.livingSpecsLine(ctx, tree)
	if err != nil {
		return err
	}
	action.Branch = branchPrefix + r.plan
	action.Title = titleOf(head)
	action.Body = r.pullRequestBody(specsLine)
	if action.Body != "" {
		action.Body = strings.TrimRight(action.Body, "\n") + "\n\n"
	}
	action.Body += r.mergeSection(titleOf(head), specsLine, tree)
	return r.setStart(ctx, action)
}

// titleOf returns the first line of the message of the commit c, which follows
// the blank line after its headers, or "" when c is nil: the plan's title, which
// shared.PlanTitle gave the head commit (pull-request PUL-003).
func titleOf(c *harnessv1alpha1.Commit) string {
	_, message, _ := strings.Cut(c.GetText(), "\n\n")
	title, _, _ := strings.Cut(message, "\n")
	return title
}

// pullRequestBody returns the body of the plan's pull request: the summary of
// its last implementation output that asks for nothing, then specsLine, the line
// on the living specs, followed, when that output lists follow-ups, by the section
// that lists each one's work and reason, each after a blank line (pull-request
// PUL-003, decision 0092). Each follow-up is one list item, so its line breaks
// become spaces.
func (r *planRun) pullRequestBody(specsLine string) string {
	if len(r.followUps) == 0 && specsLine == "" {
		return r.summary
	}
	var b strings.Builder
	if summary := strings.TrimRight(r.summary, "\n"); summary != "" {
		b.WriteString(summary + "\n\n")
	}
	if specsLine != "" {
		b.WriteString(specsLine)
		if len(r.followUps) == 0 {
			return b.String()
		}
		b.WriteString("\n\n")
	}
	b.WriteString("## Proposed follow-up\n")
	for _, f := range r.followUps {
		b.WriteString("\n- " + followUpItem(f))
	}
	return b.String()
}

// followRound records the invocation inv, whose document is doc, in the
// plan's round of runs since its last transition.fired. The first run of a
// round gives the round's input tree (requirement JDG-008).
func (r *planRun) followRound(inv string, doc *runnerv1alpha1.Invocation) {
	if len(r.round) == 0 {
		r.roundTree = doc.GetInput().GetTree()
	}
	r.round = append(r.round, inv)
}

// startAuditRound clears the plan's audit verdicts when the invocation whose
// document is doc is the first run of a conformance audit round, so that the
// next implementing task gives only the reasons of the plan's last round
// (requirement JDG-003). It runs before followRound records the invocation.
func (r *planRun) startAuditRound(doc *runnerv1alpha1.Invocation) {
	if len(r.round) == 0 && protoreflect.FullName(doc.GetOutputMessage()) == verdictOutput {
		r.audit = nil
	}
}

// judges returns how many results the current round of the plan's state needs
// before the state's result transition fires: the profile's reviewers setting
// of the state's gate when the state invokes an agent run in the gate role,
// and otherwise one (requirement JDG-008).
func (r *planRun) judges() int64 {
	s := r.states[r.state]
	inv := s.GetInvoke()
	if inv == nil || inv.GetKind() != workflowv1alpha1.Invoke_KIND_HARNESS || inv.GetRole() != workflowv1alpha1.Invoke_ROLE_GATE || s.GetGate() == "" {
		return 1
	}
	return max(r.k.cfg.Reviewers[s.GetGate()], 1)
}

// requestJudge asks for the next run of a round that has fewer results than
// the state's reviewers setting, caused by the result e, and reports whether
// the round is not complete, so that no transition fires on e. The request
// is appended once: the log tells a kernel that restarts whether it did
// (requirement JDG-008).
func (r *planRun) requestJudge(ctx context.Context, e *cloudeventsv1.CloudEvent) (bool, error) {
	if n := r.judges(); n <= 1 || int64(len(r.round)) >= n {
		return false, nil
	}
	if r.k.requestedBy[e.GetId()] {
		return true, nil
	}
	req, err := r.requestOn(ctx, r.state, r.states[r.state].GetInvoke(), e.GetId(), r.roundTree)
	if err != nil {
		return false, err
	}
	if err := r.append(ctx, []*cloudeventsv1.CloudEvent{req}); err != nil {
		return false, err
	}
	r.k.requestedBy[e.GetId()] = true
	return true, nil
}

// prepareAgent gives the document of an agent run its fixed paths, its
// grant and its task text. The implementing run gets the project's checks and
// the plan's commands in place of its grant's commands (decision 0356).
func (r *planRun) prepareAgent(ctx context.Context, doc *runnerv1alpha1.Invocation, task, state string, inv *workflowv1alpha1.Invoke, earlier *stoppedRun) error {
	doc.FixedPaths = r.fixedPaths(inv)
	if err := r.grant(doc, inv.GetModelRole()); err != nil {
		return err
	}
	if inv.GetPlanGrants() {
		r.planGrants(doc)
	}
	// The commands that a person granted to the model role after its run asked
	// come last, for the rest of the plan (decision 0357).
	r.grantRole(doc, inv.GetModelRole())
	// Every judge and every side of an arbitration may run form31-quote,
	// whatever the configuration grants (quote-index QIX-005, decision 0603).
	if GetsQuoteCommands(r.states[state]) {
		grantQuote(doc)
	}
	canAsk := r.canAsk(state) && canAskIn(inv.GetOutputMessage())
	// A state that tries arbitrate on asked tells its run that an arbitration
	// decides a command within the ceiling and how to ask for an exception
	// (requirements ASK-002 and EXC-002).
	arbitrated := canAsk && r.canArbitrate(state)
	text, err := r.agentTask(ctx, task, r.states[state], doc.GetInput().GetTree(), doc.GetCapabilities(), doc.GetFixedPaths(), askMode{canAsk, arbitrated}, earlier)
	if err != nil {
		return err
	}
	doc.Input.Task = text
	return nil
}

// grant gives the document of an agent run of the model role the grant of
// that role as its capabilities, in place of the ceiling that Base holds
// (decision 0355). With no grants at all, as in a wiring with no
// configuration file, the run keeps Base's capabilities. A model role with no
// grant is an error that names the role. The grant is the role's whole grant
// only for a state that does not set plan_grants; planGrants replaces the
// commands of one that does (decision 0356).
func (r *planRun) grant(doc *runnerv1alpha1.Invocation, modelRole string) error {
	caps, err := r.capabilitiesOf(modelRole)
	if err != nil {
		return err
	}
	doc.Capabilities = proto.CloneOf(caps)
	return nil
}

// capabilitiesOf returns the capabilities that an agent run of the model
// role gets before a state's plan grants: the role's grant, or Base's
// capabilities, the ceiling, when the kernel has no grants at all, as in a
// wiring with no configuration file. A model role with no grant is an error
// that names the role (decision 0355).
func (r *planRun) capabilitiesOf(modelRole string) (*harnessv1alpha1.Capabilities, error) {
	if r.k.cfg.Grants == nil {
		return r.k.cfg.Base.GetCapabilities(), nil
	}
	grant, ok := r.k.cfg.Grants[modelRole]
	if !ok {
		return nil, fmt.Errorf("the configuration gives the model role %q no grant (decision 0355)", modelRole)
	}
	return grant, nil
}

// agentTask returns the task of an agent run that state starts with its
// invocation, on the input tree tree: the task text, the project section,
// and the section on what the run may do, from caps, the capabilities of the
// run's document, and the fixed paths, which says how to ask for a command
// when canAsk is true (decisions 0250, 0354, 0355 and 0357). Then come, when
// the run is a judge (decision 0445), the section with Form 31's judging rules
// and, when the project has rules of its own, the section with them (JRL-001
// and JRL-003, decisions 0422 and 0449). Then comes, when tree is the tree
// that the archive step left, the section on what Form 31 put in the tree
// (SEE-003, decision 0441), then the sections that the state asks for or
// that the plan's state calls for, each with its decision in the body below,
// and last, when earlier is not nil, the section on the earlier work of that
// stopped run (decision 0348).
func (r *planRun) agentTask(ctx context.Context, task string, state *workflowv1alpha1.State, tree string, caps *harnessv1alpha1.Capabilities, fixed []string, ask askMode, earlier *stoppedRun) (string, error) {
	inv := state.GetInvoke()
	section, err := r.projectSection(ctx, tree)
	if err != nil {
		return "", err
	}
	// Every agent run is told what it may do, from the capabilities of the
	// document that the runner gives the adapter (decision 0354).
	section += "\n" + limitsSection(caps, fixed, ask)
	// Every judge gets Form 31's judging rules and then the project's, before the
	// sections that depend on the state, so that no workflow or project can
	// leave them out (JRL-001 and JRL-003, decisions 0422, 0445 and 0449).
	if isJudge(state) {
		section += "\n" + judgingSections(r.k.cfg.Project.JudgingRules)
	}
	// An agent run of any role on the tree that the archive step left is told
	// that Form 31 archived the change (SEE-003, decision 0441).
	if archived, ok := r.archivedSection(tree); ok {
		section += "\n" + archived
	}
	if inv.GetNarratives() {
		section += "\n" + r.narrativesSection()
	}
	if inv.GetCoverage() {
		section += "\n" + r.coverageSection()
	}
	if inv.GetPlanningOutput() {
		section += "\n" + r.planningOutputSection()
	}
	if inv.GetHandoff() {
		section += "\n" + r.handoffSection()
	}
	// The writing of a refinement plan's changes gets the track, the person
	// who handed the document over and the agreement line (decision 0342).
	if inv.GetOutputMessage() == string(refiningOutput) {
		section += "\n" + r.writingSection()
	}
	if inv.GetOutputMessage() == string(planningOutput) {
		planning, err := r.planningSections()
		if err != nil {
			return "", err
		}
		section += planning
	}
	section += r.gateFindingsSections(inv)
	section += r.judgmentSections(inv)
	// A run of an arbitration is told the dispute and what came before it
	// (arbitration ARB-003), and an agent run after a ruling against the work
	// gets it (ARB-011).
	section += r.arbitrationSections(inv)
	section += r.reworkSection()
	// A later implementing run is given the plan's last summary and follow-ups,
	// which its output replaces, to rewrite for the whole change (decision 0682).
	section += r.lastSummarySection(inv)
	// An agent run after a person reversed a ruling is told (requirement RVS-006).
	section += r.reversalSection()
	// An agent run after an exception was granted for the plan, or refused to
	// its model role, is told (requirements EXC-009 and EXC-012).
	section += r.grantedSection()
	section += r.refusedExceptionsSection(inv.GetModelRole())
	// The run that proposes follow-ups is given the comments to triage
	// (review-comments RVW-010).
	section += r.reviewCommentsSection(inv)
	// An agent run after a person refused commands to its model role, or, for
	// planning, after the output listed a command that is not one simple
	// command, gets them with the reasons (decisions 0356, 0357 and 0361).
	if refused, ok := r.refusedSection(inv.GetModelRole(), inv.GetOutputMessage() == string(planningOutput)); ok {
		section += "\n" + refused
	}
	// The next run of a state whose last result was no verdict is told why
	// (requirement EVD-005).
	section += r.uncountedSection(state.GetName())
	// Every planning run gets the answers that a person gave while the plan was
	// open (decision 0768), and any other first agent run after a person
	// answered the plan's escalation gets the answer (decision 0170).
	section += r.answersSection(inv)
	// A retry of a stopped invocation is told that it continues earlier work
	// (decision 0348).
	if earlier != nil {
		section += "\n" + earlierWorkSection(earlier)
	}
	if !strings.HasSuffix(task, "\n") {
		task += "\n"
	}
	return task + "\n" + section, nil
}

// lastSummarySection returns, when inv asks for an implementation output, the
// section of its task that gives the summary and follow-ups of the plan's last
// implementation output that asks for nothing, which the run's output replaces
// in the pull request and the merge message, and asks for both for the whole
// change (decision 0682). For another invocation, or with no such output yet, it
// returns nothing.
func (r *planRun) lastSummarySection(inv *workflowv1alpha1.Invoke) string {
	if inv.GetOutputMessage() != string(implementationOutput) || (r.summary == "" && len(r.followUps) == 0) {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## The plan's last summary and follow-ups\n")
	b.WriteString("\nAn earlier implementing run of this plan reported the change with the summary and follow-ups below. " +
		"Your output replaces both in the pull request and the merge message. " +
		"Write your summary for the whole change from the plan's base tree as it will merge, not only for what your run changes, " +
		"and list every follow-up below that still holds, with any new ones (decision 0682).\n")
	quote(&b, "The summary:", r.summary)
	items := make([]string, 0, len(r.followUps))
	for _, f := range r.followUps {
		items = append(items, followUpItem(f))
	}
	list(&b, "The follow-ups:", items)
	return b.String()
}

// followUpItem returns the list item of the follow-up f, as the pull request
// and the task of a later implementing run show it: its work and reason, each
// on one line (pull-request PUL-003, decision 0682).
func followUpItem(f *workflowv1alpha1.FollowUp) string {
	return oneLine(f.GetWork()) + ": " + oneLine(f.GetReason())
}

// gateFindingsSections returns the sections of an implementing task after a
// check failed the plan's tree, each after a blank line: the checks' findings
// when the last check failed the tree as the checks gate would (decision
// 0375), the paths outside the plan after the scope gate's last decision
// denied it (requirement SCP-006), and the metrics over their thresholds after
// the budgets gate's last decision denied it (requirement MTR-009), and the
// conflicts of the trunk's merge after an update that had some, until an
// implementing run succeeds (trunk-update UPD-006). It returns nothing for any
// other task.
func (r *planRun) gateFindingsSections(inv *workflowv1alpha1.Invoke) string {
	if inv.GetOutputMessage() != string(implementationOutput) {
		return ""
	}
	var sections string
	if r.checksFailed {
		sections += "\n" + r.checksFindingsSection()
	}
	if r.k.denied[planGate{r.plan, scopeAction}] && !r.declaredSinceCheck {
		sections += "\n" + r.scopeFindingsSection()
	}
	if r.k.denied[planGate{r.plan, budgetsAction}] {
		sections += "\n" + r.budgetsFindingsSection()
	}
	if len(r.conflicts) > 0 {
		sections += "\n" + r.conflictsSection()
	}
	if rejections := r.rejectionsSection(); rejections != "" {
		sections += "\n" + rejections
	}
	return sections
}

// judgmentSections returns the section of an implementing task after the
// conformance gate denied the plan's tree, which gives the audit's reasons
// (requirement JDG-003), the section of the second opinion's task, which lists
// the open questions (requirement JDG-004), and the section of the compare
// run's task, which lists the answers to compare (requirement BSO-004), each
// after a blank line, and nothing for any other task.
func (r *planRun) judgmentSections(inv *workflowv1alpha1.Invoke) string {
	switch inv.GetOutputMessage() {
	case string(implementationOutput):
		if r.k.denied[planGate{r.plan, conformanceAction}] {
			return "\n" + r.auditFindingsSection()
		}
	case string(secondOpinionOutput):
		return "\n" + r.openQuestionsSection()
	case string(answerComparisonOutput):
		return "\n" + r.answersToCompareSection()
	}
	return ""
}

// planningSections returns the sections that only a planning task gets,
// each after a blank line: the paths that the run that implements the plan
// may write, so that the planner gives a task outside them to a person
// (decision 0381); the plan's last planning output, when it has one (decision
// 0768); after a replan answer, that the requirements are open again (decision
// 0769); after the spec gate failed the change, the gate's
// findings (decision 0331); after a compare run, the answers with whether they
// agree (requirement JDG-007); and after plan review failed the plan or did not agree with one
// of its changes, plan review's reasons (decision 0388).
func (r *planRun) planningSections() (string, error) {
	paths, err := r.implementersPathsSection()
	if err != nil {
		return "", err
	}
	sections := "\n" + paths
	if r.planned {
		sections += "\n" + r.lastPlanSection()
	}
	if r.reopened {
		sections += "\n" + openSpecSection()
	}
	if r.specFailed {
		sections += "\n" + r.findingsSection()
	}
	// After a compare run, the planning task gets both answers and whether they
	// agree (requirement JDG-007).
	if r.comparisonFresh {
		sections += "\n" + r.secondOpinionSection()
	}
	// After plan review failed the plan or did not agree with one of its
	// changes, the planning task gets its reasons (decision 0388).
	if reasons, ok := r.reviewReasonsSection(); ok {
		sections += "\n" + reasons
	}
	return sections, nil
}

// roleOf gives the role of the invocation document for each role of the
// workflow.
var roleOf = map[workflowv1alpha1.Invoke_Role]harnessv1alpha1.Role{
	workflowv1alpha1.Invoke_ROLE_AGENT: harnessv1alpha1.Role_ROLE_AGENT,
	workflowv1alpha1.Invoke_ROLE_GATE:  harnessv1alpha1.Role_ROLE_GATE,
}

// kindOf gives the kind of component of the invocation document for each
// kind of the workflow.
var kindOf = map[workflowv1alpha1.Invoke_Kind]harnessv1alpha1.Component_Kind{
	workflowv1alpha1.Invoke_KIND_HARNESS:         harnessv1alpha1.Component_KIND_AGENT_RUN,
	workflowv1alpha1.Invoke_KIND_CHECK:           harnessv1alpha1.Component_KIND_CHECK,
	workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION: harnessv1alpha1.Component_KIND_EXTERNAL_ACTION,
}

// event returns the envelope of an event of the kernel about the plan,
// with a new id and the cause cause.
func (r *planRun) event(data proto.Message, cause string) (*cloudeventsv1.CloudEvent, error) {
	e, err := events.New(data, events.Attributes{
		ID: "kernel-" + rand.Text(), Source: Source, Subject: r.plan, Tenant: "kernel", Cause: cause,
	})
	if err != nil {
		return nil, fmt.Errorf("cannot build the kernel's event: %w", err)
	}
	return e, nil
}

// append appends evs.
func (r *planRun) append(ctx context.Context, evs []*cloudeventsv1.CloudEvent) error {
	res, err := r.k.cfg.Client.Append(ctx, &controlplanev1alpha1.AppendRequest{Events: evs})
	if err != nil {
		return fmt.Errorf("cannot append the kernel's events for the plan %s: %w", r.plan, err)
	}
	if n := len(res.GetPositions()); n > 0 {
		r.k.wrote(res.GetPositions()[n-1])
	}
	return nil
}

// recoverInDoubt recovers the plan's invocation when the state invokes and
// the invocation was requested, its last lease ended and it has no result:
// it is in doubt and may have run (decisions 0191 and 0199). An invocation
// that no runner claimed has not run, and one whose lease is current may
// still report, so neither is in doubt; a lease that is current when form31
// starts again gets its full timeout and expires if no runner renews it.
//
// A check in doubt runs again: the control plane grants it again, so the
// kernel does nothing. For an external action other than a push or a read of
// the check results or of the head state, the kernel asks its adapter whether
// the action happened (decision 0202); when it did, the kernel appends, for a
// merge, its merge.performed (approved-merge AMG-009), and the invocation's
// invocation.finished, resolved on recovery, which is the state's result when
// the kernel reads it. Otherwise, for an agent run, for a push, which does the
// same when it runs twice (pull-request PUL-005), and for a read, which
// changes nothing on the forge (ci-results CIR-006, approved-merge AMG-001),
// the kernel fires the state's transitions on in-doubt, with the invocation.requested as their
// cause (decision 0200): retry runs the invocation again as a new one, and
// escalate escalates.
func (r *planRun) recoverInDoubt(ctx context.Context) error {
	k := r.k
	inv := r.invocation
	if !r.started || inv == "" || k.finished[inv] || k.resolved[inv] || !k.ended[inv] {
		return nil
	}
	invoke, ok := r.states[r.state].GetEntry().(*workflowv1alpha1.State_Invoke)
	if !ok {
		return nil
	}
	if _, ok := k.firedBy[r.requested]; ok {
		return nil
	}
	switch invoke.Invoke.GetKind() {
	case workflowv1alpha1.Invoke_KIND_CHECK:
		return nil
	case workflowv1alpha1.Invoke_KIND_EXTERNAL_ACTION:
		// A push and a read are safe to run again, so nothing is asked about
		// them.
		if runsAgain(k.documents[inv].GetForgeAction().GetKind()) {
			break
		}
		happened, err := r.ask(ctx)
		if err != nil || happened {
			return err
		}
	case workflowv1alpha1.Invoke_KIND_HARNESS, workflowv1alpha1.Invoke_KIND_UNSPECIFIED:
		// An agent run in doubt runs again through the transitions on
		// in-doubt; the loader refuses a kind that is not given. When the process
		// that ran it ended, the transition says so (runsLostAgain).
	}
	ts, err := r.m.Transitions(ctx, workflow.InDoubt)
	if err != nil {
		return err
	}
	if len(ts) == 0 {
		return fmt.Errorf("the invocation %s of the state %s is in doubt, and the state has no transition on %s (decision 0200)",
			inv, r.state, workflow.InDoubt)
	}
	return r.fire(ctx, &cloudeventsv1.CloudEvent{Id: r.requested}, InDoubt, ts)
}

// runsAgain reports whether a forge action of the kind in doubt is safe to run
// again with nothing asked: a push and a comment, which do the same twice, a
// read, which changes nothing on the forge, and an update, which only fetches
// (trunk-update UPD-002, review-comments RVW-009, RVW-014 and RVW-016).
func runsAgain(kind harnessv1alpha1.ForgeAction_Kind) bool {
	return kind == harnessv1alpha1.ForgeAction_KIND_PUSH || kind == harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS ||
		kind == harnessv1alpha1.ForgeAction_KIND_HEAD_STATE || kind == harnessv1alpha1.ForgeAction_KIND_UPDATE ||
		kind == harnessv1alpha1.ForgeAction_KIND_REVIEWS || kind == harnessv1alpha1.ForgeAction_KIND_COMMENT
}

// ask asks the adapter of the plan's external action in doubt whether the
// action happened, and when it did, appends the invocation's
// invocation.finished with the outcome resolved on recovery (decision
// 0202), after the merge.performed of a merge, in one append (approved-merge
// AMG-009). It reports whether the action happened. With no Resolve, the
// kernel cannot know whether running the action again is safe, so it
// returns an error.
func (r *planRun) ask(ctx context.Context) (bool, error) {
	k := r.k
	inv := r.invocation
	if k.cfg.Resolve == nil {
		return false, fmt.Errorf("the external action %s is in doubt, and the kernel has no adapter to ask whether it happened (decision 0202)", inv)
	}
	happened, commit, err := k.cfg.Resolve(ctx, proto.CloneOf(k.documents[inv]))
	if err != nil {
		return false, fmt.Errorf("cannot ask whether the external action %s happened: %w", inv, err)
	}
	if !happened {
		return false, nil
	}
	var data []proto.Message
	if action := k.documents[inv].GetForgeAction(); action.GetKind() == harnessv1alpha1.ForgeAction_KIND_MERGE {
		if commit == "" {
			return false, fmt.Errorf("the merge %s in doubt happened, and the adapter names no merge commit", inv)
		}
		data = append(data, &eventsv1alpha1.MergePerformed{Commit: commit, Trailers: shared.Trailers(action.GetMergeMessage())})
	}
	data = append(data, &eventsv1alpha1.InvocationFinished{
		Invocation: inv, Outcome: eventsv1alpha1.InvocationFinished_OUTCOME_RESOLVED_ON_RECOVERY,
	})
	evs := make([]*cloudeventsv1.CloudEvent, 0, len(data))
	for _, d := range data {
		e, err := events.New(d, events.Attributes{ID: "kernel-" + rand.Text(), Source: Source, Subject: inv, Tenant: "kernel", Cause: r.requested})
		if err != nil {
			return false, fmt.Errorf("cannot build the kernel's event: %w", err)
		}
		evs = append(evs, e)
	}
	if err := r.append(ctx, evs); err != nil {
		return false, err
	}
	k.resolved[inv] = true
	return true, nil
}
