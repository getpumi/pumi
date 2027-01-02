// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package api

import (
	"os"
	"path/filepath"
	"testing"

	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
)

// TestEachForgeActionsOutputIsAnOutputMessage: ForgeOutput gives the output
// message of each of the eight forge actions, which Output gives with its type
// and the JSON Schema that make generate wrote for it.
//
// Verifies: FRG-001
func TestEachForgeActionsOutputIsAnOutputMessage(t *testing.T) {
	t.Parallel()
	for kind, want := range map[harnessv1alpha1.ForgeAction_Kind]string{
		harnessv1alpha1.ForgeAction_KIND_PUSH:          "form31.forge.v1alpha1.PullRequest",
		harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS: "form31.forge.v1alpha1.CheckResults",
		harnessv1alpha1.ForgeAction_KIND_HEAD_STATE:    "form31.facts.v1alpha1.HeadState",
		harnessv1alpha1.ForgeAction_KIND_MERGE:         "form31.events.v1alpha1.MergePerformed",
		harnessv1alpha1.ForgeAction_KIND_MERGE_STATUS:  "form31.forge.v1alpha1.MergeStatus",
		harnessv1alpha1.ForgeAction_KIND_UPDATE:        "form31.forge.v1alpha1.Update",
		harnessv1alpha1.ForgeAction_KIND_REVIEWS:       "form31.forge.v1alpha1.Reviews",
		harnessv1alpha1.ForgeAction_KIND_COMMENT:       "form31.forge.v1alpha1.CommentPosted",
	} {
		t.Run(kind.String(), func(t *testing.T) {
			t.Parallel()
			name, _ := ForgeOutput(kind)
			mt, schema, err := Output(name)
			if err != nil {
				t.Fatalf("Output of ForgeOutput(%v) = %q: %v", kind, name, err)
			}
			if got := string(mt.Descriptor().FullName()); got != want {
				t.Errorf("ForgeOutput(%v) gives the type %s, want %s", kind, got, want)
			}
			bundle, err := os.ReadFile(filepath.Join(jsonSchemaDir, filepath.Base(want+".jsonschema.bundle.json")))
			if err != nil {
				t.Fatal(err)
			}
			if schema != string(bundle) {
				t.Errorf("Output(%s) gives another JSON Schema than make generate wrote", want)
			}
		})
	}
}

// TestAnUnknownForgeActionHasNoOutput: ForgeOutput gives no output message for
// a kind of forge action that is not one of the eight.
//
// Verifies: FRG-001
func TestAnUnknownForgeActionHasNoOutput(t *testing.T) {
	t.Parallel()
	for _, kind := range []harnessv1alpha1.ForgeAction_Kind{harnessv1alpha1.ForgeAction_KIND_UNSPECIFIED, 99} {
		if name, ok := ForgeOutput(kind); ok || name != "" {
			t.Errorf("ForgeOutput(%v) = %q, %v, want none", kind, name, ok)
		}
	}
}
