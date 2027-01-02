// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package api

import harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"

// forgeOutputs is the output message of each kind of forge action
// (forge-adapter FRG-001).
var forgeOutputs = map[harnessv1alpha1.ForgeAction_Kind]string{
	harnessv1alpha1.ForgeAction_KIND_PUSH:          "form31.forge.v1alpha1.PullRequest",
	harnessv1alpha1.ForgeAction_KIND_CHECK_RESULTS: "form31.forge.v1alpha1.CheckResults",
	harnessv1alpha1.ForgeAction_KIND_HEAD_STATE:    "form31.facts.v1alpha1.HeadState",
	harnessv1alpha1.ForgeAction_KIND_MERGE:         "form31.events.v1alpha1.MergePerformed",
	harnessv1alpha1.ForgeAction_KIND_MERGE_STATUS:  "form31.forge.v1alpha1.MergeStatus",
	harnessv1alpha1.ForgeAction_KIND_UPDATE:        "form31.forge.v1alpha1.Update",
	harnessv1alpha1.ForgeAction_KIND_REVIEWS:       "form31.forge.v1alpha1.Reviews",
	harnessv1alpha1.ForgeAction_KIND_COMMENT:       "form31.forge.v1alpha1.CommentPosted",
}

// ForgeOutput returns the full name of the output message of the forge action
// of the kind, and false for a kind that is not one of the eight
// (forge-adapter FRG-001). Output gives the message's type and JSON Schema.
func ForgeOutput(kind harnessv1alpha1.ForgeAction_Kind) (string, bool) {
	name, ok := forgeOutputs[kind]
	return name, ok
}
