package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/agentguest"
)

// Only the worker reads kubeconfig.
// The operator controls the binary, target cluster and immutable template.
type retiredTemplate struct {
	Stateful bool   `json:"stateful,omitempty"`
	Template string `json:"template"`
	Image    string `json:"image"`
	SHA      string `json:"sha"`
}

type actorConfig struct {
	CLI       string            `json:"cli"`
	TokenFile string            `json:"apiTokenFile"`
	Context   string            `json:"context"`
	Space     string            `json:"atespace"`
	Template  string            `json:"template"`
	Image     string            `json:"image"`
	Directory string            `json:"directory"`
	SHA       string            `json:"sha"`
	Stateful  bool              `json:"stateful,omitempty"`
	Retired   []retiredTemplate `json:"retired,omitempty"`
}

var dnsLabel = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func (c *actorConfig) validTarget() bool {
	return filepath.IsAbs(c.CLI) && filepath.IsAbs(c.TokenFile) && bounded(c.Context, 256) &&
		dnsLabel.MatchString(c.Space) && dnsLabel.MatchString(c.Template) && imageID.MatchString(c.Image)
}

func (c *actorConfig) validate(p project) error {
	if !c.validTarget() || !agentgithub.ValidEditableScope(c.Directory) || !commitPattern.MatchString(c.SHA) || p.TokenFile != "" || p.ArtifactPath != "" {
		return errors.New("configure a pinned actor, checkout and directory without worker credentials or artifacts")
	}
	if len(c.Retired) > 16 {
		return errors.New("too many retired templates")
	}
	for _, prior := range c.Retired {
		if !dnsLabel.MatchString(prior.Template) || !imageID.MatchString(prior.Image) || !commitPattern.MatchString(prior.SHA) {
			return errors.New("invalid retired template pin")
		}
	}
	return agentgithub.ValidateProject(p.Repository, p.Base)
}

func (c *actorConfig) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.CLI, append([]string{"--context", c.Context, "--token-file", c.TokenFile}, args...)...) //nolint:gosec // G204: fixed operator executable, no shell.
	cmd.Env = []string{"LANG=C"}
	for _, key := range []string{"HOME", "PATH", "KUBECONFIG", "TMPDIR"} {
		if value := os.Getenv(key); value != "" {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.WaitDelay = time.Second
	return cmd
}

func (c *actorConfig) call(ctx context.Context, files agentgithub.Files, check string) (agentguest.Response, error) {
	var empty agentguest.Response
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return empty, err
	}
	id := "workspace-" + hex.EncodeToString(nonce[:])
	// Even a lost create response may leave an actor occupying the pool.
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := c.remove(cleanup, id); err != nil {
			slog.Error("could not confirm actor deletion", "actor", id, "atespace", c.Space)
		}
	}()
	if err := c.create(ctx, id); err != nil {
		return empty, errors.New("cannot create Agent Substrate actor")
	}
	return c.run(ctx, id, agentguest.Request{SHA: c.SHA, Directory: c.Directory, Check: check, Files: files})
}

func (c *actorConfig) execLogged(ctx context.Context, op, id string, args ...string) error {
	cmd := c.command(ctx, args...)
	var stderr capture
	stderr.limit = 4 << 10
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		slog.Warn("actor command failed", "op", op, "actor", id, "atespace", c.Space, "error", err, "stderr", strings.ToValidUTF8(string(stderr.bytes), "?"))
	}
	return err
}

func (c *actorConfig) run(ctx context.Context, id string, input agentguest.Request) (agentguest.Response, error) {
	return c.withProxy(ctx, id, func(base string, done <-chan struct{}) (agentguest.Response, error) {
		return exchange(ctx, base, input, done)
	})
}

func (c *actorConfig) withProxy(ctx context.Context, id string, send func(string, <-chan struct{}) (agentguest.Response, error)) (agentguest.Response, error) {
	var empty agentguest.Response
	pctx, stop := context.WithCancel(ctx)
	defer stop()
	proxy := c.command(pctx, "proxy", "actor", id, "0:80", "-a", c.Space, "--address", "127.0.0.1")
	r, w := io.Pipe()
	defer r.Close()
	proxy.Stderr = w
	if err := proxy.Start(); err != nil {
		return empty, errors.New("cannot start actor proxy")
	}
	done := make(chan struct{})
	go func() {
		_ = proxy.Wait()
		_ = w.Close()
		close(done)
	}()
	defer func() { stop(); _ = r.Close(); <-done }()

	lines := make(chan string, 16)
	var errTail capture
	errTail.limit = 4 << 10
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(r)
		for scanner.Scan() {
			line := scanner.Text()
			_, _ = errTail.Write([]byte(line + "\n"))
			select {
			case lines <- line:
			default:
			}
		}
	}()

	bindTimer := time.NewTimer(30 * time.Second)
	defer bindTimer.Stop()
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				slog.Warn("actor proxy closed before binding", "actor", id, "stderr", strings.ToValidUTF8(string(errTail.bytes), "?"))
				return empty, errors.New("actor proxy did not bind a loopback port")
			}
			if addr, ok := strings.CutPrefix(line, "Proxying 127.0.0.1:"); ok {
				port, _, found := strings.Cut(addr, " -> ")
				if !found || len(port) > 5 || port == "" || strings.Trim(port, "0123456789") != "" {
					return empty, errors.New("actor proxy did not bind a loopback port")
				}
				return send("http://127.0.0.1:"+port, done)
			}
		case <-bindTimer.C:
			slog.Warn("actor proxy bind timed out", "actor", id, "stderr", strings.ToValidUTF8(string(errTail.bytes), "?"))
			return empty, errors.New("actor proxy did not bind a loopback port")
		case <-ctx.Done():
			return empty, ctx.Err()
		}
	}
}

func exchange(ctx context.Context, base string, input agentguest.Request, done <-chan struct{}) (agentguest.Response, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return agentguest.Response{}, err
	}
	return postToGuest(ctx, base, done, "/run", "application/json", bytes.NewReader(raw), input.Binding)
}

func postToGuest(ctx context.Context, base string, done <-chan struct{}, endpoint, contentType string, body io.Reader, binding agentguest.Binding) (agentguest.Response, error) {
	var out agentguest.Response
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// An actor resumes lazily on first access. Retry only readiness. The
	// check itself may have run even when its reply was lost.
	ready, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	for {
		req, err := http.NewRequestWithContext(ready, http.MethodGet, base+"/ready", nil)
		if err != nil {
			return out, err
		}
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusNoContent {
				break
			}
		}
		select {
		case <-done:
			return out, errors.New("actor proxy exited before ready")
		case <-ready.Done():
			return out, errors.New("actor did not become ready")
		case <-time.After(350 * time.Millisecond):
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+endpoint, body)
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := client.Do(req)
	if err != nil {
		return out, errors.New("actor request interrupted")
	}
	defer resp.Body.Close()
	var reply struct {
		agentguest.Binding
		TreeSHA   string            `json:"treeSHA,omitempty"`
		Files     agentgithub.Files `json:"files"`
		ExitCode  *int              `json:"exitCode"`
		Output    string            `json:"output"`
		Truncated bool              `json:"truncated"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, agentguest.MaxPayload)).Decode(&reply) != nil || reply.Binding != binding || reply.ExitCode == nil || len(reply.Output) > agentguest.MaxOutput {
		return out, errors.New("invalid or incomplete actor reply")
	}
	return agentguest.Response{Binding: reply.Binding, TreeSHA: reply.TreeSHA, Files: reply.Files, ExitCode: *reply.ExitCode, Output: reply.Output, Truncated: reply.Truncated}, nil
}
