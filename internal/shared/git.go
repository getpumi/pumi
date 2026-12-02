// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package shared

import (
	"errors"
	"fmt"
	"strings"
)

// DiffTreeChange is one path that differs between two trees, as git
// diff-tree reports it.
type DiffTreeChange struct {
	// Path is the path, relative to the root of the trees.
	Path string
	// Status is git's letter for the change, such as A, M, D or T.
	Status string
	// OldMode and NewMode are the modes of the path in the first tree and in
	// the second tree, which are all zeros where the path is not there.
	OldMode, NewMode string
	// OldObject and NewObject are the objects of the path in the first tree
	// and in the second tree, which are all zeros where the path is not
	// there.
	OldObject, NewObject string
}

// ParseDiffTree reads the output of git diff-tree --stdin -r -z without
// --name-only: the input line that git prints back, ended by a newline, and
// then for each path a field ":<old mode> <new mode> <old object> <new
// object> <status>" and the path, each ended by a NUL. It returns no changes
// when only the input line is there.
func ParseDiffTree(raw string) ([]DiffTreeChange, error) {
	_, rest, ok := strings.Cut(raw, "\n")
	if !ok {
		return nil, fmt.Errorf("git diff-tree printed %q", raw)
	}
	if rest == "" {
		return nil, nil
	}
	fields := strings.Split(strings.TrimSuffix(rest, "\x00"), "\x00")
	if len(fields)%2 != 0 {
		return nil, errors.New("git diff-tree printed an odd number of fields")
	}
	changes := make([]DiffTreeChange, 0, len(fields)/2)
	for i := 0; i < len(fields); i += 2 {
		meta := strings.Fields(fields[i])
		if len(meta) != 5 || !strings.HasPrefix(meta[0], ":") {
			return nil, fmt.Errorf("git diff-tree printed the field %q", fields[i])
		}
		changes = append(changes, DiffTreeChange{
			Path:      fields[i+1],
			Status:    meta[4],
			OldMode:   strings.TrimPrefix(meta[0], ":"),
			NewMode:   meta[1],
			OldObject: meta[2],
			NewObject: meta[3],
		})
	}
	return changes, nil
}
