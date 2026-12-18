package config

import (
	"slices"
	"strings"
	"testing"
)

func TestLoadFunctionWorkers(t *testing.T) {
	dir := t.TempDir()
	ids := []string{"rnd-00000000000000000000000001", "rnd-00000000000000000000000002"}
	t.Setenv("DATABASE_URL", "postgres://localhost/substrate")
	t.Setenv("SUBSTRATE_DATA_ROOT", t.TempDir())
	t.Setenv("SUBSTRATE_FUNCTION_WORKER_DIR", dir)
	t.Setenv("SUBSTRATE_FUNCTION_WORKER_REPOSITORIES", strings.Join(ids, ","))
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.WorkerDirectory != dir || !slices.Equal(c.WorkerRepositories, ids) {
		t.Fatalf("got function worker directory %q, repositories %q", c.WorkerDirectory, c.WorkerRepositories)
	}
}

func TestOutsideCodeRejectsUnknownPolicy(t *testing.T) {
	for _, value := range []string{"deny", "ALLOW", "false"} {
		if err := (Config{OutsideCode: value}).Validate(); err == nil || !strings.Contains(err.Error(), "SUBSTRATE_OUTSIDE_CODE") {
			t.Fatalf("%s: %v", value, err)
		}
	}
}
