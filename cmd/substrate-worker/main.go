// Command substrate-worker runs inside one repository's resource boundary.
// It has no engine, database configuration or server credentials.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/geoah/substrate/internal/runner"
	"github.com/geoah/substrate/internal/vocabulary"
)

func main() {
	check := flag.Bool("check", false, "check the running worker")
	directory := flag.String("directory", "", "check this repository's socket from the server mount")
	pin := flag.Bool("route-id", false, "print the worker route id for a Python installation read as JSON on stdin")
	flag.Parse()
	id := os.Getenv("SUBSTRATE_WORKER_REPOSITORY")
	var err error
	switch {
	case *pin && !*check && *directory == "":
		err = printRouteID(os.Stdin, os.Stdout)
	case *pin || (*directory != "" && !*check):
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

func printRouteID(in io.Reader, out io.Writer) error {
	var spec runner.Spec
	const limit = 64 << 20
	raw, err := io.ReadAll(io.LimitReader(in, limit+1))
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &spec) != nil || !vocabulary.ValidRepositoryID(spec.Repository) ||
		spec.Function == "" || spec.Source == "" || len(spec.Network) == 0 || (spec.Runtime != "" && spec.Runtime != vocabulary.RuntimePython) {
		return errors.New("expected a Python installation with Repository, Function, Source and Network")
	}
	_, err = fmt.Fprintln(out, runner.WorkerRouteID(spec))
	return err
}
