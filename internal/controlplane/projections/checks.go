// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package projections

import (
	"fmt"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	"getpumi.dev/pumi/api/events"
	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
	eventsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/events/v1alpha1"
	factsv1alpha1 "getpumi.dev/pumi/api/gen/pumi/facts/v1alpha1"
	runnerv1alpha1 "getpumi.dev/pumi/api/gen/pumi/runner/v1alpha1"
	workflowv1alpha1 "getpumi.dev/pumi/api/gen/pumi/workflow/v1alpha1"
)

// checkingOutput is the output message of the checking states, whose
// verify.passed and paths.protected the checks gate and the merge read.
var checkingOutput = (&workflowv1alpha1.CheckingOutput{}).ProtoReflect().Descriptor().FullName()

// verifyPassed projects verify.passed: the verify_passed of the checking
// output of the plan's last checking invocation with a result whose fact is for
// the head tree (basic-checks BAS-005 and BAS-008). The fact needs a gate
// version. It is missing when no head tree is named, when the plan has no
// such check, and when the plan does not exist.
func verifyPassed() Projection {
	return Projection{
		Fact:  "verify.passed",
		Types: invocationTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			var found *factsv1alpha1.VerifyPassed
			err := eachChecking(keys, evs, func(_ *runnerv1alpha1.Invocation, out *workflowv1alpha1.CheckingOutput) {
				if v := out.GetVerifyPassed(); v != nil && v.GetTree() == keys.HeadTree && v.GetGateVersion() != "" {
					found = v
				}
			})
			if err != nil || found == nil {
				return nil, err
			}
			return found, nil
		},
	}
}

// pathsProtected projects paths.protected: the paths_protected of the checking
// output of the plan's last checking invocation with a result whose fact is for
// the head tree and for the base tree of the invocation's document, which the
// document must give (basic-checks BAS-005 and BAS-008). It is missing
// otherwise.
func pathsProtected() Projection {
	return Projection{
		Fact:  "paths.protected",
		Types: invocationTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			var found *factsv1alpha1.PathsProtected
			err := eachChecking(keys, evs, func(doc *runnerv1alpha1.Invocation, out *workflowv1alpha1.CheckingOutput) {
				p := out.GetPathsProtected()
				base := doc.GetInput().GetBaseTree()
				if p != nil && p.GetHeadTree() == keys.HeadTree && base != "" && p.GetBaseTree() == base {
					found = p
				}
			})
			if err != nil || found == nil {
				return nil, err
			}
			return found, nil
		},
	}
}

// eachChecking calls f, in the order of the results, with the document and
// the output of each invocation of the plan of keys that has a result and
// whose document names the checking output as its output message. It calls
// nothing when no head tree is named or the plan does not exist. An output
// that does not parse is an error.
func eachChecking(keys Keys, evs []*cloudeventsv1.CloudEvent, f func(*runnerv1alpha1.Invocation, *workflowv1alpha1.CheckingOutput)) error {
	if keys.HeadTree == "" {
		return nil
	}
	if ok, err := planned(keys.Plan, evs); err != nil || !ok {
		return err
	}
	docs := map[string]*runnerv1alpha1.Invocation{}
	err := each(evs, events.TypeInvocationRequested, func(r *eventsv1alpha1.InvocationRequested) {
		if r.GetPlan() != keys.Plan {
			return
		}
		doc, err := events.Document(r)
		if err != nil || protoreflect.FullName(doc.GetOutputMessage()) != checkingOutput {
			return
		}
		docs[r.GetInvocation()] = doc
	})
	if err != nil {
		return err
	}
	var failure error
	err = each(evs, events.TypeInvocationResult, func(res *eventsv1alpha1.InvocationResult) {
		doc, ok := docs[res.GetInvocation()]
		if !ok || failure != nil || res.GetOutput() == "" {
			return
		}
		var out workflowv1alpha1.CheckingOutput
		if err := protojson.Unmarshal([]byte(res.GetOutput()), &out); err != nil {
			failure = fmt.Errorf("the invocation %s: the checking output does not parse: %w", res.GetInvocation(), err)
			return
		}
		f(doc, &out)
	})
	if err != nil {
		return err
	}
	return failure
}
