// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Form 31 Authors

// Package router is the router of the Form 31 service: it serves the service's
// API, ProjectService and HealthService, over HTTP on the computer's own
// loopback address, and refuses every call but the question whether the service
// runs unless it carries the person's token (requirements SVC-002 and SVC-007,
// decisions 0706, 0715 and 0763).
//
// The router holds no state of its own and reaches the projects only through the
// Coordinator interface that it declares here; it imports no component. It also
// gives the person's commands their client of the API, which finds the service
// at FORM31_SERVICE or at 127.0.0.1:7346.
package router

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/types/known/timestamppb"

	servicev1alpha1 "form31.dev/form31/api/gen/form31/service/v1alpha1"
	"form31.dev/form31/api/gen/form31/service/v1alpha1/servicev1alpha1connect"
)

// Project is a project of the service, as the router's calls give it.
type Project struct {
	// Name, Clone and Config are the project's name, its clone's directory and
	// its configuration file.
	Name, Clone, Config string
	// Running is whether the project runs, and Reason why it does not.
	Running bool
	Reason  string
	// RetryAt is when the service tries the project again, or zero when it does
	// not by itself (requirement SVC-005).
	RetryAt time.Time
}

// Coordinator is what the router asks of the service's coordinator, which keeps
// and starts the projects. The router declares it, so that the two components do
// not import each other (requirement SVC-002).
type Coordinator interface {
	// Add keeps the clone, with its configuration file and environment, under
	// name, starts it and returns the project.
	Add(ctx context.Context, name, clone, config string, environment map[string]string) (Project, error)
	// List returns the projects, sorted by name.
	List() []Project
}

// authorization is the header that carries the person's token, as a bearer
// token.
const authorization = "Authorization"

// New returns the handler of the service's API for the coordinator c, which
// refuses every call but Running unless it carries token as a bearer token with
// the code unauthenticated, before it reaches c (requirement SVC-007).
func New(c Coordinator, token string) http.Handler {
	server := connect.NewServer()
	servicev1alpha1connect.RegisterProjectServiceHandler(server, &projects{c: c})
	servicev1alpha1connect.RegisterHealthServiceHandler(server, health{})
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	errors := connecthttp.NewErrorWriter()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != servicev1alpha1connect.HealthServiceRunningProcedure && !authorized(r, token) {
			_ = errors.Write(w, r, connect.NewError(connect.CodeUnauthenticated, "the call carries no valid token of the person"))
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// authorized reports whether r carries token, compared in constant time.
func authorized(r *http.Request, token string) bool {
	got, ok := strings.CutPrefix(r.Header.Get(authorization), "Bearer ")
	return ok && token != "" && subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
}

// projects serves ProjectService on a coordinator.
type projects struct {
	c Coordinator
}

// AddProject keeps the project and starts it (requirement SVC-003).
func (p *projects) AddProject(ctx context.Context, req *servicev1alpha1.AddProjectRequest) (*servicev1alpha1.AddProjectResponse, error) {
	project, err := p.c.Add(ctx, req.GetName(), req.GetClone(), req.GetConfig(), req.GetEnvironment())
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	return &servicev1alpha1.AddProjectResponse{Project: message(project)}, nil
}

// ListProjects lists the projects (requirement SVC-003).
func (p *projects) ListProjects(context.Context, *servicev1alpha1.ListProjectsRequest) (*servicev1alpha1.ListProjectsResponse, error) {
	var out servicev1alpha1.ListProjectsResponse
	for _, project := range p.c.List() {
		out.Projects = append(out.Projects, message(project))
	}
	return &out, nil
}

// message returns the API's message of project.
func message(project Project) *servicev1alpha1.Project {
	m := &servicev1alpha1.Project{
		Name: project.Name, Clone: project.Clone, Config: project.Config, Running: project.Running, Reason: project.Reason,
	}
	if !project.RetryAt.IsZero() {
		m.RetryAt = timestamppb.New(project.RetryAt)
	}
	return m
}

// health serves HealthService.
type health struct{}

// Running says that the service runs, and nothing about its projects
// (requirement SVC-007).
func (health) Running(context.Context, *servicev1alpha1.RunningRequest) (*servicev1alpha1.RunningResponse, error) {
	return &servicev1alpha1.RunningResponse{Running: true}, nil
}
