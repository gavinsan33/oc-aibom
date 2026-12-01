package main

import (
	"fmt"
	"strings"

	"github.com/gavinsan33/oc-aibomrun/internal/aibom"
)

// environmentExtras returns the optional environment lines (label, value) for
// `describe` -- discovery details, then the software versions the workload's
// own process reported -- skipping anything absent so an older AIBOM prints
// nothing extra.
func environmentExtras(e aibom.Environment) [][2]string {
	var out [][2]string
	add := func(label string, parts ...string) {
		var kept []string
		for _, p := range parts {
			if p != "" {
				kept = append(kept, p)
			}
		}
		if len(kept) > 0 {
			out = append(out, [2]string{label, strings.Join(kept, ", ")})
		}
	}
	get := func(m map[string]any, k string) string {
		v, ok := m[k]
		if !ok {
			return ""
		}
		// Lists since aibom-webhook #209: rdma_devices names, block_devices
		// {name, size}. Older AIBOMs have comma- or newline-joined strings.
		if list, ok := v.([]any); ok {
			parts := make([]string, 0, len(list))
			for _, item := range list {
				if d, ok := item.(map[string]any); ok {
					item = strings.TrimSpace(fmt.Sprint(d["name"], " ", d["size"]))
				}
				parts = append(parts, fmt.Sprint(item))
			}
			return strings.Join(parts, ", ")
		}
		return strings.Join(strings.Fields(strings.ReplaceAll(fmt.Sprint(v), "\n", ", ")), " ")
	}
	labeled := func(label, v string) string {
		if v == "" {
			return ""
		}
		return label + " " + v
	}

	add("GPU Memory", formatGPUMemory(e.GPUMemoryMB))
	add("CPU Details", get(e.CPU, "cpu_architecture"),
		labeled("cores/socket", get(e.CPU, "cpu_cores_per_socket")),
		labeled("threads/core", get(e.CPU, "cpu_threads_per_core")),
		labeled("L3", get(e.CPU, "cache_l3")))
	add("Network", labeled("RDMA devices", get(e.Network, "rdma_devices")), labeled("MTU", get(e.Network, "primary_mtu")))
	add("Block Devices", get(e.Storage, "block_devices"))
	add("Kernel Config", labeled("governor", get(e.KernelConfig, "cpu_governor")),
		labeled("NUMA balancing", get(e.KernelConfig, "numa_balancing")),
		labeled("THP", get(e.KernelConfig, "transparent_hugepages")),
		labeled("max_map_count", get(e.KernelConfig, "max_map_count")))
	add("Python", e.PythonVersion)
	// CUDA/Driver above is the driver's; this is what torch was built with.
	add("Torch Build", labeled("CUDA", e.TorchCUDAVersion), labeled("HIP", e.TorchHIPVersion),
		labeled("cuDNN", e.CuDNNVersion), labeled("NCCL", e.NCCLVersion))
	add("Libraries", e.LibraryList())
	return out
}

// formatGPUMemory renders per-GPU MiB as GiB, collapsing identical GPUs
// ("2 x 80 GiB"). Empty for no data.
func formatGPUMemory(mb []aibom.FlexInt) string {
	if len(mb) == 0 {
		return ""
	}
	gib := func(m aibom.FlexInt) string { return fmt.Sprintf("%.0f GiB", float64(m)/1024) }
	same := true
	for _, m := range mb {
		same = same && m == mb[0]
	}
	if same {
		return fmt.Sprintf("%d x %s", len(mb), gib(mb[0]))
	}
	parts := make([]string, len(mb))
	for i, m := range mb {
		parts[i] = gib(m)
	}
	return strings.Join(parts, ", ")
}
