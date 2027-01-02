// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"form31.dev/form31/api"
	attestationv1alpha1 "form31.dev/form31/api/gen/form31/attestation/v1alpha1"
)

// verify runs f31 verify with args, with a check that returns report and err,
// and returns what it printed and the configuration files the check was given.
// Connect fails the test.
func verify(t *testing.T, report *attestationv1alpha1.TrunkReport, checkErr error, args ...string) (string, []string, error) {
	t.Helper()
	var out, usageOut bytes.Buffer
	var configs []string
	err := Main(t.Context(), append([]string{"verify"}, args...), Env{
		Stdout: &out, Stderr: &usageOut,
		Connect: func(context.Context, string) (*Session, error) {
			t.Error("f31 verify connected to the control plane")
			return nil, errors.New("no")
		},
		Verify: func(_ context.Context, config string) (*attestationv1alpha1.TrunkReport, error) {
			configs = append(configs, config)
			return report, checkErr
		},
	})
	return out.String(), configs, err
}

// TestVerifyNeedsTheConfigurationFile: without --config it is refused.
//
// Verifies: TRK-005
func TestVerifyNeedsTheConfigurationFile(t *testing.T) {
	t.Parallel()
	out, configs, err := verify(t, &attestationv1alpha1.TrunkReport{}, nil)
	if err == nil || !strings.Contains(err.Error(), "--config") || out != "" || len(configs) != 0 {
		t.Errorf("error %v, output %q, checks %q, want a refusal that names --config", err, out, configs)
	}
}

// TestVerifyPrintsTheReport: it prints the report's protojson, and fails after
// printing when a commit is unattested.
//
// Verifies: TRK-005
func TestVerifyPrintsTheReport(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		report *attestationv1alpha1.TrunkReport
		fails  bool
	}{
		"all attested":  {&attestationv1alpha1.TrunkReport{Trunk: "main", Attested: 1}, false},
		"an unattested": {&attestationv1alpha1.TrunkReport{Trunk: "main", Unattested: 1}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, configs, err := verify(t, tt.report, nil, "--config", "form31.txtpb")
			if (err != nil) != tt.fails {
				t.Errorf("error %v, want failing %v", err, tt.fails)
			}
			want, jerr := api.TrunkReportJSON(tt.report)
			if jerr != nil {
				t.Fatal(jerr)
			}
			if out != string(want)+"\n" || len(configs) != 1 || configs[0] != "form31.txtpb" {
				t.Errorf("output %q with the checks %q, want %s of form31.txtpb", out, configs, want)
			}
		})
	}
}

// TestAFailedVerifyPrintsNothing: a check that fails prints no report.
//
// Verifies: TRK-005
func TestAFailedVerifyPrintsNothing(t *testing.T) {
	t.Parallel()
	out, _, err := verify(t, nil, errors.New("no refs/form31/start"), "--config", "form31.txtpb")
	if err == nil || !strings.Contains(err.Error(), "refs/form31/start") || out != "" {
		t.Errorf("error %v, output %q, want the error and no output", err, out)
	}
}

// TestTheUsageListsVerify.
//
// Verifies: TRK-005
func TestTheUsageListsVerify(t *testing.T) {
	t.Parallel()
	if !strings.Contains(usage, "verify --config <file>") {
		t.Errorf("the usage does not list verify:\n%s", usage)
	}
}
