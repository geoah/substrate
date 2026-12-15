package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCloudBroker(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "never-inherit")
	t.Setenv("CLOUDSDK_AUTH_ACCESS_TOKEN", "never-inherit")
	c := cloudTarget{CLI: filepath.Join(dir, "cli"), ConfigDirectory: dir, Configuration: "agent", Account: "build@example.org", Project: "work-project", Cluster: "builds", Location: "us-east1"}
	path := filepath.Join(dir, "cloud.json")
	data, _ := json.Marshal(c)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	install := func(script string) {
		t.Helper()
		if err := os.WriteFile(c.CLI, []byte("#!/bin/sh\nset -eu\n"+script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	install(`test -z "${CLOUDSDK_AUTH_ACCESS_TOKEN:-}${GOOGLE_APPLICATION_CREDENTIALS:-}"
 test -n "$CLOUDSDK_CONFIG"
 test "$1 $2 $3 $4" = "--quiet --configuration=agent --account=build@example.org --project=work-project"
 shift 4
 case "$*" in
 "projects describe work-project --format=json(projectId,projectNumber,lifecycleState)") echo '{"projectId":"work-project","projectNumber":"124","lifecycleState":"ACTIVE","private":"secret"}';;
 "container clusters describe builds --location=us-east1 --format=json(name,location,status,currentMasterVersion)") echo '{"name":"builds","location":"us-east1","status":"RUNNING","masterAuth":"secret"}';;
 *) exit 2;;
 esac`)
	tool, err := cloudTool(path)
	if err != nil {
		t.Fatal(err)
	}
	if !tool.Hints.ReadOnly || !tool.Hints.Idempotent {
		t.Fatal("workspace_cloud must advertise read-only and idempotent hints")
	}
	props, _ := tool.Input["properties"].(map[string]any)
	if _, has := props["cluster"]; !has {
		t.Fatal("missing cluster schema when configured")
	}
	noCluster := c
	noCluster.Cluster, noCluster.Location = "", ""
	noClusterData, _ := json.Marshal(noCluster)
	noClusterPath := filepath.Join(dir, "cloud-nocluster.json")
	if os.WriteFile(noClusterPath, noClusterData, 0o600) != nil {
		t.Fatal("write nocluster config")
	}
	noClusterTool, err := cloudTool(noClusterPath)
	if err != nil {
		t.Fatal(err)
	}
	noClusterProps, _ := noClusterTool.Input["properties"].(map[string]any)
	if _, has := noClusterProps["cluster"]; has {
		t.Fatal("unexpected cluster property when cluster is unconfigured")
	}
	if _, has := noClusterProps["location"]; has {
		t.Fatal("unexpected location property when cluster is unconfigured")
	}
	project := `{"_scope":"` + strings.Repeat("a", 64) + `","operation":"project","account":"build@example.org","project":"work-project"}`
	cluster := strings.Replace(project, `"operation":"project"`, `"operation":"cluster","cluster":"builds","location":"us-east1"`, 1)
	call := func(input, want string) {
		t.Helper()
		got, err := tool.Run(t.Context(), nil, json.RawMessage(input))
		raw, _ := json.Marshal(got)
		if want == "" {
			if err == nil || strings.Contains(err.Error(), "secret") {
				t.Fatal(err, string(raw))
			}
		} else if err != nil || strings.Contains(string(raw), "secret") || !strings.Contains(string(raw), want) {
			t.Fatal(err, string(raw))
		}
	}
	call(project, "ACTIVE")
	call(cluster, "RUNNING")
	for _, bad := range []string{strings.Replace(project, "work-project", "other", 1), strings.Replace(project, "build@", "other@", 1), strings.Replace(cluster, "builds", "other", 1), strings.Replace(cluster, "us-east1", "us-west1", 1), strings.Replace(project, `"operation"`, `"flags":"--log-http","operation"`, 1), strings.Replace(project, `"project"`, `"delete"`, 1)} {
		call(bad, "")
	}
	install(`echo '{"projectId":"different","lifecycleState":"secret"}'`)
	call(project, "")
	install("echo secret >&2\nexit 1")
	call(project, "")
}
