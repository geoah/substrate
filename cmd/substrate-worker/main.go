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
	directory := flag.String("directory", "", "check this repository's socket from the server mount")
	flag.Parse()
	id := os.Getenv("SUBSTRATE_WORKER_REPOSITORY")
	var err error
	switch {
	case *directory != "" && !*check:
		flag.Usage()
		os.Exit(2)
	case *directory != "":
		err = (&runner.Worker{Directory: *directory}).Check(context.Background(), id)
	case *check:
		err = runner.CheckWorker(context.Background(), id)
	default:
		err = runner.ServeWorker(id)
	}
	if err != nil {
		slog.Error("function worker", "error", err)
		os.Exit(1)
	}
}
