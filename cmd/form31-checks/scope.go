// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"fmt"
	"slices"

	"form31.dev/form31/internal/shared"
)

// outsidePaths returns, sorted and without repeats, the paths of changes that
// match none of the declared patterns (plan-scope SCP-001). It leaves out every
// path in the folder of the change named change and, when it names an archived
// change, the paths that the archive leaves out of the protected changes and
// each file that the tree added to the change's archived folder, as
// plansOwnWork says (SCP-002). A declared pattern that the runner cannot read
// as a glob matches no path; it returns a finding for each such pattern, which
// names the pattern and the reason, so that the other checks still run
// (decision 0393).
func outsidePaths(changes []shared.DiffTreeChange, declared []string, change, archived string) (outside, findings []string) {
	var readable []string
	for _, pattern := range declared {
		if err := shared.CheckGlob(pattern); err != nil {
			findings = append(findings, fmt.Sprintf("The plan's declared path %q cannot be read as a pattern, so it matches no path: %v", pattern, err))
			continue
		}
		readable = append(readable, pattern)
	}
	left := leftOutByArchive(changes, archived)
	outside = []string{}
	for _, c := range changes {
		if plansOwnWork(c, change, archived, left) {
			continue
		}
		// Every pattern of readable passed CheckGlob, so MatchesAny gives no
		// error; a path it could not match would count as outside.
		if ok, err := shared.MatchesAny(c.Path, readable); err != nil || !ok {
			outside = append(outside, c.Path)
		}
	}
	slices.Sort(outside)
	return slices.Compact(outside), findings
}
