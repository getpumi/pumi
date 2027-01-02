// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package firstworkflow holds the first workflow, from spec to merge
// (decision 0171), and the text of each task it names. The workflow is
// built into the release: the files are embedded in the binary and pinned
// with the kernel version (decisions 0166 and 0167).
//
// A project may run a workflow derived from it, so that it follows the first
// workflow with no copy to keep up to date (decision 0494). Up to merge
// approval (own-workflow OWF-002), each transition to ready-to-merge goes to a
// final state done that does not mark the plan merged, and the states that the
// plan can then no longer reach from the initial state are left out. With a
// folder of the project's own task texts (OWF-003), each file <task>.md in it
// replaces the text of that task, and any other file there is refused. The
// derived workflow keeps the name and the version of the first workflow.
package firstworkflow

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"google.golang.org/protobuf/encoding/prototext"

	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/internal/kernel/workflow"
)

// File is the name of the workflow file among the embedded files.
const File = "workflow.txtpb"

// Done is the final state that ends a workflow that stops at merge approval.
const Done = "done"

// The states of the first workflow that the derivation up to merge approval
// names: the one that done takes the place of, and the one before which done
// is added.
const (
	readyToMerge = "ready-to-merge"
	cancelled    = "cancelled"
)

// files are the workflow file and the task texts beside it.
//
//go:embed workflow.txtpb *.md
var files embed.FS

// Files returns the embedded files: the workflow file and the task texts.
func Files() fs.FS { return files }

// Options say how a workflow is derived from the first workflow. The zero
// value takes it as it is.
type Options struct {
	// UntilMergeApproval stops the workflow at merge approval.
	UntilMergeApproval bool
	// Tasks holds the project's own task texts, or is nil when it has none.
	Tasks fs.FS
}

// OptionsOf returns the options that first, the first_workflow of the
// configuration file in the directory dir, gives: its tasks folder is
// relative to dir or absolute, as every path of the file is (decision 0167).
func OptionsOf(first *configv1alpha1.FirstWorkflow, dir string) Options {
	opts := Options{UntilMergeApproval: first.GetUntilMergeApproval()}
	if tasks := first.GetTasks(); tasks != "" {
		if !filepath.IsAbs(tasks) {
			tasks = filepath.Join(dir, tasks)
		}
		opts.Tasks = os.DirFS(tasks)
	}
	return opts
}

// Load loads the first workflow with the workflow loader, which reads the
// task texts beside it and refuses a workflow that breaks a rule of
// decision 0168 or 0169.
func Load() (*workflow.Workflow, error) {
	return LoadFrom(files, Options{})
}

// LoadFrom derives a workflow as opts say from the first workflow whose files
// base holds, such as Files, and loads it with the workflow loader.
func LoadFrom(base fs.FS, opts Options) (*workflow.Workflow, error) {
	src, err := fs.ReadFile(base, File)
	if err != nil {
		return nil, fmt.Errorf("cannot read the first workflow: %w", err)
	}
	def := &workflowv1alpha1.Workflow{}
	if err := prototext.Unmarshal(src, def); err != nil {
		return nil, fmt.Errorf("cannot parse the first workflow: %w", err)
	}
	if opts.UntilMergeApproval {
		if err := stopAtMergeApproval(def); err != nil {
			return nil, err
		}
	}
	texts, err := taskTexts(def, base, opts.Tasks)
	if err != nil {
		return nil, err
	}
	return workflow.FromDefinition(def, texts, ".")
}

// stopAtMergeApproval changes def to end at merge approval: each target
// ready-to-merge becomes done, and the states that cannot be reached then are
// left out. It refuses a workflow in which no transition goes to
// ready-to-merge, because done would then be dropped as unreachable and the
// merge states kept. A state done of the workflow's own is refused by the
// loader, as a state declared twice.
func stopAtMergeApproval(def *workflowv1alpha1.Workflow) error {
	cut := false
	for _, s := range def.GetStates() {
		for _, t := range s.GetTransitions() {
			if t.GetTarget() == readyToMerge {
				t.Target = Done
				cut = true
			}
		}
	}
	if !cut {
		return fmt.Errorf("cannot stop the first workflow %s at merge approval: no transition goes to %s", def.GetName(), readyToMerge)
	}
	at := slices.IndexFunc(def.GetStates(), func(s *workflowv1alpha1.State) bool { return s.GetName() == cancelled })
	if at < 0 {
		at = len(def.GetStates())
	}
	def.States = slices.Insert(def.States, at, &workflowv1alpha1.State{
		Name:  Done,
		Entry: &workflowv1alpha1.State_Final{Final: &workflowv1alpha1.Final{}},
	})
	reached := reachedStates(def)
	def.States = slices.DeleteFunc(def.States, func(s *workflowv1alpha1.State) bool { return !reached[s.GetName()] })
	return nil
}

// reachedStates returns the names of the states of def that a plan can be in
// from the initial state on. A plan in a state is also in its superstates, so
// they are reached with it, and their transitions apply.
func reachedStates(def *workflowv1alpha1.Workflow) map[string]bool {
	states := map[string]*workflowv1alpha1.State{}
	for _, s := range def.GetStates() {
		states[s.GetName()] = s
	}
	reached := map[string]bool{}
	queue := []string{def.GetInitial()}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if name == "" || reached[name] {
			continue
		}
		reached[name] = true
		queue = append(queue, states[name].GetParent())
		for _, t := range states[name].GetTransitions() {
			queue = append(queue, t.GetTarget())
		}
	}
	return reached
}

// taskTexts returns the files that the task texts of def are read from: each
// from own when own holds it, and from base otherwise. It refuses any entry of
// own that is not the text of a task of an agent run or an external action of
// def, so that a text that no longer applies is not kept unnoticed.
func taskTexts(def *workflowv1alpha1.Workflow, base, own fs.FS) (fs.FS, error) {
	if own == nil {
		return base, nil
	}
	named := map[string]bool{}
	for _, s := range def.GetStates() {
		if inv := s.GetInvoke(); inv != nil && inv.GetKind() != workflowv1alpha1.Invoke_KIND_CHECK {
			named[inv.GetTask()+".md"] = true
		}
		if s.GetWait().GetReadReviews() {
			named[workflow.ReadReviewsTask+".md"] = true
		}
	}
	entries, err := fs.ReadDir(own, ".")
	if err != nil {
		return nil, fmt.Errorf("cannot read the folder of task texts: %w", err)
	}
	held := map[string]bool{}
	var refused []string
	for _, e := range entries {
		if e.IsDir() || !named[e.Name()] {
			refused = append(refused, e.Name())
			continue
		}
		held[e.Name()] = true
	}
	if len(refused) > 0 {
		return nil, errors.New("the folder of task texts holds " + strings.Join(refused, ", ") +
			", and only a file <task>.md of a task that an agent run or an external action of the workflow starts may be there (decision 0494)")
	}
	return overlay{base: base, own: own, held: held}, nil
}

// overlay is the files of base with those that held names taken from own.
type overlay struct {
	base, own fs.FS
	held      map[string]bool
}

// Open opens the file name from the files it is taken from.
func (o overlay) Open(name string) (fs.File, error) {
	if o.held[name] {
		return o.own.Open(name)
	}
	return o.base.Open(name)
}
