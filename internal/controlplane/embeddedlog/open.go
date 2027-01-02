// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package embeddedlog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"google.golang.org/protobuf/encoding/protojson"

	"form31.dev/form31/api/events"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
)

// head is the content of the head file: the position of the last committed
// event and the hash of its line. An empty log has position 0 and no hash.
type head struct {
	Position uint64 `json:"position"`
	Hash     string `json:"hash,omitempty"`
}

// hashForm is the form of a line's hash.
var hashForm = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// load reads the head and the log into l, creating both for a new log, and
// drops the lines after the committed head.
func (l *Log) load() error {
	h, err := l.readHead()
	if err != nil {
		return err
	}
	logPath := filepath.Join(l.dir, logName)
	flag := os.O_RDWR
	if h.Position == 0 {
		// Only an empty log may be created; a missing log with committed
		// events is not repaired.
		flag |= os.O_CREATE
	}
	l.file, err = l.root.OpenFile(logName, flag, 0o600)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s line 1: missing, while head commits position %d", logPath, h.Position)
	}
	if err != nil {
		return fmt.Errorf("opening %s: %w", logPath, err)
	}
	if err := l.readLines(h); err != nil {
		return err
	}
	info, err := l.file.Stat()
	if err != nil {
		return fmt.Errorf("reading the size of %s: %w", logPath, err)
	}
	if info.Size() > l.end {
		// The append that wrote these lines never replaced head, so it
		// never returned.
		if err := l.file.Truncate(l.end); err != nil {
			return fmt.Errorf("dropping the lines after the committed head of %s: %w", logPath, err)
		}
		if err := l.file.Sync(); err != nil {
			return fmt.Errorf("syncing %s: %w", logPath, err)
		}
	}
	return nil
}

// readHead reads the head file. When neither it nor log.jsonl exists, the
// log is new, and readHead writes a head at position 0.
func (l *Log) readHead() (head, error) {
	headPath := filepath.Join(l.dir, headName)
	b, err := l.root.ReadFile(headName)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if _, err := l.root.Stat(logName); !errors.Is(err, fs.ErrNotExist) {
			return head{}, fmt.Errorf("%s: missing while %s exists; the log is not repaired automatically", headPath, logName)
		}
		return head{}, l.replaceHead(head{})
	case err != nil:
		return head{}, fmt.Errorf("%s: %w", headPath, err)
	}
	return parseHead(headPath, b)
}

// parseHead parses the content b of the head file at headPath.
func parseHead(headPath string, b []byte) (head, error) {
	var h head
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&h); err != nil {
		return head{}, fmt.Errorf("%s: not the JSON of a head: %w", headPath, err)
	}
	if (h.Position == 0) != (h.Hash == "") || (h.Hash != "" && !hashForm.MatchString(h.Hash)) {
		return head{}, fmt.Errorf("%s: position %d with the hash %q", headPath, h.Position, h.Hash)
	}
	return h, nil
}

// readLines reads the committed lines up to h into l and checks each one
// and the head.
func (l *Log) readLines(h head) error {
	logPath := filepath.Join(l.dir, logName)
	return readCommitted(logPath, bufio.NewReader(l.file), &h, func(rec record, line []byte) {
		l.add(rec)
		l.hash = hashOf(line)
		l.end += int64(len(line)) + 1
	})
}

// readCommitted reads the lines of r, which holds the log at path, in order,
// and checks each one as chainLine checks it: it is the one place that holds
// the rules of a log's lines. With h it reads the lines up to the position of h
// and checks that the last one has the hash that h holds, and each of them has
// its newline. With no h it reads every line, and a last line may lack its
// newline. It calls each with the record of each line that it has checked and
// the line without its newline, and fails naming the first line that does not
// parse, does not chain or is missing.
func readCommitted(path string, r *bufio.Reader, h *head, each func(rec record, line []byte)) error {
	hash := ""
	for p := uint64(1); h == nil || p <= h.Position; p++ {
		line, err := r.ReadBytes('\n')
		switch {
		case errors.Is(err, io.EOF) && len(line) == 0 && h == nil:
			return nil
		case errors.Is(err, io.EOF) && len(line) == 0:
			return fmt.Errorf("%s line %d: missing, while head commits position %d", path, p, h.Position)
		case errors.Is(err, io.EOF) && h != nil:
			return fmt.Errorf("%s line %d: no newline at its end, while head commits it", path, p)
		case errors.Is(err, io.EOF):
			// With no head, a last line with no newline is still a line.
		case err != nil:
			return fmt.Errorf("%s line %d: %w", path, p, err)
		default:
			line = line[:len(line)-1]
		}
		rec, err := chainLine(line, hash)
		if err != nil {
			return fmt.Errorf("%s line %d: %w", path, p, err)
		}
		each(rec, line)
		hash = hashOf(line)
	}
	if hash != h.Hash {
		return fmt.Errorf("%s line %d: its hash is %s, while head commits %s", path, h.Position, hash, h.Hash)
	}
	return nil
}

// chainLine checks that line is the protojson of a Form 31 event of the tenant
// Tenant whose prevhash is prev, the hash of the line before it or "" for the
// first line, and returns its record without its offset.
func chainLine(line []byte, prev string) (record, error) {
	var e cloudeventsv1.CloudEvent
	if err := protojson.Unmarshal(line, &e); err != nil {
		return record{}, fmt.Errorf("not the protojson of a CloudEvent: %w", err)
	}
	if err := events.Validate(&e); err != nil {
		return record{}, fmt.Errorf("not a Form 31 event: %w", err)
	}
	attrs := e.GetAttributes()
	if got := attrs[events.ExtensionTenant].GetCeString(); got != Tenant {
		return record{}, fmt.Errorf("the tenant is %q, want %q", got, Tenant)
	}
	got := attrs[events.ExtensionPrevHash].GetCeString()
	switch {
	case prev == "" && got != "":
		return record{}, fmt.Errorf("the first event has the prevhash %s, want none", got)
	case got != prev:
		return record{}, fmt.Errorf("the prevhash is %q, want %s, the hash of the line before it", got, prev)
	}
	return record{typ: e.GetType(), subject: attrs["subject"].GetCeString(), event: &e}, nil
}

// replaceHead replaces the head file with h: it writes and syncs head.tmp,
// renames it to head and syncs the directory.
func (l *Log) replaceHead(h head) error {
	if err := l.writeTemp(h); err != nil {
		return err
	}
	l.step("rename head.tmp to head")
	if err := l.root.Rename(tempName, headName); err != nil {
		return fmt.Errorf("replacing %s: %w", filepath.Join(l.dir, headName), err)
	}
	l.step("sync directory")
	if err := syncDir(l.root); err != nil {
		return fmt.Errorf("syncing %s: %w", l.dir, err)
	}
	return nil
}

// writeTemp writes h to head.tmp and syncs it.
func (l *Log) writeTemp(h head) error {
	path := filepath.Join(l.dir, tempName)
	b, err := json.Marshal(h)
	if err != nil {
		return fmt.Errorf("encoding the head: %w", err)
	}
	l.step("write head.tmp")
	f, err := l.root.OpenFile(tempName, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		_ = f.Close()
		return fmt.Errorf("writing %s: %w", path, err)
	}
	l.step("sync head.tmp")
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("syncing %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("closing %s: %w", path, err)
	}
	return nil
}
