package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/strictjson"
)

// Profiles describe the checkout. The operator binds each one to a reusable
// image and a separate authenticated endpoint. Only the authenticated broker
// can supply the optional checkout credential for an enrolled binding.
type workspaceCatalog struct {
	Environments map[string]workerEnvironment `json:"environments"`
	Repositories map[string]repositoryProfile `json:"repositories"`
	Bindings     map[string]workerBinding     `json:"bindings"`
}

type repositoryProfile struct {
	Realm         string   `json:"realm"`
	Base          string   `json:"base"`
	Scope         string   `json:"scope"`
	Instructions  string   `json:"instructions"`
	Setup         string   `json:"setup"`
	Check         string   `json:"check"`
	Review        string   `json:"review"`
	MaxExecutions int      `json:"maxExecutions,omitempty"`
	Environments  []string `json:"environments"`
	// Prepare makes the environment's image ready for this repository.
	Prepare *preparation `json:"prepare,omitempty"`
}

type workerEnvironment struct {
	Actor *actorConfig `json:"agentSubstrate,omitempty"`
	Realm string       `json:"realm"`
	// Runtime is where commands run, as in worktreeConfig. On the machine
	// itself there is no image.
	Runtime           string   `json:"runtime,omitempty"`
	Image             string   `json:"image,omitempty"`
	Repositories      []string `json:"repositories"`
	CPUs              string   `json:"cpus,omitempty"`
	Memory            string   `json:"memory,omitempty"`
	PIDs              int      `json:"pids,omitempty"`
	BackgroundSeconds int      `json:"backgroundSeconds,omitempty"`
	// Commands bounds the drafts of a binding that run a command at once. What
	// Docker says of its machine is too much where Docker runs in a container
	// with limits of its own.
	Commands int `json:"commands,omitempty"`
}

type workerBinding struct {
	Environment        string `json:"environment"`
	Repository         string `json:"repository"`
	Directory          string `json:"directory"`
	Mirror             string `json:"mirror"`
	TokenFile          string `json:"tokenFile"`
	FetchTokenFile     string `json:"fetchTokenFile,omitempty"`
	Publish            bool   `json:"publish,omitempty"`
	Exec               bool   `json:"exec,omitempty"`
	ThreadIdle         bool   `json:"threadIdle,omitempty"`
	DraftHours         *int   `json:"draftHours,omitempty"`
	AllowCheckoutToken bool   `json:"allowCheckoutToken,omitempty"`
}

var catalogID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

func (c workspaceCatalog) resolve(realm, name string) (project, string, error) {
	b := c.Bindings[name]
	p := c.Repositories[b.Repository]
	e := c.Environments[b.Environment]
	if !catalogID.MatchString(name) || !catalogID.MatchString(realm) || realm != e.Realm || realm != p.Realm ||
		!slices.Contains(e.Repositories, b.Repository) || !slices.Contains(p.Environments, b.Environment) {
		return project{}, "", errors.New("repository, environment and worker must authorize the same binding")
	}
	image := e.Image
	if e.Runtime == runtimeHost {
		if image != "" {
			return project{}, "", errors.New("the runtime host runs commands on the machine itself, so leave out image")
		}
		image = hostImage
	} else if !imageID.MatchString(image) {
		return project{}, "", errors.New("an environment needs the ID of its image, sha256 and 64 digits, or the runtime host")
	}
	if agentgithub.ValidateProject(b.Repository, p.Base) != nil || !agentgithub.ValidEditableScope(p.Scope) ||
		p.MaxExecutions < 0 || e.Commands < 0 || !bounded(p.Check, 4096) || !bounded(p.Setup, 2048) || !bounded(p.Review, 2048) || !bounded(p.Instructions, 4096) ||
		(e.Actor != nil && e.Image != e.Actor.Image) || !filepath.IsAbs(b.Directory) || !filepath.IsAbs(b.Mirror) ||
		!filepath.IsAbs(b.TokenFile) || (b.FetchTokenFile != "" && !filepath.IsAbs(b.FetchTokenFile)) {
		return project{}, "", errors.New("invalid repository profile, Agent Substrate image or binding path")
	}
	if b.AllowCheckoutToken && b.FetchTokenFile != "" {
		return project{}, "", errors.New("choose one source of checkout credentials")
	}
	var lifetime time.Duration
	if h := b.DraftHours; h != nil {
		if !b.ThreadIdle || *h < minDraftHours || *h > maxDraftHours {
			return project{}, "", fmt.Errorf("draftHours must be %d to %d and requires threadIdle", minDraftHours, maxDraftHours)
		}
		lifetime = time.Duration(*h) * time.Hour
	}
	// These operator defaults do not redirect a checkout. Toggling either
	// must leave existing drafts and publication receipts reachable.
	threadIdle, allowCheckoutToken := b.ThreadIdle, b.AllowCheckoutToken
	b.ThreadIdle, b.AllowCheckoutToken, b.DraftHours = false, false, nil
	// A draft outlives the images that its commands run in.
	identity := p
	identity.Prepare = nil
	// Include the route and profile in the persistent draft identity. Never
	// store the credential bytes or disclose storage paths in tool responses.
	binding, err := json.Marshal([]any{name, b, identity})
	if err != nil {
		return project{}, "", err
	}
	return project{
		Profile: &p, binding: digest(binding), threadIdle: threadIdle, draftLifetime: lifetime, allowCheckoutToken: allowCheckoutToken,
		Directory: b.Directory, Repository: b.Repository,
		Base: p.Base, SourceDirectory: p.Scope, Check: p.Check, AllowExec: b.Exec, AllowPullRequests: b.Publish,
		TokenFile: b.FetchTokenFile, Worktree: &worktreeConfig{
			Actor: e.Actor, Prepare: p.Prepare, Runtime: e.Runtime, Mirror: b.Mirror, FetchBeforeOpen: true,
			RemoteURL: checkoutURL(b.Repository), BrokerPublish: true,
			CPUs: e.CPUs, Memory: e.Memory, PIDsLimit: e.PIDs, BackgroundSeconds: e.BackgroundSeconds,
		},
	}, image, nil
}

func checkoutURL(repository string) string {
	return "https://github.com/" + repository + ".git"
}

func (p project) checkoutPin() string {
	return agentgithub.CheckoutPin(p.Repository, p.Base, p.SourceDirectory)
}

func (p project) acceptsCheckoutToken() bool {
	return p.allowCheckoutToken && p.binding != "" && p.Profile != nil && p.TokenFile == "" &&
		p.Worktree != nil && p.Worktree.FetchBeforeOpen && p.Worktree.BrokerPublish &&
		p.Worktree.RemoteURL == checkoutURL(p.Repository)
}

type checkoutTokenKey struct{}

const (
	checkoutHeader    = "X-Substrate-Checkout-Token"
	checkoutPinHeader = "X-Substrate-Checkout-Pin"
)

var checkoutTokenChars = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

// The token may accompany exactly one Git-backed tool call. In particular
// never admit it to discovery, a script or a detached background job.
func (p project) checkoutCall(body []byte) bool {
	var msg struct {
		Method string `json:"method"`
		Params struct {
			Name      string `json:"name"`
			Arguments struct {
				RefreshBase string `json:"refreshBase"`
			} `json:"arguments"`
		} `json:"params"`
	}
	if json.Unmarshal(body, &msg) != nil || msg.Method != "tools/call" {
		return false
	}
	switch msg.Params.Name {
	case "workspace_preflight", "workspace_open":
		return true
	case "workspace_edit":
		return commitPattern.MatchString(msg.Params.Arguments.RefreshBase)
	case "workspace_publish":
		return p.AllowPullRequests
	}
	return false
}

func (c workspaceCatalog) store(b workerBinding, cfg project, image string, size func() (int, uint64), used *sharedRoom) (*workspaceStore, error) {
	store, err := configuredStore(cfg, image)
	if err != nil {
		return nil, err
	}
	store.capacity = catalogPlaces(c.Environments[b.Environment], cfg.Worktree, size, used)
	return store, nil
}

// catalogPlaces is what a binding may run at once: one command always, and more
// up to the environment's commands, as long as the machine has room for them
// beside the other bindings, by the limits of each. Nil is one, for a template of
// Agent Substrate, whose free workers nobody knows here.
func catalogPlaces(e workerEnvironment, c *worktreeConfig, size func() (int, uint64), used *sharedRoom) func(context.Context) allowance {
	cpus, memory, err := c.size()
	if err != nil || e.Actor != nil {
		return nil
	}
	most := cmp.Or(e.Commands, maxTasks)
	if e.Runtime == runtimeHost {
		most = 1
	}
	return func(context.Context) allowance {
		processors, total := size()
		return allowance{
			most: most, one: load{cpus: cpus, memory: memory},
			has: []load{{cpus: int64(processors) * 1000, memory: int64(total)}}, in: used,
		}
	}
}

func catalogWorker(ctx context.Context, path, realm string) (http.Handler, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: operator-supplied catalog.
	if err != nil {
		return nil, err
	}
	var c workspaceCatalog
	if strictjson.DecodeBytes(raw, &c, false) != nil || len(c.Bindings) == 0 || len(c.Bindings) > 16 {
		return nil, errors.New("expected one to sixteen workspace bindings")
	}
	mux := http.NewServeMux()
	var paths []string
	seen := map[string]bool{}
	var stores []*workspaceStore
	used := &sharedRoom{}
	size := sync.OnceValues(func() (int, uint64) {
		ctx, cancel := context.WithTimeout(ctx, dockerPatience)
		defer cancel()
		if n, memory, err := dockerSize(ctx, runDocker); err == nil {
			return n, memory
		}
		return machineSize()
	})
	ready := false
	defer func() {
		if !ready {
			for _, s := range stores {
				_ = s.disk.Close()
			}
		}
	}()
	for name, b := range c.Bindings {
		cfg, image, err := c.resolve(realm, name)
		if err != nil {
			return nil, err
		}
		for _, dir := range []string{cfg.Directory, cfg.Worktree.Mirror} {
			// Resolve aliases before comparing persistent paths. Catalog storage
			// is provisioned by the operator before startup.
			dir, err = filepath.EvalSymlinks(dir)
			if err != nil {
				return nil, errors.New("provision workspace directories and mirrors first")
			}
			for _, other := range paths {
				if pathsOverlap(dir, other) {
					return nil, errors.New("workspace bindings need separate storage")
				}
			}
			paths = append(paths, dir)
		}
		data, err := os.ReadFile(b.TokenFile)
		token := strings.TrimSpace(string(data))
		if err != nil || !bounded(token, 4096) || len(token) < 32 || strings.ContainsAny(token, " \t\r\n") || seen[digest([]byte(token))] {
			return nil, errors.New("each workspace requires its own worker token")
		}
		seen[digest([]byte(token))] = true
		store, err := c.store(b, cfg, image, size, used)
		if err != nil {
			return nil, err
		}
		stores = append(stores, store)
		prefix := "/" + name
		mux.Handle("POST "+prefix+"/mcp", http.StripPrefix(prefix, toolHandler(token, store.tools(), store)))
	}
	for _, s := range stores {
		if _, err := s.sweep(); err != nil {
			return nil, err
		}
	}
	for _, s := range stores {
		go func() {
			defer s.disk.Close()
			s.reap(ctx)
		}()
	}
	ready = true
	return mux, nil
}
