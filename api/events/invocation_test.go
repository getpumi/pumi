// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package events

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	runnerv1alpha1 "form31.dev/form31/api/gen/form31/runner/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// document returns an invocation document that Validate accepts.
func document() *runnerv1alpha1.Invocation {
	return &runnerv1alpha1.Invocation{
		Invocation:     "invocation-1",
		IdempotencyKey: "key-1",
		Component:      &harnessv1alpha1.Component{Kind: harnessv1alpha1.Component_KIND_CHECK, Name: "tests", Version: "1"},
		Input:          &harnessv1alpha1.Input{Repo: "repo", Tree: "tree-1"},
		Role:           harnessv1alpha1.Role_ROLE_GATE,
	}
}

// requested returns an invocation.requested event whose data is data,
// which Validate has not checked.
func requested(t *testing.T, data *eventsv1alpha1.InvocationRequested) *cloudeventsv1.CloudEvent {
	t.Helper()
	packed, err := anypb.New(data)
	if err != nil {
		t.Fatal(err)
	}
	e := valid(t)
	e.Type = TypeInvocationRequested
	e.Data = &cloudeventsv1.CloudEvent_ProtoData{ProtoData: packed}
	return e
}

func TestInvocationRequestedCarriesItsDocument(t *testing.T) {
	t.Parallel()
	data, err := InvocationRequested("plan-1", document())
	if err != nil {
		t.Fatal(err)
	}
	if data.GetInvocation() != "invocation-1" || data.GetIdempotencyKey() != "key-1" {
		t.Errorf("the data names %q and %q, want the document's invocation and key", data.GetInvocation(), data.GetIdempotencyKey())
	}
	if data.GetPlan() != "plan-1" {
		t.Errorf("the data names the plan %q, want plan-1", data.GetPlan())
	}
	if want := HashOf(data.GetDocument()); data.GetDocumentHash() != want || !strings.HasPrefix(want, "sha256:") {
		t.Errorf("the document hash is %q, want %q", data.GetDocumentHash(), want)
	}
	if err := Validate(requested(t, data)); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	doc, err := Document(data)
	if err != nil {
		t.Fatal(err)
	}
	if !proto.Equal(doc, document()) {
		t.Errorf("Document = %v, want %v", doc, document())
	}
}

func TestInvocationRequestedRefusesABadDocument(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(*eventsv1alpha1.InvocationRequested)
		want   string
	}{
		{"no document", func(d *eventsv1alpha1.InvocationRequested) { d.Document = nil }, "document"},
		{"another hash", func(d *eventsv1alpha1.InvocationRequested) { d.DocumentHash = HashOf([]byte("other")) }, "hash"},
		{"a document that does not parse", func(d *eventsv1alpha1.InvocationRequested) {
			d.Document = []byte{0xff, 0xff}
			d.DocumentHash = HashOf(d.Document)
		}, "document"},
		{"another invocation", func(d *eventsv1alpha1.InvocationRequested) { d.Invocation = "invocation-2" }, "invocation-2"},
		{"another idempotency key", func(d *eventsv1alpha1.InvocationRequested) { d.IdempotencyKey = "key-2" }, "key-2"},
		{"no plan", func(d *eventsv1alpha1.InvocationRequested) { d.Plan = "" }, "plan"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			data, err := InvocationRequested("plan-1", document())
			if err != nil {
				t.Fatal(err)
			}
			tt.change(data)
			err = Validate(requested(t, data))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Validate = %v, want an error that names %q", err, tt.want)
			}
		})
	}
}

func TestInvocationRequestedRefusesAnIncompleteDocument(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*runnerv1alpha1.Invocation){
		"no invocation":        func(d *runnerv1alpha1.Invocation) { d.Invocation = "" },
		"no role":              func(d *runnerv1alpha1.Invocation) { d.Role = harnessv1alpha1.Role_ROLE_UNSPECIFIED },
		"no kind of component": func(d *runnerv1alpha1.Invocation) { d.Component.Kind = harnessv1alpha1.Component_KIND_UNSPECIFIED },
		"no component":         func(d *runnerv1alpha1.Invocation) { d.Component = nil },
		"no idempotency key":   func(d *runnerv1alpha1.Invocation) { d.IdempotencyKey = "" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := document()
			change(doc)
			if _, err := InvocationRequested("plan-1", doc); err == nil {
				t.Fatalf("InvocationRequested with %s succeeded, want an error", name)
			}
			raw, err := proto.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			data := &eventsv1alpha1.InvocationRequested{
				Invocation: doc.GetInvocation(), IdempotencyKey: doc.GetIdempotencyKey(), Document: raw, DocumentHash: HashOf(raw),
				Plan: "plan-1",
			}
			if err := Validate(requested(t, data)); err == nil {
				t.Fatalf("Validate of a document with %s succeeded, want an error", name)
			}
		})
	}
}

func TestInvocationRequestedNeedsAPlan(t *testing.T) {
	t.Parallel()
	if _, err := InvocationRequested("", document()); err == nil || !strings.Contains(err.Error(), "plan") {
		t.Fatalf("InvocationRequested with no plan = %v, want an error that names the plan", err)
	}
}
