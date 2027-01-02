// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package cli

import (
	"testing"
)

// The tests of how the report writes numbers.

// TestReportWritesNumbersWithTheSignFirst: tokens and money that an adapter
// reported as negative are written with their sign first, and grouped by their
// digits.
//
// Verifies: RPT-001
func TestReportWritesNumbersWithTheSignFirst(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		got, want string
	}{
		{groupDigits(0), "0"},
		{groupDigits(999), "999"},
		{groupDigits(1234567), "1,234,567"},
		{groupDigits(-5), "-5"},
		{groupDigits(-123), "-123"},
		{groupDigits(-1234), "-1,234"},
		{groupDigits(-1234567), "-1,234,567"},
		{dollars(0), "$0.00"},
		{dollars(678900), "$0.68"},
		{dollars(-1), "$0.00"},
		{dollars(-1234567), "-$1.23"},
		{dollars(-10000), "-$0.01"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}

	f := &fakeLog{t: t}
	addPlan(f, "p", "t", clock(10, 0))
	addInvocation(t, f, "p", "p/1", 1000, -1234567)
	out := mustReport(t, f)
	if got := field(section(t, out, "Plan p"), 4, "cost"); got != "-$1.23" {
		t.Errorf("the plan p has cost %q, want -$1.23", got)
	}
}
