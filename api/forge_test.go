// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package api

import (
	"os"
	"path/filepath"
	"testing"
)

// TestEachForgeActionsOutputIsAnOutputMessage: the output of each of the five
// forge actions is a message that Output gives with its type and the JSON
// Schema that make generate wrote for it.
//
// Verifies: FRG-001
func TestEachForgeActionsOutputIsAnOutputMessage(t *testing.T) {
	for action, name := range map[string]string{
		"push":          "pumi.forge.v1alpha1.PullRequest",
		"check results": "pumi.forge.v1alpha1.CheckResults",
		"head state":    "pumi.facts.v1alpha1.HeadState",
		"merge":         "pumi.events.v1alpha1.MergePerformed",
		"merge status":  "pumi.forge.v1alpha1.MergeStatus",
	} {
		t.Run(action, func(t *testing.T) {
			mt, schema, err := Output(name)
			if err != nil {
				t.Fatalf("Output(%s): %v", name, err)
			}
			if got := string(mt.Descriptor().FullName()); got != name {
				t.Errorf("Output(%s) gives the type %s", name, got)
			}
			want, err := os.ReadFile(filepath.Join(jsonSchemaDir, filepath.Base(name+".jsonschema.bundle.json")))
			if err != nil {
				t.Fatal(err)
			}
			if schema != string(want) {
				t.Errorf("Output(%s) gives another JSON Schema than make generate wrote", name)
			}
		})
	}
}
