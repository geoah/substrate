package metrics

import (
	"maps"
	"testing"
)

func TestFunctionResourcesSeries(t *testing.T) {
	const repository = "rnd-functions"
	unregister := RegisterFunctionResources(repository, func() FunctionResources {
		return FunctionResources{
			CPUSeconds: 1.5, Memory: 2, MemoryPeak: 3, ProcessMemoryPeak: 4,
			Processes: 5, Tasks: 6, TasksPeak: 7, Scratch: 8, ScratchPeak: 9, Environments: 10,
		}
	})
	read := func() map[string]float64 {
		families, err := Registry.Gather()
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]float64{}
		for _, f := range families {
			for _, m := range f.GetMetric() {
				for _, l := range m.GetLabel() {
					if l.GetName() == "repository" && l.GetValue() == repository {
						out[f.GetName()] = m.GetGauge().GetValue() + m.GetCounter().GetValue()
					}
				}
			}
		}
		return out
	}
	want := map[string]float64{
		"substrate_function_cpu_seconds_total":         1.5,
		"substrate_function_memory_bytes":              2,
		"substrate_function_memory_peak_bytes":         3,
		"substrate_function_process_memory_peak_bytes": 4,
		"substrate_function_processes":                 5,
		"substrate_function_tasks":                     6,
		"substrate_function_tasks_peak":                7,
		"substrate_function_scratch_bytes":             8,
		"substrate_function_scratch_peak_bytes":        9,
		"substrate_function_environment_bytes":         10,
	}
	if got := read(); !maps.Equal(got, want) {
		t.Fatalf("function series = %v, want %v", got, want)
	}
	unregister()
	if got := read(); len(got) != 0 {
		t.Fatalf("function series after the unregister = %v", got)
	}
}
