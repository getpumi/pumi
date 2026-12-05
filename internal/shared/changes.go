// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package shared

import "slices"

// Withdrawn returns the changes that a plan's earlier planning outputs made
// and its last output, later, does not hold: those of withdrawn, the changes
// withdrawn before the output earlier, and those of earlier, the output
// before later, that later holds no change the same as, by same, each once
// (decision 0457).
func Withdrawn[T any](withdrawn, earlier, later []T, same func(a, b T) bool) []T {
	var out []T
	for _, c := range append(append([]T{}, withdrawn...), earlier...) {
		held := func(other T) bool { return same(c, other) }
		if !slices.ContainsFunc(later, held) && !slices.ContainsFunc(out, held) {
			out = append(out, c)
		}
	}
	return out
}
