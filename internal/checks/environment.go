package checks

import (
	"context"
	"fmt"
	"strings"

	"github.com/koskenai/pgtuner/internal/osinspect"
	"github.com/koskenai/pgtuner/pkg/pgtuner"
)

// EnvironmentCheck reports the execution environment (bare-metal, VM, container)
// and the cgroup version. When a cgroup limit puts RAM below the host total, it
// states which memory figure pgtuner uses for ratios.
// All advice is Info. Without OS inspection (-os-inspect on the database host) it emits one message.
// src: https://docs.kernel.org/admin-guide/cgroup-v2.html
// src: https://www.postgresql.org/docs/current/kernel-resources.html
type EnvironmentCheck struct{ clusterScoped }

func (EnvironmentCheck) Name() string { return "environment" }

// Run never panics and never returns an error.
func (EnvironmentCheck) Run(_ context.Context, p *Probe) []pgtuner.Advice {
	const section = "Environment"

	env, err := p.OS.Environment()
	if err == osinspect.ErrNoOSFacts {
		return []pgtuner.Advice{{
			ID:      "environment.host-access-required",
			Level:   pgtuner.Info,
			Section: section,
			Title:   "Environment detection requires host access",
			Message: "Environment detection requires running pgtuner on the database host (-os-inspect). Without OS inspection, memory and CPU advice uses PostgreSQL settings alone.",
		}}
	}
	if err != nil {
		return []pgtuner.Advice{{
			ID:      "environment.detection-failed",
			Level:   pgtuner.Unknown,
			Section: section,
			Title:   "Environment detection failed",
			Message: fmt.Sprintf("Could not determine execution environment: %v", err),
		}}
	}

	var out []pgtuner.Advice

	cgroupDesc := fmt.Sprintf("cgroup v%d", env.CgroupVersion)
	if env.CgroupVersion == 0 {
		cgroupDesc = "cgroup version unknown"
	}
	out = append(out, pgtuner.Advice{
		ID:      "environment.detected",
		Level:   pgtuner.Info,
		Section: section,
		Title:   fmt.Sprintf("Running on %s (%s)", env.Kind, cgroupDesc),
		Message: fmt.Sprintf("Detected execution environment: %s with %s. Memory and CPU advice uses the resources available in this environment.", env.Kind, cgroupDesc),
	})

	// Without this note, advice such as "shared_buffers is too high" confuses when
	// shared_buffers is 25 % of host RAM but 100 % of the cgroup limit.
	// src: https://docs.kernel.org/admin-guide/cgroup-v2.html#memory-interface-files
	if h := p.Host; h != nil && h.MemTotal > 0 {
		return append(out, hostMemory(h, section))
	}
	effMem, constrained, effErr := p.OS.EffectiveMemoryBytes()
	if effErr == nil && constrained {
		hostMem, hostErr := p.OS.Memory()
		hostGiB := float64(0)
		if hostErr == nil && hostMem.TotalBytes > 0 {
			hostGiB = float64(hostMem.TotalBytes) / (1024 * 1024 * 1024)
		}
		effGiB := float64(effMem) / (1024 * 1024 * 1024)

		var hostDesc string
		if hostGiB > 0 {
			hostDesc = fmt.Sprintf(" (host has %.1f GiB)", hostGiB)
		}
		out = append(out, pgtuner.Advice{
			ID:      "environment.cgroup-memory-limit",
			Level:   pgtuner.Info,
			Section: section,
			Title:   "Running under a cgroup memory limit",
			Message: fmt.Sprintf("Running under a cgroup memory limit of %.1f GiB%s. Memory advice uses the effective limit instead of total host RAM.", effGiB, hostDesc),
		})
	}

	return out
}

// hostMemory rates the memory of the processes outside the server and gives the budget that the
// memory advice uses.
func hostMemory(h *pgtuner.Host, section string) pgtuner.Advice {
	total := float64(h.MemTotal)
	share := fmt.Sprintf("%.1f%% (%s of %s)", 100*float64(h.OtherRSS)/total, mibStr(int64(h.OtherRSS)), mibStr(int64(h.MemTotal)))
	detail := []string{"Host RAM: " + mibStr(int64(h.MemTotal))}
	if h.MemLimit > 0 {
		detail = append(detail, "Memory limit of the server cgroup: "+mibStr(int64(h.MemLimit)))
	}
	if h.CPULimit > 0 {
		detail = append(detail, fmt.Sprintf("CPU limit of the server cgroup: %.2f CPUs", h.CPULimit))
	}
	detail = append(detail, "Other processes: "+mibStr(int64(h.OtherRSS)), "Memory budget of the server: "+mibStr(int64(h.Budget)))
	for _, o := range h.Others {
		detail = append(detail, fmt.Sprintf("  %s: %s", o.Name, mibStr(int64(o.RSS))))
	}
	if h.Dedicated {
		return pgtuner.Advice{ID: "environment.dedicated-host", Level: pgtuner.Info, Section: section,
			Title:   "Dedicated host",
			Message: fmt.Sprintf("Processes outside the server use less than 15%% of the RAM: %s. The memory advice uses %s.", share, mibStr(int64(h.Budget))),
			Detail:  strings.Join(detail, "\n")}
	}
	return pgtuner.Advice{ID: "environment.shared-host", Level: pgtuner.Warn, Section: section,
		Title:   "Shared host",
		Message: fmt.Sprintf("Processes outside the server use more than 15%% of the RAM: %s. The memory advice uses the rest, %s.", share, mibStr(int64(h.Budget))),
		Detail:  strings.Join(append(detail, "Give the database a dedicated host, or keep the memory settings inside the budget. The OOM killer can stop PostgreSQL."), "\n")}
}
