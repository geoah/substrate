package main

import (
	"runtime"

	"golang.org/x/sys/unix"
)

// machineSize is the number of processors and the memory of this machine.
func machineSize() (cpus int, memory uint64) {
	memory, _ = unix.SysctlUint64("hw.memsize")
	return runtime.NumCPU(), memory
}
