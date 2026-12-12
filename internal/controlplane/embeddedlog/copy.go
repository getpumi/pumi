// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package embeddedlog

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	cloudeventsv1 "getpumi.dev/pumi/api/gen/io/cloudevents/v1"
)

// ReadCopy returns the events of the copy of a clone's log.jsonl at path, in
// order, for a reader that has no clone (requirement RPT-005). It checks the
// lines as Open checks them: each parses as a Pumi event and chains by its
// prevhash to the line before it. When a file named head is beside the copy,
// it leaves out the lines after the position that head names and checks the
// hash that head holds; otherwise it reads every line that chains. It
// names the line of the first one that fails. It creates, locks and changes no
// file.
func ReadCopy(path string) ([]*cloudeventsv1.CloudEvent, error) {
	dir, name := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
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
	return readCopyLines(path, bufio.NewReader(f), h)
}

// readCopyLines reads and checks the lines of r, up to the position of h when
// it is not nil.
func readCopyLines(path string, r *bufio.Reader, h *head) ([]*cloudeventsv1.CloudEvent, error) {
	var (
		evs  []*cloudeventsv1.CloudEvent
		hash string
	)
	for p := uint64(1); h == nil || p <= h.Position; p++ {
		line, err := r.ReadBytes('\n')
		switch {
		case errors.Is(err, io.EOF) && len(line) == 0 && h == nil:
			return evs, nil
		case errors.Is(err, io.EOF) && len(line) == 0:
			return nil, fmt.Errorf("%s line %d: missing, while head commits position %d", path, p, h.Position)
		case errors.Is(err, io.EOF) && h != nil:
			return nil, fmt.Errorf("%s line %d: no newline at its end, while head commits it", path, p)
		case errors.Is(err, io.EOF):
			// With no head, a last line with no newline is still a line.
		case err != nil:
			return nil, fmt.Errorf("%s line %d: %w", path, p, err)
		default:
			line = line[:len(line)-1]
		}
		rec, err := chainLine(line, hash)
		if err != nil {
			return nil, fmt.Errorf("%s line %d: %w", path, p, err)
		}
		evs = append(evs, rec.event)
		hash = hashOf(line)
	}
	if hash != h.Hash {
		return nil, fmt.Errorf("%s line %d: its hash is %s, while head commits %s", path, h.Position, hash, h.Hash)
	}
	return evs, nil
}
