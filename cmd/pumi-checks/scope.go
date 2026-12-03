// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"slices"

	"getpumi.dev/pumi/internal/shared"
)

// outsidePaths returns, sorted and without repeats, the paths of changes that
// match none of the declared patterns (plan-scope SCP-001). It leaves out every
// path in the folder of the change named change and, when it names an archived
// change, the paths that the archive leaves out of the protected changes and
// each file of the change's archived folder (SCP-002). It refuses a pattern
// that the runner cannot read as a glob.
func outsidePaths(changes []shared.DiffTreeChange, declared []string, change, archived string) ([]string, error) {
	for _, pattern := range declared {
		if err := shared.CheckGlob(pattern); err != nil {
			return nil, err
		}
	}
	left := leftOutByArchive(changes, archived)
	outside := []string{}
	for _, c := range changes {
		if left[c.Path] || inChange(c.Path, change) {
			continue
		}
		if _, _, ok := archivedFile(c.Path, archived); ok && archived != "" {
			continue
		}
		ok, err := shared.MatchesAny(c.Path, declared)
		if err != nil {
			return nil, err
		}
		if !ok {
			outside = append(outside, c.Path)
		}
	}
	slices.Sort(outside)
	return slices.Compact(outside), nil
}
