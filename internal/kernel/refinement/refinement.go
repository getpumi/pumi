// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

// Package refinement holds the refinement workflow, which the refinement
// plan of a handed-over epic runs in place of the workflow of the
// configuration (decisions 0319 and 0337). The workflow is built into the
// release: the file is embedded in the binary and pinned with the kernel
// version, as the first workflow is (decision 0166).
package refinement

import (
	"embed"

	"getpumi.dev/pumi/internal/kernel/workflow"
)

// File is the name of the workflow file among the embedded files.
const File = "workflow.txtpb"

// files is the workflow file. The workflow starts no agent run or external
// action, so it has no task texts.
//
//go:embed workflow.txtpb
var files embed.FS

// Load loads the refinement workflow with the workflow loader, which
// refuses a workflow that breaks a rule of decision 0168 or 0169.
func Load() (*workflow.Workflow, error) {
	return workflow.Load(files, File)
}
