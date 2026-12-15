package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/strictjson"
)

// This image authorizes reading an entire repository. Keep it separate
// from the general-purpose script image and from scoped draft checks.
type seedConfig struct {
	Repository string `json:"repository"`
	SHA        string `json:"sha"`
	Image      string `json:"image"`
	Checkout   string `json:"checkout"`
	PIDsLimit  int    `json:"pidsLimit,omitempty"`
}

type sourceSeed struct {
	seedConfig
	files int
	tools []string
}

func openSeed(ctx context.Context, file, workerImage string) (*sourceSeed, error) {
	raw, err := os.ReadFile(file) //nolint:gosec // G304: operator-provided worker configuration.
	if err != nil {
		return nil, err
	}
	var cfg seedConfig
	if err := strictjson.DecodeBytes(raw, &cfg, false); err != nil {
		return nil, err
	}
	if cfg.PIDsLimit == 0 {
		cfg.PIDsLimit = defaultPIDs
	}
	if cfg.PIDsLimit < 1 || cfg.PIDsLimit > 256 {
		return nil, errors.New("seed pidsLimit must be between 1 and 256")
	}
	if cfg.Checkout == "" {
		cfg.Checkout = "/opt/substrate-source"
	}
	if !imageID.MatchString(cfg.Image) || cfg.Image == workerImage || !commitPattern.MatchString(cfg.SHA) ||
		!agentgithub.ValidRepository(cfg.Repository) || !path.IsAbs(cfg.Checkout) ||
		!agentgithub.ValidPath(strings.TrimPrefix(cfg.Checkout, "/")) || strings.HasPrefix(cfg.Checkout+"/", "/workspace/") {
		return nil, errors.New("configure a separate pinned seed image, owner/repo, full SHA and absolute checkout outside /workspace")
	}
	seed := &sourceSeed{seedConfig: cfg}
	// Probe without running project setup, hooks or tool initializers.
	out, err := seed.guest(ctx, "", nil, `
test "$(git config --local --get remote.origin.url)" = "$3"
git ls-tree -r --name-only HEAD > /workspace/paths
wc -l < /workspace/paths
for tool in git gh gcloud kubectl mise bazel pulumi uv python3 go node jq rg; do
  if command -v "$tool" >/dev/null; then echo "$tool"; fi
done`, "https://github.com/"+cfg.Repository+".git")
	fields := strings.Fields(out.Output)
	if err != nil || out.ExitCode != 0 || out.Truncated || len(fields) < 2 || fields[1] != "git" {
		return nil, errors.New("seed probe failed. Check the local image, checkout, canonical GitHub origin and commit")
	}
	seed.files, err = strconv.Atoi(fields[0])
	if err != nil || seed.files < 1 {
		return nil, errors.New("invalid seed file count")
	}
	seed.tools = fields[1:]
	return seed, nil
}

// Only fixed programs are passed to sh -c. Search terms are positional
// arguments and the reviewed script travels on stdin in a separate call.
func (s *sourceSeed) guest(ctx context.Context, stdin string, stdout *capture, program string, args ...string) (result, error) {
	const verify = `set -eu
export GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_OPTIONAL_LOCKS=0 GIT_NO_REPLACE_OBJECTS=1
cd "$1"
test "$(git rev-parse --show-toplevel)" = "$1"
test "$(git rev-parse --verify HEAD)" = "$2"
`
	return runGuest(ctx, s.Image, s.PIDsLimit, maxOutput, strings.NewReader(stdin), stdout, append([]string{"-c", verify + program, "source", s.Checkout, s.SHA}, args...)...)
}

type seedArgs struct {
	Scope      string `json:"_scope"`
	Repository string `json:"repository"`
	SHA        string `json:"sha"`
	Image      string `json:"image"`
	List       bool   `json:"list"`
	Query      string `json:"query"`
	Path       string `json:"path"`
	Offset     int    `json:"offset"`
	Script     string `json:"script"`
}

func (s *sourceSeed) toolsForAgent() []mcp.Tool {
	return []mcp.Tool{
		{
			Name: "workspace_source", Title: "Inspect repository image",
			Description: "Call with no arguments for the preloaded read-only Git repository, SHA, image, file count and commands on PATH. To list tracked paths pass repository, sha, image and list=true (optionally scoped by path). To read a file pass repository, sha, image and path. To search tracked text pass the same pins and a literal query, optionally scoped to a path. Continue with nextOffset as offset. Independent of any draft or live branch.",
			Hints:       mcp.Hints{ReadOnly: true, Idempotent: true},
			Input:       workInput("", "repository sha image list query path offset"),
			Run:         func(ctx context.Context, _ mcp.API, raw json.RawMessage) (any, error) { return s.call(ctx, raw, false) },
		},
		{
			Name: "workspace_run", Title: "Run against repository image",
			Description: "Run a reviewed shell script from the root of the full, read-only repository image. Copy repository, sha and image from workspace_source. No draft edits, credentials or network. Write only to $TMPDIR. Check exitCode and truncated.",
			Input:       workInput("repository sha image script", ""),
			Run:         func(ctx context.Context, _ mcp.API, raw json.RawMessage) (any, error) { return s.call(ctx, raw, true) },
		},
	}
}

func (s *sourceSeed) call(ctx context.Context, raw json.RawMessage, run bool) (any, error) {
	var a seedArgs
	if err := strictjson.DecodeBytes(raw, &a, false); err != nil {
		return nil, err
	}
	if !scopePattern.MatchString(a.Scope) || (!run && a.Script != "") {
		return nil, errors.New("invalid repository request")
	}
	if !run && !a.List && a.Query == "" && a.Path == "" && a.Repository == "" && a.SHA == "" && a.Image == "" && a.Offset == 0 {
		return map[string]any{
			"repository": s.Repository, "sha": s.SHA, "image": s.Image, "files": s.files, "commands": s.tools,
			"readOnly": true, "network": false, "persistent": false, "outputBytes": maxOutput, "timeoutSeconds": 25, "pidsLimit": s.PIDsLimit,
		}, nil
	}
	if a.Repository != s.Repository || a.SHA != s.SHA || a.Image != s.Image {
		return nil, errors.New("repository image pins are missing or changed. Read workspace_source again")
	}
	if run {
		if a.List || !bounded(a.Script, maxScript) || a.Path != "" || a.Query != "" || a.Offset != 0 {
			return nil, errors.New("supply only the pins and a nonempty script up to 64 KiB")
		}
		return s.guest(ctx, a.Script, nil, `exec /bin/sh -s`)
	}
	if a.Offset < 0 || a.Path != "" && !agentgithub.ValidPath(a.Path) {
		return nil, errors.New("invalid relative path or byte offset")
	}
	if a.List {
		if a.Query != "" {
			return nil, errors.New("cannot combine list and query")
		}
		var args []string
		if a.Path != "" {
			args = append(args, a.Path)
		}
		return s.read(ctx, a.Offset, `
revision=$2
shift 2
if [ "$#" -gt 0 ]; then
  exec git --literal-pathspecs ls-tree -r --name-only "$revision" -- "$@"
fi
exec git --literal-pathspecs ls-tree -r --name-only "$revision"`, args...)
	}
	if a.Query != "" {
		if !bounded(a.Query, 512) || strings.ContainsAny(a.Query, "\r\n") {
			return nil, errors.New("supply a single-line literal query up to 512 bytes")
		}
		args := []string{a.Query}
		if a.Path != "" {
			args = append(args, a.Path)
		}
		return s.read(ctx, a.Offset, `
revision=$2
query=$3
shift 3
status=0
git --literal-pathspecs grep --no-textconv --threads=2 --no-color -n -I -F -e "$query" "$revision" -- "$@" || status=$?
test "$status" -le 1`, args...)
	}
	if a.Path == "" {
		return nil, errors.New("supply a path or query")
	}
	// Read blobs by object name. A tracked symlink returns its target
	// string rather than opening any file it points to.
	return s.read(ctx, a.Offset, `exec git cat-file blob "$2:$3"`, a.Path)
}

// Drain the guest while retaining just one page. Rereading an immutable
// commit needs neither a shared checkout nor a server-side result cache.
func (s *sourceSeed) read(ctx context.Context, offset int, program string, args ...string) (any, error) {
	buf := capture{skip: offset, limit: maxOutput + 1}
	out, err := s.guest(ctx, "", &buf, program, args...)
	if err != nil {
		return nil, err
	}
	if out.ExitCode != 0 {
		return nil, errors.New("cannot read tracked text at this revision")
	}
	return sourcePage(buf, offset)
}

func sourcePage(buf capture, offset int) (map[string]any, error) {
	end := min(len(buf.bytes), maxOutput)
	for end > 0 && end < len(buf.bytes) && !utf8.RuneStart(buf.bytes[end]) {
		end--
	}
	if buf.skip != 0 || end == 0 && len(buf.bytes) != 0 || !agentgithub.TextFile(buf.bytes[:end]) {
		return nil, errors.New("expected UTF-8 text at a valid byte offset")
	}
	out := map[string]any{"output": string(buf.bytes[:end]), "exitCode": 0, "truncated": end < len(buf.bytes)}
	if end < len(buf.bytes) {
		out["nextOffset"] = offset + end
	}
	return out, nil
}
