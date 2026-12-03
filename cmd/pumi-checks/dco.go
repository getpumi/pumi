// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"fmt"
	"io"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"

	factsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/facts/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
	"getpumi.dev/pumi/internal/shared"
)

// checkDCO runs the task check-dco: it reports dco.signed for the input's head
// commit, true when the commit's text has the commit's name and has a
// Signed-off-by line `Name <email>` whose email is not the author's, as `make
// dco` requires for an agent author, and false otherwise with a finding that
// says why. An input with no head commit, or whose text does not have its name,
// gives the status failed and a log that says so (merge gates MRG-003).
func checkDCO(in *harnessv1alpha1.Input, log io.Writer) *harnessv1alpha1.Result {
	failed := func(format string, a ...any) *harnessv1alpha1.Result {
		logf(log, format, a...)
		return &harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_FAILED}
	}
	head := in.GetHeadCommit()
	if head.GetName() == "" || head.GetText() == "" {
		return failed("the input has no head commit, which the sign-off is read from")
	}
	if name, err := shared.CommitName(head.GetText(), len(head.GetName())); err != nil || name != head.GetName() {
		return failed("the text of the head commit does not have the name %s", head.GetName())
	}
	out := &workflowv1alpha1.CheckingOutput{DcoSigned: &factsv1alpha1.DcoSigned{HeadCommit: head.GetName()}}
	if finding := unsignedFinding(head.GetText()); finding != "" {
		logf(log, "%s", finding)
		out.Findings = []string{finding}
	} else {
		out.DcoSigned.Value = true
	}
	text, err := protojson.Marshal(out)
	if err != nil {
		return failed("cannot write the output: %v", err)
	}
	return &harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_COMPLETED, Output: string(text)}
}

// unsignedFinding returns why the commit with the text is not signed off by a
// person, or "" when it is.
func unsignedFinding(text string) string {
	header, message, _ := strings.Cut(text, "\n\n")
	author := identityOf(strings.TrimPrefix(lineWithPrefix(header, "author "), "author "))
	for _, line := range strings.Split(message, "\n") {
		key := "signed-off-by:"
		if len(line) < len(key) || !strings.EqualFold(line[:len(key)], key) {
			continue
		}
		s := identityOf(line[len(key):])
		if s.name != "" && s.email != "" && !strings.EqualFold(s.email, author.email) {
			return ""
		}
	}
	return fmt.Sprintf("no Signed-off-by line is from a person: the commit's author is %s, and a sign-off counts only when its name and email are given and its email is not the author's", author.display())
}

// lineWithPrefix returns the first line of text that starts with prefix.
func lineWithPrefix(text, prefix string) string {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, prefix) {
			return line
		}
	}
	return ""
}

// identity is a name and an email.
type identity struct{ name, email string }

func (i identity) display() string { return i.name + " <" + i.email + ">" }

// identityOf reads `Name <email>` from the start of value, which may be
// followed by a date, as an author line is. A value that does not have that
// form gives an identity with no name and no email.
func identityOf(value string) identity {
	value = strings.TrimSpace(value)
	open := strings.Index(value, "<")
	end := strings.Index(value, ">")
	if open < 0 || end < open {
		return identity{}
	}
	return identity{name: strings.TrimSpace(value[:open]), email: strings.TrimSpace(value[open+1 : end])}
}
