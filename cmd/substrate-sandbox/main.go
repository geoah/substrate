// Command substrate-sandbox is an optional, single-owner MCP worker. Run
// it on a separate worker host. The script runtime is selected by the operator.
package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/agentdesktop"
	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/machinelink"
	"github.com/geoah/substrate/internal/mcp"
	functions "github.com/geoah/substrate/internal/runner"
)

const (
	maxScript = 64 << 10
	maxOutput = 24 << 10
	runWindow = 30 * time.Second
)

var imageID = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func legacyWorker() http.Handler {
	token := os.Getenv("SUBSTRATE_SANDBOX_WORKER_TOKEN")
	image := os.Getenv("SUBSTRATE_SANDBOX_WORKER_IMAGE")
	runtime := os.Getenv("SUBSTRATE_SANDBOX_SCRIPT_RUNTIME")
	scriptImage, run, err := scriptRuntime(runtime, image)
	if err != nil {
		slog.Error("invalid sandbox configuration", "error", err)
		os.Exit(1)
	}
	if len(token) < 32 || strings.ContainsAny(token, " \t\r\n") {
		slog.Error("set SUBSTRATE_SANDBOX_WORKER_TOKEN to a random token of at least 32 characters")
		os.Exit(1)
	}
	var extra []mcp.Tool
	if path := os.Getenv("SUBSTRATE_SANDBOX_GCLOUD"); path != "" {
		tool, err := cloudTool(path)
		if err != nil {
			slog.Error("invalid cloud configuration", "error", err)
			os.Exit(1)
		}
		extra = append(extra, tool)
	}
	var seedRepository string
	if path := os.Getenv("SUBSTRATE_SANDBOX_SEED"); path != "" {
		seed, err := openSeed(context.Background(), path, image)
		if err != nil {
			slog.Error("invalid sandbox seed", "error", err)
			os.Exit(1)
		}
		extra = append(extra, seed.toolsForAgent()...)
		seedRepository = seed.Repository
	}
	if path := os.Getenv("SUBSTRATE_SANDBOX_PROJECT"); path != "" {
		store, err := openWorkspaces(path, image)
		if err != nil {
			slog.Error("invalid sandbox project", "error", err)
			os.Exit(1)
		}
		if seedRepository != "" && seedRepository != store.config.Repository {
			slog.Error("the source image and draft must name the same repository")
			os.Exit(1)
		}
		if _, err := store.sweep(); err != nil {
			slog.Error("cannot read workspace storage", "error", err)
			os.Exit(1)
		}
		go store.reap(context.Background())
		extra = append(extra, store.tools()...)
	}
	if desktopImage := os.Getenv("SUBSTRATE_SANDBOX_DESKTOP_IMAGE"); desktopImage != "" {
		tools, err := agentdesktop.New(desktopImage)
		if err != nil {
			slog.Error("invalid desktop configuration", "error", err)
			os.Exit(1)
		}
		extra = append(extra, tools...)
	}
	return workerHandler(token, scriptImage, run, extra...)
}

// exitTokenRefused tells a service manager that starting the agent again
// cannot help (EX_CONFIG).
const exitTokenRefused = 78

func main() {
	if len(os.Args) > 1 && os.Args[1] == "agent" {
		if err := runAgent(os.Args[2:]); err != nil {
			slog.Error("the agent stopped", "error", err)
			if errors.Is(err, machinelink.ErrTokenRefused) {
				os.Exit(exitTokenRefused)
			}
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == gitSSHArgument {
		os.Exit(runGitSSH(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == guestArgument {
		if err := runRoomGuest(os.Args[2:]); err != nil {
			slog.Error("the sandbox's guest stopped", "error", err)
			os.Exit(1)
		}
		return
	}
	var handler http.Handler
	if path := os.Getenv("SUBSTRATE_SANDBOX_CATALOG"); path != "" {
		var err error
		handler, err = catalogWorker(context.Background(), path, os.Getenv("SUBSTRATE_SANDBOX_REALM"))
		if err != nil {
			slog.Error("invalid workspace catalog", "error", err)
			os.Exit(1)
		}
	} else {
		handler = legacyWorker()
	}
	// Cleartext stays on loopback. Listening on the network requires both TLS files.
	addr, err := loopbackAddress(os.Getenv("SUBSTRATE_SANDBOX_LOOPBACK_PORT"))
	if err != nil {
		slog.Error("invalid sandbox port", "error", err)
		os.Exit(1)
	}
	srv := &http.Server{
		Addr: addr, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 150 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: maxHeaders,
	}
	cert, key := os.Getenv("SUBSTRATE_SANDBOX_TLS_CERT"), os.Getenv("SUBSTRATE_SANDBOX_TLS_KEY")
	if cert != "" || key != "" {
		srv.Addr = ":8443"
		err = srv.ListenAndServeTLS(cert, key)
	} else {
		err = srv.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("sandbox worker stopped", "error", err)
		os.Exit(1)
	}
}

type runner func(ctx context.Context, image, script string) (result, error)

func loopbackAddress(port string) (string, error) {
	if port == "" {
		port = "8091"
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return "", errors.New("SUBSTRATE_SANDBOX_LOOPBACK_PORT must be a port between 1 and 65535")
	}
	return "127.0.0.1:" + strconv.FormatUint(n, 10), nil
}

func scriptRuntime(name, image string) (string, runner, error) {
	switch name {
	case "isolated":
		if os.Geteuid() == 0 {
			return "", nil, errors.New("run isolated scripts under a dedicated non-root uid")
		}
		return "isolated", func(ctx context.Context, _, script string) (result, error) {
			out, code, truncated, err := functions.RunIsolatedScript(ctx, script)
			return result{Output: out, ExitCode: code, Truncated: truncated}, err
		}, nil
	case "docker", "":
		if imageID.MatchString(image) {
			return image, execute, nil
		}
		return "", nil, errors.New("set SUBSTRATE_SANDBOX_WORKER_IMAGE to a local sha256 image ID")
	default:
		return "", nil, errors.New("unknown SUBSTRATE_SANDBOX_SCRIPT_RUNTIME")
	}
}

func workerHandler(token, image string, run runner, extra ...mcp.Tool) http.Handler {
	return toolHandler(token, append(workerTools(image, run), extra...), nil)
}

// maxHeaders holds an environment's variables, which come as base64.
const maxHeaders = 64 << 10

// errWorkChanged refuses secrets that came for other work than the store has.
var errWorkChanged = errors.New("The environment was changed just now, so nothing of this call ran. Call again in a moment.") //nolint:staticcheck,revive // ST1005: words for the assistant.

func toolHandler(token string, tools []mcp.Tool, catalog *workspaceStore) http.Handler {
	expected := sha256.Sum256([]byte("Bearer " + token))
	busy := make(chan struct{}, 1)
	// Independent helpers share one guest slot. Bound queued checks so a
	// burst of approvals cannot leave an unbounded backlog of runs.
	checks := make(chan struct{}, 4)
	for i, t := range tools {
		if catalog != nil {
			break // The store itself gives its drafts places.
		}
		if t.Name != "run_script" && t.Name != "workspace_check" && t.Name != "workspace_exec" && t.Name != "workspace_source" && t.Name != "workspace_run" && t.Name != "workspace_cloud" {
			continue
		}
		tools[i].Run = func(ctx context.Context, api mcp.API, raw json.RawMessage) (any, error) {
			if t.Name == "workspace_check" {
				select {
				case checks <- struct{}{}:
					defer func() { <-checks }()
				default:
					return nil, errors.New("sandbox check queue full")
				}
			}
			// Only reads and configured checks can wait. Arbitrary commands
			// retain their existing fail-fast semantics.
			if t.Name == "workspace_source" || t.Name == "workspace_check" {
				select {
				case busy <- struct{}{}:
					defer func() { <-busy }()
					if err := ctx.Err(); err != nil {
						return nil, err
					}
					return t.Run(ctx, api, raw)
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			select {
			case busy <- struct{}{}:
				defer func() { <-busy }()
			default:
				return nil, errors.New("sandbox worker busy")
			}
			return t.Run(ctx, api, raw)
		}
	}
	server := mcp.NewToolServer("substrate-sandbox", "4", tools)
	// It refuses in the tool's own answer, which the assistant reads.
	changed := slices.Clone(tools)
	for i := range changed {
		changed[i].Run = func(context.Context, mcp.API, json.RawMessage) (any, error) { return nil, errWorkChanged }
	}
	refusing := mcp.NewToolServer("substrate-sandbox", "4", changed)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /mcp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		got := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if subtle.ConstantTimeCompare(got[:], expected[:]) != 1 || len(r.Header.Values("Authorization")) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if len(r.Header.Values("Origin")) != 0 {
			http.Error(w, "browser requests refused", http.StatusForbidden)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 512<<10))
		if err != nil {
			http.Error(w, "invalid or oversized request", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 135*time.Second)
		defer cancel()
		answers := server
		if values := r.Header.Values(checkoutHeader); len(values) != 0 {
			// The worker may have been reconfigured since the broker's last
			// discovery. Match the approved checkout before using the token.
			pins := r.Header.Values(checkoutPinHeader)
			if catalog == nil || !catalog.config.acceptsCheckoutToken() || len(values) != 1 ||
				len(pins) != 1 || pins[0] != catalog.config.checkoutPin() ||
				!machine.CheckCheckout(values[0]) || !catalog.config.checkoutCall(body) {
				http.Error(w, "checkout credential refused", http.StatusBadRequest)
				return
			}
			ctx = context.WithValue(ctx, checkoutTokenKey{}, values[0])
		}
		if values := r.Header.Values(machine.VariablesHeader); len(values) != 0 {
			if catalog == nil || len(values) != 1 || !catalog.config.variablesCall(body) {
				http.Error(w, "environment variables refused", http.StatusBadRequest)
				return
			}
			list, err := machine.DecodeVariables(values[0])
			if err != nil {
				http.Error(w, "environment variables refused: "+err.Error(), http.StatusBadRequest)
				return
			}
			ctx = withVariables(ctx, newVariables(list))
			if work := r.Header.Values(machine.WorkHeader); len(work) != 0 && (len(work) != 1 || work[0] != catalog.config.work) {
				answers = refusing
			}
		}
		status, response := answers.Handle(ctx, nil, body, r.Header.Get("MCP-Protocol-Version"))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if len(response) > 0 {
			_ = json.NewEncoder(w).Encode(json.RawMessage(response))
		}
	})
	return mux
}

func workerTools(image string, run runner) []mcp.Tool {
	seconds := int(runWindow.Seconds())
	if image == "isolated" {
		seconds = 25
	}
	return []mcp.Tool{
		{
			Name: "sandbox_info", Title: "Sandbox limits",
			Description: "Show the configured sandbox limits without running code.",
			Hints:       mcp.Hints{ReadOnly: true, Idempotent: true},
			Input:       map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false},
			Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
				return map[string]any{
					"image": image, "scriptBytes": maxScript, "outputBytes": maxOutput,
					"timeoutSeconds": seconds, "network": false, "persistent": false,
				}, nil
			},
		},
		{
			Name: "run_script", Title: "Run an isolated script",
			Description: "Run one POSIX shell script in a fresh offline workspace. Write files in the current directory. All files are discarded. Include setup and checks in one call. No credentials, network or host checkout. Returns exitCode and bounded combined output.",
			Input: map[string]any{
				"type": "object", "additionalProperties": false, "required": []string{"script"},
				"properties": map[string]any{"script": map[string]any{"type": "string", "minLength": 1, "maxLength": maxScript}},
			},
			Run: func(ctx context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
				var args map[string]string
				if json.Unmarshal(raw, &args) != nil || len(args) != 1 || strings.TrimSpace(args["script"]) == "" ||
					len(args["script"]) > maxScript || strings.ContainsRune(args["script"], 0) {
					return nil, fmt.Errorf("supply only a nonempty script of at most %d bytes", maxScript)
				}
				return run(ctx, image, args["script"])
			},
		},
	}
}
