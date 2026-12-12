package main

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

type result struct {
	ExitCode  int    `json:"exitCode"`
	Output    string `json:"output"`
	Truncated bool   `json:"truncated"`
}

// Drain even after the cap so a writer cannot block the guest on a full
// pipe. os/exec serializes stdout and stderr when given the same writer.
type capture struct {
	bytes     []byte
	truncated bool
}

func (c *capture) Write(p []byte) (int, error) {
	n := min(len(p), maxOutput-len(c.bytes))
	c.bytes = append(c.bytes, p[:n]...)
	c.truncated = c.truncated || n < len(p)
	return len(p), nil
}

func containerArgs(image, name string) []string {
	// Only the worker chooses the image, name and options. The program
	// arrives on stdin, never in argv or a host filesystem mount.
	return []string{
		"run", "--rm", "--pull=never", "--name", name, "--interactive",
		"--network=none", "--read-only", "--no-healthcheck", "--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--user=65532:65532", "--pids-limit=64", "--cpus=1", "--memory=512m", "--memory-swap=512m",
		"--ulimit=nofile=256:256", "--ulimit=cpu=25:25", "--log-driver=none",
		"--tmpfs=/workspace:rw,exec,nosuid,nodev,size=128m,mode=1777", "--workdir=/workspace",
		"--env=HOME=/workspace", "--env=TMPDIR=/workspace",
		// Docker can inject proxy credentials from its client configuration.
		"--env=HTTP_PROXY=", "--env=HTTPS_PROXY=", "--env=ALL_PROXY=", "--env=NO_PROXY=", "--env=FTP_PROXY=",
		"--env=http_proxy=", "--env=https_proxy=", "--env=all_proxy=", "--env=no_proxy=", "--env=ftp_proxy=",
		// The guest timer also bounds work after a worker crash.
		"--entrypoint=/usr/bin/timeout", image, "-s", "KILL", "25", "/bin/sh", "-s",
	}
}

func execute(ctx context.Context, image, script string) (result, error) {
	if !imageID.MatchString(image) {
		return result{}, errors.New("sandbox requires a local image ID")
	}
	ctx, cancel := context.WithTimeout(ctx, runWindow)
	defer cancel()
	name := "substrate-" + strings.ToLower(rand.Text())
	cmd := exec.CommandContext(ctx, "docker", containerArgs(image, name)...) //nolint:gosec // G204: fixed options, validated image ID and random name. The script is stdin only.
	cmd.Env = dockerEnv()
	cmd.Stdin = strings.NewReader(script)
	var output capture
	cmd.Stdout, cmd.Stderr = &output, &output
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		// Killing the client alone leaves the daemon running the guest.
		cleanup, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		remove := exec.CommandContext(cleanup, "docker", "rm", "--force", "--volumes", name)
		remove.Env = dockerEnv()
		_ = remove.Run()
		return result{}, ctx.Err()
	}
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() < 0 || exit.ExitCode() == 125) {
		return result{}, errors.New("sandbox unavailable, check the worker runtime and local image")
	}
	return result{
		ExitCode: cmd.ProcessState.ExitCode(), Output: strings.ToValidUTF8(string(output.bytes), "�"), Truncated: output.truncated,
	}, nil
}

// Neither the Docker client nor any of its helpers needs the MCP token.
func dockerEnv() []string {
	var env []string
	for _, pair := range os.Environ() {
		if !strings.HasPrefix(pair, "SUBSTRATE_SANDBOX_WORKER_TOKEN=") {
			env = append(env, pair)
		}
	}
	return env
}
