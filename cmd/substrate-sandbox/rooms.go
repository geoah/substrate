package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/machine"
)

// rooms are where the commands of a prepared repository run. An image is what
// a preparation leaves, and a room is a copy of one with the checkout as its
// working directory. The runtime keeps both over a restart of the worker.
type rooms interface {
	// away says in words for the owner why no room can be used at all, as when
	// Docker is stopped. It is empty if the runtime answers, and comes within
	// seconds.
	away(ctx context.Context) string
	// create makes a room of an image, of the environment's own for a
	// preparation, and starts it.
	create(ctx context.Context, r roomRequest) error
	// resume starts a room again, if there is one of this image, with nothing
	// of an earlier command running in it. After an error the room and its files
	// are still there, and cannot be used now.
	resume(ctx context.Context, name, image string) (bool, error)
	// exec runs a command in a room that is started. Its error has an ExitCode
	// method if the command ran and failed.
	exec(ctx context.Context, name string, c roomCommand) error
	// kill ends all that runs in a room and keeps its files.
	kill(ctx context.Context, name string)
	remove(ctx context.Context, name string)
	list(ctx context.Context) ([]room, error)
	// commit makes an image of a room and answers with its ID. The image's key,
	// commit and time are read back later. The room may be gone after it.
	commit(ctx context.Context, name string, of preparedImage) (string, error)
	images(ctx context.Context) ([]preparedImage, error)
	removeImage(ctx context.Context, id string)
	// folders are where the runtime keeps its files, as far as it is known.
	folders() []string
	// exclusive tells whether all rooms share one place to run in. A preparation
	// then waits for the command that runs, and commands wait for it.
	exclusive() bool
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
	// own marks one of the worker's scripts. No setting of the user may change
	// what it does.
	own bool
}

type room struct {
	name, scope, image string
}

const (
	runtimeDocker = string(machine.RuntimeDocker)
	runtimeHost   = string(machine.RuntimeHost)
	runtimeActor  = string(machine.RuntimeAgentSubstrate)
)

// newRooms is the one place that picks a runtime. The id names what belongs to
// this worker, and dir is its own folder.
func newRooms(id, dir string, cfg *worktreeConfig) rooms {
	switch cfg.Runtime {
	case runtimeHost:
		return newHostRooms(dir, cfg)
	case runtimeActor:
		return newActorRooms(id, cfg)
	}
	return &dockerRooms{docker: runDocker, id: id, config: cfg}
}

func (c *worktreeConfig) validateRuntime() error {
	if c.Cluster != nil && c.Runtime != runtimeActor {
		return errors.New("cluster belongs to the runtime agentsubstrate")
	}
	switch c.Runtime {
	case "", runtimeDocker:
		if c.Prepare != nil && len(c.Prepare.Packages) > 0 {
			return errors.New("with Docker, packages belong in the image")
		}
	case runtimeHost:
		if c.Actor != nil || c.Prepare == nil || c.Prepare.Network != "" {
			return errors.New("the runtime host needs prepare, and has no network of its own")
		}
	case runtimeActor:
		if c.Actor != nil || c.Prepare == nil || len(c.Prepare.Packages) > 0 {
			return errors.New("the runtime agentsubstrate needs prepare, and packages belong in the image")
		}
		return c.Cluster.validate()
	default:
		return fmt.Errorf("unknown runtime %q", c.Runtime)
	}
	return nil
}

// validImage tells whether commands can start from this image.
func (c *worktreeConfig) validImage(image string) bool {
	if c != nil && c.Runtime == runtimeHost {
		return image == hostImage
	}
	return imageID.MatchString(image)
}

// exitCode is how a command ended that a room ran.
type exitCode int

func (e exitCode) Error() string { return "exit status " + strconv.Itoa(int(e)) }
func (e exitCode) ExitCode() int { return int(e) }

// The programs that start a command read variables of their own, HOME and
// DOCKER_HOST among them, so a command's travel under other names.
const carriedVariable = "SUBSTRATE_VARIABLE_"

var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// carry gives the variables their other names. A command that follows argv has
// them under their own.
func carry(env []string) (carried, argv []string, err error) {
	if len(env) == 0 {
		return nil, nil, nil
	}
	var rename strings.Builder
	for i, pair := range env {
		variable, value, _ := strings.Cut(pair, "=")
		if !variableName.MatchString(variable) {
			return nil, nil, errors.New("a variable's name takes letters, digits and underscores")
		}
		name := carriedVariable + strconv.Itoa(i)
		carried = append(carried, name+"="+value)
		rename.WriteString("export " + variable + `="$` + name + `"; unset ` + name + "; ")
	}
	return carried, []string{"/bin/sh", "-c", rename.String() + `exec "$@"`, "sandbox"}, nil
}
