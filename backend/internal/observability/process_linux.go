//go:build linux

package observability

import (
	"os"
	"strconv"
	"strings"
	"syscall"
)

func processSamples() []sample {
	var result []sample
	var r syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &r) == nil {
		cpu := float64(r.Utime.Sec+r.Stime.Sec) + float64(r.Utime.Usec+r.Stime.Usec)/1e6
		result = append(result, sample{"arena_process_cpu_seconds_total", cpu, "counter"}, sample{"arena_process_peak_rss_bytes", float64(r.Maxrss) * 1024, "gauge"})
	}
	if b, err := os.ReadFile("/proc/self/statm"); err == nil {
		f := strings.Fields(string(b))
		if len(f) > 1 {
			if n, err := strconv.ParseUint(f[1], 10, 64); err == nil {
				result = append(result, sample{"arena_process_resident_memory_bytes", float64(n) * float64(os.Getpagesize()), "gauge"})
			}
		}
	}
	return result
}
