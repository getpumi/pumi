// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	configv1alpha1 "getpumi.dev/pumi/api/gen/pumi/config/v1alpha1"
	"getpumi.dev/pumi/internal/gateway"
	"getpumi.dev/pumi/internal/kernel/workflow"
	"getpumi.dev/pumi/internal/runner"
)

// providerURLs are the base URLs of the providers to which the gateway
// sends the calls, by API (decision 0243). The tests give fake providers in
// the environment of each command instead.
var providerURLs = map[gateway.API]string{
	gateway.MessagesAPI:  "https://api.anthropic.com",
	gateway.ResponsesAPI: "https://api.openai.com",
}

// gatewayShutdown is how long pumi run waits for the gateway's calls in
// progress when it stops.
const gatewayShutdown = 5 * time.Second

// modelGateway is the model gateway that pumi run serves on 127.0.0.1, as
// the in-process runner sees it (decision 0231).
type modelGateway struct {
	*gateway.Gateway
	server *gateway.Server
}

// URL is the base URL that a harness is given.
func (m *modelGateway) URL() string { return m.server.URL() }

// Totals returns the usage that the gateway counted for the token's
// invocation.
func (m *modelGateway) Totals(token string) (runner.GatewayTotals, error) {
	t, err := m.Gateway.Totals(token)
	return runner.GatewayTotals{Tokens: t.Tokens, CostMicrodollars: t.CostMicrodollars, CapReached: t.CapReached}, err
}

// shutdown stops serving the gateway, after the calls in progress or
// gatewayShutdown, also when ctx is done.
func (m *modelGateway) shutdown(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), gatewayShutdown)
	defer cancel()
	_ = m.server.Shutdown(ctx)
}

// serveGateway serves the model gateway of embedded mode on 127.0.0.1, at
// a port the system picks, in front of the providers of env (decision 0231). The
// calls of each adapter go to the provider of the API of its models
// (adapterAPIs). For an
// adapter in the API key mode, the gateway sends the key of the
// environment variable of env that its entry names on every call of its
// invocations (decisions 0225 and 0245). An adapter in the sign-in mode
// does not use the gateway: its harness talks to the provider directly
// (decision 0240). serveGateway returns nil, and serves nothing, when no
// adapter is in the API key mode. The gateway logs its refusals and the
// calls it could not pass to log, which never holds a key or a token.
func serveGateway(ctx context.Context, cfg *config, env environment, log io.Writer) (*modelGateway, error) {
	if err := checkPricedModels(cfg); err != nil {
		return nil, err
	}
	apis, err := adapterAPIs(cfg)
	if err != nil {
		return nil, err
	}
	keys := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(cfg.file.GetModels().GetAdapters())) {
		a := cfg.file.GetModels().GetAdapters()[name]
		if a.GetCredentialMode() != configv1alpha1.Adapter_CREDENTIAL_MODE_API_KEY {
			continue
		}
		if keys[name] = env.getenv(a.GetApiKeyEnv()); keys[name] == "" {
			return nil, fmt.Errorf("the environment variable %s, which the api_key_env of the adapter %q names, is not set or is empty", a.GetApiKeyEnv(), name)
		}
	}
	if len(keys) == 0 {
		return nil, nil
	}
	upstreams := map[gateway.API]*url.URL{}
	for api, raw := range env.providers {
		u, err := url.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("the provider's URL %q: %w", raw, err)
		}
		upstreams[api] = u
	}
	g, err := gateway.New(gateway.Config{
		Upstreams: upstreams, AdapterAPIs: apis,
		APIKeys: keys, Roles: modelRoles(cfg), AdapterRoles: fallbackRoles(cfg),
		Log: slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelInfo})),
	})
	if err != nil {
		return nil, err
	}
	server, err := gateway.Serve(ctx, g)
	if err != nil {
		return nil, err
	}
	return &modelGateway{Gateway: g, server: server}, nil
}

// modelRoles returns the model roles of the model configuration as the
// gateway maps them (decision 0233): each role's model, and its fallback's
// model when the fallback is on the same adapter. A fallback on another
// adapter is not a fallback within a run (decision 0246).
func modelRoles(cfg *config) map[string]gateway.Role {
	roles := map[string]gateway.Role{}
	for name, r := range cfg.file.GetModels().GetRoles() {
		role := gateway.Role{Model: r.GetModel()}
		if f := r.GetFallback(); f.GetAdapter() == r.GetAdapter() {
			role.Fallback = f.GetModel()
		}
		roles[name] = role
	}
	return roles
}

// fallbacks returns the model roles whose fallback is on another adapter,
// with that adapter and model (decision 0246).
func fallbacks(cfg *config) map[string]runner.Fallback {
	out := map[string]runner.Fallback{}
	for name, r := range cfg.file.GetModels().GetRoles() {
		if f := r.GetFallback(); f != nil && f.GetAdapter() != r.GetAdapter() {
			out[name] = runner.Fallback{Adapter: f.GetAdapter(), Model: f.GetModel()}
		}
	}
	return out
}

// fallbackRoles returns, by adapter, the model roles whose fallback is on
// that adapter and not on the role's own, as the gateway maps them for the
// invocations of that adapter: to the fallback's model, with no fallback
// of its own (decision 0246).
func fallbackRoles(cfg *config) map[string]map[string]gateway.Role {
	out := map[string]map[string]gateway.Role{}
	for name, f := range fallbacks(cfg) {
		if out[f.Adapter] == nil {
			out[f.Adapter] = map[string]gateway.Role{}
		}
		out[f.Adapter][name] = gateway.Role{Model: f.Model}
	}
	return out
}

// checkPricedModels refuses a model configuration whose role names a model,
// or a fallback model, that the list-price table does not list, whichever
// path its adapter takes: the gateway refuses the calls of such a model,
// and the runner cannot price its usage figures on the sign-in path
// (decisions 0229, 0241 and 0246).
func checkPricedModels(cfg *config) error {
	roles := cfg.file.GetModels().GetRoles()
	var errs []error
	for _, name := range slices.Sorted(maps.Keys(roles)) {
		r := roles[name]
		models := []string{r.GetModel()}
		if f := r.GetFallback(); f.GetModel() != "" {
			models = append(models, f.GetModel())
		}
		for _, m := range models {
			if _, ok := gateway.Price(m); !ok {
				errs = append(errs, fmt.Errorf("the model role %q names the model %q, which the list-price table (version %s) does not list", name, m, gateway.PricesVersion))
			}
		}
	}
	return errors.Join(errs...)
}

// adapterAPIs returns the API of each adapter that a model role or a
// fallback names, the API that the price table lists for its models
// (decisions 0243 and 0261), and refuses an adapter whose models use two
// APIs, because its harness speaks one. checkPricedModels has refused a
// model that the table does not list.
func adapterAPIs(cfg *config) (map[string]gateway.API, error) {
	uses := modelUses(cfg)
	out := map[string]gateway.API{}
	var errs []error
	for _, adapter := range slices.Sorted(maps.Keys(uses)) {
		byAPI := uses[adapter]
		apis := slices.Sorted(maps.Keys(byAPI))
		if len(apis) == 1 {
			out[adapter] = apis[0]
			continue
		}
		var each []string
		for _, api := range apis {
			for _, u := range byAPI[api] {
				each = append(each, fmt.Sprintf("%s for the role %q on the %s API", u.model, u.role, api))
			}
		}
		errs = append(errs, fmt.Errorf("the adapter %q is given models of two APIs, which its harness cannot both speak: %s", adapter, strings.Join(each, ", ")))
	}
	return out, errors.Join(errs...)
}

// modelUse is a model that a model role gives an adapter.
type modelUse struct{ role, model string }

// modelUses returns, by adapter and by API, the models that the model
// roles and their fallbacks give each adapter, of those that the price
// table lists.
func modelUses(cfg *config) map[string]map[gateway.API][]modelUse {
	uses := map[string]map[gateway.API][]modelUse{}
	add := func(adapter, role, model string) {
		m, ok := gateway.Price(model)
		if !ok {
			return
		}
		if uses[adapter] == nil {
			uses[adapter] = map[gateway.API][]modelUse{}
		}
		uses[adapter][m.API] = append(uses[adapter][m.API], modelUse{role, model})
	}
	roles := cfg.file.GetModels().GetRoles()
	for _, name := range slices.Sorted(maps.Keys(roles)) {
		r := roles[name]
		add(r.GetAdapter(), name, r.GetModel())
		if f := r.GetFallback(); f.GetModel() != "" {
			add(f.GetAdapter(), name, f.GetModel())
		}
	}
	return uses
}

// roleModels returns the models of each model role for an adapter in the
// sign-in mode: the role's model, and its fallback's model when the
// fallback is on the same adapter (decisions 0246 and 0254).
func roleModels(cfg *config) map[string]runner.Models {
	out := map[string]runner.Models{}
	for name, r := range modelRoles(cfg) {
		out[name] = runner.Models{Model: r.Model, Fallback: r.Fallback}
	}
	return out
}

// runnerGateway returns the gateway as the runner sees it: nil when pumi
// run serves none.
func runnerGateway(m *modelGateway) runner.Gateway {
	if m == nil {
		return nil
	}
	return m
}

// workflowModelRoles returns the model roles of the agent runs of the workflows,
// sorted and each once.
func workflowModelRoles(wfs ...*workflow.Workflow) []string {
	var names []string
	for _, wf := range wfs {
		names = append(names, wf.ModelRoles()...)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// resolveRoles gives each model role that the workflows name and the
// configuration file does not list the file's default role, as a role of
// its own name, so that the gateway, the runner and the circuit breaker
// treat it as any other role (decisions 0257 and 0264). It refuses a
// workflow that names such a role when the file has no default role
// (decisions 0233 and 0257). The workflows are the workflow of the file and
// the refinement workflow, whose check runs on the model role
// refinement-checker.
func resolveRoles(cfg *config, wfs ...*workflow.Workflow) error {
	m := cfg.file.GetModels()
	var missing []string
	for _, r := range workflowModelRoles(wfs...) {
		if _, ok := m.GetRoles()[r]; ok {
			continue
		}
		if m.GetDefaultRole() == nil {
			missing = append(missing, strconv.Quote(r))
			continue
		}
		if m.Roles == nil {
			m.Roles = map[string]*configv1alpha1.Role{}
		}
		m.Roles[r] = proto.CloneOf(m.GetDefaultRole())
	}
	if len(missing) > 0 {
		return fmt.Errorf("the workflows name the model roles %s, which models.roles of the configuration file does not list, and the file sets no models.default_role for them (decision 0257)", strings.Join(missing, ", "))
	}
	return nil
}

// describe says where the gateway serves, when it serves, and which
// credential reaches the provider for each adapter. m may be nil.
func (m *modelGateway) describe(cfg *config) string {
	adapters := cfg.file.GetModels().GetAdapters()
	var each []string
	for _, name := range slices.Sorted(maps.Keys(adapters)) {
		if adapters[name].GetCredentialMode() == configv1alpha1.Adapter_CREDENTIAL_MODE_SIGN_IN {
			each = append(each, fmt.Sprintf("the harness of %s talks to the provider directly with the person's own sign-in", name))
		} else {
			each = append(each, fmt.Sprintf("for %s it sends the API key of %s", name, adapters[name].GetApiKeyEnv()))
		}
	}
	if m == nil {
		return fmt.Sprintf("No model gateway runs: %s.", strings.Join(each, "; "))
	}
	return fmt.Sprintf("The model gateway serves at %s; %s.", m.URL(), strings.Join(each, "; "))
}
