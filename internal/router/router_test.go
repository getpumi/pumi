// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

package router_test

import (
	"context"
	"errors"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect/v2"

	servicev1alpha1 "form31.dev/form31/api/gen/form31/service/v1alpha1"
	"form31.dev/form31/api/gen/form31/service/v1alpha1/servicev1alpha1connect"
	"form31.dev/form31/internal/router"
)

// coordinator is the test's coordinator: it keeps the projects that it is given
// and counts the calls that reach it.
type coordinator struct {
	mu       sync.Mutex
	calls    int
	projects []router.Project
}

func (c *coordinator) Add(_ context.Context, name, clone, config string, environment map[string]string) (router.Project, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	p := router.Project{Name: name, Clone: clone, Config: config, Running: environment["PATH"] != ""}
	c.projects = append(c.projects, p)
	return p, nil
}

func (c *coordinator) List() []router.Project {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	return append([]router.Project{}, c.projects...)
}

func (c *coordinator) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

// serve serves the router in front of c, which holds token, and returns the
// address that it listens on.
func serve(t *testing.T, c router.Coordinator, token string) string {
	t.Helper()
	server := httptest.NewServer(router.New(c, token))
	t.Cleanup(server.Close)
	return strings.TrimPrefix(server.URL, "http://")
}

// Verifies: SVC-007
func TestEveryCallNeedsTheToken(t *testing.T) {
	t.Parallel()
	c := &coordinator{}
	address := serve(t, c, "the-token")
	for name, token := range map[string]string{"no token": "", "another token": "another-token"} {
		client := servicev1alpha1connect.NewProjectServiceClient(router.Client(address, token))
		_, listErr := client.ListProjects(t.Context(), &servicev1alpha1.ListProjectsRequest{})
		_, addErr := client.AddProject(t.Context(), &servicev1alpha1.AddProjectRequest{Name: "a", Clone: "/a", Config: "/a/c"})
		for call, err := range map[string]error{"ListProjects": listErr, "AddProject": addErr} {
			if connect.CodeOf(err) != connect.CodeUnauthenticated {
				t.Errorf("%s with %s returned %v, want the code unauthenticated", call, name, err)
			}
		}
	}
	if n := c.count(); n != 0 {
		t.Fatalf("%d calls reached the coordinator with no valid token, want none", n)
	}
	client := servicev1alpha1connect.NewProjectServiceClient(router.Client(address, "the-token"))
	added, err := client.AddProject(t.Context(), &servicev1alpha1.AddProjectRequest{
		Name: "a", Clone: "/a", Config: "/a/c", Environment: map[string]string{"PATH": "/bin"},
	})
	if err != nil || added.GetProject().GetName() != "a" || !added.GetProject().GetRunning() {
		t.Fatalf("AddProject with the token = %v, %v; want the project a, running", added, err)
	}
	listed, err := client.ListProjects(t.Context(), &servicev1alpha1.ListProjectsRequest{})
	if err != nil || len(listed.GetProjects()) != 1 || listed.GetProjects()[0].GetClone() != "/a" {
		t.Fatalf("ListProjects with the token = %v, %v; want the project a", listed, err)
	}
}

// Verifies: SVC-007
func TestTheRunningQuestionNeedsNoToken(t *testing.T) {
	t.Parallel()
	c := &coordinator{}
	address := serve(t, c, "the-token")
	health := servicev1alpha1connect.NewHealthServiceClient(router.Client(address, ""))
	res, err := health.Running(t.Context(), &servicev1alpha1.RunningRequest{})
	if err != nil || !res.GetRunning() {
		t.Fatalf("Running with no token = %v, %v; want that the service runs", res, err)
	}
	if n := c.count(); n != 0 {
		t.Errorf("the question reached the coordinator %d times, want none", n)
	}
}

// Verifies: SVC-007
func TestTheServiceListensOnlyOnTheComputer(t *testing.T) {
	t.Parallel()
	for _, address := range []string{"0.0.0.0:7346", "[::]:7346", ":7346", "example.com:7346", "localhost:7346", "192.0.2.1:7346", "7346"} {
		l, err := router.Listen(t.Context(), address)
		if err == nil {
			_ = l.Close()
			t.Errorf("Listen(%q) succeeded, want a refusal", address)
			continue
		}
		if !strings.Contains(err.Error(), "only on the computer itself") {
			t.Errorf("Listen(%q) returned %q, want it to say that the service listens only on the computer itself", address, err)
		}
	}
	for _, address := range []string{"127.0.0.1:0", "[::1]:0"} {
		l, err := router.Listen(t.Context(), address)
		if errors.Is(err, syscall.EADDRNOTAVAIL) || errors.Is(err, syscall.EAFNOSUPPORT) {
			t.Logf("this computer has no address for %s: %v", address, err)
			continue
		}
		if err != nil {
			t.Errorf("Listen(%q) = %v, want it to listen", address, err)
			continue
		}
		_ = l.Close()
	}
}

// Verifies: SVC-007
func TestTheTokenIsKept(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "form31")
	first, err := router.EnsureToken(dir)
	if err != nil || len(first) < 32 {
		t.Fatalf("EnsureToken = %q, %v; want a long random token", first, err)
	}
	info, err := os.Stat(filepath.Join(dir, "token"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("the token file has the mode %v, want 0600", info.Mode().Perm())
	}
	if dirInfo, err := os.Stat(dir); err != nil || dirInfo.Mode().Perm() != 0o700 {
		t.Errorf("the data directory is %v, %v; want the mode 0700", dirInfo, err)
	}
	second, err := router.EnsureToken(dir)
	if err != nil || second != first {
		t.Errorf("the next start read the token %q, %v; want the same token", second, err)
	}
	read, err := router.ReadToken(dir)
	if err != nil || read != first {
		t.Errorf("ReadToken = %q, %v; want the token that the service wrote", read, err)
	}
	if _, err := router.ReadToken(filepath.Join(t.TempDir(), "none")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ReadToken of a directory with no token = %v, want fs.ErrNotExist", err)
	}
}

// An empty file holds no token: a client says so, and the next start writes one.
//
// Verifies: SVC-007
func TestAnEmptyTokenFileHoldsNoToken(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := router.ReadToken(dir); err == nil || !strings.Contains(err.Error(), "is empty") {
		t.Errorf("ReadToken of an empty file = %v, want that it is empty", err)
	}
	if renewed, err := router.EnsureToken(dir); err != nil || len(renewed) < 32 {
		t.Errorf("EnsureToken with an empty file = %q, %v; want a new token", renewed, err)
	}
}

// Verifies: SVC-005
func TestTheListGivesTheTimeOfTheNextTry(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 30, 12, 0, 5, 0, time.UTC)
	c := &coordinator{projects: []router.Project{{Name: "late", RetryAt: at}, {Name: "refused"}}}
	client := servicev1alpha1connect.NewProjectServiceClient(router.Client(serve(t, c, "a-token"), "a-token"))
	listed, err := client.ListProjects(t.Context(), &servicev1alpha1.ListProjectsRequest{})
	if err != nil || len(listed.GetProjects()) != 2 {
		t.Fatalf("ListProjects = %v, %v; want two projects", listed, err)
	}
	if got := listed.GetProjects()[0].GetRetryAt(); !got.AsTime().Equal(at) {
		t.Errorf("the stopped project is tried again at %v, want %v", got, at)
	}
	if got := listed.GetProjects()[1].GetRetryAt(); got != nil {
		t.Errorf("the refused project is tried again at %v, want no time", got)
	}
}
