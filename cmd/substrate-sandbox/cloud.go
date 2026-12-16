package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/strictjson"
)

// The operator controls the executable and an isolated, pre-authorized
// gcloud profile. No caller-supplied strings become command arguments.
type cloudTarget struct {
	CLI             string `json:"cli"`
	ConfigDirectory string `json:"configDirectory"`
	Configuration   string `json:"configuration"`
	Account         string `json:"account"`
	Project         string `json:"project"`
	Cluster         string `json:"cluster,omitempty"`
	Location        string `json:"location,omitempty"`
}

var (
	cloudLabel   = regexp.MustCompile("^[a-z][a-z0-9-]{0,62}$")
	cloudAccount = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.+-]{0,126}@[a-zA-Z0-9.-]{1,190}$")
	errCloud     = errors.New("cloud read unavailable. Check the worker profile, access and target")
)

func cloudTool(path string) (mcp.Tool, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: operator-provided worker configuration.
	var c cloudTarget
	if err != nil || strictjson.DecodeBytes(raw, &c, false) != nil || !filepath.IsAbs(c.CLI) || !filepath.IsAbs(c.ConfigDirectory) ||
		!cloudLabel.MatchString(c.Configuration) || !cloudAccount.MatchString(c.Account) || !cloudLabel.MatchString(c.Project) ||
		((c.Cluster != "" || c.Location != "") && (!cloudLabel.MatchString(c.Cluster) || !cloudLabel.MatchString(c.Location))) {
		return mcp.Tool{}, errors.New("configure a gcloud executable, profile directory, configuration, account, project and optionally a cluster and location")
	}
	ops := []string{"project"}
	optional := ""
	description := "Request a reviewed Google Cloud project status read using the broker. Copy the pinned account " + c.Account + " and project " + c.Project + "."
	if c.Cluster != "" {
		ops = append(ops, "cluster")
		optional = "cluster location"
		description += " For cluster status also supply cluster " + c.Cluster + " and location " + c.Location + "."
	}
	input := workInput("operation account project", optional)
	props := input["properties"].(map[string]any)
	props["operation"] = map[string]any{"type": "string", "enum": ops}
	return mcp.Tool{
		Name:        "workspace_cloud",
		Title:       "Read Google Cloud status",
		Description: description,
		Hints:       mcp.Hints{ReadOnly: true, Idempotent: true},
		Input:       input,
		Run:         c.read,
	}, nil
}

func (c cloudTarget) read(ctx context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
	var a struct {
		Scope     string `json:"_scope"`
		Operation string `json:"operation"`
		Account   string `json:"account"`
		Project   string `json:"project"`
		Cluster   string `json:"cluster"`
		Location  string `json:"location"`
	}
	invalid := errors.New("use the exact operation, account and target offered by this worker")
	if strictjson.DecodeBytes(raw, &a, false) != nil || !scopePattern.MatchString(a.Scope) || a.Account != c.Account || a.Project != c.Project {
		return nil, invalid
	}
	args := []string{"--quiet", "--configuration=" + c.Configuration, "--account=" + c.Account, "--project=" + c.Project}
	switch {
	case a.Operation == "project" && a.Cluster == "" && a.Location == "":
		args = append(args, "projects", "describe", c.Project, "--format=json(projectId,projectNumber,lifecycleState)")
	case a.Operation == "cluster" && c.Cluster != "" && a.Cluster == c.Cluster && a.Location == c.Location:
		args = append(args, "container", "clusters", "describe", c.Cluster, "--location="+c.Location, "--format=json(name,location,status,currentMasterVersion)")
	default:
		return nil, invalid
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.CLI, args...) //nolint:gosec // G204: fixed program and target selected by the operator.
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "CLOUDSDK_CONFIG=" + c.ConfigDirectory, "CLOUDSDK_CORE_DISABLE_PROMPTS=1", "CLOUDSDK_CORE_DISABLE_USAGE_REPORTING=true", "CLOUDSDK_COMPONENT_MANAGER_DISABLE_UPDATE_CHECK=true"}
	cmd.WaitDelay = time.Second
	var buf, errBuf capture
	cmd.Stdout = &buf
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil || buf.truncated {
		slog.Warn("workspace_cloud command failed", "operation", a.Operation, "error", err, "truncated", buf.truncated, "stderr", strings.ToValidUTF8(string(errBuf.bytes), "?"))
		return nil, errCloud
	}
	// Project replies exclude IAM policy. Cluster replies exclude endpoints,
	// auth and certificates. Never forward raw diagnostics or CLI output.
	var out struct {
		ProjectID     string      `json:"projectId"`
		ProjectNumber json.Number `json:"projectNumber"`
		Lifecycle     string      `json:"lifecycleState"`
		Name          string      `json:"name"`
		Location      string      `json:"location"`
		Status        string      `json:"status"`
		Version       string      `json:"currentMasterVersion"`
	}
	if json.Unmarshal(bytes.TrimSpace(buf.bytes), &out) != nil {
		return nil, errCloud
	}
	if a.Operation == "project" {
		if out.ProjectID != c.Project || out.Lifecycle == "" {
			return nil, errCloud
		}
		return map[string]string{"project": c.Project, "projectNumber": out.ProjectNumber.String(), "state": out.Lifecycle}, nil
	}
	if out.Name != c.Cluster || out.Location != c.Location || out.Status == "" {
		return nil, errCloud
	}
	return map[string]string{"project": c.Project, "cluster": c.Cluster, "location": c.Location, "state": out.Status, "version": out.Version}, nil
}
