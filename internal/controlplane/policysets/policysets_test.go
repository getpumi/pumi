// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package policysets

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"form31.dev/form31/api/policy"
)

// files is a repository's files by path, read as a trunk's commit is.
type files map[string]string

// read reads f as a Reader.
func (f files) read(path string) ([]byte, bool, error) {
	s, ok := f[path]
	return []byte(s), ok, nil
}

// publicPin returns the version and the digest of the bundled public set.
func publicPin(t *testing.T) (version, digest string) {
	t.Helper()
	version, digest, err := PublicPin()
	if err != nil {
		t.Fatal(err)
	}
	return version, digest
}

// ownSetText is set.txtpb of a project's own set in policy/own, which
// tightens the public set public with the profile own and the forbid
// policies of forbid.cedar.
func ownSetText(t *testing.T) string {
	t.Helper()
	version, digest := publicPin(t)
	return fmt.Sprintf(`# SPDX-License-Identifier: Apache-2.0
name: "own"
version: "0.2.0"
policies: "forbid.cedar"
public { name: "public" version: %q digest: %q }
profiles {
  key: "own"
  value {
    parallelism: 2
    warnings_cap: 7
    in_doubt_max_attempts: 4
    outside_checks_enforced: "ci"
    gates { key: "planReview" value { max_attempts: 5 reviewers: 2 usage_budget { tokens: 10 cost_microdollars: 20 seconds: 30 } } }
    gates { key: "spec" value { max_attempts: 1 } }
  }
}
`, version, digest)
}

// forbidSpec forbids the spec gate for plans of the project p1.
const forbidSpec = `@id("own.no-spec")
forbid (
  principal,
  action == Form31::Action::"spec",
  resource
)
when { resource in Form31::Project::"p1" };
`

// repo returns a repository with the project's own set, and the lock that
// pins it and the public set and chooses the profile own of the set own.
func repo(t *testing.T) files {
	t.Helper()
	f := files{"policy/own/set.txtpb": ownSetText(t), "policy/own/forbid.cedar": forbidSpec}
	own := Digest([]byte(f["policy/own/set.txtpb"]), map[string][]byte{"forbid.cedar": []byte(forbidSpec)})
	version, digest := publicPin(t)
	f["form31.lock.txtpb"] = fmt.Sprintf(`profile: "own"
profile_set: "own"
sets { name: "public" version: %q digest: %q }
sets { name: "own" version: "0.2.0" digest: %q directory: "policy/own" }
`, version, digest, own)
	return f
}

// load loads the level of f's lock.
func load(f files) (Level, error) {
	return Load("form31.lock.txtpb", f.read)
}

// Verifies: LVL-002, LVL-004
func TestALockThatPinsThePublicSetChoosesDefault(t *testing.T) {
	t.Parallel()
	version, digest := publicPin(t)
	f := files{"form31.lock.txtpb": fmt.Sprintf(`profile: "default"
profile_set: "public"
sets { name: "public" version: %q digest: %q }
`, version, digest)}
	level, err := load(f)
	if err != nil {
		t.Fatal(err)
	}
	s := level.Settings
	if s.MaxAttempts["planReview"] != 3 || s.MaxAttempts["conformance"] != 2 || s.MaxAttempts["spec"] != 2 || s.MaxAttempts["in-doubt"] != 2 {
		t.Errorf("maxAttempts = %v, want the attempts of default", s.MaxAttempts)
	}
	if s.Reviewers["planReview"] != 1 || s.Reviewers["conformance"] != 1 {
		t.Errorf("reviewers = %v, want 1 for planReview and conformance", s.Reviewers)
	}
	if s.UsageBudget["spec"] != policy.DefaultHardCaps() {
		t.Errorf("the spec gate's usage budget is %v, want the default hard caps", s.UsageBudget["spec"])
	}
	if s.WarningsCap != 10 || s.Parallelism != 3 || len(s.OutsideChecksEnforced) != 0 || len(s.OutsideChecksWarned) != 0 {
		t.Errorf("warnings cap %d, parallelism %d, outside checks %q %q, want 10, 3 and none", s.WarningsCap, s.Parallelism, s.OutsideChecksEnforced, s.OutsideChecksWarned)
	}
	if len(level.Policies) != 1 || level.Policies[0].Name != "public/gates.cedar" || !strings.Contains(level.Policies[0].Text, `@id("gate.spec")`) {
		t.Errorf("the policies are %v, want the public set's gates.cedar", level.Policies)
	}
	if level.Lock.Name != "form31.lock.txtpb" || level.Lock.Text != f["form31.lock.txtpb"] {
		t.Errorf("the lock is %+v, want the lock file", level.Lock)
	}
}

// Verifies: LVL-009, LVL-004
func TestAProfileOfTheProjectsOwnSet(t *testing.T) {
	t.Parallel()
	level, err := load(repo(t))
	if err != nil {
		t.Fatal(err)
	}
	s := level.Settings
	if s.MaxAttempts["planReview"] != 5 || s.MaxAttempts["spec"] != 1 || s.MaxAttempts["in-doubt"] != 4 {
		t.Errorf("maxAttempts = %v, want the attempts of own", s.MaxAttempts)
	}
	if _, ok := s.MaxAttempts["scope"]; ok {
		t.Error("a gate that the profile does not set has maxAttempts")
	}
	if s.Reviewers["planReview"] != 2 || s.UsageBudget["planReview"] != (policy.Caps{Tokens: 10, CostMicrodollars: 20, Seconds: 30}) {
		t.Errorf("planReview has reviewers %d and budget %v, want 2 and own's", s.Reviewers["planReview"], s.UsageBudget["planReview"])
	}
	if s.Parallelism != 2 || s.WarningsCap != 7 || len(s.OutsideChecksEnforced) != 1 || s.OutsideChecksEnforced[0] != "ci" {
		t.Errorf("parallelism %d, warnings cap %d, enforced %q, want own's", s.Parallelism, s.WarningsCap, s.OutsideChecksEnforced)
	}
	names := []string{}
	for _, p := range level.Policies {
		names = append(names, p.Name)
	}
	if strings.Join(names, " ") != "public/gates.cedar own/forbid.cedar" {
		t.Errorf("the policies are %q, want the public set's and then own's", names)
	}
}

// Verifies: MTR-004
func TestTheThresholdsOfTheChosenProfileReachTheSettings(t *testing.T) {
	t.Parallel()
	f := withOwnGates(t, `    gates { key: "spec" value { max_attempts: 1 } }
    metric_thresholds { key: "function.parameters" value: 5 }
`)
	level, err := load(f)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := level.Settings.MetricThresholds, map[string]int64{"function.parameters": 5}; !maps.Equal(got, want) {
		t.Errorf("the metric thresholds are %v, want %v", got, want)
	}
	// A profile that sets none checks no metric.
	level, err = load(repo(t))
	if err != nil {
		t.Fatal(err)
	}
	if got := level.Settings.MetricThresholds; len(got) != 0 {
		t.Errorf("the metric thresholds are %v, want none", got)
	}
}

// Verifies: MTR-004
func TestAThresholdBelowZeroOrWithNoNameIsRefusedNamingIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, threshold string
		want            []string
	}{
		{"below zero", `metric_thresholds { key: "function.parameters" value: -1 }`, []string{"function.parameters", "-1"}},
		{"no name", `metric_thresholds { key: "" value: 3 }`, []string{"no name", "3"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, err := load(withOwnGates(t, "    gates { key: \"spec\" value { max_attempts: 1 } }\n    "+c.threshold+"\n"))
			if err == nil {
				t.Fatal("load = nil, want a refusal")
			}
			for _, want := range c.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the refusal %q does not hold %q", err, want)
				}
			}
		})
	}
	// A threshold of 0 is allowed: every value over 0 breaches it.
	level, err := load(withOwnGates(t, "    gates { key: \"spec\" value { max_attempts: 1 } }\n    metric_thresholds { key: \"function.parameters\" value: 0 }\n"))
	if err != nil {
		t.Fatalf("a threshold of 0 is refused: %v", err)
	}
	if got, want := level.Settings.MetricThresholds, map[string]int64{"function.parameters": 0}; !maps.Equal(got, want) {
		t.Errorf("the metric thresholds are %v, want %v", got, want)
	}
}

// Verifies: MTR-004
func TestTheDefaultProfileChecksTwoMetricsAndTheBudgetsGateWarns(t *testing.T) {
	t.Parallel()
	level, err := load(lockOfDefault(t))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"function.cyclomatic_complexity": 15, "function.parameters": 7}
	if got := level.Settings.MetricThresholds; !maps.Equal(got, want) {
		t.Errorf("the thresholds of default are %v, want %v", got, want)
	}
	if got := level.Settings.Responses["budgets"]; got != "warn" {
		t.Errorf("the budgets gate's response is %q, want warn", got)
	}
}

// Verifies: LVL-003
func TestARefusalNamesTheSetAndWhatForm31Found(t *testing.T) {
	t.Parallel()
	version, digest := publicPin(t)
	tests := []struct {
		name    string
		keepPin bool
		edit    func(f files)
		wants   []string
	}{
		{"a project set edited without its pin", true, func(f files) {
			f["policy/own/forbid.cedar"] += "// edited\n"
		}, []string{`set "own"`, "sha256:"}},
		{"a project set with another version", false, func(f files) {
			f["policy/own/set.txtpb"] = strings.Replace(f["policy/own/set.txtpb"], `version: "0.2.0"`, `version: "0.3.0"`, 1)
		}, []string{`set "own"`, `"0.3.0"`}},
		{"another public set", false, func(f files) {
			f["form31.lock.txtpb"] = strings.Replace(f["form31.lock.txtpb"], fmt.Sprintf("version: %q", version), `version: "9.9.9"`, 1)
		}, []string{`public set`, version, digest}},
		{"a lock with no public set", false, withoutPublic, []string{`public set`, version, digest}},
		{"an unknown profile", false, func(f files) {
			f["form31.lock.txtpb"] = strings.Replace(f["form31.lock.txtpb"], `profile: "own"`, `profile: "strict"`, 1)
		}, []string{`"strict"`}},
		{"a profile set the lock does not pin", false, func(f files) {
			f["form31.lock.txtpb"] = strings.Replace(f["form31.lock.txtpb"], `profile_set: "own"`, `profile_set: "other"`, 1)
		}, []string{`"other"`}},
		{"a lock that does not parse", false, func(f files) {
			f["form31.lock.txtpb"] += "not text format {"
		}, []string{"form31.lock.txtpb"}},
		{"a set file that does not parse", false, func(f files) {
			f["policy/own/set.txtpb"] += "not text format {"
		}, []string{`policy/own/set.txtpb`}},
		{"a missing set file", false, func(f files) {
			delete(f, "policy/own/forbid.cedar")
		}, []string{`policy/own/forbid.cedar`}},
		{"a policy that does not validate", false, func(f files) {
			f["policy/own/forbid.cedar"] = strings.Replace(forbidSpec, `"spec"`, `"nosuchaction"`, 1)
		}, []string{`set "own"`}},
		{"a gate that the schema does not have", false, func(f files) {
			f["policy/own/set.txtpb"] = strings.Replace(f["policy/own/set.txtpb"], `key: "spec"`, `key: "speck"`, 1)
		}, []string{`"speck"`}},
		{"a second set named public, with a directory", false, func(f files) {
			f["form31.lock.txtpb"] += `sets { name: "public" version: "0.2.0" digest: "sha256:0" directory: "policy/own" }` + "\n"
		}, []string{`"public"`, `"policy/own"`, `"0.2.0"`}},
		{"a set pinned twice", false, func(f files) {
			for _, l := range strings.Split(f["form31.lock.txtpb"], "\n") {
				if strings.Contains(l, `name: "own"`) {
					f["form31.lock.txtpb"] += l + "\n"
				}
			}
		}, []string{`"own"`, "more than once"}},
		{"a set with no directory", true, func(f files) {
			f["form31.lock.txtpb"] = strings.Replace(f["form31.lock.txtpb"], ` directory: "policy/own"`, "", 1)
		}, []string{`set "own"`, "no directory"}},
		{"a set directory outside the repository", true, func(f files) {
			f["form31.lock.txtpb"] = strings.Replace(f["form31.lock.txtpb"], `directory: "policy/own"`, `directory: "../own"`, 1)
		}, []string{`set "own"`, `"../own"`, "not inside the repository"}},
		{"a policy file outside the set's directory", false, func(f files) {
			f["policy/own/set.txtpb"] = strings.Replace(f["policy/own/set.txtpb"], `policies: "forbid.cedar"`, `policies: "sub/forbid.cedar"`, 1)
		}, []string{`policy/own/set.txtpb`, `"sub/forbid.cedar"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := repo(t)
			tt.edit(f)
			if !tt.keepPin {
				repin(t, f)
			}
			wantRefusal(t, f, tt.wants)
		})
	}
}

// withoutPublic takes the public set out of f's lock.
func withoutPublic(f files) {
	lines := []string{}
	for _, l := range strings.Split(f["form31.lock.txtpb"], "\n") {
		if !strings.Contains(l, `name: "public"`) {
			lines = append(lines, l)
		}
	}
	f["form31.lock.txtpb"] = strings.Join(lines, "\n")
}

// wantRefusal checks that f's level does not load, with a refusal that names
// each of wants.
func wantRefusal(t *testing.T, f files, wants []string) {
	t.Helper()
	_, err := load(f)
	if err == nil {
		t.Fatal("the level loaded")
	}
	for _, want := range wants {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal %q does not name %s", err, want)
		}
	}
}

// repin writes the own set's current digest into f's lock, with the version
// 0.2.0, so that a test reaches the checks after the digest.
func repin(t *testing.T, f files) {
	t.Helper()
	own := Digest([]byte(f["policy/own/set.txtpb"]), map[string][]byte{"forbid.cedar": []byte(f["policy/own/forbid.cedar"])})
	lines := strings.Split(f["form31.lock.txtpb"], "\n")
	for i, l := range lines {
		if strings.Contains(l, `name: "own"`) {
			lines[i] = fmt.Sprintf(`sets { name: "own" version: "0.2.0" digest: %q directory: "policy/own" }`, own)
		}
	}
	f["form31.lock.txtpb"] = strings.Join(lines, "\n")
}

// Verifies: LVL-009
func TestAProjectSetWithAPermitIsRefused(t *testing.T) {
	t.Parallel()
	f := repo(t)
	f["policy/own/forbid.cedar"] = forbidSpec + `
@id("own.scope")
permit (
  principal,
  action == Form31::Action::"scope",
  resource
);
`
	repin(t, f)
	_, err := load(f)
	if err == nil || !strings.Contains(err.Error(), `set "own"`) || !strings.Contains(err.Error(), "own.scope") {
		t.Errorf("the refusal is %v, want one that names the set own and the policy own.scope", err)
	}
}

// Verifies: LVL-009
func TestAProjectSetThatNamesAnotherPublicSetIsRefused(t *testing.T) {
	t.Parallel()
	f := repo(t)
	version, _ := publicPin(t)
	f["policy/own/set.txtpb"] = strings.Replace(f["policy/own/set.txtpb"], fmt.Sprintf(`public { name: "public" version: %q`, version), `public { name: "public" version: "8.8.8"`, 1)
	repin(t, f)
	_, err := load(f)
	if err == nil || !strings.Contains(err.Error(), `set "own"`) || !strings.Contains(err.Error(), "8.8.8") {
		t.Errorf("the refusal is %v, want one that names the set own and the public set it names", err)
	}
}

// TestOnlyPlanReviewAndTheAuditCountJudges: a profile that gives the reviewers
// setting to a gate other than planReview and conformance is refused, naming
// the gate; planReview and conformance may have it.
//
// Verifies: JDG-010
func TestOnlyPlanReviewAndTheAuditCountJudges(t *testing.T) {
	t.Parallel()
	for _, gate := range []string{"refinementCheck", "spec", "door", "ambiguity", "scope", "mergeApproval", "checks"} {
		t.Run(gate, func(t *testing.T) {
			t.Parallel()
			_, err := load(withOwnGates(t, fmt.Sprintf("    gates { key: %q value { max_attempts: 2 reviewers: 2 } }\n", gate)))
			if err == nil || !strings.Contains(err.Error(), gate) || !strings.Contains(err.Error(), "reviewers") {
				t.Errorf("load = %v, want a refusal that names the gate %s and the reviewers setting", err, gate)
			}
		})
	}
	level, err := load(withOwnGates(t, `    gates { key: "planReview" value { max_attempts: 2 reviewers: 2 } }
    gates { key: "conformance" value { max_attempts: 2 reviewers: 3 } }
    gates { key: "spec" value { max_attempts: 2 } }
`))
	if err != nil {
		t.Fatalf("a profile that gives planReview and conformance reviewers is refused: %v", err)
	}
	if s := level.Settings; s.Reviewers["planReview"] != 2 || s.Reviewers["conformance"] != 3 {
		t.Errorf("reviewers = %v, want 2 for planReview and 3 for conformance", s.Reviewers)
	}
}

// Verifies: LVL-001
func TestThePublicPinIsTheBundledSet(t *testing.T) {
	t.Parallel()
	version, digest := publicPin(t)
	if version != "0.10.0" || !strings.HasPrefix(digest, "sha256:") || len(digest) != len("sha256:")+64 {
		t.Errorf("the public set is %s %s, want version 0.10.0 and a sha256 digest", version, digest)
	}
	policies, err := PublicPolicies()
	if err != nil {
		t.Fatal(err)
	}
	if len(policies) != 1 || policies[0].Name != "public/gates.cedar" {
		t.Errorf("the public set's policies are %v", policies)
	}
}

func TestTheDigestCoversEachFileAndItsName(t *testing.T) {
	t.Parallel()
	base := Digest([]byte("set"), map[string][]byte{"a.cedar": []byte("x"), "b.cedar": []byte("y")})
	for name, d := range map[string]string{
		"another set file":    Digest([]byte("set2"), map[string][]byte{"a.cedar": []byte("x"), "b.cedar": []byte("y")}),
		"another policy text": Digest([]byte("set"), map[string][]byte{"a.cedar": []byte("x"), "b.cedar": []byte("z")}),
		"another policy name": Digest([]byte("set"), map[string][]byte{"a.cedar": []byte("x"), "c.cedar": []byte("y")}),
	} {
		if d == base {
			t.Errorf("%s gives the same digest", name)
		}
	}
	if again := Digest([]byte("set"), map[string][]byte{"b.cedar": []byte("y"), "a.cedar": []byte("x")}); again != base {
		t.Error("the digest depends on the order of the map")
	}
}
