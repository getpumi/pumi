// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
)

// signoffFlag is the flag --signoff of f31 add and f31 confirm: the plans
// that the command adds are signed off by the clone's git user (merge gates
// MRG-002).
type signoffFlag struct {
	on bool
	// gitUser is the wiring's read of the clone's git user.
	gitUser func(ctx context.Context) (name, email string, err error)
}

// define defines the flag.
func (g *signoffFlag) define(fs *flag.FlagSet) {
	fs.BoolVar(&g.on, "signoff", false, "sign off each plan that the command adds as the clone's git user, with its name and email")
}

// resolve returns the sign-off, Name <email>, of the clone's git user, or an
// empty one when the flag is not given. It refuses a git user with no name or
// no email, and a name or email that would break the commit's Signed-off-by
// line, so that the command appends nothing.
func (g *signoffFlag) resolve(ctx context.Context) (string, error) {
	if !g.on {
		return "", nil
	}
	if g.gitUser == nil {
		return "", errors.New("--signoff needs the clone's git user, which the wiring does not read")
	}
	name, email, err := g.gitUser(ctx)
	if err != nil {
		return "", fmt.Errorf("cannot read the git user: %w", err)
	}
	name, email = strings.TrimSpace(name), strings.TrimSpace(email)
	switch {
	case name == "":
		return "", errors.New("--signoff: the git user has no name; set it with git config user.name")
	case email == "":
		return "", errors.New("--signoff: the git user has no email; set it with git config user.email")
	case strings.ContainsAny(name, "<>\r\n"):
		return "", fmt.Errorf("--signoff: the git user's name %q holds a character that a Signed-off-by line cannot", name)
	case strings.ContainsAny(email, "<>\r\n \t"):
		return "", fmt.Errorf("--signoff: the git user's email %q holds a character that a Signed-off-by line cannot", email)
	}
	return name + " <" + email + ">", nil
}
