// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package unit_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"form31.dev/form31/internal/runner/quote/unit"
)

// Verifies: QIX-001
func TestWriteWritesTheIndexAsJSON(t *testing.T) {
	t.Parallel()
	units := []unit.Unit{{Name: "a \"b\" \\ \n\x01 é \xff", Start: 1, End: 9, Units: []unit.Unit{{Start: 2, End: 3}}}, {Start: 10, End: 11}}
	var buf bytes.Buffer
	if err := unit.Write(&buf, units); err != nil {
		t.Fatal(err)
	}
	var got unit.Index
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("the output %q is not JSON: %v", buf.String(), err)
	}
	if got.Units[0].Name != "a \"b\" \\ \n\x01 é �" || got.Units[0].Units[0].End != 3 || got.Units[1].Units == nil {
		t.Fatalf("the index read back is %+v", got)
	}
}
