// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package runner

import (
	"fmt"
	"slices"
	"strings"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// credential is a variable of the runner's environment that holds a
// credential, with what the credential is and which processes get it. The
// list of them, Config.credentials, is the one rule that says which process
// gets which credential: the environment of every process that the runner
// starts, the values that the log masks and the values that a result may not
// hold all come from it (requirement CST-002).
type credential struct {
	// variable is the name of the variable.
	variable string
	// what says what the variable holds, for the log.
	what string
	// rule is the requirement that refuses a result that holds the value.
	rule string
	// forgeAdapter is set when the forge adapter gets the variable; no other
	// process does.
	forgeAdapter bool
}

// credentials returns the list of the credentials of the runner's environment:
// the variable of each provider API key in CredentialVariables, which no
// process that the runner starts gets (decision 0232), and the variable of the
// forge's token, which only the forge adapter gets (forge-adapter FRG-004).
func (c Config) credentials() []credential {
	var list []credential
	for _, variable := range c.CredentialVariables {
		if variable != "" {
			list = append(list, credential{variable: variable, what: "a provider API key", rule: "CST-004"})
		}
	}
	if c.Forge != nil && c.Forge.TokenEnv != "" {
		list = append(list, credential{variable: c.Forge.TokenEnv, what: "the forge's token", rule: "forge-adapter FRG-005", forgeAdapter: true})
	}
	return list
}

// environFor returns the environment of a process that the runner starts: the
// runner's own without each credential that the process is not for, the forge
// adapter's with the forge's token (requirement CST-002).
func (c Config) environFor(forgeAdapter bool) []string {
	env := c.environ()
	for _, cr := range c.credentials() {
		if !forgeAdapter || !cr.forgeAdapter {
			env = without(env, cr.variable)
		}
	}
	return env
}

// GitEnviron returns the environment of a git command: the runner's, without
// any credential, since a repository's configuration, a workspace's above all,
// is the agent's to write. The runner's own git commands run with it, and form31
// run gives it to its own (requirements CST-002 and CST-003).
func (c Config) GitEnviron() []string {
	return c.environFor(false)
}

// held is the value that a credential's variable holds in the runner's
// environment.
type held struct {
	credential
	value string
}

// held returns each value that the variable of each credential holds in the
// runner's environment. A variable that the environment sets more than once
// gives each of its values, so that what is masked and refused does not depend
// on which one a reader takes. A variable that holds nothing gives none.
func (c Config) held() []held {
	env := c.environ()
	var values []held
	for _, cr := range c.credentials() {
		prefix := cr.variable + "="
		for _, entry := range env {
			if value, found := strings.CutPrefix(entry, prefix); found && value != "" {
				values = append(values, held{credential: cr, value: value})
			}
		}
	}
	return values
}

// heldValues returns the values of held, which the log masks (decision 0232,
// forge-adapter FRG-005).
func (c Config) heldValues() []string {
	var values []string
	for _, h := range c.held() {
		values = append(values, h.value)
	}
	return values
}

// holding returns the credential whose value one of texts holds, and whether
// there is one.
func (c Config) holding(texts ...string) (credential, bool) {
	for _, h := range c.held() {
		if slices.ContainsFunc(texts, func(s string) bool { return strings.Contains(s, h.value) }) {
			return h.credential, true
		}
	}
	return credential{}, false
}

// outputOf returns the structured output of res as parseOutput does, and
// refuses a result whose structured output, as the adapter wrote it or as
// parsed, or the paths of whose output files hold the value of any credential,
// which would reach the event log. The error names the credential's variable
// and never its value (requirement CST-004, forge-adapter FRG-005).
func (r *run) outputOf(mt protoreflect.MessageType, res *harnessv1alpha1.Result) (string, error) {
	parsed, err := parseOutput(mt, res)
	if err != nil {
		return "", err
	}
	if cr, found := r.cfg.holding(res.GetOutput(), parsed); found {
		return "", fmt.Errorf("the structured output holds %s, the value of the variable %s, so the result keeps no output (%s)", cr.what, cr.variable, cr.rule)
	}
	if cr, found := r.cfg.holding(res.GetOutputFiles()...); found {
		return "", fmt.Errorf("the path of an output file holds %s, the value of the variable %s (%s)", cr.what, cr.variable, cr.rule)
	}
	return parsed, nil
}
