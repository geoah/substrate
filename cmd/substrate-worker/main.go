// Command substrate-worker runs inside one repository's resource boundary.
// It has no engine, database configuration or server credentials.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"

	"github.com/geoah/substrate/internal/runner"
)

func main() {
	check := flag.Bool("check", false, "check the running worker")
	flag.Parse()
	id := os.Getenv("SUBSTRATE_WORKER_REPOSITORY")
	var err error
	if *check {
		err = runner.CheckWorker(context.Background(), id)
	} else {
		err = runner.ServeWorker(id)
	}
	if err != nil {
		slog.Error("function worker", "error", err)
		os.Exit(1)
	}
}
