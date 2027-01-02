// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import (
	"strings"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
)

// Trailers returns the trailers of the merge message: each line "Key: value"
// of its last paragraph, in order, when the message has a paragraph after its
// title. The kernel writes a merge message and records the trailers of a merge
// in doubt with it, and the runner holds a merge's output to it
// (approved-merge AMG-008 and AMG-009).
func Trailers(message string) []*eventsv1alpha1.MergePerformed_Trailer {
	message = strings.TrimRight(message, "\n")
	at := strings.LastIndex(message, "\n\n")
	if at < 0 {
		return nil
	}
	var out []*eventsv1alpha1.MergePerformed_Trailer
	for line := range strings.SplitSeq(message[at+2:], "\n") {
		if key, value, ok := strings.Cut(line, ": "); ok {
			out = append(out, &eventsv1alpha1.MergePerformed_Trailer{Key: key, Value: value})
		}
	}
	return out
}
