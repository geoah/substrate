package agentdesktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type dockerGuest struct {
	image string
}

// A trusted guest has its own X server, bus and timer. No display socket,
// host directories, clipboard or network are shared with the worker.
func containerArgs(image, name, app string) []string {
	return []string{
		"run", "--detach", "--rm", "--pull=never", "--name", name,
		"--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--user=65532:65532", "--no-healthcheck", "--pids-limit=96", "--cpus=1",
		"--memory=512m", "--memory-swap=512m", "--ulimit=nofile=512:512",
		"--tmpfs=/tmp:rw,noexec,nosuid,nodev,size=64m,mode=1777", "--log-driver=none",
		// Override proxy credentials supplied by the Docker client.
		"--env=HTTP_PROXY=", "--env=HTTPS_PROXY=", "--env=ALL_PROXY=", "--env=NO_PROXY=", "--env=FTP_PROXY=",
		"--env=http_proxy=", "--env=https_proxy=", "--env=all_proxy=", "--env=no_proxy=", "--env=ftp_proxy=",
		"--entrypoint=/usr/bin/timeout", image, "-s", "KILL", strconv.Itoa(int(lifetime.Seconds())),
		"/usr/bin/dbus-run-session", "--", "/usr/bin/python3", "-I", "/desktop.py", app,
	}
}

func (d dockerGuest) start(ctx context.Context, name, app string) error {
	return docker(ctx, nil, nil, containerArgs(d.image, name, app)...)
}

func (d dockerGuest) step(ctx context.Context, name string, input operation) (snapshot, error) {
	body, err := json.Marshal(input)
	if err != nil {
		return snapshot{}, err
	}
	var out reply
	if err := docker(ctx, bytes.NewReader(body), &out, "exec", "-i", name, "/usr/bin/python3", "-I", "/desktop.py"); err != nil {
		return snapshot{}, err
	}
	var screen snapshot
	if err := json.Unmarshal(out.data, &screen); err != nil {
		return snapshot{}, err
	}
	return screen, nil
}

func (d dockerGuest) remove(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return docker(ctx, nil, nil, "rm", "--force", "--volumes", name)
}

func docker(ctx context.Context, in io.Reader, out io.Writer, args ...string) error {
	// Fixed flags, pinned image, generated name and one of two applications.
	// Editor input stays on stdin.
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Env = []string{}
	for _, pair := range os.Environ() {
		k, _, _ := strings.Cut(pair, "=")
		switch k {
		case "PATH", "HOME", "XDG_RUNTIME_DIR", "DOCKER_CONFIG", "DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_CERT_PATH", "DOCKER_TLS_VERIFY":
			cmd.Env = append(cmd.Env, pair)
		}
	}
	cmd.Stdin, cmd.Stdout = in, out
	cmd.WaitDelay = time.Second
	return cmd.Run()
}

type reply struct{ data []byte }

func (r *reply) Write(p []byte) (int, error) {
	if len(r.data)+len(p) > 8<<10 {
		return 0, errors.New("desktop response too large")
	}
	r.data = append(r.data, p...)
	return len(p), nil
}
