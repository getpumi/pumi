// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// gitUser returns the git user.name and user.email of the clone git, which may be
// empty (merge gates MRG-002). git config exits with 1 for a key that is not
// set, which is no error here.
func gitUser(ctx context.Context, git clone) (name, email string, err error) {
	name, err = gitConfig(git, exec.CommandContext(ctx, "git", "config", "--get", "user.name"))
	if err != nil {
		return "", "", err
	}
	email, err = gitConfig(git, exec.CommandContext(ctx, "git", "config", "--get", "user.email"))
	return name, email, err
}

// gitConfig runs cmd, a git config --get, in the clone git and returns its
// output, or empty when git config says the key is not set.
func gitConfig(git clone, cmd *exec.Cmd) (string, error) {
	out, err := git.command(cmd).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("git config: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}
