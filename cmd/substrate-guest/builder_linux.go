package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// Do not give project-controlled build steps the UID owning the checkout,
// guest binary or task binding. Keep child processes in one group so timeouts
// terminate the entire subtree before suspension.
func configureCheckCmd(cmd *exec.Cmd, stateful bool) error {
	attr := &syscall.SysProcAttr{Setpgid: true}
	if stateful {
		if os.Geteuid() != 0 {
			return errors.New("task guest requires a separate builder uid")
		}
		attr.Credential = &syscall.Credential{Uid: 65532, Gid: 65532}
	}
	cmd.SysProcAttr = attr
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	return nil
}
