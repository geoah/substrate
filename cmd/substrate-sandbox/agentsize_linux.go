package main

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
)

// machineSize is the number of processors and the memory of this machine.
func machineSize() (cpus int, memory uint64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return runtime.NumCPU(), 0
	}
	defer f.Close()
	for lines := bufio.NewScanner(f); lines.Scan(); {
		var kib uint64
		if n, _ := fmt.Sscanf(lines.Text(), "MemTotal: %d kB", &kib); n == 1 {
			return runtime.NumCPU(), kib << 10
		}
	}
	return runtime.NumCPU(), 0
}
