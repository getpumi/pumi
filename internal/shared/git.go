// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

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

// IndexInfo turns the output of git diff-tree --stdin -r -z from the empty
// tree, which ParseDiffTree reads, into the input of git update-index -z
// --index-info: "<mode> <object>\t<path>" for each path, each ended by a
// NUL. Every path of such a diff has the status A; another status means the
// diff was not from the empty tree, and is an error.
func IndexInfo(raw string) (string, error) {
	changes, err := ParseDiffTree(raw)
	if err != nil {
		return "", err
	}
	var info strings.Builder
	for _, c := range changes {
		if c.Status != "A" {
			return "", fmt.Errorf("git diff-tree printed the status %q for %q", c.Status, c.Path)
		}
		fmt.Fprintf(&info, "%s %s\t%s\x00", c.NewMode, c.NewObject, c.Path)
	}
	return info.String(), nil
}
