// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package router

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	servicev1alpha1 "form31.dev/form31/api/gen/form31/service/v1alpha1"
	"form31.dev/form31/api/gen/form31/service/v1alpha1/servicev1alpha1connect"
)

// The client of the service's API that the person's commands use.

// ReadToken returns the person's token that the service wrote in the data
// directory dir, for the client of a person's command. It fails when the service
// has not run, so that there is no token, with an error that is fs.ErrNotExist.
func ReadToken(dir string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("opening the service's data directory: %w", err)
	}
	defer func() { _ = root.Close() }()
	b, err := root.ReadFile(tokenFile)
	if err != nil {
		return "", fmt.Errorf("reading the service's token: %w", err)
	}
	token := strings.TrimSpace(string(b))
	if token == "" {
		return "", fmt.Errorf("the service's token file %s is empty: start the service again", filepath.Join(dir, tokenFile))
	}
	return token, nil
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

// runsWait is how long Runs waits for an answer, which a program other than Form 31
// at the address may never give.
const runsWait = 5 * time.Second

// Runs reports whether a Form 31 service answers at address.
func Runs(ctx context.Context, address string) bool {
	ctx, cancel := context.WithTimeout(ctx, runsWait)
	defer cancel()
	res, err := servicev1alpha1connect.NewHealthServiceClient(Client(address, "")).Running(ctx, &servicev1alpha1.RunningRequest{})
	return err == nil && res.GetRunning()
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
