// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package shared

import (
	"testing"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

func TestRefusalsNamesEachRefusal(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		refusals []*harnessv1alpha1.Refusal
		want     string
	}{
		{"none", nil, ""},
		{"a path edited", []*harnessv1alpha1.Refusal{
			{Tool: harnessv1alpha1.Capabilities_TOOL_KIND_EDIT, Asked: &harnessv1alpha1.Refusal_Path{Path: "README.md"}},
		}, "editing the path README.md"},
		{"one of each", []*harnessv1alpha1.Refusal{
			{Tool: harnessv1alpha1.Capabilities_TOOL_KIND_READ, Asked: &harnessv1alpha1.Refusal_Path{Path: "/etc/passwd"}},
			{Tool: harnessv1alpha1.Capabilities_TOOL_KIND_RUN_COMMANDS, Asked: &harnessv1alpha1.Refusal_Command{Command: "GOFLAGS=-x go test ./..."}},
			{Tool: harnessv1alpha1.Capabilities_TOOL_KIND_WEB, Asked: &harnessv1alpha1.Refusal_Host{Host: "example.com"}},
		}, "reading the path /etc/passwd; running the command GOFLAGS=-x go test ./...; using the web at the host example.com"},
		{"nothing named", []*harnessv1alpha1.Refusal{{}}, "using a tool of no kind on nothing named"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Refusals(tt.refusals); got != tt.want {
				t.Errorf("Refusals() = %q, want %q", got, tt.want)
			}
		})
	}
}
