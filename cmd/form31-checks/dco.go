// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"

	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	"form31.dev/form31/internal/shared"
)

// checkDCO runs the task check-dco: it reports dco.signed for the input's head
// commit, true when the commit's text has the commit's name and has a
// Signed-off-by line `Name <email>` whose email is neither the author's nor one
// of the project's agent emails, as `make dco` requires for an agent author
// (decision 0405), and false otherwise with a finding that
// says why. An input with no head commit, or whose text does not have its name,
// gives the status failed and a log that says so (merge gates MRG-003).
func checkDCO(ctx context.Context, in *harnessv1alpha1.Input, log io.Writer) *harnessv1alpha1.Result {
	failed := func(format string, a ...any) *harnessv1alpha1.Result {
		logf(log, format, a...)
		return &harnessv1alpha1.Result{Status: harnessv1alpha1.Result_STATUS_FAILED}
	}
	head := in.GetHeadCommit()
	if head.GetName() == "" || head.GetText() == "" {
		return failed("the input has no head commit, which the sign-off is read from")
	}
	name, err := commitName(ctx, head.GetText(), len(head.GetName()))
	if err != nil {
		return failed("cannot name the head commit %s: %v", head.GetName(), err)
	}
	if name != head.GetName() {
		return failed("the text of the head commit does not have the name %s", head.GetName())
	}
	out := &workflowv1alpha1.CheckingOutput{DcoSigned: &factsv1alpha1.DcoSigned{HeadCommit: head.GetName()}}
	if finding := unsignedFinding(head.GetText(), in.GetProjectChecks().GetAgentEmails()); finding != "" {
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
// person, or "" when it is: a Signed-off-by line counts when it has the form
// "Name <email>" and its email is neither the author's nor one of agents, the
// project's agent emails (shared.SignOffs, decision 0405). Emails are compared
// without regard to case.
func unsignedFinding(text string, agents []string) string {
	header, message, _ := strings.Cut(text, "\n\n")
	author := authorOf(header)
	isAgent := func(email string) bool {
		return strings.EqualFold(email, author.Email) ||
			slices.ContainsFunc(agents, func(a string) bool { return strings.EqualFold(a, email) })
	}
	var refused []string
	for _, s := range shared.SignOffs(message) {
		switch {
		case s.Email == "":
		case isAgent(s.Email):
			refused = append(refused, s.Email)
		default:
			return ""
		}
	}
	finding := fmt.Sprintf("no Signed-off-by line is from a person: the commit's author is %s <%s>, and a sign-off counts only when its name and email are given and its email is neither the author's nor a listed agent's", author.Name, author.Email)
	if len(refused) > 0 {
		finding += fmt.Sprintf("; the sign-offs of %s are an agent's", strings.Join(refused, ", "))
	}
	return finding
}

// commitName returns the name that git gives a commit with the text, in the
// object format whose names have length hexadecimal digits: 40 for sha1 and
// 64 for sha256. It asks git in an empty repository of that format, because
// the workspace's format need not be the clone's; the git arguments stay
// constant (gosec G204).
func commitName(ctx context.Context, text string, length int) (string, error) {
	var initCmd *exec.Cmd
	switch length {
	case 40:
		initCmd = exec.CommandContext(ctx, "git", "init", "--quiet", "--object-format=sha1")
	case 64:
		initCmd = exec.CommandContext(ctx, "git", "init", "--quiet", "--object-format=sha256")
	default:
		return "", fmt.Errorf("a commit name of %d digits is neither sha1's 40 nor sha256's 64", length)
	}
	dir, err := os.MkdirTemp("", "form31-checks-dco-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if _, err := git(dir, initCmd, ""); err != nil {
		return "", err
	}
	out, err := git(dir, exec.CommandContext(ctx, "git", "hash-object", "-t", "commit", "--literally", "--stdin"), text)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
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

// authorOf returns the identity of the author line of a commit's header,
// "author Name <email> <seconds> <zone>", or an empty one when the header has
// no author line of that form.
func authorOf(header string) shared.SignOff {
	line := strings.TrimPrefix(lineWithPrefix(header, "author "), "author ")
	return shared.ParseIdentity(line[:strings.LastIndex(line, ">")+1])
}
