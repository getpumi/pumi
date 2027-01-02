// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import (
	"fmt"
	"regexp"
	"strings"
)

// Form31Name and Form31Email are the name and email of Form 31 as the author and
// committer of the commits it writes: the plan's head commit and the runner's
// workspace commit (decision 0081, merge gates MRG-001), and Form31Identity is
// both as a commit's author line gives them.
const (
	Form31Name     = "Form 31"
	Form31Email    = "form31@form31.invalid"
	Form31Identity = Form31Name + " <" + Form31Email + ">"
)

// trailerStart matches the start of a line that reads as a git trailer: a word
// of ASCII letters, digits and hyphens, then ":" after any spaces.
var trailerStart = regexp.MustCompile(`^[A-Za-z0-9-]+ *:`)

// PlanTitle returns the title of the plan whose planning output gave title:
// title with each run of white space, line breaks included, as one space and
// none at either end, and `Plan <plan>` when that is empty or starts like a git
// trailer (merge-message MSG-002). The DCO checks count a `Signed-off-by:` line
// anywhere in a message (SignOffs), so a title that starts like a trailer would
// forge one.
func PlanTitle(title, plan string) string {
	title = strings.Join(strings.Fields(title), " ")
	if title == "" || trailerStart.MatchString(title) {
		return "Plan " + plan
	}
	return title
}

// HeadCommitText returns the text of the plan's head commit, as `git cat-file
// commit` prints a commit: the tree, the one parent, the author and committer
// Form31Identity at date, which is the parent's committer date as
// "<seconds> <zone>", and the message that is title as PlanTitle gives it, a
// blank line and the lines `Plan: <plan>` and `Track: <track>`, followed, when
// signoff is not empty, by a blank line and `Signed-off-by: <signoff>` (merge
// gates MRG-001). So no title writes a trailer. The same inputs give the same
// text.
func HeadCommitText(tree, parent, date, title, plan, track, signoff string) string {
	title = PlanTitle(title, plan)
	var b strings.Builder
	fmt.Fprintf(&b, "tree %s\nparent %s\nauthor %s %s\ncommitter %s %s\n\n%s\n\nPlan: %s\nTrack: %s\n",
		tree, parent, Form31Identity, date, Form31Identity, date, title, plan, track)
	if signoff != "" {
		fmt.Fprintf(&b, "\nSigned-off-by: %s\n", signoff)
	}
	return b.String()
}
