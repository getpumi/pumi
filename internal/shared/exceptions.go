// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import (
	"strings"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

// ExceptionKindWords returns the kind of an exception in words, as the kernel's
// tasks and the f31 commands both name it.
func ExceptionKindWords(k harnessv1alpha1.ExceptionRequest_Kind) string {
	switch k {
	case harnessv1alpha1.ExceptionRequest_KIND_DEFERRAL:
		return "deferral"
	case harnessv1alpha1.ExceptionRequest_KIND_LICENSE_EXCEPTION:
		return "license exception"
	case harnessv1alpha1.ExceptionRequest_KIND_ALLOWLIST_ADDITION:
		return "allowlist addition"
	case harnessv1alpha1.ExceptionRequest_KIND_AGENT_IDENTITY:
		return "agent identity"
	case harnessv1alpha1.ExceptionRequest_KIND_LOOSENING:
		return "loosening of a gate"
	case harnessv1alpha1.ExceptionRequest_KIND_UNSPECIFIED:
	}
	return "exception of no kind"
}

// DescribeException returns an exception in words: its kind, its rule, the
// deferred work of a deferral on one line and the paths of its entries
// (requirement EXC-009).
func DescribeException(req *harnessv1alpha1.ExceptionRequest) string {
	item := ExceptionKindWords(req.GetKind()) + ", rule `" + req.GetRule() + "`"
	if req.GetDeferred() != "" {
		item += ", deferred work: " + strings.Join(strings.Fields(req.GetDeferred()), " ")
	}
	paths := make([]string, 0, len(req.GetEntries()))
	for _, e := range req.GetEntries() {
		paths = append(paths, "`"+e.GetPath()+"`")
	}
	if len(paths) > 0 {
		item += ", entries: " + strings.Join(paths, ", ")
	}
	return item
}

// GrantedByRuling reports whether a ruling, for the work or against it, grants
// the exception on its own: a ruling for an exception with no entries does
// (requirement EXC-009).
func GrantedByRuling(req *harnessv1alpha1.ExceptionRequest, forWork bool) bool {
	return forWork && len(req.GetEntries()) == 0
}

// WaitsForAPersonsYes reports whether, after the ruling, the exception waits for
// a person's yes: a ruling for an exception with entries at protected paths
// (requirement EXC-010, decision 0477).
func WaitsForAPersonsYes(req *harnessv1alpha1.ExceptionRequest, forWork bool) bool {
	return forWork && len(req.GetEntries()) > 0
}

// GateWords returns the matter of a ruling on a disputed gate in words, as the
// kernel's tasks and f31 status both name it (requirements RVS-001 and RVS-006).
func GateWords(gate string) string {
	return "the gate `" + gate + "`"
}

// CommandRequestWords returns the matter of a ruling on a request for the
// commands in words, each command in backticks.
func CommandRequestWords(commands []string) string {
	names := make([]string, 0, len(commands))
	for _, c := range commands {
		names = append(names, "`"+c+"`")
	}
	return "the request for the commands " + strings.Join(names, ", ")
}

// ExceptionRequestWords returns the matter of a ruling on the exception request
// req in words.
func ExceptionRequestWords(req *harnessv1alpha1.ExceptionRequest) string {
	return "the request for the " + DescribeException(req)
}
