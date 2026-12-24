package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func catalogSafetyEdit(props map[string]any) bool {
	for k, v := range props {
		if k == "enabled" && v == false {
			continue
		}
		if (k == "checkoutToken" || k == "checkoutTokenFrom" || k == "checkoutBinding") && v == nil {
			continue
		}
		return false
	}
	return len(props) > 0
}

// Only the complete absence of a descriptor indicates a legacy worker.
// Ambiguous or malformed discovery must not downgrade to that path.
func checkoutDescriptor(server *erow) (map[string]any, bool) {
	var schema map[string]any
	var found bool
	for _, tool := range mcpDiscoveredToolsOf(server) {
		if tool.Name != "workspace_preflight" {
			continue
		}
		if found {
			return nil, false
		}
		found, schema = true, tool.InputSchema
	}
	raw, present := schema["x-substrate-checkout"]
	if !present {
		return nil, true
	}
	meta, ok := raw.(map[string]any)
	return meta, ok && meta != nil
}

// Original worktree workers only supported Docker and omitted runtime.
// An explicit, unrecognized runtime must never fall back to that default.
func checkoutRuntimeMatches(meta map[string]any, runtime any) bool {
	v, present := meta["runtime"]
	if !present {
		return runtime == "docker"
	}
	return (v == "docker" || v == "agentsubstrate" || v == "host") && v == runtime
}

func trustedCheckout(prop func(string) any, server *erow) bool {
	meta, ok := checkoutDescriptor(server)
	return ok && propRefID(prop("environmentProvider")) != "" && propRefID(prop("codeRepository")) != "" &&
		checkoutRuntimeMatches(meta, prop("runtime")) && prop("checkoutBinding") == propString(server, "grantBinding") && propString(server, "grantBinding") != "" &&
		(mcpAuthType(server) == "bearer" || propString(server, "url") == machine.URL(server.ID) && mcpAuthType(server) == "none") &&
		mcp.NormalizeTransport(propString(server, "transport")) == mcp.TransportStreamableHTTP &&
		strings.HasPrefix(propString(server, "url"), "https://") && meta["token"] == true &&
		meta["repository"] == prop("repository") && meta["base"] == prop("base") && meta["directory"] == prop("directory")
}

// checkoutDestination are the properties of an environment that say where its
// secrets go. Its connection has one of its own, grantBinding.
var checkoutDestination = []string{"environmentProvider", "codeRepository", "repository", "base", "directory", "runtime"}

func (t *txn) guardCheckoutSecret(sp *applySpec, prop func(string) any, server *erow) error {
	if t.movingSecret {
		return nil
	}
	token, writesToken := sp.props["checkoutToken"]
	from, writesFrom := sp.props["checkoutTokenFrom"]
	writesToken = writesToken || writesFrom
	binding, writesBinding := sp.props["checkoutBinding"]
	if writesToken || writesBinding {
		if !writesToken || !writesBinding || (token == nil && from == nil) != (binding == nil) {
			return fmt.Errorf("%w: update the checkout credential and reviewed connection together", substrate.ErrValidation)
		}
		if token == nil && from == nil {
			return nil
		}
		raw, _ := token.(string)
		if from != nil {
			var err error
			if raw, err = t.ds.openSavedSecret(t.ctx, t.tx, from); err != nil {
				return err
			}
		}
		header, _, err := checkoutCredential(raw)
		if err != nil {
			return err
		}
		if !trustedCheckout(prop, server) {
			return fmt.Errorf("%w: review the matching HTTPS worker before it gets a checkout credential", substrate.ErrValidation)
		}
		if machine.IsCheckoutKey(header) && !takesCheckoutKey(server) {
			return fmt.Errorf("%w: this worker is too old for an SSH key. Update it and refresh its connection, or choose a GitHub token", substrate.ErrValidation)
		}
	}
	if prop("checkoutToken") == nil && prop("checkoutTokenFrom") == nil && prop("checkoutBinding") == nil {
		return nil
	}
	if !writesToken && sp.existing != nil {
		for _, k := range checkoutDestination {
			if !jsonEqual(prop(k), sp.existing.Props[k]) {
				return fmt.Errorf("%w: remove or replace the checkout credential before changing this destination", substrate.ErrForbidden)
			}
		}
	}
	return nil
}

// Old workers have no descriptor. They can keep their existing local
// credentials, but can never receive a checkout token from the server.
func matchesWorker(env, server *erow) bool {
	if holdsSecret(env, "checkoutToken") || propString(env, "checkoutBinding") != "" {
		return holdsSecret(env, "checkoutToken") && trustedCheckout(func(k string) any { return env.Props[k] }, server)
	}
	if propRefID(env.Props["environmentProvider"]) == "" {
		return true
	}
	desc, ok := checkoutDescriptor(server)
	if !ok {
		return false
	}
	if desc == nil {
		return true
	}
	return propRefID(env.Props["codeRepository"]) != "" && checkoutRuntimeMatches(desc, env.Props["runtime"]) &&
		desc["repository"] == env.Props["repository"] && desc["base"] == env.Props["base"] && desc["directory"] == env.Props["directory"]
}

// checkoutArgs fills in what the environment already says about a new draft's
// checkout, before a card shows the call, so an agent gives only its goal. A
// value it does give is left as it is: configureCheckout refuses another
// checkout. A worker that takes no such argument is sent none.
func (l *agentLoop) checkoutArgs(ctx context.Context, tool *resolvedMCPTool, args map[string]any) (map[string]any, error) {
	env, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: tool.serverID})
	if err != nil || env == nil || env.DeletedAt != nil {
		return args, err
	}
	takes, _ := tool.inputSchema["properties"].(map[string]any)
	filled := make(map[string]any, len(args)+3)
	maps.Copy(filled, args)
	for arg, prop := range map[string]string{"repository": "repository", "base": "base", "sourceDirectory": "directory"} {
		value := propString(env, prop)
		if _, known := takes[arg]; !known || value == "" {
			continue
		}
		if given, exists := filled[arg]; !exists || given == "" {
			filled[arg] = value
		}
	}
	return filled, nil
}

var refreshCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

var errCheckoutUnavailable = errors.New("review the sandbox checkout and its credential before fetching")

func (l *agentLoop) configureCheckout(ctx context.Context, server *erow, name string, args map[string]any, cfg *mcp.ClientConfig) error {
	// The worker rechecks the live base before publishing. The token can read
	// that base only. GitHub publication uses the separately reviewed account.
	refresh, _ := args["refreshBase"].(string)
	if name != "workspace_preflight" && name != "workspace_open" && name != "workspace_publish" && !(name == "workspace_edit" && refreshCommit.MatchString(refresh)) {
		return nil
	}
	env, err := l.ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMEnvironment, ID: server.ID})
	if err != nil || env == nil || env.DeletedAt != nil || env.Props["enabled"] != true {
		return errCheckoutUnavailable
	}
	if propRefID(env.Props["environmentProvider"]) == "" {
		return nil
	}
	if err := reviewToken(env); err != nil {
		return err
	}
	if _, err = l.ds.liveSandboxCatalog(ctx, env); err != nil || !matchesWorker(env, server) {
		return errCheckoutUnavailable
	}
	if name == "workspace_open" {
		dir, _ := args["sourceDirectory"].(string)
		desc, _ := checkoutDescriptor(server)
		if args["repository"] != propString(env, "repository") || args["base"] != propString(env, "base") ||
			((desc != nil || propString(env, "runtime") == "docker") && agentgithub.NormalizeEditableScope(dir) != agentgithub.NormalizeEditableScope(propString(env, "directory"))) {
			return errCheckoutUnavailable
		}
	}
	if !holdsSecret(env, "checkoutToken") {
		return nil
	}
	onMachine, err := l.ds.machinePin(ctx, env)
	if err != nil || l.in.environment != env.ID || l.in.environmentBinding != sandboxDestination(env, server, onMachine) {
		return errCheckoutUnavailable
	}
	stored, err := l.ds.openSecretProp(ctx, env, "checkoutToken")
	if err != nil {
		return errCheckoutUnavailable
	}
	header, secrets, err := checkoutCredential(stored)
	if err != nil {
		return errCheckoutUnavailable
	}
	if machine.IsCheckoutKey(header) && !takesCheckoutKey(server) {
		if onMachine != "" {
			return errKeyOldMachine
		}
		return errKeyOldWorker
	}
	cfg.ToolHeaders = map[string]map[string]string{name: {
		checkoutHeader:    header,
		checkoutPinHeader: agentgithub.CheckoutPin(propString(env, "repository"), propString(env, "base"), propString(env, "directory")),
	}}
	cfg.Secrets = append(cfg.Secrets, secrets...)
	return nil
}
