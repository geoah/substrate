package metrics

import "github.com/prometheus/client_golang/prometheus"

// FunctionResources is what one repository's function processes take from the
// machine, wheel installs and descendants included. The peaks run from the
// server's start.
type FunctionResources struct {
	CPUSeconds                            float64
	Memory, MemoryPeak, ProcessMemoryPeak int64
	// Tasks is processes and their threads, which is what a pid limit counts.
	Processes, Tasks, TasksPeak        int
	Scratch, ScratchPeak, Environments int64
}

// functionResourcesCollector publishes one repository's FunctionResources,
// the repository a constant label for the reason spoolCollector's is. The
// label is the id in clear, as on the other series an operator acts on: a
// server short of memory needs to say whose functions hold it.
type functionResourcesCollector struct {
	stat func() FunctionResources
	cpu, memory, memoryPeak, processMemoryPeak,
	processes, tasks, tasksPeak,
	scratch, scratchPeak, environments *prometheus.Desc
}

func newFunctionResourcesCollector(repository string, stat func() FunctionResources) *functionResourcesCollector {
	desc := func(name, help string) *prometheus.Desc {
		return prometheus.NewDesc("substrate_function_"+name, help, nil, prometheus.Labels{"repository": repository})
	}
	return &functionResourcesCollector{
		stat:              stat,
		cpu:               desc("cpu_seconds_total", "CPU time the repository's function processes used."),
		memory:            desc("memory_bytes", "Resident memory of the repository's function processes, summed, at the last sample."),
		memoryPeak:        desc("memory_peak_bytes", "The largest substrate_function_memory_bytes sampled since the server started."),
		processMemoryPeak: desc("process_memory_peak_bytes", "The most resident memory one function process has held since the server started."),
		processes:         desc("processes", "Function processes alive at the last sample."),
		tasks:             desc("tasks", "Function processes and their threads at the last sample, what a pid limit counts."),
		tasksPeak:         desc("tasks_peak", "The largest substrate_function_tasks sampled since the server started."),
		scratch:           desc("scratch_bytes", "Disk the live function bodies' writable directories hold."),
		scratchPeak:       desc("scratch_peak_bytes", "The largest substrate_function_scratch_bytes measured since the server started."),
		environments:      desc("environment_bytes", "Disk the live function bodies' installed wheels and wheel caches hold."),
	}
}

func (c *functionResourcesCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{
		c.cpu, c.memory, c.memoryPeak, c.processMemoryPeak, c.processes, c.tasks, c.tasksPeak,
		c.scratch, c.scratchPeak, c.environments,
	} {
		ch <- d
	}
}

func (c *functionResourcesCollector) Collect(ch chan<- prometheus.Metric) {
	s := c.stat()
	gauge := func(d *prometheus.Desc, v float64) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, v)
	}
	ch <- prometheus.MustNewConstMetric(c.cpu, prometheus.CounterValue, s.CPUSeconds)
	gauge(c.memory, float64(s.Memory))
	gauge(c.memoryPeak, float64(s.MemoryPeak))
	gauge(c.processMemoryPeak, float64(s.ProcessMemoryPeak))
	gauge(c.processes, float64(s.Processes))
	gauge(c.tasks, float64(s.Tasks))
	gauge(c.tasksPeak, float64(s.TasksPeak))
	gauge(c.scratch, float64(s.Scratch))
	gauge(c.scratchPeak, float64(s.ScratchPeak))
	gauge(c.environments, float64(s.Environments))
}

// RegisterFunctionResources publishes stat as the substrate_function_*
// resource series under repository=name, with RegisterDBStats's take-over
// rule, and returns the matching unregister.
func RegisterFunctionResources(name string, stat func() FunctionResources) (unregister func()) {
	return register("functions:"+name, newFunctionResourcesCollector(name, stat))
}
