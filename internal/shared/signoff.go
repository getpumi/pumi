// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import "strings"

// SignOff is the identity in one Signed-off-by line of a commit message. Name
// and Email are both empty when the line does not have the form
// "Name <email>", and both set otherwise.
type SignOff struct {
	Name, Email string
}

// SignOffs returns the Signed-off-by lines of a commit message, in order. A
// line counts when it starts with the key "Signed-off-by:", in any case, as git
// compares trailer keys without regard to case. The lines may be anywhere in
// the message, as git commit --signoff puts them in the last paragraph but a
// person may add one by hand. make dco (decision 0070) and the task check-dco
// of form31-checks (merge gates MRG-003) both read sign-offs with it.
func SignOffs(message string) []SignOff {
	const key = "signed-off-by:"
	var out []SignOff
	for line := range strings.Lines(message) {
		line = strings.TrimRight(line, "\r\n")
		if len(line) < len(key) || !strings.EqualFold(line[:len(key)], key) {
			continue
		}
		out = append(out, ParseIdentity(strings.TrimSpace(line[len(key):])))
	}
	return out
}

// ParseIdentity parses "Name <email>". It returns an empty SignOff when value
// has another form, such as a missing name or email, or text after the ">".
func ParseIdentity(value string) SignOff {
	name, rest, ok := strings.Cut(value, "<")
	if !ok || !strings.HasSuffix(rest, ">") {
		return SignOff{}
	}
	email := strings.TrimSuffix(rest, ">")
	name = strings.TrimSpace(name)
	if name == "" || email == "" || strings.ContainsAny(email, "<>") {
		return SignOff{}
	}
	return SignOff{Name: name, Email: email}
}
