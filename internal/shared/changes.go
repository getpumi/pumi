// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import "slices"

// Withdrawn returns the changes that the plan no longer makes, after a
// planning output whose changes are later. It holds each change of withdrawn
// (those withdrawn before) and of earlier (the changes of the output before
// later) that later has no change the same as, by same, once each and in that
// order (decision 0457).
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
