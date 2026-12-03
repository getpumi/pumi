// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package shared

import (
	"fmt"
	"strings"
)

// PumiName and PumiEmail are the name and email of Pumi as the author and
// committer of the commits it writes: the plan's head commit and the runner's
// workspace commit (decision 0081, merge gates MRG-001), and PumiIdentity is
// both as a commit's author line gives them.
const (
	PumiName     = "Pumi"
	PumiEmail    = "pumi@pumi.invalid"
	PumiIdentity = PumiName + " <" + PumiEmail + ">"
)

// HeadCommitText returns the text of the plan's head commit, as `git cat-file
// commit` prints a commit: the tree, the one parent, the author and committer
// PumiIdentity at date, which is the parent's committer date as
// "<seconds> <zone>", and the message `Plan <plan>`, a blank line and `Track:
// <track>`, followed, when signoff is not empty, by a blank line and
// `Signed-off-by: <signoff>` (merge gates MRG-001). The same inputs give the
// same text.
func HeadCommitText(tree, parent, date, plan, track, signoff string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "tree %s\nparent %s\nauthor %s %s\ncommitter %s %s\n\nPlan %s\n\nTrack: %s\n",
		tree, parent, PumiIdentity, date, PumiIdentity, date, plan, track)
	if signoff != "" {
		fmt.Fprintf(&b, "\nSigned-off-by: %s\n", signoff)
	}
	return b.String()
}
