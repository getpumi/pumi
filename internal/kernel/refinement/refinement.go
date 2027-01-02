// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package refinement holds the refinement workflow, which the refinement
// plan of a handed-over epic runs in place of the workflow of the
// configuration (decisions 0319 and 0337), and the text of the task of its
// check. The workflow is built into the release: the files are embedded in
// the binary and pinned with the kernel version, as the first workflow's are
// (decision 0166).
package refinement

import (
	"embed"

	"form31.dev/form31/internal/kernel/workflow"
)

// File is the name of the workflow file among the embedded files.
const File = "workflow.txtpb"

// files are the workflow file and the task text beside it.
//
//go:embed workflow.txtpb *.md
var files embed.FS

// Load loads the refinement workflow with the workflow loader, which reads
// the task texts beside it and refuses a workflow that breaks a rule of
// decision 0168 or 0169.
func Load() (*workflow.Workflow, error) {
	return workflow.Load(files, File)
}
