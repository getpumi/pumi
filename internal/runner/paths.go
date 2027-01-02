// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"form31.dev/form31/internal/shared"
)

// CheckWritePath refuses a write path that the runner cannot read as a
// glob in the workspace, with the error that shared.CheckGlob gives, so that
// a configuration can be refused before any run (decision 0355).
func CheckWritePath(glob string) error {
	return shared.CheckGlob(glob)
}

// within returns the paths that one of the globs matches, in their order.
func within(paths, globs []string) ([]string, error) {
	in := []string{}
	for _, p := range paths {
		ok, err := shared.MatchesAny(p, globs)
		if err != nil {
			return nil, err
		}
		if ok {
			in = append(in, p)
		}
	}
	return in, nil
}

// outside returns the paths that none of the globs allows, in their order.
func outside(paths, globs []string) ([]string, error) {
	out := []string{}
	for _, p := range paths {
		ok, err := shared.MatchesAny(p, globs)
		if err != nil {
			return nil, err
		}
		if !ok {
			out = append(out, p)
		}
	}
	return out, nil
}
