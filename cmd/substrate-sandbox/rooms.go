package main

import (
	"context"
	"fmt"
	"io"
	"time"
)

// rooms are where the commands of a prepared repository run. An image is what
// a preparation leaves, and a room is a copy of one with the checkout as its
// working directory. The runtime keeps both over a restart of the worker.
type rooms interface {
	// create makes a room of an image, of the environment's own for a
	// preparation, and starts it.
	create(ctx context.Context, r roomRequest) error
	// resume starts a room again, if there is one of this image, with nothing
	// of an earlier command running in it.
	resume(ctx context.Context, name, image string) bool
	// exec runs a command in a room that is started. Its error has an ExitCode
	// method if the command ran and failed.
	exec(ctx context.Context, name string, c roomCommand) error
	// kill ends all that runs in a room and keeps its files.
	kill(ctx context.Context, name string)
	remove(ctx context.Context, name string)
	list(ctx context.Context) ([]room, error)
	// commit makes an image of a room and answers with its ID. The image's key,
	// commit and time are read back later.
	commit(ctx context.Context, name string, of preparedImage) (string, error)
	images(ctx context.Context) ([]preparedImage, error)
	removeImage(ctx context.Context, id string)
	// folders are where the runtime keeps its files, as far as it is known.
	folders() []string
}

type roomRequest struct {
	name, scope, image string
	// network lets what runs in the room reach the network.
	network bool
	// life is when the room ends by itself if the worker does not end it.
	life time.Duration
}

type roomCommand struct {
	// env holds NAME=value pairs. A value never appears in an argument of a
	// process.
	env []string
	// limit kills the command, which then has the exit code 137. 0 leaves it
	// to the context.
	limit          time.Duration
	stdin          io.Reader
	stdout, stderr io.Writer
	argv           []string
}

type room struct {
	name, scope, image string
}

const runtimeDocker = "docker"

// newRooms is the one place that picks a runtime. The id names what belongs to
// this worker.
func newRooms(id string, cfg *worktreeConfig) rooms {
	return &dockerRooms{docker: runDocker, id: id, config: cfg}
}

func validRuntime(name string) error {
	if name != "" && name != runtimeDocker {
		return fmt.Errorf("unknown runtime %q", name)
	}
	return nil
}
