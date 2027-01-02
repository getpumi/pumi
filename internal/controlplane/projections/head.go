// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package projections

import (
	"slices"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// headState projects head.state: the output of the plan's last head state read
// that succeeded and whose document names the head commit of the keys
// (approved-merge AMG-002). It is missing, so the merge is denied (decision
// 0143), when the keys name no head commit, when the plan does not exist and
// when it has no such read.
func headState() Projection {
	return Projection{
		Fact:  "head.state",
		Types: slices.Concat(invocationTypes, []string{events.TypeInvocationFinished}),
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			if keys.HeadCommit == "" {
				return nil, nil
			}
			output, err := lastHeadRead(keys, evs)
			if err != nil || output == "" {
				return nil, err
			}
			var out factsv1alpha1.HeadState
			if err := protojson.Unmarshal([]byte(output), &out); err != nil {
				return nil, err
			}
			return &out, nil
		},
	}
}

// lastHeadRead returns the output of the last head state read of the plan of
// keys, for the head commit of keys, that finished succeeded, or "" when there
// is none.
func lastHeadRead(keys Keys, evs []*cloudeventsv1.CloudEvent) (string, error) {
	if ok, err := planned(keys.Plan, evs); err != nil || !ok {
		return "", err
	}
	docs, err := documentsOf(keys.Plan, evs, (&factsv1alpha1.HeadState{}).ProtoReflect().Descriptor().FullName())
	if err != nil {
		return "", err
	}
	outputs := map[string]string{}
	if err := each(evs, events.TypeInvocationResult, func(res *eventsv1alpha1.InvocationResult) {
		outputs[res.GetInvocation()] = res.GetOutput()
	}); err != nil {
		return "", err
	}
	last := ""
	err = each(evs, events.TypeInvocationFinished, func(f *eventsv1alpha1.InvocationFinished) {
		if f.GetOutcome() == eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED && readsHead(docs[f.GetInvocation()], keys.HeadCommit) {
			last = outputs[f.GetInvocation()]
		}
	})
	return last, err
}

// readsHead reports whether doc is the document of a read of the head state of
// the head commit commit.
func readsHead(doc *runnerv1alpha1.Invocation, commit string) bool {
	a := doc.GetForgeAction()
	return a.GetKind() == harnessv1alpha1.ForgeAction_KIND_HEAD_STATE && a.GetHeadCommit().GetName() == commit
}
