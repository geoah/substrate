//go:build !linux

package main

import (
	"errors"
	"os/exec"
	"syscall"
)

func configureCheckCmd(cmd *exec.Cmd, stateful bool) error {
	if stateful {
		return errors.New("task builds require a Linux guest")
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	return nil
}
