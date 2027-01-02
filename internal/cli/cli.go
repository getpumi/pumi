// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	attestationv1alpha1 "form31.dev/form31/api/gen/form31/attestation/v1alpha1"
	"form31.dev/form31/api/gen/form31/controlplane/v1alpha1/controlplanev1alpha1connect"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/shared"
)

// Env is what the wiring of cmd/f31 gives the commands: where they write,
// how they reach the control plane as the person, and how f31 run runs
// embedded mode, which wires every component (decision 0188).
type Env struct {
	// Stdout receives the output of the commands, and Stderr the usage.
	Stdout, Stderr io.Writer
	// Connect returns the person's session with the control plane of the
	// clone: through the socket of the f31 run that holds the clone's
	// log, or, when none serves it, on the log opened in this process with
	// the configuration file config, which is then required (decision
	// 0206). config may be empty.
	Connect func(ctx context.Context, config string) (*Session, error)
	// Run runs embedded mode with the configuration file config until ctx
	// is done, writing the runner's output to out.
	Run func(ctx context.Context, config string, out io.Writer) error
	// Branch writes the plan's head commit of b's tree on the new branch
	// b.Name of the clone, and returns the commit (decision 0289 and merge
	// gates MRG-011). It fails when the branch exists.
	Branch func(ctx context.Context, b Branch) (string, error)
	// ReadFile returns the file at path, relative to the root of the
	// repository, in tree, and whether tree has it. f31 confirm reads the
	// written changes with it (requirement PLN-012).
	ReadFile func(ctx context.Context, tree, path string) ([]byte, bool, error)
	// ChangeTree returns a tree that holds only the folder of tree, a tree
	// or a commit of the clone, at folder, at the same path, and whether
	// tree has the folder; a tree or commit the clone does not have has
	// none. f31 confirm adds each plan with the tree of its change folder
	// (requirement PLN-003), and f31 add --change with that of a commit
	// (requirement PLN-016).
	ChangeTree func(ctx context.Context, tree, folder string) (string, bool, error)
	// TreeChanges returns the tree of the commit to, a commit of the clone,
	// and each path whose object differs between the tree from and that
	// tree, with its object in that tree, or all zeros where that tree has
	// none. f31 answer --tree reads with it what the person changed for
	// the plan's tasks for a person (decision 0470).
	TreeChanges func(ctx context.Context, from, to string) (string, []*harnessv1alpha1.PersonChange, error)
	// EntriesTree returns the tree of tree with each entry's whole content at its
	// path and nothing else changed, and each entry's path with its object in
	// that tree. f31 grant yes gives a plan that waits for the approval of an
	// exception that tree, so that the plan's tree holds exactly the entries
	// (requirement EXC-011).
	EntriesTree func(ctx context.Context, tree string, entries []*harnessv1alpha1.ExceptionRequest_Entry) (string, []*harnessv1alpha1.PersonChange, error)
	// PlanningTitle returns the title of the result res of the invocation
	// whose document is doc, and whether the result gives the plan one, as the
	// kernel reads it, which f31 branch writes in the plan's head commit
	// (merge-message MSG-002).
	PlanningTitle func(doc *runnerv1alpha1.Invocation, res *eventsv1alpha1.InvocationResult) (string, bool, error)
	// UpdatedBase returns the base commit that the result res of the invocation
	// whose document is doc gives its plan once that invocation succeeds, and
	// whether it gives one, as the kernel reads it, which f31 branch makes the
	// parent of the plan's head commit (merge gates MRG-011, trunk-update
	// UPD-004).
	UpdatedBase func(doc *runnerv1alpha1.Invocation, res *eventsv1alpha1.InvocationResult) (string, bool, error)
	// GitUser returns the clone's git user.name and user.email, which f31 add
	// and f31 confirm record as the sign-off of a plan with --signoff (merge
	// gates MRG-002). It may return them empty; the commands refuse that.
	GitUser func(ctx context.Context) (name, email string, err error)
	// Now returns the time, of which f31 refine keeps the UTC date of the
	// hand-over (decision 0342). It is time.Now when nil.
	Now func() time.Time
	// Verify runs the trunk check on the clone's trunk with the configuration
	// file config, from the repository alone (trunk-check TRK-005).
	Verify func(ctx context.Context, config string) (*attestationv1alpha1.TrunkReport, error)
	// ReadLog returns the events of the copy of a clone's log.jsonl at path, in
	// order, each line checked as a line of the log is checked when it is opened
	// (the head file is read when there is one beside the copy), with no clone,
	// no lock and no write. f31 report --log reads a log with it, and opens no
	// session (requirement RPT-005).
	ReadLog func(path string) ([]*cloudeventsv1.CloudEvent, error)
	// Start runs the Form 31 service, which runs every project it keeps, listening
	// on the loopback address listen, or on the default one when it is empty,
	// until ctx is done (requirement SVC-001).
	Start func(ctx context.Context, listen string, out io.Writer) error
	// Install installs the service as the systemd user service form31.service
	// (requirement SVC-010).
	Install func(ctx context.Context, out io.Writer) error
	// AddProject gives the running service a clone and its configuration file,
	// with the environment that the configuration names, and prints the project
	// (requirement SVC-003).
	AddProject func(ctx context.Context, req ProjectRequest, out io.Writer) error
	// ListProjects prints the service's projects, each with whether it runs
	// (requirement SVC-003).
	ListProjects func(ctx context.Context, out io.Writer) error
}

// Branch is the commit that f31 branch writes on a new branch: the plan's
// head commit of the plan's last tree, with the plan's base commit as its
// parent (decisions 0289, 0313 and 0314, merge gates MRG-001 and MRG-011).
type Branch struct {
	// Name is the branch's name, without refs/heads/.
	Name string
	// Plan is the plan, and Track its track.
	Plan, Track string
	// SignedOffBy is the sign-off of the plan, Name <email>, or empty.
	SignedOffBy string
	// Tree is the commit's tree, and Parent its parent.
	Tree, Parent string
	// Title is the plan's title, the first line of the commit's message
	// (merge-message MSG-002).
	Title string
}

// Session is the person's session with the control plane.
type Session struct {
	// Client is the person's client of the control plane.
	Client controlplanev1alpha1connect.ControlPlaneServiceClient
	// View is the person's client of ViewService, with which the commands
	// read an invocation's log and the workflow that the kernel runs.
	View controlplanev1alpha1connect.ViewServiceClient
	// Person is the person's principal, the clone's git user.email
	// (decision 0208).
	Person string
	// Close ends the session.
	Close func() error
}

// usage lists the commands.
const usage = `Usage: form31 <command> [flags] [arguments]

Commands:
  run --config <file>                  run the clone's plans until stopped
  start [--listen <address>]           run the Form 31 service, which runs every project it
                                       keeps until stopped; it listens only on the computer
                                       itself, 127.0.0.1:7346 by default
  install                              install the service as the systemd user service
                                       form31.service, which restarts after a crash and,
                                       with lingering on, starts with the computer; on WSL
                                       it prints the Windows task that keeps WSL running
  project add --config <file> [--name <name>] [<clone>]
                                       give the service a clone, by default the current
                                       directory, and its configuration file, with PATH
                                       and the variables that the configuration names
  project list                         list the service's projects, why one does not run and when
                                       one that stopped with an error is tried again
  verify --config <file>               check from the repository alone that each commit of
                                       the trunk after refs/form31/start has a valid
                                       attestation, and print the trunk report; exit with
                                       status 1 when a commit is unattested
  status [--config <file>]             show each plan's track, state and open escalation,
                                       and each model role on its fallback; for a plan that
                                       awaits approval, its approval request with the
                                       changes it made to its definition of done and background,
                                       and every ruling made along the way;
                                       for a refinement plan, what its check reported
  add [--config <file>] --track <track> [--depends-on <plan>]... [--signoff] [--change <commit>] <plan>
                                       add a plan to a track; --signoff signs the plan off
                                       as the clone's git user, for the Signed-off-by line
                                       of the plan's commit; --change starts the plan with
                                       its folder openspec/changes/<plan> of a commit of the clone
  refine [--config <file>] [--track <track>] <file>
                                       hand over a groomed epic: refuse a document that
                                       is missing a part, otherwise add a new track with
                                       the refinement plan refine-<track>; the track is
                                       the file's base name without .md by default
  confirm [--config <file>] [--depends-on <plan>=[<plan>,...]]... [--signoff] <refinement plan>
                                       confirm the plans that a refinement plan wrote and
                                       the order it proposed: record your approval and add
                                       the plans to its track, each with its change; each
                                       --depends-on replaces one plan's dependencies, and
                                       <plan>= removes them all; --signoff signs each plan
                                       off as the clone's git user
  cancel [--config <file>] <plan>      cancel a plan
  answer [--config <file>] [--tree <commit>] [--replan] <plan> <answer>...
                                       answer a plan's open escalation; --tree gives a
                                       plan that waits for its tasks for a person the
                                       tree of the commit that holds them; --replan
                                       sends a plan whose implementer asked a question
                                       back to planning with the question and answer
  warnings [--config <file>]           list the open warnings of gates that warned
                                       instead of stopping
  review [--config <file>] <warning>   record your review of a warning, which closes it
  override [--config <file>] <plan> <gate> <reason>...
                                       pass a gate that denied the plan, for the plan's
                                       current tree only, with your reason
  approve [--config <file>] <plan>     approve the plan's current tree at a gate that
                                       requires a person's approval
  reject [--config <file>] <plan> <comment>...
                                       reject the plan's current tree while it awaits approval,
                                       with your comment: the plan goes back to the agent, which
                                       is told the comment
  read-reviews [--config <file>] <plan>
                                       read the reviews of the plan's pull request now,
                                       without waiting for the next read
  grant [--config <file>] <plan> yes [<reason>...]
  grant [--config <file>] <plan> no <reason>...
                                       answer a plan's open request for commands beyond the
                                       project's limit: a yes allows them for this plan only;
                                       a no sends the plan back to planning with your reason;
                                       for a plan that waits for your approval of an exception
                                       an arbitration granted, a yes puts exactly its entries in
                                       the plan's tree, and a no sends the plan's work back
                                       to the agent with your reason
  reverse [--config <file>] <plan> <ruling> <reason>...
                                       reverse an arbitration's ruling of a plan that waits
                                       for final approval, with your reason, for the plan's
                                       current tree only: the plan goes back to where the
                                       ruling's work is done, and the agent is told your
                                       reason; f31 status lists the rulings of the plan
  log [--config <file>] <invocation>   show an invocation's log: its stored log,
                                       or the recent output of a running one
  ingest [--config <file>] <commit> <check> <passed|failed|pending>
                                       bring in the result of a check that f31 does not
                                       run, for the plan whose head commit <commit> is, until
                                       the forge does; the plan's outside checks gate reads it
  branch [--config <file>] <plan> <branch>
                                       write the plan's head commit of its last tree on a
                                       new branch: its tree, the trunk commit it started
                                       from as the parent, and the plan's sign-off
  report [--config <file>] [--log <file>] [--json] [--plan <plan>]... [--track <track>]...
                                       print what each plan and track cost: tokens, money,
                                       wall time, attempts, gate outcomes, warnings, overrides,
                                       reversals, every stop with its cause and length, and
                                       where the shadow profile's decisions agreed or not with
                                       the real ones; --json prints it as one JSON object;
                                       --plan and --track limit it, and a plan named must be in
                                       a track named; --log reads a copy of a log.jsonl, with
                                       its head file beside it when there is one, instead of
                                       the clone's log
  role reset [--config <file>] <role>  switch a model role back from its fallback
  version                              show f31's version

Every command but run, verify and version reaches the control plane of the f31 run
that holds the clone's log. When none runs, it opens the log itself, which
needs --config. report --log reaches no control plane and needs no clone and no
--config.
`

// errUsage is the error of a command line that the commands do not take.
var errUsage = errors.New("form31: see the usage above")

// Main runs the command that args, the arguments after the program's name,
// name.
func Main(ctx context.Context, args []string, env Env) error {
	if len(args) == 0 {
		_, _ = io.WriteString(env.Stderr, usage)
		return errUsage
	}
	cmd, ok := commands[args[0]]
	if !ok {
		_, _ = fmt.Fprintf(env.Stderr, "form31: no command %q\n\n%s", args[0], usage)
		return errUsage
	}
	return cmd(ctx, args[0], args[1:], env)
}

// commands are the commands by name. service.go adds those of the Form 31 service.
var commands = map[string]func(ctx context.Context, name string, args []string, env Env) error{
	"version": func(_ context.Context, name string, args []string, env Env) error {
		if _, err := parse(name, args, env, 0, nil); err != nil {
			return err
		}
		return shared.WriteVersion(env.Stdout, "form31")
	},
	"run": func(ctx context.Context, name string, args []string, env Env) error {
		var config string
		if _, err := parse(name, args, env, 0, func(fs *flag.FlagSet) {
			fs.StringVar(&config, "config", "", "the configuration file (required)")
		}); err != nil {
			return err
		}
		if config == "" {
			return errors.New("f31 run: --config names no configuration file (decision 0207)")
		}
		return env.Run(ctx, config, env.Stdout)
	},
	"verify": verifyTrunk,
	"status": personCommand(0, nil, status),
	"add": func(ctx context.Context, name string, args []string, env Env) error {
		a := addFlags{signoff: signoffFlag{gitUser: env.GitUser}, changeTree: env.ChangeTree}
		return personCommand(1, a.define, a.add)(ctx, name, args, env)
	},
	"refine": func(ctx context.Context, name string, args []string, env Env) error {
		f := refineFlags{now: env.Now}
		return personCommand(1, f.define, f.refine)(ctx, name, args, env)
	},
	"confirm": func(ctx context.Context, name string, args []string, env Env) error {
		f := confirmFlags{
			dependsOn: dependsOn{}, readFile: env.ReadFile, changeTree: env.ChangeTree,
			signoff: signoffFlag{gitUser: env.GitUser},
		}
		return personCommand(1, f.define, f.confirm)(ctx, name, args, env)
	},
	"cancel": personCommand(1, nil, cancelPlan),
	"answer": func(ctx context.Context, name string, args []string, env Env) error {
		f := answerFlags{treeChanges: env.TreeChanges}
		return personCommand(-2, f.define, f.answer)(ctx, name, args, env)
	},
	"warnings":     personCommand(0, nil, listWarnings),
	"review":       personCommand(1, nil, reviewWarning),
	"override":     personCommand(-2, nil, overrideGate),
	"approve":      personCommand(1, nil, approveTree),
	"reject":       personCommand(-2, nil, rejectTree),
	"read-reviews": personCommand(1, nil, readReviews),
	"ingest":       personCommand(3, nil, ingest),
	"grant": func(ctx context.Context, name string, args []string, env Env) error {
		f := grantWiring{entriesTree: env.EntriesTree}
		return personCommand(-2, nil, f.grantAnswer)(ctx, name, args, env)
	},
	"reverse": func(ctx context.Context, name string, args []string, env Env) error {
		f := reverseWiring{entriesTree: env.EntriesTree}
		return personCommand(-2, nil, f.reverse)(ctx, name, args, env)
	},
	"report": func(ctx context.Context, name string, args []string, env Env) error {
		f := reportFlags{readLog: env.ReadLog}
		return f.report(ctx, name, args, env)
	},
	"role": func(ctx context.Context, name string, args []string, env Env) error {
		if len(args) == 0 || args[0] != "reset" {
			_, _ = io.WriteString(env.Stderr, usage)
			return fmt.Errorf("f31 %s takes the command reset: %w", name, errUsage)
		}
		return personCommand(1, nil, resetRole)(ctx, name+" reset", args[1:], env)
	},
	"branch": func(ctx context.Context, name string, args []string, env Env) error {
		return personCommand(2, nil, writeBranch(env.Branch, env.PlanningTitle, env.UpdatedBase))(ctx, name, args, env)
	},
	"log": func(ctx context.Context, name string, args []string, env Env) error {
		return personCommand(1, nil, func(ctx context.Context, s *Session, args []string, w io.Writer) error {
			return printLog(ctx, s, args[0], w, env.Stderr)
		})(ctx, name, args, env)
	},
}

// parse parses the flags of the command name from args, with the flags
// that define adds, and returns the arguments after them. n is how many
// arguments the command takes, and -n at least n.
func parse(name string, args []string, env Env, n int, define func(fs *flag.FlagSet)) ([]string, error) {
	fs := flag.NewFlagSet("form31 "+name, flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	if define != nil {
		define(fs)
	}
	if err := fs.Parse(args); err != nil {
		return nil, fmt.Errorf("f31 %s: %w", name, err)
	}
	rest := fs.Args()
	switch {
	case n >= 0 && len(rest) != n:
		return nil, fmt.Errorf("f31 %s takes %d arguments, not %d: %s", name, n, len(rest), strings.Join(rest, " "))
	case n < 0 && len(rest) < -n:
		return nil, fmt.Errorf("f31 %s takes at least %d arguments, not %d", name, -n, len(rest))
	}
	return rest, nil
}

// personCommand returns a command that takes n arguments, as parse counts
// them, and the flags that define adds beside --config, and runs do with
// the person's session.
func personCommand(n int, define func(fs *flag.FlagSet),
	do func(ctx context.Context, s *Session, args []string, w io.Writer) error,
) func(ctx context.Context, name string, args []string, env Env) error {
	return func(ctx context.Context, name string, args []string, env Env) error {
		var config string
		rest, err := parse(name, args, env, n, func(fs *flag.FlagSet) {
			fs.StringVar(&config, "config", "", "the configuration file, needed when no f31 run runs")
			if define != nil {
				define(fs)
			}
		})
		if err != nil {
			return err
		}
		s, err := env.Connect(ctx, config)
		if err != nil {
			return fmt.Errorf("f31 %s: %w", name, err)
		}
		err = do(ctx, s, rest, env.Stdout)
		if cerr := s.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return fmt.Errorf("f31 %s: %w", name, err)
		}
		return nil
	}
}
