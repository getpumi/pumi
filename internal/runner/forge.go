// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package runner

import (
	"errors"
	"os"
	"slices"
	"strings"

	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// environ returns the environment of a process that the runner starts: the
// runner's own, from which the variable of the forge's token is removed for
// every process but the forge adapter (forge-adapter FRG-004).
func (r *run) environ(forgeAdapter bool) []string {
	env := r.cfg.environ()
	if forgeAdapter || r.cfg.Forge == nil {
		return r.withQuotePath(env)
	}
	return r.withQuotePath(without(env, r.cfg.Forge.TokenEnv))
}

// environ returns the runner's environment: Environ, or the process's own
// when it is nil.
func (c Config) environ() []string {
	if c.Environ == nil {
		return os.Environ()
	}
	return slices.Clone(c.Environ)
}

// gitEnviron returns the environment of the runner's git commands: the
// runner's, without the variable of the forge's token, since a workspace's
// configuration is the agent's to write (forge-adapter FRG-004).
func (c Config) gitEnviron() []string {
	if c.Forge == nil {
		return c.environ()
	}
	return without(c.environ(), c.Forge.TokenEnv)
}

// environOr returns a copy of env, or the process's environment when env is
// nil.
func environOr(env []string) []string {
	if env == nil {
		return os.Environ()
	}
	return slices.Clone(env)
}

// without returns env without the variable, or all of it when variable is "".
func without(env []string, variable string) []string {
	if variable == "" {
		return env
	}
	prefix := variable + "="
	return slices.DeleteFunc(env, func(entry string) bool { return strings.HasPrefix(entry, prefix) })
}

// forgeToken returns the forge's token as the runner's environment holds it,
// or "" when there is no forge adapter or the variable is not set. The runner
// reads it only to keep it out of what leaves the runner (FRG-005).
func (r *run) forgeToken() string {
	if r.cfg.Forge == nil || r.cfg.Forge.TokenEnv == "" {
		return ""
	}
	prefix := r.cfg.Forge.TokenEnv + "="
	env := r.cfg.environ()
	for i := len(env) - 1; i >= 0; i-- {
		if value, found := strings.CutPrefix(env[i], prefix); found {
			return value
		}
	}
	return ""
}

// holdsForgeToken reports whether any of texts holds the forge's token.
func (r *run) holdsForgeToken(texts ...string) bool {
	token := r.forgeToken()
	return token != "" && slices.ContainsFunc(texts, func(s string) bool { return strings.Contains(s, token) })
}

// outputOf returns the structured output of res as parseOutput does, and
// refuses a result whose structured output, as the adapter wrote it or as
// parsed, or the paths of whose output files hold the forge's token, which
// would reach the event log (forge-adapter FRG-005).
func (r *run) outputOf(mt protoreflect.MessageType, res *harnessv1alpha1.Result) (string, error) {
	parsed, err := parseOutput(mt, res)
	switch {
	case err != nil:
		return "", err
	case r.holdsForgeToken(res.GetOutput(), parsed):
		return "", errors.New("the structured output holds the forge's token, so the result keeps no output (forge-adapter FRG-005)")
	case r.holdsForgeToken(res.GetOutputFiles()...):
		return "", errors.New("the path of an output file holds the forge's token (forge-adapter FRG-005)")
	}
	return parsed, nil
}

// maskRefusals masks the credentials in what the refusals say was asked, as
// in the log, because the refusals go into the event log.
func (r *run) maskRefusals(refusals []*harnessv1alpha1.Refusal) {
	hide := func(s string) string { return string(r.log.hide([]byte(s))) }
	for _, refusal := range refusals {
		switch asked := refusal.GetAsked().(type) {
		case *harnessv1alpha1.Refusal_Path:
			asked.Path = hide(asked.Path)
		case *harnessv1alpha1.Refusal_Command:
			asked.Command = hide(asked.Command)
		case *harnessv1alpha1.Refusal_Host:
			asked.Host = hide(asked.Host)
		}
	}
}
