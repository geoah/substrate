package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"slices"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/build"
	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/recordid"
	"github.com/geoah/substrate/internal/strictjson"
)

const (
	maxAgentHeader       = 128 << 10
	maxAgentBody         = 256 << 10
	maxAgentEnvironments = 100
)

// handler serves the routes of internal/machine. An answer that is not a
// success holds one line of plain text for the owner.
func (a *agent) handler() http.Handler {
	mux := http.NewServeMux()
	one := machine.PathEnvironments + "/{id}"
	mux.HandleFunc("GET "+machine.PathInfo, a.serveInfo)
	mux.HandleFunc("GET "+machine.PathEnvironments, a.serveList)
	mux.HandleFunc("GET "+one, a.onEnvironment(func(w http.ResponseWriter, r *http.Request, h *hosted) {
		answer(w, h.status(r.Context()))
	}))
	mux.HandleFunc("PUT "+one, a.servePut)
	mux.HandleFunc("DELETE "+one, a.serveDelete)
	mux.HandleFunc("POST "+one+machine.PathPrepare, a.onEnvironment(a.servePrepare))
	mux.HandleFunc("POST "+one+machine.PathMCP, a.onEnvironment(func(w http.ResponseWriter, r *http.Request, h *hosted) {
		h.serveTools(w, r)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if len(r.Header.Values("Origin")) != 0 {
			http.Error(w, "browser requests refused", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func answer(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func (a *agent) onEnvironment(serve func(http.ResponseWriter, *http.Request, *hosted)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h := a.get(r.PathValue("id"))
		if h == nil {
			http.Error(w, "this machine does not have the environment", http.StatusNotFound)
			return
		}
		serve(w, r, h)
	}
}

func (a *agent) serveInfo(w http.ResponseWriter, r *http.Request) {
	name, _ := os.Hostname()
	free, _ := freeBytes(a.dir)
	cpus, memory := machineSize()
	commands := 0
	for _, h := range a.all() {
		commands += h.commands()
	}
	answer(w, machine.Info{
		Protocol: machine.Protocol, Version: build.Version(), Hostname: name, OS: runtime.GOOS, Arch: runtime.GOARCH,
		CPUs: cpus, MemoryBytes: memory, DiskFreeBytes: free, Runtimes: a.runtimes(r.Context()),
		Commands: commands,
	})
}

func (a *agent) serveList(w http.ResponseWriter, r *http.Request) {
	list := []machine.Status{}
	for _, h := range a.all() {
		list = append(list, h.status(r.Context()))
	}
	answer(w, list)
}

func (a *agent) servePut(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !recordid.Valid(id) {
		http.Error(w, "invalid environment id", http.StatusBadRequest)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAgentBody))
	if err != nil {
		http.Error(w, "invalid or oversized request", http.StatusBadRequest)
		return
	}
	var want machine.Environment
	if err := strictjson.DecodeBytes(body, &want, false); err != nil {
		http.Error(w, "the agent does not understand this environment, it may need an update: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := validateEnvironment(want); err != nil {
		http.Error(w, sentence(err.Error()), http.StatusBadRequest)
		return
	}
	given, err := readGiven(r, want)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer a.turn(id)()
	h := a.get(id)
	if h != nil && (h.removing() || !h.sameCheckout(want)) {
		// A removal goes on when the server hangs up.
		drafts, err := a.remove(context.WithoutCancel(r.Context()), h, !h.removing())
		switch {
		case errors.Is(err, errEnvironmentBusy), errors.Is(err, errDraftsUnread):
			http.Error(w, err.Error(), http.StatusConflict)
			return
		case err != nil:
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		case drafts > 0:
			http.Error(w, draftsInTheWay(drafts), http.StatusConflict)
			return
		}
		h = nil
	}
	if h == nil {
		if len(a.all()) >= maxAgentEnvironments {
			http.Error(w, "this machine has as many environments as an agent takes", http.StatusConflict)
			return
		}
		h = a.host(savedEnvironment{ID: id, Environment: want, Variables: given.names()}, given)
		h.begin()
	} else {
		h.change(want, given)
	}
	answer(w, h.status(r.Context()))
}

func (a *agent) serveDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	defer a.turn(id)()
	if h := a.get(id); h != nil {
		if _, err := a.remove(context.WithoutCancel(r.Context()), h, false); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *agent) servePrepare(w http.ResponseWriter, r *http.Request, h *hosted) {
	if n, _ := io.ReadFull(r.Body, make([]byte, 1)); n != 0 {
		http.Error(w, "a preparation takes no body", http.StatusBadRequest)
		return
	}
	defer a.turn(h.id)()
	given, err := readGiven(r, h.want())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	h.again(given)
	answer(w, h.status(r.Context()))
}

// given is what travels beside an environment and is never written down.
type given struct {
	variables []machine.Variable
	token     string // reads the repository once
}

func (g given) names() []string {
	var out []string
	for _, v := range g.variables {
		out = append(out, v.Name)
	}
	slices.Sort(out)
	return out
}

func readGiven(r *http.Request, e machine.Environment) (given, error) {
	var out given
	if values := r.Header.Values(machine.VariablesHeader); len(values) != 0 {
		if len(values) != 1 {
			return given{}, errors.New("the environment's variables cannot be read")
		}
		var err error
		if out.variables, err = machine.DecodeVariables(values[0]); err != nil {
			return given{}, err
		}
	}
	if values := r.Header.Values(checkoutHeader); len(values) != 0 {
		pins := r.Header.Values(checkoutPinHeader)
		if len(values) != 1 || len(pins) != 1 || pins[0] != agentgithub.CheckoutPin(e.Repository, e.Base, e.Directory) ||
			len(values[0]) < 16 || len(values[0]) > 4096 || !checkoutTokenChars.MatchString(values[0]) {
			return given{}, errors.New("checkout credential refused")
		}
		out.token = values[0]
	}
	return out, nil
}

// serveTools answers a call of the environment's tools.
func (h *hosted) serveTools(w http.ResponseWriter, r *http.Request) {
	h.gate.RLock()
	defer h.gate.RUnlock()
	if h.store == nil || h.removing() {
		http.Error(w, "the environment is not ready on this machine", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(h.ctx, cancel)()
	r = r.Clone(ctx)
	r.URL.Path = "/mcp"
	r.Header.Set("Authorization", "Bearer "+h.agent.bearer)
	h.tools.ServeHTTP(w, r)
}

// runtimes tells where commands can run on this machine.
func (a *agent) runtimes(ctx context.Context) map[machine.Runtime]machine.RuntimeState {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	docker := dockerState(ctx, a.docker)
	out := map[machine.Runtime]machine.RuntimeState{
		machine.RuntimeDocker:         docker,
		machine.RuntimeHost:           {Available: true},
		machine.RuntimeAgentSubstrate: a.clusterRuntime(ctx, docker),
	}
	if err := (&worktreeConfig{Runtime: runtimeHost, Prepare: &preparation{}}).validateRuntime(); err != nil {
		out[machine.RuntimeHost] = machine.RuntimeState{Detail: err.Error()}
	}
	if err := gitState(ctx); err != nil {
		for name := range out {
			out[name] = machine.RuntimeState{Detail: err.Error()}
		}
	}
	return out
}

// gitState tells whether the agent can keep a repository.
func gitState(ctx context.Context) error {
	raw, err := gitCmd(ctx, nil, "version").Output()
	var major, minor int
	if n, _ := fmt.Sscanf(string(raw), "git version %d.%d", &major, &minor); err != nil || n != 2 {
		slog.Warn("git does not answer", "error", err)
		return errors.New("Git is not installed on this machine. Install the package git.") //nolint:staticcheck,revive // ST1005: words for the owner.
	}
	if major < 2 || major == 2 && minor < 34 {
		return fmt.Errorf("Git %d.%d is too old. Install 2.34 or a newer one.", major, minor) //nolint:staticcheck,revive // ST1005: words for the owner.
	}
	return nil
}

// draftsInTheWay tells the owner how to give an environment another checkout.
// Its drafts are of the one that it has, and cannot be published while its
// record names another.
func draftsInTheWay(drafts int) string {
	open, them, chats := "1 draft is open", "it", "its chat"
	if drafts > 1 {
		open, them, chats = fmt.Sprintf("%d drafts are open", drafts), "them", "their chats"
	}
	return open + ", so the environment keeps its repository, branch and folder. Change them back, publish what is open or close it with End sandbox in " + chats +
		", then make the change again. Or remove the environment and add it again, which deletes " + them + "."
}
