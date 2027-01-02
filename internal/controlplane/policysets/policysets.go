// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package policysets loads a project's level of strictness: the lock file
// that chooses a profile and pins the policy sets, the public set that the
// release bundles and the project's own sets, read from the commit of the
// trunk branch (decisions 0011, 0037 and 0038, choose-how-strict LVL-001 to
// LVL-009).
package policysets

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/cedar-policy/cedar-go"
	"google.golang.org/protobuf/encoding/prototext"

	policyv1alpha1 "form31.dev/form31/api/gen/form31/policy/v1alpha1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/controlplane/projections"
)

// publicName is the name of the public set (decision 0037).
const publicName = "public"

// setFile is the name of a set's own file in its directory.
const setFile = "set.txtpb"

// Reader reads a file of the repository by its path relative to the root,
// as the trunk's commit holds it. ok is false when the commit holds no such
// file.
type Reader func(path string) (data []byte, ok bool, err error)

// Level is a loaded level of strictness: the settings of the chosen
// profile, the policies of the pinned sets, the public set's first, each
// named <set>/<file>, and the lock, named by its path.
type Level struct {
	// Settings are the chosen profile's settings.
	Settings controlplane.Settings
	// Policies are the policy files of the pinned sets.
	Policies []controlplane.PolicyFile
	// Lock is the lock file.
	Lock controlplane.PolicyFile
	// Shadow are the settings of the shadow profile that the lock names, or nil
	// when it names none (shadow-profile SHD-001).
	Shadow *controlplane.Settings
}

// set is a set that is loaded and checked against its pin.
type set struct {
	// found is the set's name and version as its file gives them, and the
	// digest that f31 computed.
	found *policyv1alpha1.SetRef
	// file is the parsed set.txtpb.
	file *policyv1alpha1.PolicySet
	// policies are the set's policy files, each named <set>/<file>.
	policies []controlplane.PolicyFile
}

// samePin reports whether a and b name the same set: the same name, version
// and digest. The directory is not part of a pin.
func samePin(a, b *policyv1alpha1.SetRef) bool {
	return a.GetName() == b.GetName() && a.GetVersion() == b.GetVersion() && a.GetDigest() == b.GetDigest()
}

// Digest returns the digest of a set: sha256:<hex> over the name and text
// of its set.txtpb and of each policy file, sorted by name, each name and
// text ended by a zero byte.
func Digest(setText []byte, policies map[string][]byte) string {
	h := sha256.New()
	write := func(name string, text []byte) {
		h.Write([]byte(name))
		h.Write([]byte{0})
		h.Write(text)
		h.Write([]byte{0})
	}
	write(setFile, setText)
	for _, name := range slices.Sorted(maps.Keys(policies)) {
		write(name, policies[name])
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// PublicPin returns the version and the digest of the public set that the
// release bundles, which a lock pins.
func PublicPin() (version, digest string, err error) {
	s, err := public()
	if err != nil {
		return "", "", err
	}
	return s.found.GetVersion(), s.found.GetDigest(), nil
}

// PublicPolicies returns the policy files of the public set that the
// release bundles, each named public/<file>. A configuration file that names
// no lock decides with them (choose-how-strict LVL-010).
func PublicPolicies() ([]controlplane.PolicyFile, error) {
	s, err := public()
	if err != nil {
		return nil, err
	}
	return s.policies, nil
}

// public loads the public set from the release.
func public() (*set, error) {
	read := func(p string) ([]byte, bool, error) {
		b, err := policy.Public.ReadFile(path.Join(publicName, p))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}
		return b, err == nil, err
	}
	return readSet(publicName, read)
}

// readSet reads and parses the set in dir with read, whose paths are
// relative to dir, and computes its digest. It names the files it reads by
// dir.
func readSet(dir string, read Reader) (*set, error) {
	text, err := readFile(dir, setFile, read)
	if err != nil {
		return nil, err
	}
	ps := &policyv1alpha1.PolicySet{}
	if err := prototext.Unmarshal(text, ps); err != nil {
		return nil, fmt.Errorf("%s does not parse: %w", path.Join(dir, setFile), err)
	}
	texts := map[string][]byte{}
	s := &set{file: ps}
	for _, name := range ps.GetPolicies() {
		if name != path.Base(name) || !strings.HasSuffix(name, ".cedar") {
			return nil, fmt.Errorf("%s names the policy file %q, which is not a .cedar file of its directory", path.Join(dir, setFile), name)
		}
		b, err := readFile(dir, name, read)
		if err != nil {
			return nil, err
		}
		texts[name] = b
		s.policies = append(s.policies, controlplane.PolicyFile{Name: ps.GetName() + "/" + name, Text: string(b)})
	}
	s.found = &policyv1alpha1.SetRef{Name: ps.GetName(), Version: ps.GetVersion(), Digest: Digest(text, texts)}
	return s, nil
}

// readFile reads name in dir with read, whose paths are relative to dir,
// and refuses a file that read does not hold.
func readFile(dir, name string, read Reader) ([]byte, error) {
	b, ok, err := read(name)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", path.Join(dir, name), err)
	}
	if !ok {
		return nil, fmt.Errorf("%s is not there", path.Join(dir, name))
	}
	return b, nil
}

// Load loads the level that the lock at lockPath chooses, reading the lock
// and the project's own sets with read, whose paths are relative to the
// root of the repository. It refuses a set that does not match its pin, a
// lock that does not pin the release's public set, a profile that the lock's
// sets do not have, a gate that the schema does not have, a file that does
// not parse or validate, a set that the lock pins twice, another set named
// public, and a project set with a permit policy or that names another
// public set (choose-how-strict LVL-003 and LVL-009). It refuses also a
// shadow profile that the lock names badly: only one of its two fields, a set
// that it does not pin, a profile that the set does not have, or a refused
// setting (shadow-profile SHD-001).
func Load(lockPath string, read Reader) (Level, error) {
	lockText, err := readFile(".", lockPath, read)
	if err != nil {
		return Level{}, fmt.Errorf("the lock: %w", err)
	}
	lock := &policyv1alpha1.Lock{}
	if err := prototext.Unmarshal(lockText, lock); err != nil {
		return Level{}, fmt.Errorf("the lock %s does not parse: %w", lockPath, err)
	}
	pub, err := pinnedPublic(lockPath, lock)
	if err != nil {
		return Level{}, err
	}
	sets, err := pinnedSets(lockPath, lock, pub, read)
	if err != nil {
		return Level{}, err
	}
	level := Level{Lock: controlplane.PolicyFile{Name: lockPath, Text: string(lockText)}}
	if level.Policies, err = validPolicies(sets); err != nil {
		return Level{}, err
	}
	profile, err := chosen(lock.GetProfile(), lock.GetProfileSet(), sets)
	if err != nil {
		return Level{}, err
	}
	level.Settings, err = settings(profile)
	if err != nil {
		return Level{}, fmt.Errorf("the profile %q of the set %q: %w", lock.GetProfile(), lock.GetProfileSet(), err)
	}
	if level.Shadow, err = shadowSettings(lockPath, lock, sets); err != nil {
		return Level{}, err
	}
	return level, nil
}

// shadowSettings returns the settings of the shadow profile that the lock
// names, or none when it names none (shadow-profile SHD-001). It refuses a lock
// that names only one of shadow_profile and shadow_profile_set, a set that the
// lock does not pin, a profile that the set does not have, and a profile with
// a setting that a profile in use may not have.
func shadowSettings(lockPath string, lock *policyv1alpha1.Lock, sets []*set) (*controlplane.Settings, error) {
	name, setName := lock.GetShadowProfile(), lock.GetShadowProfileSet()
	if name == "" && setName == "" {
		return nil, nil
	}
	if name == "" || setName == "" {
		return nil, fmt.Errorf("the lock %s sets one of shadow_profile and shadow_profile_set; both are needed", lockPath)
	}
	profile, err := chosen(name, setName, sets)
	if err != nil {
		return nil, fmt.Errorf("the shadow profile: %w", err)
	}
	s, err := settings(profile)
	if err != nil {
		return nil, fmt.Errorf("the shadow profile %q of the set %q: %w", name, setName, err)
	}
	return &s, nil
}

// pinnedSets returns the public set pub and the project's own sets that the
// lock pins, in the lock's order. It refuses a set that the lock pins twice
// and a set named public that is not pub.
func pinnedSets(lockPath string, lock *policyv1alpha1.Lock, pub *set, read Reader) ([]*set, error) {
	sets := []*set{pub}
	pinned := map[string]bool{}
	for _, ref := range lock.GetSets() {
		// pinnedPublic found the bundled set in the lock; any other set
		// with its name is refused.
		isPublic := ref.GetName() == publicName
		if isPublic && (ref.GetDirectory() != "" || !samePin(ref, pub.found)) {
			return nil, fmt.Errorf("the lock %s pins a set named %q that is not the one this release bundles: directory %q, version %q and digest %q; a project's own set needs another name", lockPath, publicName, ref.GetDirectory(), ref.GetVersion(), ref.GetDigest())
		}
		if pinned[ref.GetName()] {
			return nil, fmt.Errorf("the lock %s pins the set %q more than once", lockPath, ref.GetName())
		}
		pinned[ref.GetName()] = true
		if isPublic {
			continue
		}
		s, err := projectSet(ref, pub.found, read)
		if err != nil {
			return nil, err
		}
		sets = append(sets, s)
	}
	return sets, nil
}

// pinnedPublic returns the public set that the release bundles, and
// refuses a lock that does not pin it at its version and digest.
func pinnedPublic(lockPath string, lock *policyv1alpha1.Lock) (*set, error) {
	pub, err := public()
	if err != nil {
		return nil, err
	}
	for _, ref := range lock.GetSets() {
		if ref.GetDirectory() == "" && samePin(ref, pub.found) {
			return pub, nil
		}
	}
	return nil, fmt.Errorf("the lock %s does not pin the public set that this release bundles, version %q and digest %q", lockPath, pub.found.GetVersion(), pub.found.GetDigest())
}

// validPolicies returns the policy files of sets, in order, and refuses a
// set whose policies do not validate with the core policies and the sets
// before it, naming the set.
func validPolicies(sets []*set) ([]controlplane.PolicyFile, error) {
	var files []controlplane.PolicyFile
	for _, s := range sets {
		files = append(files, s.policies...)
		if _, err := controlplane.NewDecider(policy.Schema, append(controlplane.CorePolicies(), files...)...); err != nil {
			return nil, fmt.Errorf("the policies of the set %q, version %q and digest %q, do not validate: %w", s.found.GetName(), s.found.GetVersion(), s.found.GetDigest(), err)
		}
	}
	return files, nil
}

// projectSet loads the project's own set that ref pins, checks it against
// the pin and refuses one with a permit policy or that names another public
// set than pub.
func projectSet(ref, pub *policyv1alpha1.SetRef, read Reader) (*set, error) {
	dir := path.Clean(ref.GetDirectory())
	if ref.GetDirectory() == "" {
		return nil, fmt.Errorf("the lock pins the set %q with no directory", ref.GetName())
	}
	if path.IsAbs(dir) || dir == ".." || strings.HasPrefix(dir, "../") {
		return nil, fmt.Errorf("the lock pins the set %q in the directory %q, which is not inside the repository", ref.GetName(), ref.GetDirectory())
	}
	s, err := readSet(dir, func(p string) ([]byte, bool, error) { return read(path.Join(dir, p)) })
	if err != nil {
		return nil, fmt.Errorf("the set %q: %w", ref.GetName(), err)
	}
	found := s.found
	if !samePin(found, ref) {
		return nil, fmt.Errorf("the set %q in %s does not match its pin: f31 found the set %q, version %q and digest %q", ref.GetName(), dir, found.GetName(), found.GetVersion(), found.GetDigest())
	}
	if p := s.file.GetPublic(); !samePin(p, pub) {
		return nil, fmt.Errorf("the set %q names the public set %q, version %q and digest %q, not the one the lock pins, version %q and digest %q", ref.GetName(), p.GetName(), p.GetVersion(), p.GetDigest(), pub.GetVersion(), pub.GetDigest())
	}
	for _, f := range s.policies {
		ps, err := cedar.NewPolicySetFromBytes(f.Name, []byte(f.Text))
		if err != nil {
			return nil, fmt.Errorf("the set %q: %s does not parse: %w", ref.GetName(), f.Name, err)
		}
		for id, p := range ps.All() {
			if p.Effect() == cedar.Permit {
				name := cmp.Or(string(p.Annotations()["id"]), string(id))
				return nil, fmt.Errorf("the set %q has the permit policy %q in %s; a project's own set may only forbid", ref.GetName(), name, f.Name)
			}
		}
	}
	return s, nil
}

// chosen returns the profile named name of the set named setName, from the
// sets that the lock pins: the profile in use or the shadow profile, whichever
// the lock names.
func chosen(name, setName string, sets []*set) (*policyv1alpha1.Profile, error) {
	for _, s := range sets {
		if s.found.GetName() != setName {
			continue
		}
		p, ok := s.file.GetProfiles()[name]
		if !ok {
			return nil, fmt.Errorf("the set %q has no profile %q", setName, name)
		}
		return p, nil
	}
	return nil, fmt.Errorf("the lock names the profile %q of the set %q, which it does not pin", name, setName)
}

// settings returns the control plane's settings of profile.
func settings(p *policyv1alpha1.Profile) (controlplane.Settings, error) {
	s := controlplane.Settings{
		MaxAttempts:           map[string]int64{},
		Reviewers:             map[string]int64{},
		UsageBudget:           map[string]policy.Caps{},
		Responses:             map[string]string{},
		ApprovalRequired:      map[string]bool{},
		OtherMaker:            map[string]string{},
		DistinctMakers:        map[string]bool{},
		OutsideChecksEnforced: slices.Clone(p.GetOutsideChecksEnforced()),
		OutsideChecksWarned:   slices.Clone(p.GetOutsideChecksWarned()),
		WarningsCap:           p.GetWarningsCap(),
		Parallelism:           int(p.GetParallelism()),
	}
	if p.GetInDoubtMaxAttempts() > 0 {
		s.MaxAttempts[projections.InDoubt] = p.GetInDoubtMaxAttempts()
	}
	// errors.Join leaves out a nil error, so a profile whose thresholds hold
	// is not refused (metrics MTR-004).
	var thresholdErr error
	s.MetricThresholds, thresholdErr = MetricThresholds(p.GetMetricThresholds())
	errs := []error{thresholdErr}
	for _, gate := range slices.Sorted(maps.Keys(p.GetGates())) {
		if !slices.Contains(policy.Gates(), gate) {
			errs = append(errs, fmt.Errorf("the schema has no gate %q", gate))
			continue
		}
		g := p.GetGates()[gate]
		if err := refusedSetting(gate, g); err != nil {
			errs = append(errs, err)
			continue
		}
		if g.GetMaxAttempts() > 0 {
			s.MaxAttempts[gate] = g.GetMaxAttempts()
		}
		s.Reviewers[gate] = g.GetReviewers()
		// Only the gate ambiguity gets this far with show_answers
		// (refusedSetting, blind-second-opinion BSO-002).
		s.AnswersShown = s.AnswersShown || g.GetShowAnswers()
		setMakers(gate, g, &s)
		u := g.GetUsageBudget()
		s.UsageBudget[gate] = policy.Caps{Tokens: u.GetTokens(), CostMicrodollars: u.GetCostMicrodollars(), Seconds: u.GetSeconds()}
		response, approval, err := responseOf(gate, g)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if response != "" {
			s.Responses[gate] = response
		}
		if approval {
			s.ApprovalRequired[gate] = true
		}
	}
	return s, errors.Join(errs...)
}

// MetricThresholds returns a copy of the metric thresholds of a profile or of
// the settings section of a configuration file, by metric name, or an error
// that names each threshold below 0 and each one with no name (metrics
// MTR-004). It returns no map for no threshold. A threshold of 0 is allowed:
// every value over 0 breaches it.
func MetricThresholds(in map[string]int64) (map[string]int64, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make(map[string]int64, len(in))
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(in)) {
		switch {
		case name == "":
			errs = append(errs, fmt.Errorf("a metric threshold of %d has no name", in[name]))
		case in[name] < 0:
			errs = append(errs, fmt.Errorf("the threshold of the metric %q is %d, which is below 0", name, in[name]))
		default:
			out[name] = in[name]
		}
	}
	return out, errors.Join(errs...)
}

// judgedGates are the gates whose state runs as many judges as the reviewers
// setting says: plan review and the conformance audit (model-judgment JDG-008
// and JDG-010).
var judgedGates = []string{"planReview", "conformance"}

// makerGates are the gates that take the other_maker setting, and distinctGates
// those that take distinct_makers: the gates that judge the work of an earlier
// state (judge-from-another-maker MKR-001).
var (
	makerGates    = []string{"planReview", "ambiguity", "conformance"}
	distinctGates = []string{"planReview", "conformance"}
)

// refusedSetting returns the error that names the gate when the gate's settings
// g hold a setting that the gate does not take: reviewers for a gate that is no
// judge (model-judgment JDG-010), other_maker for a gate other than planReview,
// ambiguity and conformance, and distinct_makers for a gate other than
// planReview and conformance (judge-from-another-maker MKR-001), and an
// other_maker value that is not in the enum. It refuses a response value that
// is not in the enum for any gate, so that the error names the value also for
// a gate that takes no response (warn-instead-of-stop WRN-014).
func refusedSetting(gate string, g *policyv1alpha1.GateSettings) error {
	// A response this release does not know is refused, so that it is never
	// read as enforce.
	if err := unknownValue(gate, "response", int32(g.GetResponse()), policyv1alpha1.Response_name); err != nil {
		return err
	}
	if g.GetReviewers() != 0 && !slices.Contains(judgedGates, gate) {
		return fmt.Errorf("the gate %q takes no reviewers setting, because only %s count judges (model-judgment JDG-010)",
			gate, strings.Join(judgedGates, " and "))
	}
	// A value this release does not know, such as one a later release adds, is
	// refused, so that it is never read as no requirement.
	if err := unknownValue(gate, "other_maker", int32(g.GetOtherMaker()), policyv1alpha1.OtherMaker_name); err != nil {
		return err
	}
	if g.GetOtherMaker() != policyv1alpha1.OtherMaker_OTHER_MAKER_UNSPECIFIED && !slices.Contains(makerGates, gate) {
		return fmt.Errorf("the gate %q takes no other_maker setting, because only %s judge the work of an earlier state",
			gate, strings.Join(makerGates, ", "))
	}
	if g.GetDistinctMakers() && !slices.Contains(distinctGates, gate) {
		return fmt.Errorf("the gate %q takes no distinct_makers setting, because only %s count judges",
			gate, strings.Join(distinctGates, " and "))
	}
	// Only the gate ambiguity has a second opinion whose answers can be shown
	// (blind-second-opinion BSO-002).
	if g.GetShowAnswers() && gate != "ambiguity" {
		return fmt.Errorf("the gate %q takes no show_answers setting, because only ambiguity has a second opinion (blind-second-opinion BSO-002)", gate)
	}
	return nil
}

// unknownValue returns the error that names the gate, the setting, the value
// and the values this release knows when value is not a key of names, the
// generated name map of the setting's enum, and nil otherwise. A value that a
// later release adds is refused this way, so that it is never read as the
// enum's unspecified value (judge-from-another-maker MKR-001,
// warn-instead-of-stop WRN-014).
func unknownValue(gate, setting string, value int32, names map[int32]string) error {
	if _, known := names[value]; known {
		return nil
	}
	return fmt.Errorf("the gate %q has the %s value %d, which is none of %s",
		gate, setting, value, strings.Join(slices.Sorted(maps.Values(names)), ", "))
}

// setMakers reads the other_maker and distinct_makers settings of the gate's
// settings g into s (judge-from-another-maker MKR-001).
func setMakers(gate string, g *policyv1alpha1.GateSettings, s *controlplane.Settings) {
	switch g.GetOtherMaker() {
	case policyv1alpha1.OtherMaker_OTHER_MAKER_ENFORCE:
		s.OtherMaker[gate] = controlplane.Enforce
	case policyv1alpha1.OtherMaker_OTHER_MAKER_WARN:
		s.OtherMaker[gate] = controlplane.Warn
	case policyv1alpha1.OtherMaker_OTHER_MAKER_UNSPECIFIED:
	}
	if g.GetDistinctMakers() {
		s.DistinctMakers[gate] = true
	}
}

// responseOf returns the response of the profile's gate g, or none when
// it gives none, and whether the gate requires a person's approval. It
// refuses either for a gate that is not settable, which is the confirmation
// gate, naming it (warn-instead-of-stop WRN-001 and WRN-007). A response value
// that this release does not know is refused earlier, by refusedSetting
// (WRN-014), so the switch below sees only known values.
func responseOf(gate string, g *policyv1alpha1.GateSettings) (string, bool, error) {
	response := g.GetResponse()
	if !slices.Contains(policy.SettableGates(), gate) {
		if response != policyv1alpha1.Response_RESPONSE_UNSPECIFIED || g.GetApprovalRequired() {
			return "", false, fmt.Errorf("the gate %q takes no response and no approval requirement, because it is not a settable gate", gate)
		}
		return "", false, nil
	}
	switch response {
	case policyv1alpha1.Response_RESPONSE_WARN:
		return controlplane.Warn, g.GetApprovalRequired(), nil
	case policyv1alpha1.Response_RESPONSE_ENFORCE:
		return controlplane.Enforce, g.GetApprovalRequired(), nil
	case policyv1alpha1.Response_RESPONSE_UNSPECIFIED:
	}
	return "", g.GetApprovalRequired(), nil
}
