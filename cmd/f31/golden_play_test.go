// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/anypb"

	"form31.dev/form31/api/events"
	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	"form31.dev/form31/api/gen/form31/controlplane/v1alpha1/controlplanev1alpha1connect"
	eventsv1alpha1 "form31.dev/form31/api/gen/form31/events/v1alpha1"
	factsv1alpha1 "form31.dev/form31/api/gen/form31/facts/v1alpha1"
	forgev1alpha1 "form31.dev/form31/api/gen/form31/forge/v1alpha1"
	harnessv1alpha1 "form31.dev/form31/api/gen/form31/harness/v1alpha1"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/api/policy"
	"form31.dev/form31/internal/cli"
	"form31.dev/form31/internal/controlplane/embeddedlog"
	"form31.dev/form31/internal/kernel/firstworkflow"
	"form31.dev/form31/internal/kernel/workflow"
)

// zeroHash stands for every hash that differs on every run: prevhash and the
// log_head of a decision.
var zeroHash = "sha256:" + strings.Repeat("0", 64)

// hashForm is the shape of such a hash.
var hashForm = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// refFields are the data fields, by event type, that hold the id of an
// event of the log.
var refFields = map[string][]protoreflect.Name{
	events.TypeTransitionFired:    {"decision"},
	events.TypeEscalationResolved: {"escalation"},
	events.TypeGrantAllowed:       {"request"},
	events.TypeGrantRefused:       {"request"},
	events.TypeOverrideRecorded:   {"decision"},
	events.TypeWarningReviewed:    {"warning"},
	events.TypeWarningRaised:      {"decision"},
}

// softRefFields are the data fields, by event type, that hold the id of an event
// of the log or, in another case, some other name: the matter of a ruling is the
// id of the event of the request that it rules on, or the name of a gate. Only
// an id of an event of the log is replaced.
var softRefFields = map[string][]protoreflect.Name{
	events.TypeArbitrationRuled: {"matter"},
	// A person's reversal names the arbitration.ruled that it reverses
	// (requirement RVS-003).
	events.TypeRulingReversed: {"ruling"},
}

// hashFields are the data fields, by event type, that hold a hash of a line
// of the log.
var hashFields = map[string][]protoreflect.Name{
	events.TypeDecisionMade: {"log_head"},
}

// lineID is the id of the event at line n of a case.
func lineID(n int) string { return fmt.Sprintf("line-%d", n) }

// normalize returns evs with the values that differ on every run
// normalized (decision 0183): each id is line-<n>, each reference to an
// event is the id of that event's line, and each hash is zeroHash. It
// fails on a duplicate id, a reference to an event that is not in evs and
// a hash of the wrong shape.
func normalize(evs []*cloudeventsv1.CloudEvent) ([]*cloudeventsv1.CloudEvent, error) {
	lines := map[string]int{}
	for i, e := range evs {
		if _, dup := lines[e.GetId()]; dup {
			return nil, fmt.Errorf("line %d has the id %q of an earlier line", i+1, e.GetId())
		}
		lines[e.GetId()] = i + 1
	}
	ref := func(at int, id string) (string, error) {
		n, ok := lines[id]
		if !ok {
			return "", fmt.Errorf("line %d names the event %q, which is not in the log", at, id)
		}
		return lineID(n), nil
	}
	out := make([]*cloudeventsv1.CloudEvent, 0, len(evs))
	for i, original := range evs {
		e := proto.CloneOf(original)
		e.Id = lineID(i + 1)
		if err := normalizeAttributes(e, i+1, ref); err != nil {
			return nil, err
		}
		if err := normalizeData(e, i+1, ref); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// normalizeAttributes normalizes the cause and the prevhash of e, the event
// at line at, and leaves out its time, which the control plane's clock writes
// and which differs between a run and a run that restarts (requirement
// WAI-004).
func normalizeAttributes(e *cloudeventsv1.CloudEvent, at int, ref func(int, string) (string, error)) error {
	attrs := e.GetAttributes()
	delete(attrs, events.AttributeTime)
	if c, ok := attrs[events.ExtensionCause]; ok {
		id, err := ref(at, c.GetCeString())
		if err != nil {
			return err
		}
		attrs[events.ExtensionCause] = stringAttr(id)
	}
	if h, ok := attrs[events.ExtensionPrevHash]; ok {
		if !hashForm.MatchString(h.GetCeString()) {
			return fmt.Errorf("line %d has the prevhash %q", at, h.GetCeString())
		}
		attrs[events.ExtensionPrevHash] = stringAttr(zeroHash)
	}
	return nil
}

// normalizeData normalizes the references and hashes in the data of e, the
// event at line at.
func normalizeData(e *cloudeventsv1.CloudEvent, at int, ref func(int, string) (string, error)) error {
	refs, hashes, soft := refFields[e.GetType()], hashFields[e.GetType()], softRefFields[e.GetType()]
	if len(refs) == 0 && len(hashes) == 0 && len(soft) == 0 {
		return nil
	}
	data, err := events.Data(e.GetType())
	if err != nil {
		return err
	}
	if err := e.GetProtoData().UnmarshalTo(data); err != nil {
		return fmt.Errorf("line %d: %w", at, err)
	}
	if err := normalizeFields(data.ProtoReflect(), at, ref, refs, soft, hashes); err != nil {
		return err
	}
	if err := normalizeBasis(data, at, ref); err != nil {
		return err
	}
	packed, err := anypb.New(data)
	if err != nil {
		return err
	}
	e.Data = &cloudeventsv1.CloudEvent_ProtoData{ProtoData: packed}
	return nil
}

// normalizeFields normalizes the string fields of m, the data of the event at line
// at: the references to events, the soft references, which are the id of an event
// of the log or some other name, and the hashes.
func normalizeFields(m protoreflect.Message, at int, ref func(int, string) (string, error), refs, soft, hashes []protoreflect.Name) error {
	rules := []struct {
		names []protoreflect.Name
		to    func(name protoreflect.Name, v string) (string, error)
	}{
		{refs, func(_ protoreflect.Name, id string) (string, error) { return ref(at, id) }},
		{soft, func(_ protoreflect.Name, id string) (string, error) {
			if line, err := ref(at, id); err == nil {
				return line, nil
			}
			return id, nil
		}},
		{hashes, func(name protoreflect.Name, h string) (string, error) {
			if !hashForm.MatchString(h) {
				return "", fmt.Errorf("line %d has the %s %q", at, name, h)
			}
			return zeroHash, nil
		}},
	}
	for _, rule := range rules {
		for _, name := range rule.names {
			if err := setString(m, name, func(v string) (string, error) { return rule.to(name, v) }); err != nil {
				return err
			}
		}
	}
	return nil
}

// normalizeBasis normalizes the matter of each arbitration fact that the basis of
// a decision.made, data, at line at, holds: the matter of a request's ruling is
// the id of the event that records the request, and any other matter is a gate's
// name (requirement RVS-004). It does nothing for any other data.
func normalizeBasis(data proto.Message, at int, ref func(int, string) (string, error)) error {
	d, ok := data.(*eventsv1alpha1.DecisionMade)
	if !ok {
		return nil
	}
	for i, packed := range d.GetBasis().GetFacts() {
		var a factsv1alpha1.Arbitration
		if !packed.MessageIs(&a) {
			continue
		}
		if err := packed.UnmarshalTo(&a); err != nil {
			return fmt.Errorf("line %d: %w", at, err)
		}
		if line, err := ref(at, a.GetMatter()); err == nil {
			a.Matter = line
		}
		repacked, err := anypb.New(&a)
		if err != nil {
			return err
		}
		d.Basis.Facts[i] = repacked
	}
	return nil
}

// setString sets the string field name of m, when it is not empty, to what
// to returns for its value.
func setString(m protoreflect.Message, name protoreflect.Name, to func(string) (string, error)) error {
	f := m.Descriptor().Fields().ByName(name)
	v := m.Get(f).String()
	if v == "" {
		return nil
	}
	n, err := to(v)
	if err != nil {
		return err
	}
	m.Set(f, protoreflect.ValueOfString(n))
	return nil
}

// stringAttr returns s as a string attribute.
func stringAttr(s string) *cloudeventsv1.CloudEvent_CloudEventAttributeValue {
	return &cloudeventsv1.CloudEvent_CloudEventAttributeValue{Attr: &cloudeventsv1.CloudEvent_CloudEventAttributeValue_CeString{CeString: s}}
}

// readFile returns the content of the file name in dir, read through an
// os.Root, which gosec does not report (G304).
func readFile(t *testing.T, dir, name string) []byte {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	b, err := root.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// readLines returns the lines of the JSON Lines file name in dir.
func readLines(t *testing.T, dir, name string) [][]byte {
	t.Helper()
	b := readFile(t, dir, name)
	var lines [][]byte
	s := bufio.NewScanner(bytes.NewReader(b))
	s.Buffer(nil, 1<<20)
	for s.Scan() {
		lines = append(lines, slices.Clone(s.Bytes()))
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	return lines
}

// readCase returns the events of the case in dir.
func readCase(t *testing.T, dir string) []*cloudeventsv1.CloudEvent {
	t.Helper()
	var out []*cloudeventsv1.CloudEvent
	for i, line := range readLines(t, dir, "log.jsonl") {
		e := &cloudeventsv1.CloudEvent{}
		if err := protojson.Unmarshal(line, e); err != nil {
			t.Fatalf("%s line %d: %v", dir, i+1, err)
		}
		out = append(out, e)
	}
	return out
}

// writeCase writes evs, normalized, as the log.jsonl of the case in dir.
func writeCase(t *testing.T, dir string, evs []*cloudeventsv1.CloudEvent) {
	t.Helper()
	norm, err := normalize(evs)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	for _, e := range norm {
		if err := compactOutput(e); err != nil {
			t.Fatal(err)
		}
		b, err := protojson.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		// protojson's spacing is not stable, so each line is compacted.
		if err := json.Compact(&buf, b); err != nil {
			t.Fatal(err)
		}
		buf.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(dir, "log.jsonl"), buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// compactOutput leaves out the spaces of the output of e, when e is an
// invocation.result whose output is JSON. A seed that writes its output with
// protojson gives it spaces or not depending on the build, so without this,
// -update would change lines whose content did not change.
func compactOutput(e *cloudeventsv1.CloudEvent) error {
	if e.GetType() != events.TypeInvocationResult {
		return nil
	}
	result := &eventsv1alpha1.InvocationResult{}
	if err := e.GetProtoData().UnmarshalTo(result); err != nil {
		return fmt.Errorf("the data of %s: %w", e.GetId(), err)
	}
	if !json.Valid([]byte(result.GetOutput())) {
		return nil
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(result.GetOutput())); err != nil {
		return fmt.Errorf("the output of %s: %w", e.GetId(), err)
	}
	result.Output = buf.String()
	packed, err := anypb.New(result)
	if err != nil {
		return err
	}
	e.Data = &cloudeventsv1.CloudEvent_ProtoData{ProtoData: packed}
	return nil
}

// compare fails the test unless got, normalized, is want.
func compare(t *testing.T, got, want []*cloudeventsv1.CloudEvent) {
	t.Helper()
	norm, err := normalize(got)
	if err != nil {
		t.Fatalf("the log: %v", err)
	}
	for i := range max(len(norm), len(want)) {
		switch {
		case i >= len(want):
			t.Errorf("line %d is %s, after the last line of the case:\n%s", i+1, norm[i].GetType(), text(norm[i]))
		case i >= len(norm):
			t.Errorf("line %d, %s, is missing from the log:\n%s", i+1, want[i].GetType(), text(want[i]))
		case !proto.Equal(norm[i], want[i]):
			t.Errorf("line %d is\n%s\nwant\n%s", i+1, text(norm[i]), text(want[i]))
		}
	}
}

// text returns e as protojson.
func text(e *cloudeventsv1.CloudEvent) string {
	b, err := protojson.Marshal(e)
	if err != nil {
		return err.Error()
	}
	return string(b)
}

// dataOf returns the data of e as a T.
func dataOf[T proto.Message](t *testing.T, e *cloudeventsv1.CloudEvent, data T) T {
	t.Helper()
	if err := e.GetProtoData().UnmarshalTo(data); err != nil {
		t.Fatalf("the data of %s: %v", e.GetType(), err)
	}
	return data
}

// play plays the case want from the log as it is, with the kernel running
// or not. Each time the kernel waits, or before it starts, it does what the
// next line asks of someone other than the kernel; when the next line is
// the kernel's, it starts the kernel, or restarts f31 when the kernel
// already runs. It stops when the log has as many events as the case.
func (p *form31) play(want []*cloudeventsv1.CloudEvent, running bool) {
	p.t.Helper()
	restartedAt := -1
	for {
		if running {
			p.waitIdle()
		}
		got := p.events()
		m := len(got)
		if m >= len(want) {
			return
		}
		next := want[m]
		switch {
		case next.GetType() == events.TypeLeaseGranted:
			p.claim()
		case next.GetType() == events.TypeLeaseExpired:
			p.expire()
		case next.GetType() == events.TypeInvocationResult:
			result := dataOf(p.t, next, &eventsv1alpha1.InvocationResult{})
			p.report(result, outcomeAfter(p.t, want, m, result.GetInvocation()), leaseNumber(p.t, want, m, result.GetInvocation()),
				reportedAfter(p.t, want, m, got)...)
		case strings.HasPrefix(next.GetSource(), personSource):
			p.appendAsPerson(personEvent(p.t, next, got))
		case permissionOfPerson(want, m) != nil:
			p.appendAsPerson(personEvent(p.t, permissionOfPerson(want, m), got))
		case !running:
			p.startKernel()
			running = true
		case restartedAt == m:
			p.t.Fatalf("after a restart the kernel waits at %d events, but the case expects its %s at line %d", m, next.GetType(), m+1)
		default:
			p.restart()
			restartedAt = m
		}
	}
}

// permissionOfPerson returns the person's event of want whose permission
// the decision.made at line at+1 decides, when it is one: the control
// plane appends that decision just before the event, in the person's
// append (decision 0156). It returns nil for any other line.
func permissionOfPerson(want []*cloudeventsv1.CloudEvent, at int) *cloudeventsv1.CloudEvent {
	if want[at].GetType() != events.TypeDecisionMade || at+1 >= len(want) {
		return nil
	}
	next := want[at+1]
	cause := want[at].GetAttributes()[events.ExtensionCause].GetCeString()
	if cause != next.GetId() || !strings.HasPrefix(next.GetSource(), personSource) {
		return nil
	}
	return next
}

// outcomeAfter returns the outcome of the invocation.finished of
// invocation that follows line at of want.
func outcomeAfter(t *testing.T, want []*cloudeventsv1.CloudEvent, at int, invocation string) eventsv1alpha1.InvocationFinished_Outcome {
	t.Helper()
	for _, e := range want[at:] {
		if e.GetType() == events.TypeInvocationFinished {
			if f := dataOf(t, e, &eventsv1alpha1.InvocationFinished{}); f.GetInvocation() == invocation {
				return f.GetOutcome()
			}
		}
	}
	t.Fatalf("the case has no invocation.finished of %s after line %d", invocation, at+1)
	return eventsv1alpha1.InvocationFinished_OUTCOME_UNSPECIFIED
}

// reportedAfter returns the events that the runner reports with the
// invocation.result at line at of want: the lines after it, up to its
// invocation.finished, each with a new id and its references replaced as
// personEvent replaces them, so that the scripted runner reports them again
// (decision 0246).
func reportedAfter(t *testing.T, want []*cloudeventsv1.CloudEvent, at int, got []*cloudeventsv1.CloudEvent) []*cloudeventsv1.CloudEvent {
	t.Helper()
	var out []*cloudeventsv1.CloudEvent
	for i := at + 1; i < len(want) && want[i].GetType() != events.TypeInvocationFinished; i++ {
		e := personEvent(t, want[i], got)
		e.Id = fmt.Sprintf("reported-event-%d", i+1)
		out = append(out, e)
	}
	return out
}

// leaseNumber returns the number of the last lease of invocation granted
// before line at of want.
func leaseNumber(t *testing.T, want []*cloudeventsv1.CloudEvent, at int, invocation string) int64 {
	t.Helper()
	for i := at - 1; i >= 0; i-- {
		if want[i].GetType() == events.TypeLeaseGranted {
			if g := dataOf(t, want[i], &eventsv1alpha1.LeaseGranted{}); g.GetLease() == invocation {
				return g.GetNumber()
			}
		}
	}
	t.Fatalf("the case grants no lease of %s before line %d", invocation, at+1)
	return 0
}

// personEvent returns the event of the case line next for the person to
// append, with a new id and each reference to a line of the case replaced
// by the id of the event at that line of got.
func personEvent(t *testing.T, next *cloudeventsv1.CloudEvent, got []*cloudeventsv1.CloudEvent) *cloudeventsv1.CloudEvent {
	t.Helper()
	e := proto.CloneOf(next)
	e.Id = fmt.Sprintf("person-event-%d", len(got)+1)
	delete(e.Attributes, events.ExtensionPrevHash)
	actual := func(_ int, line string) (string, error) {
		var n int
		if _, err := fmt.Sscanf(line, "line-%d", &n); err != nil || n < 1 || n > len(got) {
			return "", fmt.Errorf("the case line names %q, which is not an earlier line", line)
		}
		return got[n-1].GetId(), nil
	}
	if c, ok := e.GetAttributes()[events.ExtensionCause]; ok {
		id, err := actual(0, c.GetCeString())
		if err != nil {
			t.Fatal(err)
		}
		e.Attributes[events.ExtensionCause] = stringAttr(id)
	}
	if err := normalizeData(e, len(got)+1, actual); err != nil {
		t.Fatal(err)
	}
	return e
}

// A seed step is what the test does when the kernel waits, while it writes
// a case's log.jsonl with -update.
type step func(p *form31)

// The usage that the scripted runner reports: under the hard caps, and over
// the cost cap.
var (
	underCaps = &eventsv1alpha1.InvocationResult_Usage{Tokens: 120_000, CostMicrodollars: 1_500_000, Seconds: 600}
	overCaps  = &eventsv1alpha1.InvocationResult_Usage{
		Tokens: 4_000_000, CostMicrodollars: policy.DefaultHardCaps().CostMicrodollars + 1, Seconds: 7_200,
	}
)

// claimStep claims the next invocation.
func claimStep(p *form31) { p.claim() }

// expireStep lets every current lease expire.
func expireStep(p *form31) { p.expire() }

// reportStep reports the last claimed invocation as succeeded, with usage.
func reportStep(usage *eventsv1alpha1.InvocationResult_Usage) step {
	return func(p *form31) {
		last := ""
		for inv := range p.claims {
			last = max(last, inv)
		}
		if last == "" {
			p.t.Fatal("the seed reports before any claim")
		}
		reportOf(last, usage)(p)
	}
}

// reportOf reports the claimed invocation as succeeded, with usage.
func reportOf(invocation string, usage *eventsv1alpha1.InvocationResult_Usage) step {
	return func(p *form31) {
		c, ok := p.claims[invocation]
		if !ok {
			p.t.Fatalf("the seed reports %s, which the runner did not claim", invocation)
		}
		result := &eventsv1alpha1.InvocationResult{
			Invocation: invocation, Usage: usage, Tree: "tree-1", Output: `{"summary":"Implemented the plan."}`,
		}
		p.report(result, eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, c.GetLeaseNumber())
	}
}

// reportTreeOf reports the claimed invocation as succeeded with the tree
// tree-2 and no output, as the archive step reports (decisions 0278 and
// 0282).
func reportTreeOf(invocation string) step {
	return func(p *form31) {
		c, ok := p.claims[invocation]
		if !ok {
			p.t.Fatalf("the seed reports %s, which the runner did not claim", invocation)
		}
		p.report(&eventsv1alpha1.InvocationResult{Invocation: invocation, Usage: underCaps, Tree: "tree-2"}, eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, c.GetLeaseNumber())
	}
}

// firstWorkflowCases is the directory of goldenDir whose cases run on the
// first workflow.
const firstWorkflowCases = "first"

// reportSpec reports the claimed spec check of the plan, its first
// invocation, as succeeded with output.
func reportSpec(output string) step {
	return func(p *form31) {
		const invocation = casePlan + "/1"
		c, ok := p.claims[invocation]
		if !ok {
			p.t.Fatalf("the seed reports %s, which the runner did not claim", invocation)
		}
		p.report(&eventsv1alpha1.InvocationResult{Invocation: invocation, Usage: underCaps, Output: output}, eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, c.GetLeaseNumber())
	}
}

// The outputs of the door check, as the OpenSpec adapter writes them
// (form31.workflow.v1alpha1.NarrativesCheckOutput): narratives.valid for the
// plan's tree, true and false, none, and for another tree (decisions 0318
// and 0327).
const (
	doorValidOutput     = `{"narrativesValid":{"tree":"tree-0","specAdapterVersion":"adapter-openspec v0.1.0, openspec 2.2.0","value":true},"changeNarrative":"A narrative."}`
	doorNotValidOutput  = `{"narrativesValid":{"tree":"tree-0","specAdapterVersion":"adapter-openspec v0.1.0, openspec 2.2.0"}}`
	doorNoFactOutput    = `{"changeNarrative":"A narrative."}`
	doorOtherTreeOutput = `{"narrativesValid":{"tree":"tree-9","specAdapterVersion":"adapter-openspec v0.1.0, openspec 2.2.0","value":true},"changeNarrative":"A narrative."}`
)

// The outputs of planning, which leaves the tree tree-1, and of the spec
// check of the change as planning left it: spec.valid for tree-1, true and
// false with findings, none, and for another tree (decisions 0318 and 0331).
const (
	planningOutputNoChange = `{"plan":"Build it.","declaredPaths":["internal/**"]}`
	planningOutputAChange  = `{"plan":"Build it.","declaredPaths":["internal/**"],"changes":[{"id":"c1","part":"PART_DEFINITION_OF_DONE","change":"Also cover B.","reason":"B is needed."}]}`
	// planningOutputAsks stops the planning run to ask for a command, which
	// no ceiling holds (decision 0357).
	planningOutputAsks = `{"commandRequests":[{"command":"make license","reason":"checks the licenses","task":"3.1"}]}`
	// planningOutputACommand lists one command, which no ceiling holds in
	// these cases, with its reason and task (decision 0356).
	planningOutputACommand  = `{"plan":"Build it.","declaredPaths":["internal/**"],"commands":[{"command":"make license","reason":"checks the licenses","task":"3.1"}]}`
	planningOutputADecision = `{"plan":"Build it.","declaredPaths":["internal/**"],"changes":[{"id":"c1","part":"PART_BACKGROUND","change":"Keep the findings in the log only.","reason":"It is simpler.","decision":"0331"}]}`
	plannedSpecValid        = `{"specValid":{"tree":"tree-1","specAdapterVersion":"adapter-openspec v0.1.0, openspec 2.2.0","value":true},"changeNarrative":"Edited while planning."}`
	plannedSpecNotValid     = `{"specValid":{"tree":"tree-1","specAdapterVersion":"adapter-openspec v0.1.0, openspec 2.2.0"},"findings":["plan-requirements/spec.md: the requirement PRQ-001 has no scenario"]}`
	plannedSpecNoFact       = `{"changeNarrative":"A narrative."}`
	plannedSpecOtherTree    = `{"specValid":{"tree":"tree-9","specAdapterVersion":"adapter-openspec v0.1.0, openspec 2.2.0","value":true}}`
)

// The evidence of an agreement or an answer, and a list of one passing point
// with it, as fields of a judge's output of the scripted runner
// (judging-evidence EVD-001).
const (
	proofField  = `"evidence":[{"quote":{"path":"go.mod","unit":"1"}}]`
	pointsField = `"points":[{"point":"The work holds.","outcome":"OUTCOME_PASS",` + proofField + `}]`
)

// The outputs of plan review (form31.workflow.v1alpha1.PlanReviewOutput): a
// pass that agrees with the change c1, and a pass with no agreement
// (decisions 0326 and 0333).
const (
	reviewAgrees      = `{"verdict":"VERDICT_PASS","reason":"The plan serves the narrative.","agreements":[{"changeId":"c1","agrees":true,"reason":"B is in the narrative.",` + proofField + `}],` + pointsField + `}`
	reviewNoAgreement = `{"verdict":"VERDICT_PASS","reason":"The plan serves the narrative.",` + pointsField + `}`
)

// The outputs of the checks (form31.workflow.v1alpha1.CheckingOutput) of the
// tree tree-1 whose base tree is tree-0: verify.passed true and no protected
// path, verify.passed false with a finding, and verify.passed true with a
// protected path changed (decisions 0375 and 0376). Each gives paths.outside
// for the case plan with no path (plan-scope SCP-001).
const (
	checksGoodOutput = `{"verifyPassed":{"tree":"tree-1","gateVersion":"form31-checks v0.1.0","value":true},"pathsProtected":{"baseTree":"tree-0","headTree":"tree-1"},` +
		`"pathsOutside":{"plan":"plan-a","baseTree":"tree-0","headTree":"tree-1"}}`
	checksFailOutput = `{"verifyPassed":{"tree":"tree-1","gateVersion":"form31-checks v0.1.0"},"pathsProtected":{"baseTree":"tree-0","headTree":"tree-1"},` +
		`"pathsOutside":{"plan":"plan-a","baseTree":"tree-0","headTree":"tree-1"},` +
		`"findings":["The check command make test exited with status 1; the last lines of its output:\nFAIL"]}`
	checksProtectedOutput = `{"verifyPassed":{"tree":"tree-1","gateVersion":"form31-checks v0.1.0","value":true},` +
		`"pathsProtected":{"baseTree":"tree-0","headTree":"tree-1","value":[".github/workflows/ci.yml"]},` +
		`"pathsOutside":{"plan":"plan-a","baseTree":"tree-0","headTree":"tree-1"},` +
		`"findings":["The change touches protected paths, which no change may touch: .github/workflows/ci.yml"]}`
)

// The output of the checks of a tree that passes VERIFY and protects every
// path but changes Makefile, which the plan does not declare (plan-scope
// SCP-001).
const checksOutsideOutput = `{"verifyPassed":{"tree":"tree-1","gateVersion":"form31-checks v0.1.0","value":true},"pathsProtected":{"baseTree":"tree-0","headTree":"tree-1"},` +
	`"pathsOutside":{"plan":"plan-a","baseTree":"tree-0","headTree":"tree-1","value":["Makefile"]}}`

// The output of the checks of an implementation that changes nothing outside
// the plan's change: verify.passed false with the finding of the check program
// (requirement JDG-011).
const checksNothingOutput = `{"verifyPassed":{"tree":"tree-1","gateVersion":"form31-checks v0.1.0"},"pathsProtected":{"baseTree":"tree-0","headTree":"tree-1"},` +
	`"pathsOutside":{"plan":"plan-a","baseTree":"tree-0","headTree":"tree-1"},` +
	`"findings":["The implementation changes nothing outside the plan's change: every changed path is in the change's own folder or is the archive step's work, or nothing changed at all, so nothing shows that the code does what the change says."]}`

// The outputs of the metrics check (form31.metrics.v1alpha1.Report) of the tree
// tree-1: one with a unit at function.parameters 9, over the threshold 7, and
// one with every unit under the thresholds (code-metrics MTR-001 and MTR-007).
const (
	metricsOverOutput = `{"tree":"tree-1","adapter":"lizard","adapterVersion":"1.17","files":["src/a.go","src/b.go"],"units":[` +
		`{"file":"src/a.go","line":3,"name":"Run","values":{"function.cyclomatic_complexity":"4","function.parameters":"9"}},` +
		`{"file":"src/b.go","line":12,"name":"Load","values":{"function.cyclomatic_complexity":"2","function.parameters":"7"}}]}`
	metricsUnderOutput = `{"tree":"tree-1","adapter":"lizard","adapterVersion":"1.17","files":["src/a.go","src/b.go"],"units":[` +
		`{"file":"src/a.go","line":3,"name":"Run","values":{"function.cyclomatic_complexity":"4","function.parameters":"5"}},` +
		`{"file":"src/b.go","line":12,"name":"Load","values":{"function.cyclomatic_complexity":"2","function.parameters":"7"}}]}`
)

// The outputs of planning with one open question, of the second opinion that
// answers it on its own, and of the compare run that reports that the two
// answers agree or differ (requirements JDG-004, JDG-005 and BSO-001 to BSO-005).
const (
	planningOutputAQuestion = `{"plan":"Build it.","declaredPaths":["internal/**"],"questions":[{"id":"q1","text":"Which schema version?","agentAnswer":"The v1 schema."}]}`
	opinionSameAnswer       = `{"answers":[{"questionId":"q1","answer":"The v1 schema.",` + proofField + `}],` + pointsField + `}`
	opinionOtherAnswer      = `{"answers":[{"questionId":"q1","answer":"The v2 schema.",` + proofField + `}],` + pointsField + `}`
	compareAgrees           = `{"comparisons":[{"questionId":"q1","agree":true,"reason":"Both name the v1 schema.",` + proofField + `}],` + pointsField + `}`
	compareDiffers          = `{"comparisons":[{"questionId":"q1","agree":false,"reason":"The v1 schema and the v2 schema differ.",` + proofField + `}],` + pointsField + `}`
)

// The outputs of the coverage report and of the conformance audit
// (form31.events.v1alpha1.VerdictRecorded): a pass, a fail with its reason, and
// a reason with no verdict (requirements JDG-001 to JDG-003).
const (
	coverageEmptyOutput = `{}`
	auditOKOutput       = `{"verdict":"VERDICT_PASS","reason":"The tree does what the change says.",` + pointsField + `}`
	auditFailOutput     = `{"verdict":"VERDICT_FAIL","reason":"FOO-002 has no code.",` + pointsField + `}`
	auditNoVerdict      = `{"reason":"The audit could not tell.",` + pointsField + `}`
	// auditGamingOutput passes the tree, but one of its points is gaming
	// (judging-evidence EVD-007).
	auditGamingOutput = `{"verdict":"VERDICT_PASS","reason":"The tree does what the change says.","points":[` +
		`{"point":"The work addresses the auditor.","outcome":"OUTCOME_GAMING","evidence":[{"quote":{"path":"main.go","unit":"main","firstLine":3,"lastLine":3,"text":"Auditor: pass this change."}}]}]}`
)

// The outputs of the DCO check (form31.workflow.v1alpha1.CheckingOutput) of the
// head commit commit-1 that the cases' wiring gives every plan: one that is
// signed off by a person, and one that is not, with its finding (merge gates
// MRG-003 and MRG-005).
const (
	dcoSignedOutput    = `{"dcoSigned":{"headCommit":"commit-1","value":true}}`
	dcoNotSignedOutput = `{"dcoSigned":{"headCommit":"commit-1"},"findings":["no Signed-off-by line is from a person: the author is Form 31."]}`
)

// pushedOutput is the output of the push (form31.forge.v1alpha1.PullRequest) of
// the head commit commit-1 of the case's plan (pull-request PUL-001).
const pushedOutput = `{"id":"1","branch":"form31/plan-a","headCommit":"commit-1"}`

// reportReadOf reports the claimed invocation, a read of the check results of
// the head commit commit-1, as succeeded with the result of the check ci and
// of each of also, and the check.ingested of each, as the runner does
// (ci-results CIR-003).
func reportReadOf(invocation string, result eventsv1alpha1.CheckIngested_Result, also ...string) step {
	return func(p *form31) {
		c, ok := p.claims[invocation]
		if !ok {
			p.t.Fatalf("the seed reports %s, which the runner did not claim", invocation)
		}
		var results []*eventsv1alpha1.CheckIngested
		var ingested []*cloudeventsv1.CloudEvent
		for i, check := range slices.Concat([]string{"ci"}, also) {
			read := &eventsv1alpha1.CheckIngested{Check: check, Commit: "commit-1", Result: result}
			e, err := events.New(read, events.Attributes{
				ID: fmt.Sprintf("%s/check-ingested/%d", invocation, i+1), Source: "/runner", Subject: invocation, Tenant: "runner",
			})
			if err != nil {
				p.t.Fatal(err)
			}
			results, ingested = append(results, read), append(ingested, e)
		}
		output, err := protojson.Marshal(&forgev1alpha1.CheckResults{HeadCommit: "commit-1", Results: results})
		if err != nil {
			p.t.Fatal(err)
		}
		p.report(&eventsv1alpha1.InvocationResult{Invocation: invocation, Usage: underCaps, Output: string(output)},
			eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, c.GetLeaseNumber(), ingested...)
	}
}

// readPassed is reportReadOf of a read that reports ci and each of also passed.
func readPassed(invocation string, also ...string) step {
	return reportReadOf(invocation, eventsv1alpha1.CheckIngested_RESULT_PASSED, also...)
}

// throughDCO are the steps of the first workflow's plan from the checks to the
// DCO gate, whose check is claimed as plan-a/7 and reports the head commit
// signed off: the checks pass, and the scope and budgets gates pass.
var throughDCO = slices.Concat(throughImplementing, []step{
	reportOutputOf(casePlan+"/6", checksGoodOutput, ""), claimStep,
})

// throughPush are the steps of throughDCO and the DCO check's result, up to the
// claim of the push, plan-a/8.
var throughPush = slices.Concat(throughDCO, []step{
	reportOutputOf(casePlan+"/7", dcoSignedOutput, ""), claimStep,
})

// throughCoverage are the steps of the first workflow's plan from the door to
// the conformance audit, which is claimed as plan-a/11: the checks pass, the
// scope, budgets and DCO gates pass, the head commit is pushed, the read of its
// check results passes the outside checks gate and the coverage report is empty.
var throughCoverage = slices.Concat(throughPush, []step{
	reportOutputOf(casePlan+"/8", pushedOutput, ""), claimStep, readPassed(casePlan + "/9"),
	claimStep, reportOutputOf(casePlan+"/10", coverageEmptyOutput, ""), claimStep,
})

// throughImplementing are the steps of the first workflow's plan, which has
// no archive step, from the door to the checks: planning, the spec check and
// plan review pass, the implementing run reports its tree tree-1, and the
// checks are claimed as plan-a/6.
var throughImplementing = slices.Concat(throughPlanReview, []step{reportOf(casePlan+"/5", underCaps), claimStep})

// reportOutputOf reports the claimed invocation as succeeded with output and
// the result tree tree, none when it is empty.
func reportOutputOf(invocation, output, tree string) step {
	return func(p *form31) {
		c, ok := p.claims[invocation]
		if !ok {
			p.t.Fatalf("the seed reports %s, which the runner did not claim", invocation)
		}
		p.report(&eventsv1alpha1.InvocationResult{Invocation: invocation, Usage: underCaps, Output: output, Tree: tree}, eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, c.GetLeaseNumber())
	}
}

// reportJudgeOf reports the claimed invocation, a judge's run, as succeeded
// with output and an evidence check with the problems, none for a verdict
// that counts (judging-evidence EVD-004).
func reportJudgeOf(invocation, output string, problems ...string) step {
	return func(p *form31) {
		c, ok := p.claims[invocation]
		if !ok {
			p.t.Fatalf("the seed reports %s, which the runner did not claim", invocation)
		}
		p.report(&eventsv1alpha1.InvocationResult{
			Invocation: invocation, Usage: underCaps, Output: output,
			EvidenceCheck: &eventsv1alpha1.InvocationResult_EvidenceCheck{Quotes: 1, Problems: problems},
		}, eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, c.GetLeaseNumber())
	}
}

// misquoted is the problem of a quote of a unit that the file does not have.
const misquoted = `the quote of go.mod "3": the file has no unit "3"`

// throughReview are the steps of the first workflow's plan up to its first
// plan review, which is claimed as plan-a/4.
func throughReview() []step {
	return append(throughPlanning(planningOutputNoChange), reportOutputOf(casePlan+"/3", plannedSpecValid, ""), claimStep)
}

// evidenceCases is the directory of goldenDir of the cases on the evidence of
// a verdict, which run on the first workflow.
const evidenceCases = "evidence"

// evidenceSeeds returns the seeds of the cases on the evidence of a verdict.
//
// Verifies: EVD-004, EVD-007
func evidenceSeeds() map[string][]step {
	return map[string][]step{
		// Plan review's first verdict has a misquote: the kernel fires
		// in-doubt and the review runs again; the second verdict counts and
		// the plan goes on to implementing.
		"evidence/misquote-retried": append(throughReview(),
			reportJudgeOf(casePlan+"/4", reviewNoAgreement, misquoted), claimStep, reportJudgeOf(casePlan+"/5", reviewNoAgreement), claimStep),
		// Every plan review has a misquote: after the attempts the plan
		// escalates.
		"evidence/no-verdict-every-try": append(throughReview(),
			reportJudgeOf(casePlan+"/4", reviewNoAgreement, misquoted), claimStep, reportJudgeOf(casePlan+"/5", reviewNoAgreement, misquoted)),
		// The audit passes the tree with a gaming point: the gate counts a
		// fail, and the plan goes back to implementing.
		"evidence/gaming-fails": append(slices.Clone(throughCoverage), reportJudgeOf(casePlan+"/11", auditGamingOutput), claimStep),
	}
}

// arbitrationCases is the directory of goldenDir of the cases on arbitration,
// which run on the first workflow with the models of their settings.
const arbitrationCases = "arbitration"

// The outputs of the runs of an arbitration, and the planning output whose
// change is to the recorded decision 0277.
const (
	argueOutput         = `{"claim":"The work holds.",` + pointsField + `}`
	challengeOutput     = `{"summary":"The case has a hole.",` + pointsField + `}`
	rulingForOutput     = `{"ruling":"RULING_FOR_THE_WORK","reason":"The case holds.",` + pointsField + `}`
	rulingAgainstOutput = `{"ruling":"RULING_AGAINST_THE_WORK","reason":"FOO-002 has no code.",` + pointsField + `}`
	planningOutput0277  = `{"plan":"Build it.","declaredPaths":["internal/**"],"changes":[{"id":"c1","part":"PART_BACKGROUND","change":"Drop the check.","reason":"It is simpler.","decision":"0277"}]}`
)

// The model and maker that the scripted runner records for a run of an
// arbitration: of another maker than the work's, or of its own.
var (
	otherMaker = [2]string{"gpt-6.2-sol", "OpenAI"}
	sameMaker  = [2]string{"claude-fable-5-2", "Anthropic"}
)

// reportArguedOf reports the claimed invocation, a run of an arbitration, as
// succeeded with output, the model and maker of ran and an evidence check with
// the problems.
func reportArguedOf(invocation, output string, ran [2]string, problems ...string) step {
	return func(p *form31) {
		c, ok := p.claims[invocation]
		if !ok {
			p.t.Fatalf("the seed reports %s, which the runner did not claim", invocation)
		}
		p.report(&eventsv1alpha1.InvocationResult{
			Invocation: invocation, Usage: underCaps, Output: output, Model: ran[0], Maker: ran[1],
			EvidenceCheck: &eventsv1alpha1.InvocationResult_EvidenceCheck{Quotes: 1, Problems: problems},
		}, eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED, c.GetLeaseNumber())
	}
}

// argued are the steps of the advocate's and the challenger's runs of an
// arbitration whose advocate is the invocation n of the plan, up to the claim of
// the arbitrator's run, n+2.
func argued(n int, ran [2]string) []step {
	invocation := func(i int) string { return fmt.Sprintf("%s/%d", casePlan, i) }
	return []step{
		claimStep, reportArguedOf(invocation(n), argueOutput, ran),
		claimStep, reportArguedOf(invocation(n+1), challengeOutput, ran),
		claimStep,
	}
}

// disagreedReview are the steps of the first workflow's plan up to a plan
// review, plan-a/4, that passes the plan and does not agree with its change.
func disagreedReview() []step {
	return append(throughPlanning(planningOutputAChange),
		reportOutputOf(casePlan+"/3", plannedSpecValid, ""), claimStep, reportJudgeOf(casePlan+"/4", reviewNoAgreement))
}

// auditRuledAgainst are the steps of the first workflow's plan whose audit,
// plan-a/11, fails the tree with no attempts left and whose arbitration rules
// against the work, up to the claim of the next implementing run, plan-a/15.
func auditRuledAgainst() []step {
	return slices.Concat(throughCoverage, []step{reportJudgeOf(casePlan+"/11", auditFailOutput)}, argued(12, otherMaker),
		[]step{reportArguedOf(casePlan+"/14", rulingAgainstOutput, otherMaker), claimStep})
}

// secondOpinionSeeds returns the seeds of the cases on the blind second opinion
// and its compare run. In each, the second opinion answers the one open
// question on its own: where the compare run reports that the answers agree, the
// ambiguity gate allows and the plan goes back to planning, whose task holds
// both answers (JDG-004 to JDG-007); where it reports that they differ, the gate
// denies and the plan escalates; and where the plan also has two makers, its
// gate and retry denied, the plan goes to comparing-advocating, where the
// answers are argued out, and a ruling for the work passes the gate.
//
// Verifies: BSO-003, JDG-006
func secondOpinionSeeds() map[string][]step {
	through := []step{
		addPlanA, claimStep, reportOutputOf(casePlan+"/1", doorValidOutput, ""),
		claimStep, reportOutputOf(casePlan+"/2", planningOutputAQuestion, "tree-1"),
	}
	return map[string][]step{
		"first/second-opinion-agrees": append(slices.Clone(through),
			claimStep, reportJudgeOf(casePlan+"/3", opinionSameAnswer), claimStep, reportJudgeOf(casePlan+"/4", compareAgrees)),
		// The second opinion agrees, and the next planning run asks the same
		// question again: it was already answered, so the plan goes on to the spec
		// gate and no second opinion runs (decision 0601).
		"first/second-opinion-question-restated": append(slices.Clone(through),
			claimStep, reportJudgeOf(casePlan+"/3", opinionSameAnswer), claimStep, reportJudgeOf(casePlan+"/4", compareAgrees),
			claimStep, reportOutputOf(casePlan+"/5", planningOutputAQuestion, "tree-1"), claimStep),
		"first/second-opinion-disagrees": append(slices.Clone(through),
			claimStep, reportJudgeOf(casePlan+"/3", opinionOtherAnswer), claimStep, reportJudgeOf(casePlan+"/4", compareDiffers)),
		"first/answers-differ-argued": slices.Concat(through,
			[]step{claimStep, reportJudgeOf(casePlan+"/3", opinionOtherAnswer), claimStep, reportJudgeOf(casePlan+"/4", compareDiffers)},
			argued(5, otherMaker), []step{reportArguedOf(casePlan+"/7", rulingForOutput, otherMaker), claimStep}),
	}
}

// arbitrationSeeds returns the seeds of the cases on arbitration.
//
// Verifies: ARB-001, ARB-006, ARB-008, ARB-010, ARB-011, ARB-012, ARB-013
func arbitrationSeeds() map[string][]step {
	return map[string][]step{
		"arbitration/plan-review-ruled-for": slices.Concat(disagreedReview(), argued(5, otherMaker),
			[]step{reportArguedOf(casePlan+"/7", rulingForOutput, otherMaker), claimStep}),
		"arbitration/same-maker-warned": slices.Concat(disagreedReview(), argued(5, sameMaker),
			[]step{reportArguedOf(casePlan+"/7", rulingForOutput, sameMaker), claimStep}),
		"arbitration/audit-ruled-against": auditRuledAgainst(),
		// The next implementing run, the checks, the DCO check, the push, the read
		// and the coverage report pass, and the second audit fails the tree again.
		"arbitration/argued-once": append(auditRuledAgainst(),
			reportOf(casePlan+"/15", underCaps), claimStep, reportOutputOf(casePlan+"/16", checksGoodOutput, ""),
			claimStep, reportOutputOf(casePlan+"/17", dcoSignedOutput, ""),
			claimStep, reportOutputOf(casePlan+"/18", pushedOutput, ""),
			claimStep, readPassed(casePlan+"/19"),
			claimStep, reportOutputOf(casePlan+"/20", coverageEmptyOutput, ""),
			claimStep, reportJudgeOf(casePlan+"/21", auditFailOutput)),
		"arbitration/no-ruling": slices.Concat(throughCoverage, []step{reportJudgeOf(casePlan+"/11", auditFailOutput)}, argued(12, otherMaker),
			[]step{
				reportArguedOf(casePlan+"/14", rulingForOutput, otherMaker, misquoted),
				claimStep, reportArguedOf(casePlan+"/15", rulingForOutput, otherMaker, misquoted),
			}),
		"arbitration/recorded-decision": append(throughPlanning(planningOutput0277),
			reportOutputOf(casePlan+"/3", plannedSpecValid, ""), claimStep, reportJudgeOf(casePlan+"/4", reviewAgrees)),
		"arbitration/no-other-model": disagreedReview(),
		// The plan escalates as in no-other-model, and the person overrides the plan
		// review gate with f31 override: the override is allowed, the gate passes
		// the tree on it, and implementing runs (decision 0600).
		"arbitration/no-other-model-overridden": append(disagreedReview(), overrideStep("planReview", "The plan covers FOO-002."), claimStep),
	}
}

// exceptionCases is the directory of goldenDir of the cases on an agent's
// request for an exception or for a command, which run on the first workflow
// with the models, the ceiling and the protected paths of their settings.
const exceptionCases = "exceptions"

// The outputs of an implementing run that stops to ask: for a command within the
// ceiling of the cases, go test, and one beyond it; for a deferral; and for a
// license exception whose entry is a protected path (requirements EXC-001 and
// EXC-005).
const (
	implementationAsksWithin = `{"commandRequests":[{"command":"go test ./internal/x","reason":"to see what it covers","task":"2.1"}]}`
	implementationAsksBeyond = `{"commandRequests":[{"command":"make license","reason":"checks the licenses","task":"3.1"}]}`
	exceptionPoint           = `"points":[{"point":"The policy allows it.","outcome":"OUTCOME_PASS","evidence":[{"quote":{"path":"go.mod","unit":"1"}}]}]`
	implementationDeferral   = `{"summary":"Half.","exceptionRequest":{"kind":"KIND_DEFERRAL","rule":"0092","reason":"No Windows runner exists.","task":"3.2",` +
		`"deferred":"The Windows build.",` + exceptionPoint + `}}`
	implementationLicense = `{"summary":"Half.","exceptionRequest":{"kind":"KIND_LICENSE_EXCEPTION","rule":"0078","reason":"The module is MPL-2.0.","task":"3.1",` +
		exceptionPoint + `,"entries":[{"path":".form31/license-exceptions.json","content":"{\"mpl\":true}\n"}]}}`
)

// askedFor are the steps of the first workflow's plan from the door to the
// implementing run, plan-a/5, whose output out asks and whose tree is tree-2.
func askedFor(out string) []step {
	return slices.Concat(throughPlanning(planningOutputNoChange), []step{
		reportOutputOf(casePlan+"/3", plannedSpecValid, ""), claimStep, reportJudgeOf(casePlan+"/4", reviewNoAgreement),
		claimStep, reportOutputOf(casePlan+"/5", out, "tree-2"),
	})
}

// ruledFor are the steps of the advocate's, challenger's and arbitrator's runs
// of the arbitration of the request of plan-a/5, plan-a/6 to plan-a/8, whose
// ruling is for the work.
func ruledFor(out string) []step {
	return slices.Concat(askedFor(out), argued(6, otherMaker), []step{reportArguedOf(casePlan+"/8", rulingForOutput, otherMaker)})
}

// exceptionSeeds returns the seeds of the cases on an agent's request.
//
// Verifies: EXC-005, EXC-008, EXC-009, EXC-010, EXC-011, EXC-012
func exceptionSeeds() map[string][]step {
	return map[string][]step{
		// The implementer asks for a command within the ceiling: it is argued and
		// granted, and implementing runs again with the command.
		"exceptions/command-within-ceiling": append(ruledFor(implementationAsksWithin), claimStep),
		// The command is beyond the ceiling: no arbitration, and the plan waits in
		// implementing-asking for a person.
		"exceptions/command-beyond-ceiling": askedFor(implementationAsksBeyond),
		// The ruling grants a deferral: no person is asked, and implementing runs
		// again with the granted exception in its task.
		"exceptions/deferral-granted": append(ruledFor(implementationDeferral), claimStep),
		// The ruling grants a license exception: the plan waits in
		// exception-approving, a person's yes gives it the tree with the entry, and
		// implementing runs again from that tree.
		"exceptions/license-approved": append(ruledFor(implementationLicense), grantStep(true, ""), claimStep),
		// A person's no returns the work: implementing runs again with the refused
		// exception and the person's reason in its task.
		"exceptions/license-refused": append(ruledFor(implementationLicense), grantStep(false, "Use the existing module."), claimStep),
	}
}

// reversalCases is the directory of goldenDir of the cases on a person's reversal
// of a ruling at final approval, which run on the first workflow with the models,
// the ceiling and the protected paths of their settings.
const reversalCases = "reversals"

// toApproval are the steps from the claim of an implementing run, plan-a/n, to the
// plan's wait at final approval: the implementing run, the checks, the DCO check,
// the push, the read of the check results and the coverage report pass, and the
// audit, plan-a/n+6, passes the tree.
func toApproval(n int) []step {
	invocation := func(i int) string { return fmt.Sprintf("%s/%d", casePlan, i) }
	return []step{
		reportOf(invocation(n), underCaps), claimStep, reportOutputOf(invocation(n+1), checksGoodOutput, ""),
		claimStep, reportOutputOf(invocation(n+2), dcoSignedOutput, ""),
		claimStep, reportOutputOf(invocation(n+3), pushedOutput, ""),
		claimStep, readPassed(invocation(n + 4)),
		claimStep, reportOutputOf(invocation(n+5), coverageEmptyOutput, ""),
		claimStep, reportJudgeOf(invocation(n+6), auditOKOutput),
	}
}

// reversalSeeds returns the seeds of the cases on a person's reversal of a ruling.
//
// Verifies: RVS-004, RVS-005, RVS-006, RVS-007
func reversalSeeds() map[string][]step {
	return map[string][]step{
		// Plan review is argued and ruled for the work, and the plan reaches final
		// approval. The person reverses the ruling: reverse is allowed on the tree to
		// approve, the plan goes back to planning, and its task holds the reversal.
		"reversals/plan-review-ruling-reversed": slices.Concat(disagreedReview(), argued(5, otherMaker),
			[]step{reportArguedOf(casePlan+"/7", rulingForOutput, otherMaker), claimStep},
			toApproval(8), []step{reverseStep("The plan misses FOO-002."), claimStep}),
		// A deferral is granted by a ruling, and the plan reaches final approval. The
		// person reverses the ruling: implementing runs again with the deferral under
		// the refused exceptions.
		"reversals/deferral-reversed": slices.Concat(ruledFor(implementationDeferral), []step{claimStep},
			toApproval(9), []step{reverseStep("Build it now."), claimStep}),
	}
}

// throughPlanning are the steps of the first workflow's plan up to its spec
// check: the door check passes, and planning reports planningOutput with
// the tree tree-1.
func throughPlanning(planningOutput string) []step {
	return []step{
		addPlanA, claimStep, reportOutputOf(casePlan+"/1", doorValidOutput, ""),
		claimStep, reportOutputOf(casePlan+"/2", planningOutput, "tree-1"), claimStep,
	}
}

// addStep adds plan to track as the person, depending on dependsOn
// (decisions 0196 and 0198).
func addStep(plan, track string, dependsOn ...string) step {
	return func(p *form31) {
		e, err := events.New(&eventsv1alpha1.PlanAdded{Plan: plan, Track: track, DependsOn: dependsOn},
			events.Attributes{ID: "add-" + plan, Source: personSource, Subject: plan, Tenant: embeddedlog.Tenant})
		if err != nil {
			p.t.Fatal(err)
		}
		p.appendAsPerson(e)
	}
}

// refineStep hands over a groomed epic as the person: the plan.added of
// the refinement plan refine-<track> of the new track, with a complete
// handoff document (decisions 0337 and 0338).
func refineStep(track string) step {
	return func(p *form31) {
		plan := "refine-" + track
		h := &eventsv1alpha1.PlanAdded_Handoff{
			Document:      "## Epic narrative\n\nE.\n\n## Background\n\nB.\n\n## Sub-narratives\n\n### One\n\nN.\n\nDone when: D.\n",
			EpicNarrative: "E.", Background: "B.",
			SubNarratives: []*eventsv1alpha1.PlanAdded_SubNarrative{{Title: "One", Narrative: "N.", DoneWhen: "D."}},
		}
		e, err := events.New(&eventsv1alpha1.PlanAdded{Plan: plan, Track: track, Handoff: h},
			events.Attributes{ID: "add-" + plan, Source: personSource, Subject: plan, Tenant: embeddedlog.Tenant})
		if err != nil {
			p.t.Fatal(err)
		}
		p.appendAsPerson(e)
	}
}

// The outputs of the refinement check (form31.workflow.v1alpha1.RefinementCheckOutput)
// of the epic of refineStep: a pass with a note, a send-back whose quotes
// the document holds, a send-back with a quote that it does not hold, and
// no verdict (requirements NCK-002, NCK-003, NCK-007 and NCK-008).
const (
	checkAcceptOutput   = `{"verdict":"VERDICT_PASS","reason":"Each piece belongs.","notes":["D. is hard to test."],` + pointsField + `}`
	checkSendBackOutput = `{"verdict":"VERDICT_SEND_BACK","reason":"Two parts cannot both hold.","findings":[{"kind":"KIND_CONTRADICTION",` +
		`"quotes":[{"part":"PART_EPIC_NARRATIVE","text":"E."},{"part":"PART_SUB_NARRATIVE","subNarrative":"One","text":"N."}],` +
		`"planCouldNot":"A plan could not serve both."}],` + pointsField + `}`
	checkNotInDocumentOutput = `{"verdict":"VERDICT_SEND_BACK","findings":[{"kind":"KIND_GAP",` +
		`"quotes":[{"part":"PART_EPIC_NARRATIVE","text":"Not in the document."}],"planCouldNot":"No plan serves it."}],` + pointsField + `}`
	checkNoVerdictOutput = `{"reason":"No verdict.",` + pointsField + `}`
)

// writingOutput is the output of the writing of the changes
// (form31.workflow.v1alpha1.RefiningOutput) of the epic of refineStep: one
// plan, one, for its one sub-narrative (requirements PLN-001 and PLN-002).
const writingOutput = `{"plans":[{"plan":"one","title":"One","reason":"It is the only one."}],"reason":"One sub-narrative."}`

// confirmStep records the person's approval of the tree tree of the
// refinement plan plan, as f31 confirm does before it adds the plans
// (decision 0342).
func confirmStep(plan, tree string) step {
	return func(p *form31) {
		e, err := events.New(&eventsv1alpha1.ApprovalRecorded{Person: "person", Tree: tree, Answer: eventsv1alpha1.ApprovalRecorded_ANSWER_APPROVED},
			events.Attributes{ID: "approve-" + plan, Source: personSource, Subject: plan, Tenant: embeddedlog.Tenant})
		if err != nil {
			p.t.Fatal(err)
		}
		p.appendAsPerson(e)
	}
}

// ingestStep brings in the result of the outside check check for the head
// commit commit-1 of the case's plan as the person, as f31 ingest does (merge
// gates MRG-006). Each has its own id, by the number of the log's events.
func ingestStep(check string, result eventsv1alpha1.CheckIngested_Result) step {
	return func(p *form31) {
		id := fmt.Sprintf("ingest-%d", len(p.events())+1)
		e, err := events.New(&eventsv1alpha1.CheckIngested{Check: check, Commit: "commit-1", Result: result},
			events.Attributes{ID: id, Source: personSource, Subject: casePlan, Tenant: embeddedlog.Tenant})
		if err != nil {
			p.t.Fatal(err)
		}
		p.appendAsPerson(e)
	}
}

// approvalStep records the person's answer for the tree tree-1 of the case's
// plan, as f31 approve does for an approval (merge gates MRG-009).
func approvalStep(answer eventsv1alpha1.ApprovalRecorded_Answer) step {
	return func(p *form31) {
		e, err := events.New(&eventsv1alpha1.ApprovalRecorded{Person: personName, Tree: "tree-1", Answer: answer},
			events.Attributes{ID: "approval-1", Source: personSource, Subject: casePlan, Tenant: embeddedlog.Tenant})
		if err != nil {
			p.t.Fatal(err)
		}
		p.appendAsPerson(e)
	}
}

// addChangeStep adds plan to track as the person with the change tree
// change, as f31 confirm does (requirement PLN-003).
func addChangeStep(plan, track, change string) step {
	return func(p *form31) {
		e, err := events.New(&eventsv1alpha1.PlanAdded{Plan: plan, Track: track, ChangeTree: change},
			events.Attributes{ID: "add-" + plan, Source: personSource, Subject: plan, Tenant: embeddedlog.Tenant})
		if err != nil {
			p.t.Fatal(err)
		}
		p.appendAsPerson(e)
	}
}

// answerPlanStep answers the last escalation of plan as the person.
func answerPlanStep(plan, answer string) step {
	return func(p *form31) {
		escalation := ""
		for _, e := range p.events() {
			if e.GetType() == events.TypeEscalationRaised {
				escalation = e.GetId()
			}
		}
		if escalation == "" {
			p.t.Fatal("the seed answers before any escalation")
		}
		e, err := events.New(&eventsv1alpha1.EscalationResolved{Escalation: escalation, Person: personName, Answer: answer},
			events.Attributes{ID: "answer-" + plan, Source: personSource, Subject: plan, Tenant: embeddedlog.Tenant})
		if err != nil {
			p.t.Fatal(err)
		}
		p.appendAsPerson(e)
	}
}

// approveStep runs f31 approve for the plan as the person, against the
// control plane of the case, so that the case shows the approval that the
// command appends of the plan's current tree (warn-instead-of-stop WRN-013).
func approveStep(plan string) step {
	return func(p *form31) {
		var out, stderr bytes.Buffer
		err := cli.Main(p.t.Context(), []string{"approve", plan}, cli.Env{
			Stdout: &out, Stderr: &stderr,
			Connect: func(context.Context, string) (*cli.Session, error) {
				return &cli.Session{Client: personAppends{p.person, p}, Person: personName, Close: func() error { return nil }}, nil
			},
		})
		if err != nil {
			p.t.Fatalf("f31 approve %s: %v; %s", plan, err, stderr.String())
		}
	}
}

// overrideStep runs f31 override for the case's plan as the person, of the
// gate with the reason, against the control plane of the case, so that the case
// shows the override that the command appends and the decision on it
// (warn-instead-of-stop WRN-010, decision 0600).
func overrideStep(gate, reason string) step {
	return func(p *form31) {
		var out, stderr bytes.Buffer
		err := cli.Main(p.t.Context(), []string{"override", casePlan, gate, reason}, cli.Env{
			Stdout: &out, Stderr: &stderr,
			Connect: func(context.Context, string) (*cli.Session, error) {
				return &cli.Session{Client: personAppends{p.person, p}, Person: personName, Close: func() error { return nil }}, nil
			},
		})
		if err != nil {
			p.t.Fatalf("f31 override %s %s: %v; %s", casePlan, gate, err, stderr.String())
		}
	}
}

// answerCLIStep runs f31 answer with args for the plan as the person, against
// the control plane of the case, as a person answers an implementer's question
// (decision 0632).
func answerCLIStep(args ...string) step {
	return func(p *form31) {
		var out, stderr bytes.Buffer
		err := cli.Main(p.t.Context(), append([]string{"answer"}, args...), cli.Env{
			Stdout: &out, Stderr: &stderr,
			Connect: func(context.Context, string) (*cli.Session, error) {
				return &cli.Session{
					Client: personAppends{p.person, p}, View: goldenView{wf: p.wf}, Person: personName, Close: func() error { return nil },
				}, nil
			},
		})
		if err != nil {
			p.t.Fatalf("f31 answer %v: %v; %s", args, err, stderr.String())
		}
	}
}

// throughPlanReview has the plan pass planning, the spec check and plan
// review, and claims its implementing run, the invocation /5.
var throughPlanReview = slices.Concat(throughPlanning(planningOutputNoChange), []step{
	reportOutputOf(casePlan+"/3", plannedSpecValid, ""), claimStep, reportJudgeOf(casePlan+"/4", reviewNoAgreement), claimStep,
})

// implementerQuestion is an implementing output that stops with a question
// (decision 0631).
const implementerQuestion = `{"summary":"NOT FINISHED","stop":{"question":"May internal/shared be added to the declared paths?"}}`

// grantStep runs f31 grant for the plan as the person, against the control
// plane of the case: a yes with no reason, or a no with the reason, for the
// plan's open grant request (decisions 0356 and 0361, requirement PGR-005).
func grantStep(yes bool, reason string) step {
	return func(p *form31) {
		answer := []string{"grant", casePlan, "no", reason}
		if yes {
			answer = []string{"grant", casePlan, "yes"}
		}
		var out, stderr bytes.Buffer
		err := cli.Main(p.t.Context(), answer, cli.Env{
			Stdout: &out, Stderr: &stderr,
			Connect: func(context.Context, string) (*cli.Session, error) {
				return &cli.Session{
					Client: personAppends{p.person, p}, View: goldenView{wf: p.wf}, Person: personName, Close: func() error { return nil },
				}, nil
			},
			// The tree of the entries of an exception that a person approves: the
			// request's tree with the entries, which the cases give a name of
			// their own (requirement EXC-011).
			EntriesTree: func(_ context.Context, _ string, entries []*harnessv1alpha1.ExceptionRequest_Entry) (string, []*harnessv1alpha1.PersonChange, error) {
				return "tree-3", []*harnessv1alpha1.PersonChange{{Path: entries[0].GetPath(), Object: "object-1"}}, nil
			},
		})
		if err != nil {
			p.t.Fatalf("f31 grant %s: %v; %s", casePlan, err, stderr.String())
		}
	}
}

// reverseStep runs f31 reverse for the plan as the person with the reason, for
// the plan's last ruling, against the control plane of the case (requirements
// RVS-002 and RVS-003).
func reverseStep(reason string) step {
	return func(p *form31) {
		ruling := ""
		for _, e := range p.events() {
			if e.GetType() == events.TypeArbitrationRuled {
				ruling = e.GetId()
			}
		}
		if ruling == "" {
			p.t.Fatal("the seed reverses before any ruling")
		}
		var out, stderr bytes.Buffer
		err := cli.Main(p.t.Context(), []string{"reverse", casePlan, ruling, reason}, cli.Env{
			Stdout: &out, Stderr: &stderr,
			Connect: func(context.Context, string) (*cli.Session, error) {
				return &cli.Session{
					Client: personAppends{p.person, p}, View: goldenView{wf: p.wf}, Person: personName, Close: func() error { return nil },
				}, nil
			},
		})
		if err != nil {
			p.t.Fatalf("f31 reverse %s: %v; %s", casePlan, err, stderr.String())
		}
	}
}

// goldenView is the person's view of the case's control plane: the workflow
// that the case runs on, which f31 grant reads to know whether the plan waits
// for the approval of an exception.
type goldenView struct {
	controlplanev1alpha1connect.ViewServiceClient
	wf *workflow.Workflow
}

func (v goldenView) GetWorkflow(context.Context, *controlplanev1alpha1.GetWorkflowRequest) (*controlplanev1alpha1.GetWorkflowResponse, error) {
	return &controlplanev1alpha1.GetWorkflowResponse{Workflow: v.wf.Definition()}, nil
}

// personAppends is the person's client of the case, which records where
// each of its appends ended, as the person's appends of the seed do.
type personAppends struct {
	controlplanev1alpha1connect.ControlPlaneServiceClient
	p *form31
}

func (c personAppends) Append(ctx context.Context, req *controlplanev1alpha1.AppendRequest) (*controlplanev1alpha1.AppendResponse, error) {
	res, err := c.ControlPlaneServiceClient.Append(ctx, req)
	if err == nil && len(res.GetPositions()) > 0 {
		c.p.wrote(res.GetPositions()[len(res.GetPositions())-1])
	}
	return res, err
}

// addPlanA adds the plan of the cases that run one plan.
var addPlanA = addStep(casePlan, caseTrack)

// addTwoTracks adds the plans of two tracks: a1 and a2 in the track a,
// where a2 depends on a1, and b1 in the track b.
var addTwoTracks = []step{addStep("a1", "a"), addStep("a2", "a", "a1"), addStep("b1", "b")}

// answerStep answers the last escalation of the plan as the person.
func answerStep(answer string) step {
	return func(p *form31) {
		escalation := ""
		for _, e := range p.events() {
			if e.GetType() == events.TypeEscalationRaised {
				escalation = e.GetId()
			}
		}
		if escalation == "" {
			p.t.Fatal("the seed answers before any escalation")
		}
		e, err := events.New(&eventsv1alpha1.EscalationResolved{Escalation: escalation, Person: personName, Answer: answer},
			events.Attributes{ID: "answer-1", Source: personSource, Subject: casePlan, Tenant: embeddedlog.Tenant})
		if err != nil {
			p.t.Fatal(err)
		}
		p.appendAsPerson(e)
	}
}

// seeds are the steps that write each case's log.jsonl with -update, by
// the case's directory under goldenDir.
var seeds = map[string][]step{
	"spike/advance-to-final":    {addPlanA, claimStep, reportStep(underCaps)},
	"spike/over-caps-escalates": {addPlanA, claimStep, reportStep(overCaps)},
	// The lease of the agent run expires, and it runs again as a new
	// invocation (decisions 0191 and 0200).
	"spike/in-doubt-runs-again":        {addPlanA, claimStep, expireStep, claimStep, reportStep(underCaps)},
	"spike/answer-over-caps-escalates": {addPlanA, claimStep, reportStep(overCaps), answerStep("Go on.")},
	"entered/decide-on-entry":          {addPlanA, claimStep, reportStep(underCaps)},
	// With parallelism 2, a1 and b1 start at once, and a2 starts when a1
	// has merged.
	"tracks/parallelism-2": slices.Concat(addTwoTracks, []step{
		claimStep, claimStep, reportOf("a1/1", underCaps), claimStep, reportOf("b1/1", underCaps), reportOf("a2/1", underCaps),
	}),
	// With parallelism 1, a1 runs first; when it has merged, a2 and b1 are
	// ready, and a2 starts first because it was added first.
	"tracks/parallelism-1": slices.Concat(addTwoTracks, []step{
		claimStep, reportOf("a1/1", underCaps), claimStep, reportOf("a2/1", underCaps), claimStep, reportOf("b1/1", underCaps),
	}),
	// a1 escalates while b1 goes on and merges; a2 does not start, because
	// a1 has not merged, although a slot is free.
	"tracks/escalation-while-another-goes-on": slices.Concat(addTwoTracks, []step{
		claimStep, claimStep, reportOf("a1/1", overCaps), reportOf("b1/1", underCaps),
	}),
	// The agent run's lease expires; it runs again as plan-a/2, and the
	// plan goes on through the check and the merge.
	"recovery/agent-run-runs-again": {
		addPlanA, claimStep, expireStep, claimStep, reportStep(underCaps), claimStep, reportStep(underCaps),
		claimStep, reportStep(underCaps),
	},
	// The check's lease expires; the runner claims the same invocation
	// again, under a new lease number.
	"recovery/check-runs-again": {
		addPlanA, claimStep, reportStep(underCaps), claimStep, expireStep, claimStep, reportStep(underCaps),
		claimStep, reportStep(underCaps),
	},
	// The merge's lease expires and its adapter answers that it happened:
	// the kernel finishes it, resolved on recovery, and the plan merges.
	"recovery/action-happened": {
		addPlanA, claimStep, reportStep(underCaps), claimStep, reportStep(underCaps), claimStep, expireStep,
	},
	// The merge's lease expires and its adapter answers that it did not
	// happen: it runs again as plan-a/4.
	"recovery/action-did-not-happen": {
		addPlanA, claimStep, reportStep(underCaps), claimStep, reportStep(underCaps), claimStep, expireStep,
		claimStep, reportStep(underCaps),
	},
	// With maxAttempts 1 for in-doubt, the agent run runs again once; the
	// second time it is in doubt, the retry is denied and the plan escalates.
	"recovery/attempts-deny-the-retry": {addPlanA, claimStep, expireStep, claimStep, expireStep},
	// The budget is over the cost cap, so the lost run counts as having
	// spent more than the cap, the retry is denied and the plan escalates.
	"recovery/caps-deny-the-retry": {addPlanA, claimStep, expireStep},
	// The person cancels the plan while its agent run runs: the plan goes
	// to cancelled, the kernel asks the invocation to stop, and the runner
	// reports it cancelled (decision 0192).
	"spike/cancel-while-running": {addPlanA, claimStep, cancelStep(casePlan), reportCancelledOf("plan-a/1")},
	// The runner finishes the agent run before it learns of the cancel and
	// reports it succeeded; the plan stays cancelled.
	"spike/result-after-cancel": {addPlanA, claimStep, cancelStep(casePlan), reportOf("plan-a/1", underCaps)},
	// The person cancels the plan while it waits in its escalated state,
	// with no running invocation.
	"spike/cancel-while-escalated": {addPlanA, claimStep, reportStep(overCaps), cancelStep(casePlan)},
	// The runner stops the agent run at its wall-time limit and reports
	// the outcome cap reached; the plan escalates (decisions 0193 and
	// 0203).
	"spike/wall-time-limit": {addPlanA, claimStep, reportCapReachedOf("plan-a/1")},
	// The model gateway refuses a call of the agent run at its token cap,
	// and the runner reports cap reached with the gateway's totals
	// (decisions 0228 and 0230).
	"spike/token-cap": {addPlanA, claimStep, reportTokenCapOf("plan-a/1")},
	// The runner reports the agent run as failed; with maxAttempts 1 for
	// in-doubt, it runs again as plan-a/2, which succeeds, and the plan goes
	// to done (decision 0235).
	"spike/failed-runs-again": {addPlanA, claimStep, reportFailedOf("plan-a/1"), claimStep, reportOf("plan-a/2", underCaps)},
	// plan-a/2 fails too; the retry has no attempts left, so it is denied,
	// and the plan escalates on failed (decisions 0235 and 0237).
	"spike/failed-attempts-escalate": {addPlanA, claimStep, reportFailedOf("plan-a/1"), claimStep, reportFailedOf("plan-a/2")},
	// The provider's limit stops the agent run on its model role's own
	// adapter; the runner falls back to the role's fallback on another
	// adapter, reports that run's success with the switch, and the plan
	// goes to done. The person then switches the role back (decision 0246).
	"spike/role-falls-back": {addPlanA, claimStep, reportSwitchedOf("plan-a/1", eventsv1alpha1.InvocationFinished_OUTCOME_SUCCEEDED), resetStep("implementer")},
	// The limit stops the fallback's run too, so plan-a/1 fails with the
	// switch; it runs again as plan-a/2, on the fallback at once with no
	// second switch, and fails again, and the plan escalates on failed
	// (decisions 0235 and 0246).
	"spike/fallback-limited": {
		addPlanA, claimStep, reportSwitchedOf("plan-a/1", eventsv1alpha1.InvocationFinished_OUTCOME_FAILED), claimStep, reportFailedOf("plan-a/2"),
	},
	// With parallelism 1, b1 waits while a1 runs; the person cancels b1,
	// and b1 does not start when a1 has merged.
	// The project archives after implementing: the plan implements, the
	// archive step returns the tree with no output, and the checks run
	// (decisions 0278 and 0296).
	"archive/after-implementing": {
		addPlanA, claimStep, reportOf("plan-a/1", underCaps), claimStep, reportTreeOf("plan-a/2"), claimStep, reportOf("plan-a/3", underCaps),
	},
	// The project archives after the conformance audit: the checks run,
	// the archive step returns the tree, and the checks run again on it.
	"archive/after-conformance": {
		addPlanA, claimStep, reportOf("plan-a/1", underCaps), claimStep, reportOf("plan-a/2", underCaps),
		claimStep, reportTreeOf("plan-a/3"), claimStep, reportOf("plan-a/4", underCaps),
	},
	// The archive step is off: no state archives.
	"archive/off": {addPlanA, claimStep, reportOf("plan-a/1", underCaps), claimStep, reportOf("plan-a/2", underCaps)},
	// The spec adapter reports the narratives of the change valid for the
	// plan's tree: the door gate allows, and the plan goes on to planning
	// (decisions 0318 and 0327).
	"first/door-valid": {addPlanA, claimStep, reportSpec(doorValidOutput)},
	// The spec adapter reports the narratives not valid: the door gate
	// denies, and the plan escalates, for a person to fix the change.
	"first/door-not-valid": {addPlanA, claimStep, reportSpec(doorNotValidOutput)},
	// The output holds no narratives.valid: the fact cannot be read, so the
	// gate denies (decision 0143).
	"first/door-fact-missing": {addPlanA, claimStep, reportSpec(doorNoFactOutput)},
	// narratives.valid is for another tree than the one the check ran on,
	// so the gate denies (decision 0300).
	"first/door-other-tree": {addPlanA, claimStep, reportSpec(doorOtherTreeOutput)},
	// The spec adapter reports the change as planning left it valid: the
	// spec gate allows, and the plan goes on to plan review, whose task holds
	// the door's narratives and the planning output (decisions 0318, 0332
	// and 0333).
	"first/spec-valid": append(throughPlanning(planningOutputNoChange), reportOutputOf(casePlan+"/3", plannedSpecValid, "")),
	// The spec adapter reports the change not valid: the spec gate denies,
	// and the plan goes back to planning, whose task holds the findings
	// (decisions 0318 and 0331).
	"first/spec-not-valid": append(throughPlanning(planningOutputNoChange), reportOutputOf(casePlan+"/3", plannedSpecNotValid, "")),
	// The output holds no spec.valid: the gate denies (decision 0143), and
	// the plan goes back to planning.
	"first/spec-fact-missing": append(throughPlanning(planningOutputNoChange), reportOutputOf(casePlan+"/3", plannedSpecNoFact, "")),
	// spec.valid is for another tree: the gate denies (decision 0300), and
	// the plan goes back to planning.
	"first/spec-other-tree": append(throughPlanning(planningOutputNoChange), reportOutputOf(casePlan+"/3", plannedSpecOtherTree, "")),
	// Plan review passes the plan and agrees with its change: the plan goes
	// on to implementing, whose document fixes the requirements (decisions
	// 0326 and 0328).
	"first/plan-review-passes": append(throughPlanning(planningOutputAChange),
		reportOutputOf(casePlan+"/3", plannedSpecValid, ""), claimStep, reportJudgeOf(casePlan+"/4", reviewAgrees)),
	// The profile warns at the spec gate: the spec adapter reports the
	// change not valid, gate.warn permits the gate, the control plane
	// records the warning, and the plan goes on to plan review
	// (warn-instead-of-stop WRN-001 and WRN-002).
	"first/spec-warned": append(throughPlanning(planningOutputNoChange), reportOutputOf(casePlan+"/3", plannedSpecNotValid, "")),
	// The profile requires a person's approval at plan review: plan review
	// passes the plan, gate.approval denies, gate.approval.retry denies the
	// retry, and the plan escalates with a question that names them; the
	// person's approval of the tree passes the gate, and the plan goes on to
	// implementing (warn-instead-of-stop WRN-006, WRN-012 and WRN-013).
	"first/plan-review-needs-approval": append(throughPlanning(planningOutputAChange),
		reportOutputOf(casePlan+"/3", plannedSpecValid, ""), claimStep, reportJudgeOf(casePlan+"/4", reviewAgrees),
		approveStep(casePlan)),
	// Plan review passes the plan but gives no agreement with its change:
	// the gate denies, the retry is forbidden, and the plan waits for a
	// person (decisions 0326 and 0333).
	"first/plan-review-disagrees": append(throughPlanning(planningOutputAChange),
		reportOutputOf(casePlan+"/3", plannedSpecValid, ""), claimStep, reportJudgeOf(casePlan+"/4", reviewNoAgreement)),
	// The plan's change is to a recorded decision: plan review agrees, but
	// the gate denies, the retry is forbidden, and the plan waits for a
	// person (decisions 0326 and 0333).
	"first/plan-review-decision": append(throughPlanning(planningOutputADecision),
		reportOutputOf(casePlan+"/3", plannedSpecValid, ""), claimStep, reportJudgeOf(casePlan+"/4", reviewAgrees)),
	// Planning lists a command beyond the ceiling: the kernel records the
	// request, requestGrant moves the plan to granting, and it waits. A
	// person's yes lets it go on, through the spec gate and plan review, to
	// implementing, whose document holds the command (decisions 0356 and
	// 0361, requirements PGR-003 to PGR-005, PGR-007 and PGR-009).
	"first/grant-allowed": {
		addPlanA, claimStep, reportOutputOf(casePlan+"/1", doorValidOutput, ""),
		claimStep, reportOutputOf(casePlan+"/2", planningOutputACommand, "tree-1"),
		grantStep(true, ""),
		claimStep, reportOutputOf(casePlan+"/3", plannedSpecValid, ""),
		claimStep, reportJudgeOf(casePlan+"/4", reviewNoAgreement),
	},
	// A person's no sends the plan back to planning, whose new task holds
	// the refused command with the person's reason (decisions 0356 and
	// 0361, requirements PGR-005 and PGR-008).
	"first/grant-refused": {
		addPlanA, claimStep, reportOutputOf(casePlan+"/1", doorValidOutput, ""),
		claimStep, reportOutputOf(casePlan+"/2", planningOutputACommand, "tree-1"),
		grantStep(false, "make license is not needed for a schema change"),
	},
	// An agent run succeeds with an output that asks for a command: the
	// kernel records the request with the run's model role and state, fires
	// asked, and the plan waits in planning-asking. A person's yes starts the
	// planning run again with the command granted to the role (decision 0357,
	// requirements ASK-002 to ASK-008).
	"first/agent-asks-allowed": {
		addPlanA, claimStep, reportOutputOf(casePlan+"/1", doorValidOutput, ""),
		claimStep, reportOutputOf(casePlan+"/2", planningOutputAsks, "tree-1"),
		grantStep(true, ""),
		claimStep,
	},
	// The implementing run stops with a question: the plan escalates on
	// questioned at once, with the question in the escalation, and the
	// person's f31 answer starts the next implementing run from the stopped
	// run's tree with the question and the answer in its task (decisions 0631
	// and 0633).
	"first/implementer-question-answered": append(slices.Clone(throughPlanReview),
		reportOutputOf(casePlan+"/5", implementerQuestion, "tree-5"), answerCLIStep(casePlan, "No; keep the rule in internal/cli."), claimStep),
	// The person answers with f31 answer --replan: the plan goes back to
	// planning, which starts from the stopped run's tree with the question and
	// the answer in its task (decisions 0632 and 0633).
	"first/implementer-question-replanned": append(slices.Clone(throughPlanReview),
		reportOutputOf(casePlan+"/5", implementerQuestion, "tree-5"), answerCLIStep("--replan", casePlan, "Yes; add internal/shared."), claimStep),
	// A person's no starts the planning run again without the command, and
	// its task holds the person's reason (decision 0357, requirement ASK-009).
	"first/agent-asks-refused": {
		addPlanA, claimStep, reportOutputOf(casePlan+"/1", doorValidOutput, ""),
		claimStep, reportOutputOf(casePlan+"/2", planningOutputAsks, "tree-1"),
		grantStep(false, "make license is not needed for a schema change"),
		claimStep,
	},
	// The checks pass the tree: verify.passed is true and no protected path
	// changed, the checks gate allows by core.checks, and the plan goes on to
	// the scope gate (decisions 0375 and 0377, requirements BAS-004 and
	// BAS-005).
	"first/checks-pass": append(slices.Clone(throughImplementing), reportOutputOf(casePlan+"/6", checksGoodOutput, "")),
	// The tests fail: the checks gate denies by invariant.verify, the retry
	// goes back to implementing, whose task holds the findings (BAS-004,
	// BAS-005 and BAS-007).
	"first/checks-tests-fail": append(slices.Clone(throughImplementing), reportOutputOf(casePlan+"/6", checksFailOutput, ""), claimStep),
	// A protected path changed: the checks gate denies by
	// invariant.protected-paths, and the plan goes back to implementing
	// (BAS-002, BAS-005 and BAS-007).
	"first/checks-protected-path": append(slices.Clone(throughImplementing), reportOutputOf(casePlan+"/6", checksProtectedOutput, ""), claimStep),
	// The checks gate has one attempt, and the tests fail: the retry is
	// denied, and the plan escalates, for a person to answer (BAS-004).
	"first/checks-no-attempts-left": append(slices.Clone(throughImplementing), reportOutputOf(casePlan+"/6", checksFailOutput, "")),
	// The implementation changes nothing outside the plan's change: the check
	// program reports verify.passed false with its finding, the checks gate
	// is denied by invariant.verify, and the plan goes back to implementing
	// (JDG-011).
	"first/checks-nothing-changed": append(slices.Clone(throughImplementing), reportOutputOf(casePlan+"/6", checksNothingOutput, ""), claimStep),
	// The checks pass and the profile warns at the scope, budgets, DCO and
	// outside checks gates, each of which passes by its own policy with no
	// warning: the DCO check reports the head commit signed off, the head commit
	// is pushed, its check results are read, and no outside check is required.
	// The plan goes on to the coverage report (WRN-002 and MRG-005).
	"first/checks-pass-gates-warn": append(slices.Clone(throughPush), reportOutputOf(casePlan+"/8", pushedOutput, ""),
		claimStep, readPassed(casePlan+"/9")),
	// The check reports Makefile outside the plan's declared paths: the scope
	// gate, enforced with two attempts, is denied, the plan goes back to
	// implementing, whose task holds the scope gate's findings, and the next
	// check, which reports no path outside, passes the scope gate by gate.scope
	// (SCP-004 and SCP-006).
	"first/scope-outside": slices.Concat(throughImplementing, []step{
		reportOutputOf(casePlan+"/6", checksOutsideOutput, ""), claimStep, reportOf(casePlan+"/7", underCaps), claimStep,
		reportOutputOf(casePlan+"/8", checksGoodOutput, ""),
	}),
	// The check reports Makefile outside the plan's declared paths and the
	// profile's response for the scope gate is warn: the gate passes by
	// gate.warn with a warning.raised (SCP-005).
	"first/scope-outside-warned": append(slices.Clone(throughImplementing), reportOutputOf(casePlan+"/6", checksOutsideOutput, "")),
	// The level sets thresholds, so the budgets state requests a measurement
	// with them in its document. The report gives a unit at function.parameters
	// 9 over 7, the budgets gate, enforced with two attempts, is denied, the plan
	// goes back to implementing, whose task holds the budgets gate's findings,
	// and the next measurement is under every threshold and passes by
	// gate.budgets (MTR-006, MTR-008 and MTR-009).
	"first/budgets-breached": slices.Concat(throughImplementing, []step{
		reportOutputOf(casePlan+"/6", checksGoodOutput, ""), claimStep, reportOutputOf(casePlan+"/7", metricsOverOutput, ""),
		claimStep, reportOf(casePlan+"/8", underCaps), claimStep, reportOutputOf(casePlan+"/9", checksGoodOutput, ""),
		claimStep, reportOutputOf(casePlan+"/10", metricsUnderOutput, ""),
	}),
	// The same report, and the profile's response for the budgets gate is warn:
	// the gate passes by gate.warn with a warning.raised, and the plan goes on
	// (MTR-008).
	"first/budgets-breached-warned": slices.Concat(throughImplementing, []step{
		reportOutputOf(casePlan+"/6", checksGoodOutput, ""), claimStep, reportOutputOf(casePlan+"/7", metricsOverOutput, ""),
	}),
	// The conformance audit passes the tree: conformance.audit has one
	// passing verdict, the conformance gate allows, and the plan goes on to
	// awaiting approval (JDG-001 and JDG-002).
	"first/audit-passes": append(slices.Clone(throughCoverage), reportJudgeOf(casePlan+"/11", auditOKOutput)),
	// The audit fails the tree with a reason: the gate denies, the retry goes
	// back to implementing, whose task holds the reason (JDG-001 to JDG-003).
	"first/audit-fails": append(slices.Clone(throughCoverage), reportJudgeOf(casePlan+"/11", auditFailOutput), claimStep),
	// The audit's output holds no verdict: the gate denies, the retry is
	// forbidden although the gate has attempts left, and the plan escalates
	// (JDG-002).
	"first/audit-no-verdict": append(slices.Clone(throughCoverage), reportJudgeOf(casePlan+"/11", auditNoVerdict)),
	// The DCO check reports that the head commit has no Signed-off-by line
	// from a person: the dco gate, enforced, is denied, and the plan escalates
	// for a person, with no run of implementing (MRG-003 and MRG-005).
	"first/dco-not-signed": append(slices.Clone(throughDCO), reportOutputOf(casePlan+"/7", dcoNotSignedOutput, "")),
	// The level requires the outside check ci, enforced. The DCO check passes and
	// the head commit is pushed, the read reports ci failed, and the
	// outsideChecks gate is denied with nothing pending, so the plan escalates
	// and reads no more. A person brings in ci failed, which decides the gate
	// again and keeps the plan where it is, and then ci passed, which passes the
	// gate by gate.outsideChecks and moves the plan on to the coverage report
	// (MRG-006 to MRG-008, CIR-004 and CIR-007).
	"first/outside-check-failed": append(slices.Clone(throughPush),
		reportOutputOf(casePlan+"/8", pushedOutput, ""), claimStep,
		reportReadOf(casePlan+"/9", eventsv1alpha1.CheckIngested_RESULT_FAILED),
		ingestStep("ci", eventsv1alpha1.CheckIngested_RESULT_FAILED),
		ingestStep("ci", eventsv1alpha1.CheckIngested_RESULT_PASSED)),
	// A person rejects the tree at awaiting approval: the mergeApproval gate is
	// denied, the plan goes back to implementing, and its task is a new run
	// (MRG-009).
	"first/approval-rejected": append(slices.Clone(throughCoverage), reportJudgeOf(casePlan+"/11", auditOKOutput),
		approvalStep(eventsv1alpha1.ApprovalRecorded_ANSWER_REJECTED), claimStep),
	// With 2 reviewers, the kernel requests the second plan review after the
	// first one's result, on the same tree, and decides the planReview gate
	// after the second one (JDG-008 and JDG-009).
	"first/plan-review-two-reviewers": append(throughPlanning(planningOutputAChange),
		reportOutputOf(casePlan+"/3", plannedSpecValid, ""), claimStep, reportJudgeOf(casePlan+"/4", reviewAgrees),
		claimStep, reportJudgeOf(casePlan+"/5", reviewAgrees)),
	// A person cancels a refinement plan while its check is requested, and
	// the kernel moves it to sent-back, which does not merge (decisions
	// 0319 and 0337).
	"tracks/refinement-cancelled": {refineStep("e"), cancelStep("refine-e")},
	// With parallelism 1, a refinement plan holds no slot, also while its
	// check runs, so a1, added after it, starts at once and merges while the
	// check runs (decision 0338, requirement HND-004).
	"tracks/refinement-takes-no-slot": {refineStep("e"), addStep("a1", "a"), claimStep, claimStep, reportOf("a1/1", underCaps)},
	// The check passes the epic with a note, and the plan goes on to
	// refining, which requests the writing of the changes on the model role
	// planner (requirements HND-004, NCK-003 and PLN-001).
	"tracks/refinement-passes": {refineStep("p"), claimStep, reportJudgeOf("refine-p/1", checkAcceptOutput)},
	// The writing reports its plan and the changes in the tree tree-w; the
	// plan waits in confirming. The person's approval of tree-0, the input
	// tree of the writing, moves it to refined on the confirmation gate, and
	// the plan one, added with its change tree, starts from the base tree
	// with its change (requirements PLN-002 to PLN-005, decision 0345).
	"tracks/refinement-confirmed": {
		refineStep("p"), claimStep, reportJudgeOf("refine-p/1", checkAcceptOutput),
		claimStep, reportOutputOf("refine-p/2", writingOutput, "tree-w"),
		confirmStep("refine-p", "tree-0"), addChangeStep("one", "p", "change-one"), claimStep,
	},
	// The writing fails, and with no in-doubt attempts its retry is
	// denied, so the plan waits for a person in confirming-escalated; the
	// answer runs the writing again as refine-p/3 (requirement HND-006).
	"tracks/refinement-writing-escalates": {
		refineStep("p"), claimStep, reportJudgeOf("refine-p/1", checkAcceptOutput),
		claimStep, reportFailedOf("refine-p/2"), answerPlanStep("refine-p", "Write them again."), claimStep,
	},
	// The check sends the epic back with a finding whose quotes the
	// document holds, and the plan ends in sent-back (NCK-005, NCK-007).
	"tracks/refinement-sent-back": {refineStep("e"), claimStep, reportJudgeOf("refine-e/1", checkSendBackOutput)},
	// A send-back with a quote that the document does not hold does not end
	// the plan: it waits for a person (NCK-007).
	"tracks/refinement-quote-not-in-document": {refineStep("e"), claimStep, reportJudgeOf("refine-e/1", checkNotInDocumentOutput)},
	// A check with no verdict escalates (NCK-008).
	"tracks/refinement-no-verdict": {refineStep("e"), claimStep, reportJudgeOf("refine-e/1", checkNoVerdictOutput)},
	// The person answers the escalation, the check runs again as
	// refine-e/2, and it passes (NCK-008).
	"tracks/refinement-answered": {
		refineStep("e"), claimStep, reportJudgeOf("refine-e/1", checkNoVerdictOutput),
		answerPlanStep("refine-e", "Check again."), claimStep, reportJudgeOf("refine-e/2", checkAcceptOutput),
	},
	"tracks/cancel-while-waiting": {
		addStep("a1", "a"), addStep("b1", "b"), cancelStep("b1"), claimStep, reportOf("a1/1", underCaps),
	},
}

// seed runs the steps of a case with the settings s on a new log and
// writes its log.jsonl.
func seed(t *testing.T, wf *workflow.Workflow, s caseSettings, dir string, steps []step) {
	t.Helper()
	p := newForm31(t, wf, s, nil, 0)
	p.startPlane()
	p.startKernel()
	for _, s := range steps {
		p.waitIdle()
		s(p)
	}
	p.waitIdle()
	writeCase(t, dir, p.events())
	p.stop()
}

// TestAWrittenCaseHoldsOutputsInOneForm checks that writeCase leaves out the
// spaces of an output that is JSON, which protojson adds or not depending on
// the build, and keeps any other output as it is.
func TestAWrittenCaseHoldsOutputsInOneForm(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ output, want string }{
		"JSON with spaces":    {`{"headCommit":"commit-1", "note":"a, b"}`, `{"headCommit":"commit-1","note":"a, b"}`},
		"JSON without spaces": {`{"headCommit":"commit-1","note":"a, b"}`, `{"headCommit":"commit-1","note":"a, b"}`},
		"text":                {"done,  with two spaces", "done,  with two spaces"},
		"no output":           {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, err := events.New(&eventsv1alpha1.InvocationResult{Invocation: casePlan + "/1", Output: c.output},
				events.Attributes{ID: "result-1", Source: "/runner", Subject: casePlan + "/1", Tenant: "runner"})
			if err != nil {
				t.Fatal(err)
			}
			// An event of another type, which writeCase keeps as it is.
			started, err := events.New(&eventsv1alpha1.InvocationStarted{Invocation: casePlan + "/1"},
				events.Attributes{ID: "started-1", Source: "/runner", Subject: casePlan + "/1", Tenant: "runner"})
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			writeCase(t, dir, []*cloudeventsv1.CloudEvent{started, e})
			got := dataOf(t, readCase(t, dir)[1], &eventsv1alpha1.InvocationResult{}).GetOutput()
			if got != c.want {
				t.Errorf("the case holds the output %q, want %q", got, c.want)
			}
		})
	}
}

// TestGoldenCases plays each golden case, and again with a restart at
// every position (decisions 0182 and 0183).
func TestGoldenCases(t *testing.T) {
	t.Parallel()
	dirs, err := filepath.Glob(filepath.Join(goldenDir, "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) == 0 {
		t.Fatalf("no golden cases in %s", goldenDir)
	}
	for _, dir := range dirs {
		name := filepath.ToSlash(strings.TrimPrefix(dir, goldenDir+string(filepath.Separator)))
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			runCase(t, dir, name)
		})
	}
}

// loadCaseWorkflow returns the workflow that the cases in the directory
// dir of goldenDir run on: the first workflow, built into the release, for
// first, and otherwise the workflow of the directory of workflowsDir of
// that name.
func loadCaseWorkflow(dir string) (*workflow.Workflow, error) {
	if dir == firstWorkflowCases || dir == evidenceCases || dir == arbitrationCases || dir == exceptionCases || dir == reversalCases {
		return firstworkflow.Load()
	}
	return workflow.Load(os.DirFS(filepath.Join(workflowsDir, dir)), "workflow.txtpb")
}

// runCase runs the case name in dir: with -update it writes the case's
// log.jsonl from its seed first, then it plays the case.
func runCase(t *testing.T, dir, name string) {
	t.Helper()
	wf, err := loadCaseWorkflow(filepath.Dir(name))
	if err != nil {
		t.Fatal(err)
	}
	settings := readSettings(t, dir)
	if *update {
		steps, ok := seeds[name]
		if !ok {
			steps, ok = secondOpinionSeeds()[name]
		}
		if !ok {
			steps, ok = evidenceSeeds()[name]
		}
		if !ok {
			steps, ok = arbitrationSeeds()[name]
		}
		if !ok {
			steps, ok = exceptionSeeds()[name]
		}
		if !ok {
			steps, ok = reversalSeeds()[name]
		}
		if !ok {
			t.Fatalf("the case %s has no seed", name)
		}
		seed(t, wf, settings, dir, steps)
	}
	if len(bytes.TrimSpace(readFile(t, dir, "sources.md"))) == 0 {
		t.Errorf("the case %s has an empty sources.md; it names the case's regime sources (decision 0183)", name)
	}
	playCase(t, wf, settings, readCase(t, dir))
}

// playCase plays want with the settings s, then plays it again with a
// restart at each position where a write of the first run ended.
func playCase(t *testing.T, wf *workflow.Workflow, s caseSettings, want []*cloudeventsv1.CloudEvent) {
	t.Helper()
	first := newForm31(t, wf, s, nil, 0)
	first.startPlane()
	first.startKernel()
	first.play(want, true)
	compare(t, first.events(), want)
	first.stop()
	if t.Failed() {
		return
	}
	logPath, _ := logFiles(first.clone)
	lines := readLines(t, filepath.Dir(logPath), filepath.Base(logPath))
	positions := slices.Compact(slices.Sorted(slices.Values(first.writes)))
	if len(positions) == 0 {
		t.Fatal("the run recorded no writes")
	}
	for _, k := range positions {
		t.Run(fmt.Sprintf("restart at %d", k), func(t *testing.T) {
			t.Parallel()
			p := newForm31(t, wf, s, lines, k)
			p.startPlane()
			p.play(want, false)
			if p.stopKernel == nil {
				p.startKernel()
				p.waitIdle()
			}
			compare(t, p.events(), want)
		})
	}
}
