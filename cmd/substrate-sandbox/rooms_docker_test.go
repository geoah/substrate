package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// A command's variables reach it whatever they are called and hold, and the
// docker program neither shows them in its arguments nor takes them for its own.
func TestDockerRoomCarriesVariables(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	f.must(scope, &cp, "true")
	rooms, name := f.store.guests.rooms.(*dockerRooms), f.store.guests.name(scope)
	if there, _ := rooms.resume(t.Context(), name, f.store.guests.images[0].id); !there {
		t.Fatal("the room does not start again")
	}
	const secret = "one line\nand 'another' $HOME"
	var said excerpt
	if err := rooms.exec(t.Context(), name, roomCommand{
		env: []string{"API_TOKEN=" + secret, "DOCKER_HOST=tcp://192.0.2.1:1", "EMPTY="}, limit: time.Minute, stdout: &said, stderr: &said,
		argv: []string{"/bin/sh", "-ec", `printf '%s|%s|%s|%s|' "$API_TOKEN" "$DOCKER_HOST" "${EMPTY-unset}" "$1"; env | grep -c SUBSTRATE_ || true`, "sandbox", "an argument"},
	}); err != nil {
		t.Fatal(err)
	}
	if got, _ := said.text(); got != secret+"|tcp://192.0.2.1:1||an argument|0\n" {
		t.Errorf("the command found %q", got)
	}
	for _, call := range f.docker.calls {
		if strings.Contains(strings.Join(call, " "), "another") {
			t.Errorf("a value is in the arguments %q", call)
		}
	}
	// The exit code is the command's own.
	err := rooms.exec(t.Context(), name, roomCommand{env: []string{"A=b"}, stdout: &said, stderr: &said, argv: []string{"/bin/sh", "-c", "exit 7"}})
	var exit interface{ ExitCode() int }
	if !errors.As(err, &exit) || exit.ExitCode() != 7 {
		t.Errorf("exit code 7 came back as %v", err)
	}
	calls := len(f.docker.calls)
	if err := rooms.exec(t.Context(), name, roomCommand{env: []string{"A;id=b"}, argv: []string{"true"}}); err == nil || len(f.docker.calls) != calls {
		t.Errorf("a name that is a command of the shell: %v", err)
	}
	if last := f.docker.calls[calls-1]; !slices.Contains(last, "--env="+carriedVariable+"0") {
		t.Errorf("the last call was %q", last)
	}
}

func TestUnknownRuntimeIsRefused(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	c := *f.store.config.Worktree
	for name, ok := range map[string]bool{"": true, "docker": true, "podman": false} {
		c.Runtime = name
		if err := c.validate(f.store.config, f.image); (err == nil) != ok {
			t.Errorf("runtime %q: %v", name, err)
		}
	}
}
