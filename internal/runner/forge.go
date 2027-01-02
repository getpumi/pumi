// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"os"
	"slices"
	"strings"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

// environ returns the environment of a process that the runner starts, with
// the form31-quote link on its PATH when the run has one. Which credentials the
// process gets is the rule of credentials.go (requirement CST-002).
func (r *run) environ(forgeAdapter bool) []string {
	return r.withQuotePath(r.cfg.environFor(forgeAdapter))
}

// environ returns the runner's environment: Environ, or the process's own
// when it is nil.
func (c Config) environ() []string {
	if c.Environ == nil {
		return os.Environ()
	}
	return slices.Clone(c.Environ)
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
