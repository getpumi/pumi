// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package router

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// DefaultAddress is where the service listens and its clients look for it
// unless --listen or FORM31_SERVICE gives another (requirement SVC-007).
const DefaultAddress = "127.0.0.1:7346"

// tokenFile is the name of the file of the person's token in the service's data
// directory (decision 0763).
const tokenFile = "token"

// Listen listens on the loopback address that address names, a literal IP
// address and a port, and refuses any other, which would reach the service from
// another computer (requirement SVC-007).
func Listen(ctx context.Context, address string) (net.Listener, error) {
	if err := OnThisComputer(address); err != nil {
		return nil, err
	}
	var lc net.ListenConfig
	l, err := lc.Listen(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("listening on %s: %w", address, err)
	}
	return l, nil
}

// OnThisComputer returns an error unless address is a literal loopback address
// and a port. The connection is not encrypted, so the person's token never goes to
// another computer (requirement SVC-007, decision 0767).
func OnThisComputer(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("%q is no address with a port; the service listens only on the computer itself, such as %s", address, DefaultAddress)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("the service listens only on the computer itself, and %q is not a loopback address: use 127.0.0.1 or [::1]", address)
	}
	return nil
}

// headerTimeout is how long the server waits for the headers of a request.
const headerTimeout = 10 * time.Second

// Serve serves handler on l until ctx is done, then closes every connection
// without waiting for the calls that still run,
// and returns nil when ctx ended it.
func Serve(ctx context.Context, l net.Listener, handler http.Handler) error {
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: headerTimeout}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(l) }()
	select {
	case <-ctx.Done():
		err := srv.Close()
		if serr := <-served; err == nil && !errors.Is(serr, http.ErrServerClosed) {
			err = serr
		}
		return err
	case err := <-served:
		return fmt.Errorf("serving %s: %w", l.Addr(), err)
	}
}

// EnsureToken returns the person's token in the data directory dir: the one
// that its file holds, or a new random one that it writes there, in a file that
// only the person can read, when there is none (requirement SVC-007, decision
// 0715). The directory is created with the mode 0700.
func EnsureToken(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("creating the data directory: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("opening the data directory: %w", err)
	}
	defer func() { _ = root.Close() }()
	if b, err := root.ReadFile(tokenFile); err == nil && strings.TrimSpace(string(b)) != "" {
		return strings.TrimSpace(string(b)), nil
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("reading the token: %w", err)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("making a token: %w", err)
	}
	token := hex.EncodeToString(raw)
	if err := root.Chmod(".", 0o700); err != nil {
		return "", fmt.Errorf("protecting the data directory: %w", err)
	}
	if err := root.WriteFile(tokenFile, []byte(token+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("writing the token: %w", err)
	}
	if err := root.Chmod(tokenFile, 0o600); err != nil {
		return "", fmt.Errorf("protecting the token: %w", err)
	}
	return token, nil
}
