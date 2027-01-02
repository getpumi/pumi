// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package controlplane_test

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	controlplanev1alpha1 "form31.dev/form31/api/gen/form31/controlplane/v1alpha1"
	"form31.dev/form31/api/gen/form31/controlplane/v1alpha1/controlplanev1alpha1connect"
	cloudeventsv1 "form31.dev/form31/api/gen/io/cloudevents/v1"
	"form31.dev/form31/internal/controlplane"
	"form31.dev/form31/internal/controlplane/conformance"
)

// serveSocket serves server on a new Unix socket until the test ends, and
// returns the socket's path.
func serveSocket(t *testing.T, server *connect.Server) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "socket")
	sock, err := controlplane.ListenSocket(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- sock.Serve(ctx, server) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Serve: %v", err)
		}
	})
	return path
}

// sockets counts the sockets of the conformance run, so that each has its
// own short path.
var sockets atomic.Int64

// TestConformanceOverASocket runs the conformance suite against the
// embedded control plane over the Unix socket that f31 run serves
// (decision 0206).
func TestConformanceOverASocket(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	conformance.Run(t, start(func(t *testing.T, server *connect.Server) connect.Transport {
		path := filepath.Join(dir, strconv.FormatInt(sockets.Add(1), 10))
		sock, err := controlplane.ListenSocket(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- sock.Serve(ctx, server) }()
		t.Cleanup(func() {
			cancel()
			if err := <-done; err != nil {
				t.Errorf("Serve: %v", err)
			}
		})
		return controlplane.SocketTransport(path)
	}))
}

// personServer returns the server of the person on a new embedded control
// plane.
func personServer(t *testing.T) *connect.Server {
	t.Helper()
	svc, err := controlplane.New(openLog(t), config())
	if err != nil {
		t.Fatal(err)
	}
	server, err := svc.Server(identity(controlplane.CallerPerson))
	if err != nil {
		t.Fatal(err)
	}
	return server
}

// TestTheSocketIsOnlyForItsUser: the socket's file can be read and written
// only by the user who runs f31 (decision 0206).
func TestTheSocketIsOnlyForItsUser(t *testing.T) {
	t.Parallel()
	path := serveSocket(t, personServer(t))
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0o600 {
		t.Errorf("the socket's mode is %v, want a socket with the permissions 0600", info.Mode())
	}
}

// TestASocketLeftByAnEndedRunIsReplaced: a run that was killed leaves its
// socket's file, and the next run listens at the same path.
func TestASocketLeftByAnEndedRunIsReplaced(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "socket")
	var lc net.ListenConfig
	listener, err := lc.Listen(t.Context(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	left, ok := listener.(*net.UnixListener)
	if !ok {
		t.Fatalf("the listener is a %T, not a Unix socket's", listener)
	}
	// A killed process does not remove its socket's file.
	left.SetUnlinkOnClose(false)
	if err := left.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("the closed socket left no file: %v", err)
	}
	sock, err := controlplane.ListenSocket(t.Context(), path)
	if err != nil {
		t.Fatalf("ListenSocket at the path of a socket left behind: %v", err)
	}
	server := personServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- sock.Serve(ctx, server) }()
	client := controlplanev1alpha1connect.NewControlPlaneServiceClient(controlplane.SocketClient(path))
	if _, err := client.Query(t.Context(), &controlplanev1alpha1.QueryRequest{}); err != nil {
		t.Errorf("Query over the new socket: %v", err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("Serve: %v", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Serve left the socket's file after it ended: %v", err)
	}
}

// TestACallWithNoServerIsUnavailable: with no run serving the socket, a
// call fails with CodeUnavailable, which the f31 commands read as no run.
func TestACallWithNoServerIsUnavailable(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "socket")
	client := controlplanev1alpha1connect.NewControlPlaneServiceClient(controlplane.SocketClient(path))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err := client.Query(ctx, &controlplanev1alpha1.QueryRequest{})
	if connect.CodeOf(err) != connect.CodeUnavailable || !controlplane.NotServed(err) {
		t.Errorf("Query with no server = %v, want CodeUnavailable, which NotServed reports", err)
	}
	if controlplane.NotServed(nil) || controlplane.NotServed(connect.NewError(connect.CodeInternal, "internal")) {
		t.Error("NotServed reports a call that succeeded or failed with another code")
	}
}

// largeQuery answers every Query with one event of five MiB, larger than
// Connect's default limit of four MiB on a message a client reads.
type largeQuery struct {
	controlplanev1alpha1connect.UnimplementedControlPlaneServiceHandler
}

func (largeQuery) Query(context.Context, *controlplanev1alpha1.QueryRequest) (*controlplanev1alpha1.QueryResponse, error) {
	data := strings.Repeat("x", 5<<20)
	return &controlplanev1alpha1.QueryResponse{Head: 1, Events: []*controlplanev1alpha1.Entry{{
		Position: 1,
		Event:    &cloudeventsv1.CloudEvent{Data: &cloudeventsv1.CloudEvent_TextData{TextData: data}},
	}}}, nil
}

// TestAClientOverTheSocketReadsALargeAnswer: the f31 commands read the log
// of a run over the socket, and a plan's log grows past four MiB, so a client
// from SocketClient reads an answer of any size.
func TestAClientOverTheSocketReadsALargeAnswer(t *testing.T) {
	t.Parallel()
	server := connect.NewServer()
	controlplanev1alpha1connect.RegisterControlPlaneServiceHandler(server, largeQuery{})
	path := serveSocket(t, server)
	client := controlplanev1alpha1connect.NewControlPlaneServiceClient(controlplane.SocketClient(path))
	res, err := client.Query(t.Context(), &controlplanev1alpha1.QueryRequest{})
	if err != nil {
		t.Fatalf("Query of an answer of five MiB: %v", err)
	}
	if got := len(res.GetEvents()[0].GetEvent().GetTextData()); got != 5<<20 {
		t.Errorf("the event's data has %d bytes, want %d", got, 5<<20)
	}
}
