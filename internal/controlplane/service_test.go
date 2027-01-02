// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane_test

import (
	"testing"

	"google.golang.org/protobuf/proto"

	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/controlplane/projections"
)

// TestServerRefusesAnIdentityItCannotServe: the wiring gives each client an
// identity (decision 0156), and the embedded control plane serves only the
// callers it knows, in the tenant of its log (decision 0157).
func TestServerRefusesAnIdentityItCannotServe(t *testing.T) {
	t.Parallel()
	svc := newService(t)
	for name, id := range map[string]controlplane.Identity{
		"no caller":         {Principal: "p", Tenant: embeddedlog.Tenant},
		"an unknown caller": {Caller: "adapter", Principal: "p", Tenant: embeddedlog.Tenant},
		"no tenant":         {Caller: controlplane.CallerKernel, Principal: "kernel"},
		"another tenant":    {Caller: controlplane.CallerPerson, Principal: "p", Tenant: "other"},
		"no principal":      {Caller: controlplane.CallerPerson, Tenant: embeddedlog.Tenant},
	} {
		if _, err := svc.Server(id); err == nil {
			t.Errorf("Server with %s succeeded, want an error", name)
		}
	}
	for _, caller := range []controlplane.Caller{controlplane.CallerKernel, controlplane.CallerPerson, controlplane.CallerRunner} {
		if _, err := svc.Server(identity(caller)); err != nil {
			t.Errorf("Server for a %s: %v", caller, err)
		}
	}
}

// TestNewRefusesAWiringItCannotDecideWith: the policies of the wiring must
// parse and validate against the schema, and the project needs a name.
func TestNewRefusesAWiringItCannotDecideWith(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*controlplane.Config){
		"a policy that does not parse": func(c *controlplane.Config) {
			c.Policies = append(c.Policies, controlplane.PolicyFile{Name: "bad.cedar", Text: "permit ("})
		},
		"a policy that reads an undeclared fact": func(c *controlplane.Config) {
			c.Policies = append(c.Policies, controlplane.PolicyFile{
				Name: "bad.cedar",
				Text: "@id(\"bad\")\nforbid (principal, action == Form31::Action::\"merge\", resource) unless { context.specValid };\n",
			})
		},
		"a project with no name": func(c *controlplane.Config) { c.Project.Name = "" },
		"an extra projection of a fact that a projection gives": func(c *controlplane.Config) {
			c.ExtraProjections = []projections.Projection{{Fact: "verify.passed", Project: func(projections.Keys, []*cloudeventsv1.CloudEvent) (proto.Message, error) {
				return &factsv1alpha1.VerifyPassed{Value: true}, nil
			}}}
		},
		"an extra projection of a fact that the catalog does not have": func(c *controlplane.Config) {
			c.ExtraProjections = []projections.Projection{{Fact: "no.such.fact"}}
		},
	} {
		cfg := config()
		change(&cfg)
		if _, err := controlplane.New(openLog(t), cfg); err == nil {
			t.Errorf("New with %s succeeded, want an error", name)
		}
	}
}
