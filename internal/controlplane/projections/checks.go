// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package projections

import (
	"fmt"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"form31.dev/form31/api/events"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	workflowv1alpha1 "form31.dev/form31/api/gen/form31/workflow/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// lastCheck returns the document and the checking output of the plan's last
// check of the head tree: the last checking result whose verify_passed is for
// the head tree and names a gate version. verify.passed and paths.protected
// both come from this one result, so that the checks gate and the merge read
// one check (basic-checks BAS-005 and BAS-008). It returns no output when no
// head tree is named, when the plan has no such result, and when the plan
// does not exist.
func lastCheck(keys Keys, evs []*cloudeventsv1.CloudEvent) (*runnerv1alpha1.Invocation, *workflowv1alpha1.CheckingOutput, error) {
	var doc *runnerv1alpha1.Invocation
	var found *workflowv1alpha1.CheckingOutput
	err := eachChecking(keys, evs, func(d *runnerv1alpha1.Invocation, out *workflowv1alpha1.CheckingOutput) {
		if v := out.GetVerifyPassed(); v != nil && v.GetTree() == keys.HeadTree && v.GetGateVersion() != "" {
			doc, found = d, out
		}
	})
	if err != nil {
		return nil, nil, err
	}
	return doc, found, nil
}

// verifyPassed projects verify.passed: the verify_passed of the plan's last
// check of the head tree (see lastCheck). It is missing when there is no such
// check.
func verifyPassed() Projection {
	return Projection{
		Fact:  "verify.passed",
		Types: invocationTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			_, out, err := lastCheck(keys, evs)
			if err != nil || out == nil {
				return nil, err
			}
			return out.GetVerifyPassed(), nil
		},
	}
}

// pathsProtected projects paths.protected: the paths_protected of the plan's
// last check of the head tree (see lastCheck), which must be for the head
// tree and for the base tree of the check's document, which the document must
// give. It is missing otherwise, also when an earlier check of the tree gave
// one that would match.
func pathsProtected() Projection {
	return Projection{
		Fact:  "paths.protected",
		Types: invocationTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			doc, out, err := lastCheck(keys, evs)
			if err != nil || out == nil {
				return nil, err
			}
			p := out.GetPathsProtected()
			if p == nil || !forCheckedTrees(keys, doc, p.GetBaseTree(), p.GetHeadTree()) {
				return nil, nil
			}
			return p, nil
		},
	}
}

// pathsOutside projects paths.outside: the paths_outside of the plan's last
// check of the head tree (see lastCheck), which must be for the plan, the head
// tree and the base tree of the check's document, which the document must
// give. It is missing otherwise (plan-scope SCP-004).
func pathsOutside() Projection {
	return Projection{
		Fact:  "paths.outside",
		Types: invocationTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			doc, out, err := lastCheck(keys, evs)
			if err != nil || out == nil {
				return nil, err
			}
			p := out.GetPathsOutside()
			if p == nil || p.GetPlan() != keys.Plan || !forCheckedTrees(keys, doc, p.GetBaseTree(), p.GetHeadTree()) {
				return nil, nil
			}
			return p, nil
		},
	}
}

// dcoSigned projects dco.signed: the dco_signed of the plan's last checking
// output whose check ran on the head tree and reports one for the head commit
// of the keys (merge gates MRG-005). It is missing when no head tree or head
// commit is named, when the plan has no such output, and for another commit,
// another tree or another plan. A later checking output of the same tree that
// has no dco_signed, such as the run-checks of the same tree, does not hide it.
func dcoSigned() Projection {
	return Projection{
		Fact:  "dco.signed",
		Types: invocationTypes,
		Project: func(keys Keys, evs []*cloudeventsv1.CloudEvent) (proto.Message, error) {
			if keys.HeadCommit == "" {
				return nil, nil
			}
			var found *factsv1alpha1.DcoSigned
			err := eachChecking(keys, evs, func(doc *runnerv1alpha1.Invocation, out *workflowv1alpha1.CheckingOutput) {
				if d := out.GetDcoSigned(); d != nil && d.GetHeadCommit() == keys.HeadCommit && doc.GetInput().GetTree() == keys.HeadTree {
					found = d
				}
			})
			if err != nil || found == nil {
				return nil, err
			}
			return found, nil
		},
	}
}

// forCheckedTrees reports whether a fact of the trees base and head is for the
// head tree of keys and for the base tree of doc, the document of the check
// that gave it, which must give one.
func forCheckedTrees(keys Keys, doc *runnerv1alpha1.Invocation, base, head string) bool {
	checked := doc.GetInput().GetBaseTree()
	return head == keys.HeadTree && checked != "" && base == checked
}

// eachChecking calls f with the document and the output of each check of the
// plan of keys, as eachOutput does for the checking output.
func eachChecking(keys Keys, evs []*cloudeventsv1.CloudEvent, f func(*runnerv1alpha1.Invocation, *workflowv1alpha1.CheckingOutput)) error {
	return eachOutput(keys, evs, "checking output", f)
}

// eachOutput calls f, in the order of the results, with the document and the
// output of each invocation of the plan of keys that has a result and whose
// document names the message of P as its output message; what names the
// output in an error. It calls nothing when no head tree is named or the plan
// does not exist. A document of the plan that cannot be read is an error, and
// so is the first output that does not parse.
func eachOutput[T any, P interface {
	*T
	proto.Message
}](keys Keys, evs []*cloudeventsv1.CloudEvent, what string, f func(*runnerv1alpha1.Invocation, P)) error {
	if keys.HeadTree == "" {
		return nil
	}
	if ok, err := planned(keys.Plan, evs); err != nil || !ok {
		return err
	}
	docs, err := documentsOf(keys.Plan, evs, P(new(T)).ProtoReflect().Descriptor().FullName())
	if err != nil {
		return err
	}
	var failure error
	err = each(evs, events.TypeInvocationResult, func(res *eventsv1alpha1.InvocationResult) {
		doc, ok := docs[res.GetInvocation()]
		if !ok || failure != nil || res.GetOutput() == "" {
			return
		}
		out := P(new(T))
		if err := protojson.Unmarshal([]byte(res.GetOutput()), out); err != nil {
			failure = fmt.Errorf("the invocation %s: the %s does not parse: %w", res.GetInvocation(), what, err)
			return
		}
		f(doc, out)
	})
	if err != nil {
		return err
	}
	return failure
}
