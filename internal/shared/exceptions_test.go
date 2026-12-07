// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package shared

import (
	"testing"

	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
)

// Verifies: EXC-009
func TestDescribeExceptionNamesItsKindRuleDeferredWorkAndEntries(t *testing.T) {
	for _, tc := range []struct {
		req  *harnessv1alpha1.ExceptionRequest
		want string
	}{
		{&harnessv1alpha1.ExceptionRequest{Kind: harnessv1alpha1.ExceptionRequest_KIND_DEFERRAL, Rule: "0092", Deferred: "the Windows\n build"},
			"deferral, rule `0092`, deferred work: the Windows build"},
		{&harnessv1alpha1.ExceptionRequest{Kind: harnessv1alpha1.ExceptionRequest_KIND_LICENSE_EXCEPTION, Rule: "0078", Entries: []*harnessv1alpha1.ExceptionRequest_Entry{
			{Path: ".pumi/a.json"}, {Path: ".pumi/b.json"},
		}}, "license exception, rule `0078`, entries: `.pumi/a.json`, `.pumi/b.json`"},
		{&harnessv1alpha1.ExceptionRequest{Kind: harnessv1alpha1.ExceptionRequest_KIND_ALLOWLIST_ADDITION, Rule: "0064"}, "allowlist addition, rule `0064`"},
		{&harnessv1alpha1.ExceptionRequest{Kind: harnessv1alpha1.ExceptionRequest_KIND_AGENT_IDENTITY, Rule: "0083"}, "agent identity, rule `0083`"},
		{&harnessv1alpha1.ExceptionRequest{Kind: harnessv1alpha1.ExceptionRequest_KIND_LOOSENING, Rule: "0012"}, "loosening of a gate, rule `0012`"},
		{&harnessv1alpha1.ExceptionRequest{Rule: "x"}, "exception of no kind, rule `x`"},
	} {
		if got := DescribeException(tc.req); got != tc.want {
			t.Errorf("DescribeException(%v) = %q, want %q", tc.req, got, tc.want)
		}
	}
}

// Verifies: EXC-009, EXC-010, EXC-012
func TestARulingGrantsOnlyAnExceptionWithNoEntries(t *testing.T) {
	deferral := &harnessv1alpha1.ExceptionRequest{Kind: harnessv1alpha1.ExceptionRequest_KIND_DEFERRAL}
	license := &harnessv1alpha1.ExceptionRequest{Kind: harnessv1alpha1.ExceptionRequest_KIND_LICENSE_EXCEPTION,
		Entries: []*harnessv1alpha1.ExceptionRequest_Entry{{Path: ".pumi/a.json"}}}
	for _, tc := range []struct {
		req                *harnessv1alpha1.ExceptionRequest
		forWork            bool
		granted, waitsForA bool
	}{
		{deferral, true, true, false},
		{deferral, false, false, false},
		{license, true, false, true},
		{license, false, false, false},
	} {
		if got := GrantedByRuling(tc.req, tc.forWork); got != tc.granted {
			t.Errorf("GrantedByRuling(%v, %v) = %v, want %v", tc.req.GetKind(), tc.forWork, got, tc.granted)
		}
		if got := WaitsForAPersonsYes(tc.req, tc.forWork); got != tc.waitsForA {
			t.Errorf("WaitsForAPersonsYes(%v, %v) = %v, want %v", tc.req.GetKind(), tc.forWork, got, tc.waitsForA)
		}
	}
}
