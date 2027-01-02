// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package embeddedlog

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// ReadCopy returns the events of the copy of a clone's log.jsonl at path, in
// order, for a reader that has no clone (requirement RPT-005). It reads the
// lines with the rules that Open reads them with: each parses as a Form 31 event
// and chains by its prevhash to the line before it. It differs from Open in
// what a copy may lack. When a file named head is beside the file that path
// names, after its symbolic links are followed, ReadCopy leaves out the lines
// after the position that head names, and fails unless the last of them has the
// hash that head holds and each has its newline. With no head it reads every
// line that chains, and its last line may lack a newline. It fails at the first
// line that does not parse or does not chain, and names that line. It creates,
// locks and changes no file.
func ReadCopy(path string) ([]*cloudeventsv1.CloudEvent, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	dir, name := filepath.Dir(resolved), filepath.Base(resolved)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("opening the directory of %s: %w", path, err)
	}
	defer func() { _ = root.Close() }()

	var h *head
	b, err := root.ReadFile(headName)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, headName), err)
	default:
		parsed, err := parseHead(filepath.Join(dir, headName), b)
		if err != nil {
			return nil, err
		}
		h = &parsed
	}

	f, err := root.Open(name)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	var evs []*cloudeventsv1.CloudEvent
	err = readCommitted(path, bufio.NewReader(f), h, func(rec record, _ []byte) {
		evs = append(evs, rec.event)
	})
	if err != nil {
		return nil, err
	}
	return evs, nil
}
