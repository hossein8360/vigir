package metrics

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/hossein8360/vigir/internal/model"
	"github.com/hossein8360/vigir/internal/storage"
)

// Handler serves native Prometheus metrics in text exposition format 0.0.4.
func Handler(store *storage.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		monitors, err := store.ListMonitors(ctx)
		if err != nil {
			http.Error(w, "failed to query monitors", http.StatusInternalServerError)
			return
		}
		counts, err := store.ListCheckCounts(ctx)
		if err != nil {
			http.Error(w, "failed to query check counts", http.StatusInternalServerError)
			return
		}

		var b strings.Builder
		b.Grow(4096)

		b.WriteString("# HELP vigir_monitor_up Whether the monitor is currently reachable (1 = up/degraded, 0 = down).\n")
		b.WriteString("# TYPE vigir_monitor_up gauge\n")
		for _, m := range monitors {
			if m.Paused || m.Status == model.StatusPending {
				continue
			}
			val := 0
			if m.Status == model.StatusUp || m.Status == model.StatusDegraded {
				val = 1
			}
			fmt.Fprintf(&b, "vigir_monitor_up{id=%q,name=%q,type=%q,target=%q,group=%q} %d\n",
				strconv.FormatInt(m.ID, 10), m.Name, m.Type, m.Target, m.GroupName, val)
		}

		b.WriteString("# HELP vigir_monitor_response_seconds Latest measured probe latency in seconds.\n")
		b.WriteString("# TYPE vigir_monitor_response_seconds gauge\n")
		for _, m := range monitors {
			if m.Paused || m.LastCheckedAt == nil {
				continue
			}
			fmt.Fprintf(&b, "vigir_monitor_response_seconds{id=%q,name=%q,type=%q,target=%q} %.6f\n",
				strconv.FormatInt(m.ID, 10), m.Name, m.Type, m.Target, m.LastLatencyMs/1000.0)
		}

		b.WriteString("# HELP vigir_monitor_ssl_days_remaining Days remaining until the TLS certificate expires.\n")
		b.WriteString("# TYPE vigir_monitor_ssl_days_remaining gauge\n")
		for _, m := range monitors {
			if m.SSLDaysRemaining == nil {
				continue
			}
			fmt.Fprintf(&b, "vigir_monitor_ssl_days_remaining{id=%q,name=%q,target=%q,issuer=%q} %d\n",
				strconv.FormatInt(m.ID, 10), m.Name, m.Target, m.SSLIssuer, *m.SSLDaysRemaining)
		}

		b.WriteString("# HELP vigir_checks_total Total number of executed checks by monitor and status.\n")
		b.WriteString("# TYPE vigir_checks_total counter\n")
		for _, c := range counts {
			fmt.Fprintf(&b, "vigir_checks_total{id=%q,name=%q,type=%q,status=%q} %d\n",
				strconv.FormatInt(c.MonitorID, 10), c.MonitorName, c.MonitorType, c.Status, c.Count)
		}

		if probes, pErr := store.ListProbes(ctx); pErr == nil && len(probes) > 0 {
			b.WriteString("# HELP vigir_probe_up Whether a remote regional probe reported recently (1 = online, 0 = stale).\n")
			b.WriteString("# TYPE vigir_probe_up gauge\n")
			for _, p := range probes {
				val := 0
				if p.Online {
					val = 1
				}
				fmt.Fprintf(&b, "vigir_probe_up{name=%q,region=%q,version=%q} %d\n",
					p.Name, p.Region, p.Version, val)
			}

			b.WriteString("# HELP vigir_probe_cpu_percent Host CPU utilization percentage reported by remote probe.\n")
			b.WriteString("# TYPE vigir_probe_cpu_percent gauge\n")
			for _, p := range probes {
				if p.VitalsUpdatedAt == nil {
					continue
				}
				fmt.Fprintf(&b, "vigir_probe_cpu_percent{name=%q,region=%q} %.2f\n",
					p.Name, p.Region, p.CPUPercent)
			}

			b.WriteString("# HELP vigir_probe_memory_percent Host memory utilization percentage reported by remote probe.\n")
			b.WriteString("# TYPE vigir_probe_memory_percent gauge\n")
			for _, p := range probes {
				if p.VitalsUpdatedAt == nil {
					continue
				}
				fmt.Fprintf(&b, "vigir_probe_memory_percent{name=%q,region=%q} %.2f\n",
					p.Name, p.Region, p.MemoryPercent)
			}

			b.WriteString("# HELP vigir_probe_disk_percent Root filesystem disk utilization percentage reported by remote probe.\n")
			b.WriteString("# TYPE vigir_probe_disk_percent gauge\n")
			for _, p := range probes {
				if p.VitalsUpdatedAt == nil {
					continue
				}
				fmt.Fprintf(&b, "vigir_probe_disk_percent{name=%q,region=%q} %.2f\n",
					p.Name, p.Region, p.DiskPercent)
			}
		}

		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(b.String()))
	}
}
