// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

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
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
)

// DefaultAddress is where the service listens and its clients look for it
// unless --listen or PUMI_SERVICE gives another (requirement SVC-007).
const DefaultAddress = "127.0.0.1:7346"

// tokenFile is the name of the file of the person's token in the service's data
// directory (decision 0763).
const tokenFile = "token"

// Listen listens on the loopback address that address names, a literal IP
// address and a port, and refuses any other, which would reach the service from
// another computer (requirement SVC-007).
func Listen(ctx context.Context, address string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("%q is no address with a port; the service listens only on the computer itself, such as %s", address, DefaultAddress)
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("the service listens only on the computer itself, and %q is not a loopback address: use 127.0.0.1 or [::1]", address)
	}
	var lc net.ListenConfig
	l, err := lc.Listen(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("listening on %s: %w", address, err)
	}
	return l, nil
}

// headerTimeout is how long the server waits for the headers of a request.
const headerTimeout = 10 * time.Second

// Serve serves handler on l until ctx is done, then closes every connection,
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

// ReadToken returns the person's token that the service wrote in the data
// directory dir, for the client of a person's command. It fails when the service
// has not run, so that there is no token.
func ReadToken(dir string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("no Pumi service has written a token: %w", err)
	}
	defer func() { _ = root.Close() }()
	b, err := root.ReadFile(tokenFile)
	if err != nil {
		return "", fmt.Errorf("no Pumi service has written a token in %s: %w", filepath.Join(dir, tokenFile), err)
	}
	return strings.TrimSpace(string(b)), nil
}

// bearer is a transport that sends the person's token with each call.
type bearer struct {
	token string
	next  http.RoundTripper
}

// RoundTrip sends r with the token.
func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if b.token != "" {
		r.Header.Set(authorization, "Bearer "+b.token)
	}
	return b.next.RoundTrip(r)
}

// Client returns a client of the service at address, a host and a port, which
// sends token with each call, or none when it is empty, which only Running needs.
// A call when no service listens there fails with the code unavailable.
func Client(address, token string) *connect.Client {
	next := &http.Transport{}
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		next = base.Clone()
	}
	next.Proxy = nil
	httpClient := &http.Client{Transport: bearer{token: token, next: next}}
	return connect.NewClient(connecthttp.NewTransport(httpClient, "http://"+address))
}

// Unreachable reports whether err is the error of a call that no service
// answered: the code unavailable.
func Unreachable(err error) bool {
	return connect.CodeOf(err) == connect.CodeUnavailable
}

// Unauthenticated reports whether err is the error of a call that the service
// refused because it carried no valid token: the code unauthenticated
// (requirement SVC-007).
func Unauthenticated(err error) bool {
	return connect.CodeOf(err) == connect.CodeUnauthenticated
}
