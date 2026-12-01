// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	configv1alpha1 "getpumi.dev/pumi/api/gen/pumi/config/v1alpha1"
	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	"getpumi.dev/pumi/internal/kernel/workflow"
	"getpumi.dev/pumi/internal/runner"
)

// checkGrantsWithin returns the errors of the grants of the file at configPath, in
// the order of the roles' names: a grant that goes beyond the ceiling, which
// is the capabilities of the file's base (decision 0355), with one error
// that names the role and each command, write path, tool, network access or
// host beyond it (GRT-004, GRT-007 to GRT-009), and a grant whose network
// access is none or unspecified, because an agent run must reach its models
// (GRT-005, decision 0226).
func checkGrantsWithin(configPath string, file *configv1alpha1.Config) []error {
	ceiling := file.GetBase().GetCapabilities()
	var errs []error
	for _, role := range slices.Sorted(maps.Keys(file.GetGrants())) {
		grant := file.GetGrants()[role]
		if beyond := grantBeyond(grant, ceiling); len(beyond) > 0 {
			errs = append(errs, fmt.Errorf("the configuration file %s: the grant of the model role %q goes beyond the ceiling, the capabilities of base: %s (decision 0355)",
				configPath, role, strings.Join(beyond, ", ")))
		}
		switch grant.GetNetwork().GetAccess() {
		case harnessv1alpha1.Capabilities_Network_ACCESS_NONE, harnessv1alpha1.Capabilities_Network_ACCESS_UNSPECIFIED:
			errs = append(errs, fmt.Errorf("the configuration file %s: the grant of the model role %q has no network access, and the runner refuses an agent run that cannot reach its models (decision 0226)", configPath, role))
		case harnessv1alpha1.Capabilities_Network_ACCESS_GATEWAY, harnessv1alpha1.Capabilities_Network_ACCESS_HOSTS:
		}
	}
	return errs
}

// grantBeyond returns what of grant goes beyond ceiling: each command, write
// path and tool, then the network access and each host (GRT-007 to GRT-009).
func grantBeyond(grant, ceiling *harnessv1alpha1.Capabilities) []string {
	var beyond []string
	for _, c := range grant.GetCommands() {
		if !commandWithin(c, ceiling.GetCommands()) {
			beyond = append(beyond, "the command "+strconv.Quote(c))
		}
	}
	for _, p := range grant.GetWritePaths() {
		if err := runner.CheckWritePath(p); err != nil {
			beyond = append(beyond, "the write path "+strconv.Quote(p)+", which the runner refuses")
			continue
		}
		if !writePathWithin(p, ceiling.GetWritePaths()) {
			beyond = append(beyond, "the write path "+strconv.Quote(p))
		}
	}
	for _, tool := range grant.GetTools() {
		if !slices.Contains(ceiling.GetTools(), tool) {
			beyond = append(beyond, "the tool for "+toolPhrase(tool))
		}
	}
	return append(beyond, networkBeyond(grant.GetNetwork(), ceiling.GetNetwork())...)
}

// checkGrants refuses the workflows that have an agent run whose model role
// the configuration's grants do not name, with an error that names each such
// role. The default role of the model configuration does not stand in for a
// grant (decision 0355).
func checkGrants(cfg *config, wfs ...*workflow.Workflow) error {
	var missing []string
	for _, r := range workflowModelRoles(wfs...) {
		if _, ok := cfg.file.GetGrants()[r]; !ok {
			missing = append(missing, strconv.Quote(r))
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("the workflows have agent runs of the model roles %s, which the grants of the configuration file do not name; models.default_role is no grant (decision 0355)", strings.Join(missing, ", "))
	}
	return nil
}

// toolPhrase returns the words that name a kind of tool.
func toolPhrase(t harnessv1alpha1.Capabilities_ToolKind) string {
	switch t {
	case harnessv1alpha1.Capabilities_TOOL_KIND_READ:
		return "reading files"
	case harnessv1alpha1.Capabilities_TOOL_KIND_EDIT:
		return "editing files"
	case harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS:
		return "running commands"
	case harnessv1alpha1.Capabilities_TOOL_KIND_WEB:
		return "using the web"
	case harnessv1alpha1.Capabilities_TOOL_KIND_UNSPECIFIED:
		return "an unspecified kind"
	}
	return t.String()
}

// networkBeyond returns what of the network access grant goes beyond the
// ceiling's, in the order no network, the models only, and the models and
// listed hosts: its access when it is wider, and each host that the ceiling
// does not list (GRT-009).
func networkBeyond(grant, ceiling *harnessv1alpha1.Capabilities_Network) []string {
	rank := func(n *harnessv1alpha1.Capabilities_Network) int {
		switch n.GetAccess() {
		case harnessv1alpha1.Capabilities_Network_ACCESS_GATEWAY:
			return 1
		case harnessv1alpha1.Capabilities_Network_ACCESS_HOSTS:
			return 2
		case harnessv1alpha1.Capabilities_Network_ACCESS_NONE, harnessv1alpha1.Capabilities_Network_ACCESS_UNSPECIFIED:
		}
		return 0
	}
	if rank(grant) > rank(ceiling) {
		words := "the network access to the models only"
		if rank(grant) == 2 {
			words = "the network access to the models and listed hosts"
		}
		return []string{words}
	}
	var beyond []string
	if rank(grant) == 2 {
		for _, h := range grant.GetHosts() {
			if !slices.Contains(ceiling.GetHosts(), h) {
				beyond = append(beyond, "the host "+strconv.Quote(h))
			}
		}
	}
	return beyond
}

// commandWithin reports whether the command c of a grant is within the
// ceiling's commands: some command of the ceiling has exactly the same
// leading NAME=value assignments, in the same order, and its other words are
// the first words of c (GRT-007, decision 0248).
func commandWithin(c string, ceiling []string) bool {
	assigns, words := splitCommand(c)
	for _, entry := range ceiling {
		eAssigns, eWords := splitCommand(entry)
		if len(eWords) > 0 && len(words) >= len(eWords) && slices.Equal(assigns, eAssigns) && slices.Equal(words[:len(eWords)], eWords) {
			return true
		}
	}
	return false
}

// splitCommand returns the leading NAME=value words of the command and the
// words after them.
func splitCommand(c string) (assigns, words []string) {
	fields := strings.Fields(c)
	i := 0
	for i < len(fields) && isAssignment(fields[i]) {
		i++
	}
	return fields[:i], fields[i:]
}

// isAssignment reports whether w is a NAME=value word, whose name starts with
// a letter or underscore and holds only letters, digits and underscores.
func isAssignment(w string) bool {
	name, _, ok := strings.Cut(w, "=")
	if !ok || name == "" {
		return false
	}
	for i, r := range name {
		letter := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if !letter && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// writePathWithin reports whether the write path p of a grant is within the
// ceiling's write paths, segment by segment (GRT-008).
func writePathWithin(p string, ceiling []string) bool {
	segments := strings.Split(p, "/")
	for _, c := range ceiling {
		if segmentsCover(strings.Split(c, "/"), segments) {
			return true
		}
	}
	return false
}

// segmentsCover reports whether the segments of a ceiling's write path cover
// those of a grant's: a ** covers any number of segments, except that a last
// ** covers one or more, as the runner matches it (internal/runner/paths.go),
// a * any one segment other than **, and any other segment a segment that is
// the same text or that has no wildcard and matches it.
func segmentsCover(ceiling, grant []string) bool {
	if len(ceiling) == 0 {
		return len(grant) == 0
	}
	c := ceiling[0]
	if c == "**" {
		// A last ** matches the paths below a directory, not the directory.
		first := 0
		if len(ceiling) == 1 {
			first = 1
		}
		for i := first; i <= len(grant); i++ {
			if segmentsCover(ceiling[1:], grant[i:]) {
				return true
			}
		}
		return false
	}
	if len(grant) == 0 {
		return false
	}
	g := grant[0]
	covers := g == c
	switch {
	case c == "*":
		covers = g != "**"
	case !covers && !strings.ContainsAny(g, "*?["):
		ok, err := path.Match(c, g)
		covers = err == nil && ok
	}
	return covers && segmentsCover(ceiling[1:], grant[1:])
}
