// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/reflect/protoreflect"

	configv1alpha1 "form31.dev/form31/api/gen/form31/config/v1alpha1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/controlplane/policysets"
	"form31.dev/form31/internal/kernel"
	"form31.dev/form31/internal/kernel/firstworkflow"
	"form31.dev/form31/internal/kernel/workflow"
	"form31.dev/form31/internal/runner"
	"form31.dev/form31/internal/shared"
)

// config is the configuration file of form31, read (decision 0207).
type config struct {
	file *configv1alpha1.Config
	// dir is the absolute path of the file's directory, against which its
	// relative paths are read.
	dir string
}

// readConfig reads the configuration file at path, in protobuf text
// format, and refuses one with an unknown field, with a workflow that
// checkWorkflow refuses, without the trunk or the project's name, with the
// replaced adapter field or gateway
// section, with a model configuration that checkModels refuses, with a
// project section that checkProject refuses, with check programs that
// checkCheckPrograms refuses, with a forge section that checkForgeSection
// refuses, or with a grant that checkGrantsWithin refuses:
// one that goes beyond the ceiling, the capabilities of base, or that has no
// network access (decision 0355).
func readConfig(path string) (*config, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(abs))
	if err != nil {
		return nil, fmt.Errorf("cannot open the directory of the configuration file: %w", err)
	}
	defer func() { _ = root.Close() }()
	src, err := root.ReadFile(filepath.Base(abs))
	if err != nil {
		return nil, fmt.Errorf("cannot read the configuration file: %w", err)
	}
	file := &configv1alpha1.Config{}
	if err := prototext.Unmarshal(src, file); err != nil {
		return nil, fmt.Errorf("cannot parse the configuration file %s: %w", path, err)
	}
	missing := checkWorkflow(path, file)
	for _, f := range []struct{ name, value string }{
		{"trunk", file.GetTrunk()},
		{"project.name", file.GetProject().GetName()},
	} {
		if f.value == "" {
			missing = append(missing, fmt.Errorf("the configuration file %s sets no %s", path, f.name))
		}
	}
	// The replaced fields are read by name, because their getters are
	// deprecated.
	for _, name := range []protoreflect.Name{"adapter", "gateway"} {
		if file.ProtoReflect().Has(file.ProtoReflect().Descriptor().Fields().ByName(name)) {
			missing = append(missing, fmt.Errorf("the configuration file %s sets %s, which models replaces: the adapters, their API key variables and the model roles are in models (decision 0245)", path, name))
		}
	}
	missing = append(missing, checkModels(path, file.GetModels())...)
	missing = append(missing, checkProject(path, file.GetProject())...)
	missing = append(missing, checkCheckPrograms(path, file.GetChecks())...)
	missing = append(missing, checkForgeSection(path, file.GetForge(), file.GetModels())...)
	missing = append(missing, checkLock(path, file)...)
	missing = append(missing, checkGrantsWithin(path, file)...)
	if err := errors.Join(missing...); err != nil {
		return nil, err
	}
	return &config{file: file, dir: filepath.Dir(abs)}, nil
}

// checkWorkflow returns an error when the file at path does not name exactly
// one workflow: a workflow file, workflow, or the first workflow built into the
// release, first_workflow (decision 0494).
func checkWorkflow(path string, file *configv1alpha1.Config) []error {
	named, first := file.GetWorkflow() != "", file.GetFirstWorkflow() != nil
	if named != first {
		return nil
	}
	found := "neither workflow nor first_workflow"
	if named {
		found = "both workflow and first_workflow"
	}
	return []error{fmt.Errorf("the configuration file %s sets %s; set one of them (decision 0494)", path, found)}
}

// checkModels returns the errors of the model configuration m of the file
// at path (decisions 0240 and 0245): the errors of checkAdapters and
// checkRoles. The replaced check_adapter is not checked or used (forge-adapter
// FRG-002).
func checkModels(path string, m *configv1alpha1.Models) []error {
	if m == nil {
		return []error{fmt.Errorf("the configuration file %s sets no models (decision 0245)", path)}
	}
	errs := checkAdapters(path, m.GetAdapters())
	return append(errs, checkRoles(path, m)...)
}

// checkCheckPrograms returns the errors of the check programs of the file
// at path: each needs a component name, an executable and a SHA-256 in
// lowercase hexadecimal, as an adapter does (decisions 0245 and 0272).
func checkCheckPrograms(path string, checks map[string]*configv1alpha1.Check) []error {
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(checks)) {
		c := checks[name]
		if name == "" {
			errs = append(errs, fmt.Errorf("the configuration file %s: checks has a check program with no component name (decision 0272)", path))
			continue
		}
		if c.GetExecutable() == "" {
			errs = append(errs, fmt.Errorf("the configuration file %s: the check program %q: it has no executable", path, name))
		}
		if !isSHA256(c.GetSha256()) {
			errs = append(errs, fmt.Errorf("the configuration file %s: the check program %q: its sha256 %q is not 64 lowercase hexadecimal digits", path, name, c.GetSha256()))
		}
	}
	return errs
}

// checkPrograms refuses a workflow that starts a check for which the
// configuration names no program, with an error that names each such
// check. A program for a check that the workflow does not start is
// accepted (decision 0272). A check that the states start with
// metric_thresholds set measures the code, and needs a program only when the
// level sets a metric threshold, whose names are thresholds: with none, the
// kernel starts no measurement (metrics MTR-005 and MTR-006).
func checkPrograms(cfg *config, wf *workflow.Workflow, thresholds map[string]int64) error {
	measuring := wf.MeasuringChecks()
	var missing, measuringMissing []string
	for _, c := range wf.Checks() {
		if _, ok := cfg.file.GetChecks()[c]; ok {
			continue
		}
		if slices.Contains(measuring, c) {
			if len(thresholds) > 0 {
				measuringMissing = append(measuringMissing, c)
			}
			continue
		}
		missing = append(missing, strconv.Quote(c))
	}
	var errs []error
	if len(missing) > 0 {
		errs = append(errs, fmt.Errorf("the workflow starts the checks %s, for which checks of the configuration file names no program (decision 0272)", strings.Join(missing, ", ")))
	}
	names := slices.Sorted(maps.Keys(thresholds))
	for _, c := range measuringMissing {
		errs = append(errs, fmt.Errorf("the level sets a threshold for %s and the workflow measures the code, but checks of the configuration file names no program for the component %q: name a metrics adapter under `checks` for `%s` or remove the thresholds (metrics MTR-005)",
			strings.Join(names, ", "), c, c))
	}
	return errors.Join(errs...)
}

// envName is the form of the name of an environment variable.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// checkForgeSection returns the errors of the forge section of the file at
// path, when it has one: it needs an executable, a SHA-256 in lowercase
// hexadecimal, the name of the token's variable and the repository, and its
// URL, when set, is an absolute http or https URL with no user name or
// password (forge-adapter FRG-002), and its check interval is not negative
// (ci-results CIR-005). The token's variable is not the api_key_env of an
// adapter: the runner gives that variable to no process, the forge adapter
// included (decision 0232).
func checkForgeSection(path string, f *configv1alpha1.Forge, models *configv1alpha1.Models) []error {
	if f == nil {
		return nil
	}
	var errs []error
	problem := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("the configuration file %s: "+format, append([]any{path}, args...)...))
	}
	if f.GetExecutable() == "" {
		problem("forge.executable is not set")
	}
	if !isSHA256(f.GetSha256()) {
		problem("forge.sha256 %q is not 64 lowercase hexadecimal digits", f.GetSha256())
	}
	if !envName.MatchString(f.GetTokenEnv()) {
		problem("forge.token_env %q is not the name of an environment variable", f.GetTokenEnv())
	}
	for _, name := range slices.Sorted(maps.Keys(models.GetAdapters())) {
		if a := models.GetAdapters()[name]; a.GetApiKeyEnv() != "" && a.GetApiKeyEnv() == f.GetTokenEnv() {
			problem("forge.token_env %s is also the api_key_env of the adapter %q; the forge's token needs a variable of its own, because no process the runner starts gets a provider's key (decision 0232)", f.GetTokenEnv(), name)
		}
	}
	if f.GetRepository() == "" {
		problem("forge.repository is not set")
	}
	switch u := f.GetUrl(); {
	case hasUserInfo(u):
		problem("forge.url holds a user name or a password, which it does not repeat here: give the token only in the variable that forge.token_env names")
	case u != "" && !isWebURL(u):
		problem("forge.url %q is not an absolute http or https URL", u)
	}
	if d := f.GetCheckInterval().AsDuration(); d < 0 {
		problem("forge.check_interval %v is negative", d)
	}
	for _, login := range slices.Sorted(maps.Keys(f.GetReviewers())) {
		switch {
		case login == "":
			problem("forge.reviewers maps an empty login to %q", f.GetReviewers()[login])
		case f.GetReviewers()[login] == "":
			problem("forge.reviewers maps the login %q to an empty person", login)
		}
	}
	checkIdentities(f, problem)
	return errs
}

// checkIdentities reports to problem each identity of forge.identities that is
// for a login that forge.reviewers does not map, that is not `Name <email>`, or
// that differs from that of another login of the same person (merge-message
// MSG-005).
func checkIdentities(f *configv1alpha1.Forge, problem func(format string, args ...any)) {
	// first holds, by person, the first login that gives the person an
	// identity.
	first := map[string]string{}
	for _, login := range slices.Sorted(maps.Keys(f.GetIdentities())) {
		identity := f.GetIdentities()[login]
		person, reviewer := f.GetReviewers()[login]
		if !reviewer {
			problem("forge.identities gives an identity for the login %q, which forge.reviewers does not map", login)
			continue
		}
		if shared.ParseIdentity(identity) == (shared.SignOff{}) {
			problem("forge.identities maps the login %q to %q, which is not `Name <email>`", login, identity)
		}
		other, ok := first[person]
		if !ok {
			first[person] = login
			continue
		}
		if f.GetIdentities()[other] != identity {
			problem("forge.identities gives the logins %q and %q of the person %q different identities", other, login, person)
		}
	}
}

// identities returns the identity that forge.identities publishes for each
// person that forge.reviewers gives its login (merge-message MSG-006).
func (c *config) identities() map[string]string {
	f := c.file.GetForge()
	out := map[string]string{}
	for login, identity := range f.GetIdentities() {
		out[f.GetReviewers()[login]] = identity
	}
	return out
}

// isWebURL reports whether s is an absolute http or https URL with a host.
func isWebURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// hasUserInfo reports whether s parses as a URL with a user name or a
// password, which could hold a token outside forge.token_env.
func hasUserInfo(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.User != nil
}

// checkForgeNamed refuses a workflow that starts an external action when the
// configuration names no forge adapter (forge-adapter FRG-002).
func checkForgeNamed(cfg *config, wf *workflow.Workflow) error {
	if cfg.file.GetForge() == nil && wf.StartsExternalActions() {
		return errors.New("the workflow starts an external action, such as the push or the merge, and the configuration file names no forge adapter: name a forge adapter in a `forge` section (forge-adapter FRG-002)")
	}
	return nil
}

// checkForgeToken refuses a workflow that starts an external action when the
// variable of the forge's token is unset or empty, naming it, before the log
// opens (forge-adapter FRG-004), as env holds it. The value is not read for
// anything else.
func checkForgeToken(cfg *config, env environment, wf *workflow.Workflow) error {
	f := cfg.file.GetForge()
	if f == nil || !wf.StartsExternalActions() || env.getenv(f.GetTokenEnv()) != "" {
		return nil
	}
	return fmt.Errorf("the environment variable %s, which forge.token_env names for the forge's token, is unset or empty (forge-adapter FRG-004)", f.GetTokenEnv())
}

// forge returns the forge adapter of the runner, with an absolute path, or nil
// when the file names none (forge-adapter FRG-002 and FRG-003).
func (c *config) forge() *runner.Forge {
	f := c.file.GetForge()
	if f == nil {
		return nil
	}
	return &runner.Forge{
		Path: c.path(f.GetExecutable()), SHA256: f.GetSha256(), TokenEnv: f.GetTokenEnv(),
		Repository: f.GetRepository(), URL: f.GetUrl(), Reviewers: maps.Clone(f.GetReviewers()),
	}
}

// defaultCheckInterval is how long the runner waits before each read of the
// check results when forge.check_interval is not set (ci-results CIR-005).
const defaultCheckInterval = time.Minute

// checkInterval returns the runner's wait before each read of the check
// results: the forge section's check_interval, or defaultCheckInterval when it
// is not set.
func (c *config) checkInterval() time.Duration {
	if d := c.file.GetForge().GetCheckInterval(); d != nil {
		return d.AsDuration()
	}
	return defaultCheckInterval
}

// checkAdapters returns the errors of the adapters of the file at path: it
// needs one at least, each with an executable, a SHA-256 in lowercase
// hexadecimal and a credential mode, with the variable that holds the key
// in the API key mode and none in the sign-in mode (decisions 0240 and
// 0245).
func checkAdapters(path string, adapters map[string]*configv1alpha1.Adapter) []error {
	if len(adapters) == 0 {
		return []error{fmt.Errorf("the configuration file %s: models.adapters lists no adapter", path)}
	}
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(adapters)) {
		for _, p := range adapterProblems(adapters[name]) {
			errs = append(errs, fmt.Errorf("the configuration file %s: the adapter %q: %s", path, name, p))
		}
	}
	return errs
}

// adapterProblems returns what is wrong with the adapter entry a.
func adapterProblems(a *configv1alpha1.Adapter) []string {
	var problems []string
	if a.GetExecutable() == "" {
		problems = append(problems, "it has no executable")
	}
	if !isSHA256(a.GetSha256()) {
		problems = append(problems, fmt.Sprintf("its sha256 %q is not 64 lowercase hexadecimal digits", a.GetSha256()))
	}
	for _, p := range a.GetReadPaths() {
		if !filepath.IsAbs(p) {
			problems = append(problems, fmt.Sprintf("its read path %q is not absolute (decision 0269)", p))
		}
	}
	switch a.GetCredentialMode() {
	case configv1alpha1.Adapter_CREDENTIAL_MODE_API_KEY:
		if a.GetApiKeyEnv() == "" {
			problems = append(problems, "it is in the API key mode and names no api_key_env (decision 0240)")
		}
	case configv1alpha1.Adapter_CREDENTIAL_MODE_SIGN_IN:
		if a.GetApiKeyEnv() != "" {
			problems = append(problems, fmt.Sprintf("it is in the sign-in mode and names the key variable %s; the sign-in mode uses no API key (decision 0240)", a.GetApiKeyEnv()))
		}
	case configv1alpha1.Adapter_CREDENTIAL_MODE_UNSPECIFIED:
		problems = append(problems, "it sets no credential_mode (decision 0240)")
	default:
		problems = append(problems, fmt.Sprintf("its credential_mode %v is unknown", a.GetCredentialMode()))
	}
	return problems
}

// checkRoles returns the errors of the model roles of m in the file at
// path, and of its default role when it has one: each needs an adapter
// that m lists and a model, and a fallback, when it has one, needs an
// adapter that m lists and a model, and must differ from the role
// (decisions 0245, 0246 and 0257).
func checkRoles(path string, m *configv1alpha1.Models) []error {
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(m.GetRoles())) {
		for _, p := range roleProblems(m, m.GetRoles()[name]) {
			errs = append(errs, fmt.Errorf("the configuration file %s: the model role %q: %s", path, name, p))
		}
	}
	if d := m.GetDefaultRole(); d != nil {
		for _, p := range roleProblems(m, d) {
			errs = append(errs, fmt.Errorf("the configuration file %s: models.default_role: %s", path, p))
		}
	}
	return errs
}

// roleProblems returns what is wrong with the role r of the model
// configuration m.
func roleProblems(m *configv1alpha1.Models, r *configv1alpha1.Role) []string {
	known := func(adapter string) bool { _, ok := m.GetAdapters()[adapter]; return ok }
	var problems []string
	switch {
	case r.GetAdapter() == "":
		problems = append(problems, "it names no adapter (decision 0245)")
	case !known(r.GetAdapter()):
		problems = append(problems, fmt.Sprintf("it names the adapter %q, which models.adapters does not list", r.GetAdapter()))
	}
	if r.GetModel() == "" {
		problems = append(problems, "it names no model")
	}
	if f := r.GetFallback(); f != nil {
		switch {
		case !known(f.GetAdapter()):
			problems = append(problems, fmt.Sprintf("its fallback names the adapter %q, which models.adapters does not list", f.GetAdapter()))
		case f.GetModel() == "":
			problems = append(problems, "its fallback names no model")
		case f.GetAdapter() == r.GetAdapter() && f.GetModel() == r.GetModel():
			problems = append(problems, "its fallback is the role's own adapter and model")
		}
	}
	return problems
}

// isSHA256 reports whether s is a SHA-256 in lowercase hexadecimal.
func isSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// adapters returns the adapters of the model configuration for the
// runner, with absolute paths (decision 0245).
func (c *config) adapters() map[string]runner.Adapter {
	out := map[string]runner.Adapter{}
	for name, a := range c.file.GetModels().GetAdapters() {
		out[name] = runner.Adapter{
			Path: c.path(a.GetExecutable()), SHA256: a.GetSha256(),
			SignIn:    a.GetCredentialMode() == configv1alpha1.Adapter_CREDENTIAL_MODE_SIGN_IN,
			ReadPaths: slices.Clone(a.GetReadPaths()),
		}
	}
	return out
}

// credentialVariables returns the variables that the api_key_env of each adapter on
// the API key path names, in order. They hold the provider API keys, which
// only the gateway in f31's own process sends, so the runner gives them to
// no process it starts (decision 0232).
func (c *config) credentialVariables() []string {
	var out []string
	for _, name := range c.apiKeyAdapters() {
		out = append(out, c.file.GetModels().GetAdapters()[name].GetApiKeyEnv())
	}
	return out
}

// apiKeyAdapters returns the names of the adapters on the API key path, in
// order, whose keys the gateway sends (decision 0240).
func (c *config) apiKeyAdapters() []string {
	var out []string
	adapters := c.file.GetModels().GetAdapters()
	for _, name := range slices.Sorted(maps.Keys(adapters)) {
		if adapters[name].GetCredentialMode() == configv1alpha1.Adapter_CREDENTIAL_MODE_API_KEY {
			out = append(out, name)
		}
	}
	return out
}

// checks returns the check programs for the runner by the component name
// of the check, each executable an absolute path (decision 0272).
func (c *config) checks() map[string]runner.Check {
	out := map[string]runner.Check{}
	for name, p := range c.file.GetChecks() {
		out[name] = runner.Check{Path: c.path(p.GetExecutable()), SHA256: p.GetSha256()}
	}
	return out
}

// roleAdapters returns the name of the adapter of each model role.
func (c *config) roleAdapters() map[string]string {
	out := map[string]string{}
	for name, r := range c.file.GetModels().GetRoles() {
		out[name] = r.GetAdapter()
	}
	return out
}

// path returns p, a path of the file, as an absolute path.
func (c *config) path(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(c.dir, p)
}

// workflow loads the workflow that the file names: its workflow file, or the
// one derived from the first workflow built into the release (decision 0494).
func (c *config) workflow() (*workflow.Workflow, error) {
	return c.workflowFrom(firstworkflow.Files())
}

// workflowFrom is workflow with base as the files of the first workflow.
func (c *config) workflowFrom(base fs.FS) (*workflow.Workflow, error) {
	first := c.file.GetFirstWorkflow()
	if first == nil {
		p := c.path(c.file.GetWorkflow())
		return workflow.Load(os.DirFS(filepath.Dir(p)), filepath.Base(p))
	}
	wf, err := firstworkflow.LoadFrom(base, firstworkflow.OptionsOf(first, c.dir))
	if err != nil {
		tasks := "no task texts of its own"
		if first.GetTasks() != "" {
			tasks = "the task texts of " + c.path(first.GetTasks())
		}
		return nil, fmt.Errorf("the first workflow, until merge approval %t, with %s: %w", first.GetUntilMergeApproval(), tasks, err)
	}
	return wf, nil
}

// cloneWithoutCredentials returns the clone at dir for the git commands of a form31
// command that has the configuration c, in the environment env: f31's own,
// without the variable of any provider API key and of the forge's token, by the
// list of the runner (requirements CST-002 and CST-003).
func (c *config) cloneWithoutCredentials(env environment, dir string) clone {
	rcfg := runner.Config{Environ: env.vars, CredentialVariables: c.credentialVariables(), Forge: c.forge()}
	return clone{dir: dir, env: rcfg.GitEnviron()}
}

// plane returns the configuration of the embedded control plane with the
// level of strictness of the clone c. When the file names a
// lock, f31 reads the lock and the project's own sets that it pins from
// the commit of the trunk branch, never from the working tree or a plan's
// tree, and takes the settings and the policies from them
// (choose-how-strict LVL-004 to LVL-006). A file with no lock keeps its
// settings section and decides with the public set's policies (LVL-010).
// The hard caps are the release's defaults when the file sets none.
func (c *config) plane(ctx context.Context, git clone) (controlplane.Config, error) {
	if c.file.GetPolicyLock() == "" {
		return c.planeFrom(nil)
	}
	trunk, err := trunkHead(ctx, git, c.file.GetTrunk())
	if err != nil {
		return controlplane.Config{}, err
	}
	plane, err := c.planeFrom(func(path string) ([]byte, bool, error) { return readTreeFile(ctx, git, trunk.Tree, path) })
	var level *levelError
	if errors.As(err, &level) {
		return controlplane.Config{}, fmt.Errorf("the level of strictness on the trunk %s at %s: %w", c.file.GetTrunk(), trunk.Commit, level.err)
	}
	return plane, err
}

// levelError is the error of a level that does not load.
type levelError struct{ err error }

func (e *levelError) Error() string { return e.err.Error() }

func (e *levelError) Unwrap() error { return e.err }

// planeFrom is plane with the lock and the project's sets read with read, which
// is used only when the file names a lock.
func (c *config) planeFrom(read policysets.Reader) (controlplane.Config, error) {
	caps := policy.DefaultHardCaps()
	if h := c.file.GetHardCaps(); h != nil {
		caps = policy.Caps{Tokens: h.GetTokens(), CostMicrodollars: h.GetCostMicrodollars(), Seconds: h.GetSeconds()}
	}
	plane := controlplane.Config{
		HardCaps: caps,
		Project:  controlplane.Project{Name: c.file.GetProject().GetName(), ProtectedPaths: c.file.GetProject().GetProtectedPaths()},
	}
	lock := c.file.GetPolicyLock()
	if lock == "" {
		policies, err := policysets.PublicPolicies()
		if err != nil {
			return controlplane.Config{}, err
		}
		plane.Policies = policies
		thresholds, err := policysets.MetricThresholds(c.file.GetSettings().GetMetricThresholds())
		if err != nil {
			return controlplane.Config{}, fmt.Errorf("the settings section of the configuration file: metric_thresholds: %w", err)
		}
		plane.Settings = controlplane.Settings{
			MaxAttempts:      c.file.GetSettings().GetMaxAttempts(),
			Parallelism:      int(c.file.GetSettings().GetParallelism()),
			MetricThresholds: thresholds,
		}
		return plane, nil
	}
	level, err := policysets.Load(lock, read)
	if err != nil {
		return controlplane.Config{}, &levelError{err}
	}
	plane.Policies, plane.Settings, plane.Lock = level.Policies, level.Settings, level.Lock
	// Only the control plane reads the shadow settings: the kernel, the runner and
	// the check programs read those of the profile in use (shadow-profile SHD-007).
	plane.Shadow = level.Shadow
	return plane, nil
}

// checkLock returns the errors of the lock that the file at path names: a
// path that is not a clean path inside the repository, and a settings
// section beside it (choose-how-strict LVL-002 and LVL-004).
func checkLock(path string, file *configv1alpha1.Config) []error {
	lock := file.GetPolicyLock()
	if lock == "" {
		return nil
	}
	var errs []error
	if !isRepoPath(lock) {
		errs = append(errs, fmt.Errorf("the configuration file %s: policy_lock %q is not a clean path inside the repository, relative to its root and with forward slashes", path, lock))
	}
	if file.GetSettings() != nil {
		errs = append(errs, fmt.Errorf("the configuration file %s names the lock %s and has a settings section; the settings come from the profile the lock chooses, so remove the settings section", path, lock))
	}
	return errs
}

// project returns the project section of the file for the kernel
// (decision 0250), with its archive step, which is after implementing
// when the file does not set it (decision 0278).
func (c *config) project() kernel.Project {
	p := c.file.GetProject()
	step := p.GetArchiveStep()
	if step == configv1alpha1.Project_ARCHIVE_STEP_UNSPECIFIED {
		step = configv1alpha1.Project_ARCHIVE_STEP_AFTER_IMPLEMENTING
	}
	return kernel.Project{
		Commands: p.GetCheckCommands(), Conventions: p.GetConventionFiles(), ProtectedPaths: p.GetProtectedPaths(),
		ArchiveStep: step, AgentEmails: p.GetAgentEmails(), JudgingRules: p.GetJudgingRules(),
	}
}

// checkProject returns the errors of the project section p of the file at
// path (decision 0250): an empty command, a convention file that is not a
// clean path inside the repository, with forward slashes, an archive
// step that is unknown (decision 0278), a judging rule that
// kernel.CheckJudgingRule refuses (decision 0447), and a quote parser that
// checkQuoteParsers refuses (decision 0602).
func checkProject(path string, p *configv1alpha1.Project) []error {
	var errs []error
	for i, c := range p.GetCheckCommands() {
		if strings.TrimSpace(c) == "" {
			errs = append(errs, fmt.Errorf("the configuration file %s: project.check_commands[%d] is empty", path, i))
		}
	}
	if _, ok := configv1alpha1.Project_ArchiveStep_name[int32(p.GetArchiveStep())]; !ok {
		errs = append(errs, fmt.Errorf("the configuration file %s: project.archive_step %d is unknown (decision 0278)", path, p.GetArchiveStep()))
	}
	for i, f := range p.GetConventionFiles() {
		if !isRepoPath(f) {
			errs = append(errs, fmt.Errorf("the configuration file %s: project.convention_files[%d] %q is not a clean path inside the repository, relative to its root and with forward slashes", path, i, f))
		}
	}
	for i, e := range p.GetAgentEmails() {
		if !strings.Contains(e, "@") || strings.ContainsAny(e, "<> \t\r\n") {
			errs = append(errs, fmt.Errorf("the configuration file %s: project.agent_emails[%d] %q is not a bare email, such as noreply@anthropic.com (decision 0405)", path, i, e))
		}
	}
	for i, rule := range p.GetJudgingRules() {
		if err := kernel.CheckJudgingRule(rule); err != nil {
			errs = append(errs, fmt.Errorf("the configuration file %s: project.judging_rules[%d] %q: %w (decision 0447)", path, i, rule, err))
		}
	}
	return append(errs, checkQuoteParsers(path, p)...)
}

// checkQuoteParsers returns why the project's parsers are refused: a glob
// that is empty or not a pattern, and a module that is not a clean path of
// the repository that the project's protected paths cover (quote-index
// QIX-003, decision 0602).
func checkQuoteParsers(path string, p *configv1alpha1.Project) []error {
	var errs []error
	for i, q := range p.GetQuoteParsers() {
		if _, err := pathpkg.Match(q.GetGlob(), ""); q.GetGlob() == "" || err != nil {
			errs = append(errs, fmt.Errorf("the configuration file %s: project.quote_parsers[%d] glob %q is not a pattern", path, i, q.GetGlob()))
		}
		if !isRepoPath(q.GetModule()) || pathpkg.Clean(q.GetModule()) != q.GetModule() {
			errs = append(errs, fmt.Errorf("the configuration file %s: project.quote_parsers[%d] module %q is not a clean path inside the repository", path, i, q.GetModule()))
			continue
		}
		ok, err := shared.MatchesAny(q.GetModule(), p.GetProtectedPaths())
		if err != nil {
			errs = append(errs, fmt.Errorf("the configuration file %s: project.quote_parsers[%d] module %s: the protected paths: %w", path, i, q.GetModule(), err))
			continue
		}
		if !ok {
			errs = append(errs, fmt.Errorf("the configuration file %s: project.quote_parsers[%d] module %s is not covered by the project's protected paths (decision 0602)", path, i, q.GetModule()))
		}
	}
	return errs
}

// quoteParsers returns the project's parsers for the runner, in order.
func (c *config) quoteParsers() []runner.QuoteParser {
	var out []runner.QuoteParser
	for _, q := range c.file.GetProject().GetQuoteParsers() {
		out = append(out, runner.QuoteParser{Glob: q.GetGlob(), Module: q.GetModule()})
	}
	return out
}

// isRepoPath reports whether p is a clean path inside the repository,
// relative to its root and with forward slashes, as git names a file.
func isRepoPath(p string) bool {
	return fs.ValidPath(p) && p != "." && !strings.Contains(p, `\`)
}
