// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"strings"
	"testing"
	"testing/fstest"

	cedartypes "github.com/cedar-policy/cedar-go/types"

	"form31.dev/form31/api/policy"
)

// repoRoot is the repository root, seen from this package's directory.
const repoRoot = "../.."

// invariantsPath is the path of the core invariants from the root.
const invariantsPath = "api/policy/invariants.cedar"

// agreementCase is one case of a cedar run-tests file, with the request
// and the entities kept as JSON so that both deciders read the same bytes.
type agreementCase struct {
	Name    string `json:"name"`
	Request struct {
		Principal string          `json:"principal"`
		Action    string          `json:"action"`
		Resource  string          `json:"resource"`
		Context   json.RawMessage `json:"context"`
	} `json:"request"`
	Entities  json.RawMessage `json:"entities"`
	Decision  string          `json:"decision"`
	Reason    json.RawMessage `json:"reason,omitempty"`
	NumErrors int             `json:"num_errors"`
}

// runTestsFiles returns the cedar run-tests files that git tracks, by path
// from the repository root, which are the files that make cedar runs.
// safe.directory is set because the workspace in CI's container belongs
// to another user.
func runTestsFiles(t *testing.T) []string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", "-c", "safe.directory=*", "ls-files", "-z", "--", "*.tests.json")
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	var files []string
	for _, p := range strings.Split(string(out), "\x00") {
		if p != "" {
			files = append(files, p)
		}
	}
	return files
}

// agreementCases reads the cases of the run-tests file p, with an entities
// value that names a file replaced by that file's content, as make cedar
// does.
func agreementCases(t *testing.T, root fs.FS, p string) []agreementCase {
	t.Helper()
	b, err := fs.ReadFile(root, p)
	if err != nil {
		t.Fatal(err)
	}
	var cases []agreementCase
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatalf("cannot read %s: %v", p, err)
	}
	for i, c := range cases {
		if len(c.Entities) == 0 {
			t.Fatalf("%s: the case %q has no entities", p, c.Name)
		}
		var file string
		if json.Unmarshal(c.Entities, &file) != nil {
			continue
		}
		entities, err := fs.ReadFile(root, path.Join(path.Dir(p), file))
		if err != nil {
			t.Fatalf("%s: entities file %s: %v", p, file, err)
		}
		cases[i].Entities = entities
	}
	return cases
}

// checkFileAgrees decides the cases of the run-tests file p with Decide, as
// make cedar joins its policies, checks those decisions with the cedar CLI and
// records each decision of a case without evaluation errors in seen.
func checkFileAgrees(t *testing.T, root fs.FS, p string, seen map[string]bool) {
	t.Helper()
	lowerName := strings.TrimSuffix(p, ".tests.json") + ".cedar"
	lower, err := fs.ReadFile(root, lowerName)
	if err != nil {
		t.Fatalf("%s has no policy file beside it: %v", p, err)
	}
	// As make cedar does, a lower set is joined to the invariants, and
	// the invariants' own cases run on the invariants alone.
	files, joined := []PolicyFile{{Name: lowerName, Text: string(lower)}}, string(lower)
	if lowerName != invariantsPath {
		files = append([]PolicyFile{{Name: invariantsPath, Text: policy.Invariants}}, files...)
		joined = policy.Invariants + "\n" + joined
	}
	d, err := NewDecider(policy.Schema, files...)
	if err != nil {
		t.Fatal(err)
	}
	cases := agreementCases(t, root, p)
	for i, c := range cases {
		decision := decide(t, d, c)
		if c.NumErrors > 0 {
			if decision != "deny" {
				t.Errorf("%s: Decide() = %s for the case %q, whose evaluation has %d errors", p, decision, c.Name, c.NumErrors)
			}
			continue
		}
		seen[decision] = true
		cases[i].Decision = decision
	}
	for _, line := range cliFailures(t, joined, cases) {
		t.Errorf("%s: the cedar CLI does not decide as Decide: %s", p, line)
	}
}

// cliFailures runs the Rust cedar CLI's run-tests command once on the cases
// with the schema and the policies text, and returns the lines of the cases
// it failed. Each case's decision is the one to check against the CLI.
func cliFailures(t *testing.T, policies string, cases []agreementCase) []string {
	t.Helper()
	dir := t.TempDir()
	tests, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "schema.cedarschema", []byte(policy.Schema))
	writeFile(t, dir, "policies.cedar", []byte(policies))
	writeFile(t, dir, "tests.json", tests)
	cmd := exec.CommandContext(t.Context(), "cedar", "run-tests",
		"--schema", "schema.cedarschema", "--policies", "policies.cedar", "--tests", "tests.json")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	var failed []string
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "... fail") || strings.Contains(line, "... error") {
			failed = append(failed, strings.TrimSpace(line))
		}
	}
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || len(failed) == 0) {
		t.Fatalf("cedar run-tests: %v\n%s", err, out)
	}
	return failed
}

// writeFile writes b to name in dir.
func writeFile(t *testing.T, dir, name string, b []byte) {
	t.Helper()
	if err := os.WriteFile(dir+"/"+name, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestDecideAgreesWithTheCedarCLIOnEveryRunTestsCase takes over a second,
// because it runs cedar run-tests once for each file of cases, which is the CLI
// that Decide has to agree with: only the CLI itself shows that it decides
// as Decide does (decisions 0582, 0585 and 0586).
func TestDecideAgreesWithTheCedarCLIOnEveryRunTestsCase(t *testing.T) {
	t.Parallel()
	root := os.DirFS(repoRoot)
	seen := map[string]bool{}
	files := runTestsFiles(t)
	if len(files) == 0 {
		t.Fatal("the repository has no cedar run-tests files")
	}
	for _, p := range files {
		checkFileAgrees(t, root, p, seen)
	}
	// Both decisions occur, so the test shows that the CLI is checked on
	// each, not only that the two deciders agree on one answer.
	if !seen["allow"] || !seen["deny"] {
		t.Errorf("the cases were decided %v; they need both allow and deny", seen)
	}
}

// decide decides c with d and returns allow or deny, as run-tests writes a
// decision.
func decide(t *testing.T, d *Decider, c agreementCase) string {
	t.Helper()
	var context cedartypes.Record
	if err := json.Unmarshal(c.Request.Context, &context); err != nil {
		t.Fatalf("cannot read the context: %v", err)
	}
	var entities cedartypes.EntityMap
	if err := json.Unmarshal(c.Entities, &entities); err != nil {
		t.Fatalf("cannot read the entities: %v", err)
	}
	got := d.Decide(Request{
		Principal: uid(t, c.Request.Principal),
		Action:    uid(t, c.Request.Action),
		Resource:  uid(t, c.Request.Resource),
		Context:   context,
		Entities:  entities,
	})
	if got.Allow {
		return "allow"
	}
	return "deny"
}

func TestAgreementCasesInlineAnEntitiesFile(t *testing.T) {
	t.Parallel()
	root := fstest.MapFS{
		"p/x.tests.json": {Data: []byte(`[{"name":"a","entities":"e.json"},{"name":"b","entities":[]}]`)},
		"p/e.json":       {Data: []byte(`[{"uid":{"type":"T","id":"1"},"attrs":{},"parents":[]}]`)},
	}
	cases := agreementCases(t, root, "p/x.tests.json")
	if len(cases) != 2 || string(cases[0].Entities) != string(root["p/e.json"].Data) || string(cases[1].Entities) != "[]" {
		t.Errorf("agreementCases() = %+v, want the file's content in the first case only", cases)
	}
}
